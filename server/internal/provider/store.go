package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/cryptobox"
	"yanzhi/server/internal/platform/db"
)

type Store struct {
	Pool *pgxpool.Pool
	Key  []byte
	HTTP Client
}

type Saved struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	BaseURL   string `json:"base_url"`
	ModelName string `json:"model_name"`
	APIKey    string `json:"api_key"`
	HasAPIKey bool   `json:"has_api_key"`
	Dimension *int   `json:"dimension"`
	IsActive  bool   `json:"is_active"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func maskStoredKey(last4 string) (string, bool) {
	trimmed := strings.TrimSpace(last4)
	if trimmed == "" {
		return "", false
	}
	return cryptobox.Mask(trimmed), true
}

func sealAPIKey(encKey []byte, rawKey string) (nonce, ct []byte, last4 string, err error) {
	trimmed := strings.TrimSpace(rawKey)
	nonce, ct, err = cryptobox.Seal(encKey, []byte(trimmed))
	if err != nil {
		return nil, nil, "", err
	}
	if trimmed == "" {
		return nonce, ct, "    ", nil
	}
	last4 = cryptobox.Last4(trimmed)
	for utf8.RuneCountInString(last4) < 4 {
		last4 += " "
	}
	return nonce, ct, last4, nil
}

func (s Store) List(ctx context.Context) ([]Saved, error) {
	if s.Pool == nil {
		return []Saved{}, nil
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, kind, name, protocol, base_url, model_name, api_key_last4, dimension, is_active, updated_at
		FROM model_configs
		ORDER BY kind, is_active DESC, updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Saved
	for rows.Next() {
		var item Saved
		var last4 string
		var dim *int
		var updatedAt time.Time
		if err := rows.Scan(
			&item.ID, &item.Kind, &item.Name, &item.Protocol,
			&item.BaseURL, &item.ModelName, &last4, &dim, &item.IsActive, &updatedAt,
		); err != nil {
			return nil, err
		}
		item.Protocol = NormalizeProtocol(item.Protocol)
		item.APIKey, item.HasAPIKey = maskStoredKey(last4)
		item.Dimension = dim
		item.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
		out = append(out, item)
	}
	if out == nil {
		out = []Saved{}
	}
	return out, rows.Err()
}

func (s Store) Load(ctx context.Context, kind string) (Remote, error) {
	return s.loadOne(ctx, `WHERE kind = $1 AND is_active = true`, kind)
}

func (s Store) LoadByID(ctx context.Context, id string) (Remote, error) {
	uid, ok := db.UUID(id)
	if !ok {
		return Remote{}, apperr.ErrNotFound
	}
	remote, err := s.loadOne(ctx, `WHERE id = $1`, uid)
	if errors.Is(err, apperr.ErrModelMissing) {
		return Remote{}, apperr.ErrNotFound
	}
	return remote, err
}

func (s Store) loadOne(ctx context.Context, whereClause string, arg any) (Remote, error) {
	if s.Pool == nil {
		return Remote{}, apperr.ErrModelMissing
	}
	var nonce, ct []byte
	var remote Remote
	var dim *int
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, kind, name, protocol, base_url, model_name, api_key_nonce, api_key_ciphertext, dimension
		FROM model_configs `+whereClause, arg).Scan(
		&remote.ID, &remote.Kind, &remote.Name, &remote.Protocol,
		&remote.BaseURL, &remote.Model, &nonce, &ct, &dim,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Remote{}, apperr.ErrModelMissing
	}
	if err != nil {
		return Remote{}, err
	}
	plain, err := cryptobox.Open(s.Key, nonce, ct)
	if err != nil {
		return Remote{}, apperr.ErrModelMissing
	}
	remote.Protocol = NormalizeProtocol(remote.Protocol)
	remote.APIKey = string(plain)
	if dim != nil {
		remote.Dimension = *dim
	}
	return remote, nil
}

func (s Store) ActiveGeneration(ctx context.Context) (int64, error) {
	var id int64
	err := s.Pool.QueryRow(ctx, `SELECT id FROM embedding_generations WHERE active LIMIT 1`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

type PutInput struct {
	Name           string
	Protocol       string
	BaseURL        string
	ModelName      string
	APIKey         *string
	Dimension      *int
	IsActive       *bool
	ConfirmReindex bool
}

func validateProfileInput(kind string, in *PutInput) error {
	if err := ValidateKindProtocol(kind, in.Protocol); err != nil {
		return err
	}
	in.Protocol = NormalizeProtocol(in.Protocol)
	in.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	in.ModelName = strings.TrimSpace(in.ModelName)
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = in.ModelName
	}
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 80 {
		return apperr.WithDetails("VALIDATION_ERROR", "配置名称需要在 1 到 80 个字符之间", map[string]any{"field": "name"})
	}
	if in.BaseURL == "" || in.ModelName == "" {
		return apperr.WithDetails("VALIDATION_ERROR", "地址和模型名不能为空", map[string]any{"field": "base_url"})
	}
	if kind == "embedding" {
		if in.Dimension == nil || *in.Dimension < 1 || *in.Dimension > 4096 {
			return apperr.WithDetails("VALIDATION_ERROR", "向量维度需要在 1 到 4096 之间", map[string]any{"field": "dimension"})
		}
	} else {
		in.Dimension = nil
	}
	return nil
}

func (s Store) checkEmbeddingReindex(ctx context.Context, newModel string, newDim int, confirm bool) (needsReindex bool, err error) {
	var genModel string
	var genDim int
	err = s.Pool.QueryRow(ctx, `SELECT model_name, dimension FROM embedding_generations WHERE active LIMIT 1`).Scan(&genModel, &genDim)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if genModel == newModel && genDim == newDim {
		return false, nil
	}
	n, err := s.vectorCount(ctx)
	if err != nil {
		return false, err
	}
	if n > 0 && !confirm {
		return false, apperr.ErrReindexConfirm
	}
	return true, nil
}

func (s Store) Create(ctx context.Context, kind string, in PutInput) (Saved, error) {
	if err := validateProfileInput(kind, &in); err != nil {
		return Saved{}, err
	}
	apiKey := ""
	if in.APIKey != nil {
		apiKey = strings.TrimSpace(*in.APIKey)
	}
	if apiKey == "" && RequiresAPIKey(in.Protocol) {
		return Saved{}, apperr.WithDetails("VALIDATION_ERROR", "请填写 API 密钥", map[string]any{"field": "api_key"})
	}
	_, err := s.Load(ctx, kind)
	noActive := errors.Is(err, apperr.ErrModelMissing)
	if err != nil && !noActive {
		return Saved{}, err
	}
	wantActive := noActive
	if !noActive && in.IsActive != nil {
		wantActive = *in.IsActive
	}

	var needsReindex bool
	if kind == "embedding" && wantActive {
		needsReindex, err = s.checkEmbeddingReindex(ctx, in.ModelName, *in.Dimension, in.ConfirmReindex)
		if err != nil {
			return Saved{}, err
		}
	}

	nonce, ct, last4, err := sealAPIKey(s.Key, apiKey)
	if err != nil {
		return Saved{}, err
	}
	id := db.NewID()
	uid := db.MustUUID(id)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Saved{}, err
	}
	defer tx.Rollback(ctx)
	if wantActive {
		if _, err := tx.Exec(ctx, `UPDATE model_configs SET is_active = false WHERE kind = $1 AND is_active = true`, kind); err != nil {
			return Saved{}, err
		}
	}
	var updatedAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO model_configs
			(id, kind, name, protocol, base_url, model_name, api_key_nonce, api_key_ciphertext, api_key_last4, dimension, is_active, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now(), now())
		RETURNING updated_at`,
		uid, kind, in.Name, in.Protocol, in.BaseURL, in.ModelName, nonce, ct, last4, in.Dimension, wantActive,
	).Scan(&updatedAt)
	if err != nil {
		return Saved{}, err
	}
	if kind == "embedding" && wantActive && needsReindex {
		if err := s.reindex(ctx, tx, in.ModelName, *in.Dimension); err != nil {
			return Saved{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Saved{}, err
	}
	masked, hasKey := maskStoredKey(last4)
	return Saved{
		ID:        id,
		Kind:      kind,
		Name:      in.Name,
		Protocol:  in.Protocol,
		BaseURL:   in.BaseURL,
		ModelName: in.ModelName,
		APIKey:    masked,
		HasAPIKey: hasKey,
		Dimension: in.Dimension,
		IsActive:  wantActive,
		UpdatedAt: updatedAt.UTC().Format(time.RFC3339),
	}, nil
}

func (s Store) Update(ctx context.Context, id string, in PutInput) (Saved, error) {
	uid, ok := db.UUID(id)
	if !ok {
		return Saved{}, apperr.ErrNotFound
	}
	var existing Remote
	var isActive bool
	var nonce, ct []byte
	var dim *int
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, kind, name, protocol, base_url, model_name, api_key_nonce, api_key_ciphertext, dimension, is_active
		FROM model_configs WHERE id = $1`, uid).Scan(
		&existing.ID, &existing.Kind, &existing.Name, &existing.Protocol,
		&existing.BaseURL, &existing.Model, &nonce, &ct, &dim, &isActive,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Saved{}, apperr.ErrNotFound
	}
	if err != nil {
		return Saved{}, err
	}
	plain, err := cryptobox.Open(s.Key, nonce, ct)
	if err != nil {
		return Saved{}, apperr.ErrModelMissing
	}
	existing.APIKey = string(plain)

	if strings.TrimSpace(in.Protocol) == "" {
		in.Protocol = existing.Protocol
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = existing.Name
	}
	if err := validateProfileInput(existing.Kind, &in); err != nil {
		return Saved{}, err
	}
	apiKey := ""
	if in.APIKey != nil {
		apiKey = strings.TrimSpace(*in.APIKey)
	}
	if apiKey == "" {
		apiKey = existing.APIKey
	}
	if apiKey == "" && RequiresAPIKey(in.Protocol) {
		return Saved{}, apperr.WithDetails("VALIDATION_ERROR", "请填写 API 密钥", map[string]any{"field": "api_key"})
	}

	var needsReindex bool
	if existing.Kind == "embedding" && isActive {
		needsReindex, err = s.checkEmbeddingReindex(ctx, in.ModelName, *in.Dimension, in.ConfirmReindex)
		if err != nil {
			return Saved{}, err
		}
	}

	newNonce, newCT, last4, err := sealAPIKey(s.Key, apiKey)
	if err != nil {
		return Saved{}, err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Saved{}, err
	}
	defer tx.Rollback(ctx)

	var updatedAt time.Time
	err = tx.QueryRow(ctx, `
		UPDATE model_configs
		SET name = $2,
		    protocol = $3,
		    base_url = $4,
		    model_name = $5,
		    api_key_nonce = $6,
		    api_key_ciphertext = $7,
		    api_key_last4 = $8,
		    dimension = $9,
		    updated_at = now()
		WHERE id = $1
		RETURNING updated_at`,
		uid, in.Name, in.Protocol, in.BaseURL, in.ModelName, newNonce, newCT, last4, in.Dimension,
	).Scan(&updatedAt)
	if err != nil {
		return Saved{}, err
	}
	if existing.Kind == "embedding" && isActive && needsReindex {
		if err := s.reindex(ctx, tx, in.ModelName, *in.Dimension); err != nil {
			return Saved{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Saved{}, err
	}
	masked, hasKey := maskStoredKey(last4)
	return Saved{
		ID:        existing.ID,
		Kind:      existing.Kind,
		Name:      in.Name,
		Protocol:  in.Protocol,
		BaseURL:   in.BaseURL,
		ModelName: in.ModelName,
		APIKey:    masked,
		HasAPIKey: hasKey,
		Dimension: in.Dimension,
		IsActive:  isActive,
		UpdatedAt: updatedAt.UTC().Format(time.RFC3339),
	}, nil
}

func (s Store) Activate(ctx context.Context, id string, confirmReindex bool) (Saved, error) {
	uid, ok := db.UUID(id)
	if !ok {
		return Saved{}, apperr.ErrNotFound
	}
	var item Saved
	var last4 string
	var dim *int
	var updatedAt time.Time
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, kind, name, protocol, base_url, model_name, api_key_last4, dimension, is_active, updated_at
		FROM model_configs WHERE id = $1`, uid).Scan(
		&item.ID, &item.Kind, &item.Name, &item.Protocol,
		&item.BaseURL, &item.ModelName, &last4, &dim, &item.IsActive, &updatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Saved{}, apperr.ErrNotFound
	}
	if err != nil {
		return Saved{}, err
	}
	item.Protocol = NormalizeProtocol(item.Protocol)
	item.APIKey, item.HasAPIKey = maskStoredKey(last4)
	item.Dimension = dim
	item.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
	if item.IsActive {
		return item, nil
	}

	var needsReindex bool
	if item.Kind == "embedding" {
		targetDim := 0
		if dim != nil {
			targetDim = *dim
		}
		needsReindex, err = s.checkEmbeddingReindex(ctx, item.ModelName, targetDim, confirmReindex)
		if err != nil {
			return Saved{}, err
		}
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Saved{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE model_configs SET is_active = false WHERE kind = $1 AND is_active = true`, item.Kind); err != nil {
		return Saved{}, err
	}
	if err := tx.QueryRow(ctx, `UPDATE model_configs SET is_active = true, updated_at = now() WHERE id = $1 RETURNING updated_at`, uid).Scan(&updatedAt); err != nil {
		return Saved{}, err
	}
	if item.Kind == "embedding" && needsReindex && dim != nil {
		if err := s.reindex(ctx, tx, item.ModelName, *dim); err != nil {
			return Saved{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Saved{}, err
	}
	item.IsActive = true
	item.UpdatedAt = updatedAt.UTC().Format(time.RFC3339)
	return item, nil
}

func (s Store) Delete(ctx context.Context, id string) error {
	uid, ok := db.UUID(id)
	if !ok {
		return apperr.ErrNotFound
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM model_configs WHERE id = $1`, uid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

// Put 兼容既有按 kind 覆盖当前生效配置的入口，无生效配置时新建并启用。
func (s Store) Put(ctx context.Context, kind string, in PutInput) (Saved, error) {
	if err := ValidateKindProtocol(kind, in.Protocol); err != nil {
		return Saved{}, err
	}
	current, err := s.Load(ctx, kind)
	if err == nil {
		return s.Update(ctx, current.ID, in)
	}
	if !errors.Is(err, apperr.ErrModelMissing) {
		return Saved{}, err
	}
	active := true
	in.IsActive = &active
	return s.Create(ctx, kind, in)
}

func (s Store) vectorCount(ctx context.Context) (int64, error) {
	var n int64
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM chunks WHERE embedding IS NOT NULL`).Scan(&n)
	return n, err
}

func (s Store) reindex(ctx context.Context, tx pgx.Tx, model string, dim int) error {
	var currentDim int
	err := tx.QueryRow(ctx, `SELECT dimension FROM embedding_generations WHERE active LIMIT 1`).Scan(&currentDim)
	if errors.Is(err, pgx.ErrNoRows) {
		currentDim = 1024
	} else if err != nil {
		return err
	}
	if currentDim != dim {
		stmt := fmt.Sprintf("ALTER TABLE chunks ALTER COLUMN embedding TYPE vector(%d) USING NULL", dim)
		if _, err := tx.Exec(ctx, stmt); err != nil {
			return err
		}
		qStmt := fmt.Sprintf("ALTER TABLE chunk_questions ALTER COLUMN embedding TYPE vector(%d) USING NULL", dim)
		if _, err := tx.Exec(ctx, qStmt); err != nil {
			return err
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE chunks SET embedding = NULL`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chunk_questions SET embedding = NULL`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE embedding_generations SET active = false WHERE active`); err != nil {
		return err
	}
	var gen int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO embedding_generations (model_name, dimension, active) VALUES ($1, $2, true) RETURNING id`,
		model, dim).Scan(&gen); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE kg_relations SET suspended = true WHERE suspended = false`); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT d.id::text, d.owner_id::text
		FROM documents d
		JOIN chunks c ON c.document_id = d.id`)
	if err != nil {
		return err
	}
	type pair struct{ doc, owner string }
	var docs []pair
	for rows.Next() {
		var p pair
		if err := rows.Scan(&p.doc, &p.owner); err != nil {
			rows.Close()
			return err
		}
		docs = append(docs, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range docs {
		tag, err := tx.Exec(ctx, `
			UPDATE documents
			SET status = 'pending', failure_reason = NULL, graph_status = NULL, graph_failure_reason = NULL,
			    embedding_generation = $2, cancel_requested = false, updated_at = now()
			WHERE id = $1`, db.MustUUID(p.doc), gen)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO jobs (id, kind, owner_id, target_id, request_id, priority, attempt, status, created_at)
			VALUES ($1, 'reembed', $2, $3, $4, 10, 1, 'pending', now())`,
			db.MustUUID(db.NewID()), db.MustUUID(p.owner), db.MustUUID(p.doc), db.MustUUID(db.NewID()))
		if err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" {
				continue
			}
			return err
		}
	}
	return nil
}

func (s Store) Probe(ctx context.Context, remote Remote) Probe {
	return s.HTTP.Probe(ctx, remote)
}

func (s Store) ResolveKey(ctx context.Context, kind, protocol, configID, base, model string, key *string, dim *int) (Remote, error) {
	if err := ValidateKindProtocol(kind, protocol); err != nil {
		return Remote{}, err
	}
	normProto := NormalizeProtocol(protocol)
	remote := Remote{
		ID:       strings.TrimSpace(configID),
		Kind:     kind,
		Protocol: normProto,
		BaseURL:  strings.TrimRight(strings.TrimSpace(base), "/"),
		Model:    strings.TrimSpace(model),
	}
	if dim != nil {
		remote.Dimension = *dim
	}
	if key != nil {
		if trimmed := strings.TrimSpace(*key); trimmed != "" {
			remote.APIKey = trimmed
			return remote, nil
		}
	}
	if !RequiresAPIKey(normProto) && remote.ID == "" {
		return remote, nil
	}
	if s.Pool == nil {
		return remote, nil
	}
	var saved Remote
	var err error
	if remote.ID != "" {
		saved, err = s.LoadByID(ctx, remote.ID)
	} else {
		saved, err = s.Load(ctx, kind)
	}
	if err != nil {
		return remote, nil
	}
	if remote.ID == "" && saved.Protocol != normProto {
		return remote, nil
	}
	if remote.BaseURL == "" {
		remote.BaseURL = saved.BaseURL
	}
	if remote.Model == "" {
		remote.Model = saved.Model
	}
	if strings.TrimSpace(protocol) == "" {
		remote.Protocol = saved.Protocol
	}
	remote.APIKey = saved.APIKey
	return remote, nil
}

func validKind(kind string) bool {
	switch kind {
	case "chat", "embedding", "rerank", "vision":
		return true
	default:
		return false
	}
}
