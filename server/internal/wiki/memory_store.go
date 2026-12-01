package wiki

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
)

type memPage struct {
	ID               string
	KBID             string
	OwnerID          string
	Slug             string
	Title            string
	CurrentVersionID string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type memVersion struct {
	ID        string
	PageID    string
	VersionNo int
	Body      string
	Sources   []SourceRef
	Origin    string
	CreatedAt time.Time
}

type memGeneration struct {
	ID             string
	KBID           string
	OwnerID        string
	Status         string
	TotalPages     int
	CompletedPages int
	ErrorMessage   *string
	CreatedAt      time.Time
	FinishedAt     *time.Time
}

// MemoryStore 基于 knowledge.MemoryStore 实现知识库 Wiki 内存存储。
type MemoryStore struct {
	kb *knowledge.MemoryStore

	mu          sync.RWMutex
	generations map[string]memGeneration
	pages       map[string]memPage
	kbSlugIndex map[string]map[string]string // kbID -> slug -> pageID
	versions    map[string][]memVersion
	versionByID map[string]memVersion
	links       map[string][]string // fromPageID -> []toPageID
}

// NewMemoryStore 创建内存 Wiki 存储。
func NewMemoryStore(kb *knowledge.MemoryStore) *MemoryStore {
	return &MemoryStore{
		kb:          kb,
		generations: make(map[string]memGeneration),
		pages:       make(map[string]memPage),
		kbSlugIndex: make(map[string]map[string]string),
		versions:    make(map[string][]memVersion),
		versionByID: make(map[string]memVersion),
		links:       make(map[string][]string),
	}
}

func (m *MemoryStore) ReadyKBChunks(ctx context.Context, owner, kbID string) (string, []ChunkSnapshot, error) {
	if m.kb == nil {
		return "", nil, apperr.ErrNotFound
	}
	kbRec, err := m.kb.GetKB(ctx, owner, kbID)
	if err != nil {
		return "", nil, err
	}
	raw, err := m.kb.KBReadyChunks(owner, kbID)
	if err != nil {
		return "", nil, err
	}
	out := make([]ChunkSnapshot, len(raw))
	for i, ch := range raw {
		out[i] = ChunkSnapshot{
			ChunkID:    ch.ChunkID,
			DocumentID: ch.DocumentID,
			Title:      ch.Title,
			PageStart:  ch.PageStart,
			Text:       ch.Text,
		}
	}
	return kbRec.Name, out, nil
}

func (m *MemoryStore) CreateGeneration(_ context.Context, owner, kbID string, totalPages int) (Generation, error) {
	now := time.Now().UTC()
	rec := memGeneration{
		ID:         uuid.NewString(),
		KBID:       kbID,
		OwnerID:    owner,
		Status:     GenRunning,
		TotalPages: totalPages,
		CreatedAt:  now,
	}
	m.mu.Lock()
	m.generations[rec.ID] = rec
	m.mu.Unlock()
	return toGeneration(rec), nil
}

func (m *MemoryStore) UpdateGenerationProgress(_ context.Context, owner, genID string, completedPages int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.generations[genID]
	if !ok || rec.OwnerID != owner {
		return apperr.ErrNotFound
	}
	rec.CompletedPages = completedPages
	m.generations[genID] = rec
	return nil
}

func (m *MemoryStore) FinishGeneration(_ context.Context, owner, genID, status string, completedPages int, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.generations[genID]
	if !ok || rec.OwnerID != owner {
		return apperr.ErrNotFound
	}
	now := time.Now().UTC()
	rec.Status = status
	rec.CompletedPages = completedPages
	rec.FinishedAt = &now
	if errMsg != "" {
		msg := errMsg
		rec.ErrorMessage = &msg
	} else {
		rec.ErrorMessage = nil
	}
	m.generations[genID] = rec
	return nil
}

func (m *MemoryStore) GetGeneration(_ context.Context, owner, kbID, genID string) (Generation, error) {
	if m.kb == nil || !m.kb.OwnsKB(owner, kbID) {
		return Generation{}, apperr.ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.generations[genID]
	if !ok || rec.OwnerID != owner || rec.KBID != kbID {
		return Generation{}, apperr.ErrNotFound
	}
	return toGeneration(rec), nil
}

func (m *MemoryStore) SaveGeneratedPage(_ context.Context, owner, kbID string, draft GeneratedDraft) (PageSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	if m.kbSlugIndex[kbID] == nil {
		m.kbSlugIndex[kbID] = make(map[string]string)
	}
	pageID, exists := m.kbSlugIndex[kbID][draft.Slug]
	var pg memPage
	if !exists {
		pageID = uuid.NewString()
		pg = memPage{
			ID:        pageID,
			KBID:      kbID,
			OwnerID:   owner,
			Slug:      draft.Slug,
			Title:     draft.Title,
			CreatedAt: now,
			UpdatedAt: now,
		}
		m.kbSlugIndex[kbID][draft.Slug] = pageID
	} else {
		pg = m.pages[pageID]
		pg.Title = draft.Title
		pg.UpdatedAt = now
	}

	nextVerNo := len(m.versions[pageID]) + 1
	ver := memVersion{
		ID:        uuid.NewString(),
		PageID:    pageID,
		VersionNo: nextVerNo,
		Body:      draft.Body,
		Sources:   cloneSourceRefs(draft.Sources),
		Origin:    OriginGenerated,
		CreatedAt: now,
	}
	m.versions[pageID] = append(m.versions[pageID], ver)
	m.versionByID[ver.ID] = ver
	pg.CurrentVersionID = ver.ID
	m.pages[pageID] = pg

	return m.buildSummaryLocked(pg, ver), nil
}

func (m *MemoryStore) SyncKBLinks(_ context.Context, owner, kbID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kb == nil || !m.kb.OwnsKB(owner, kbID) {
		return apperr.ErrNotFound
	}
	for id, pg := range m.pages {
		if pg.KBID == kbID && pg.OwnerID == owner {
			m.recomputePageLinksLocked(id)
		}
	}
	return nil
}

func (m *MemoryStore) ListPages(_ context.Context, owner, kbID string) ([]PageSummary, error) {
	if m.kb == nil || !m.kb.OwnsKB(owner, kbID) {
		return nil, apperr.ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	var out []PageSummary
	for _, pg := range m.pages {
		if pg.KBID == kbID && pg.OwnerID == owner {
			ver := m.versionByID[pg.CurrentVersionID]
			out = append(out, m.buildSummaryLocked(pg, ver))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Title != out[j].Title {
			return out[i].Title < out[j].Title
		}
		return out[i].ID < out[j].ID
	})
	if out == nil {
		out = []PageSummary{}
	}
	return out, nil
}

func (m *MemoryStore) GetPage(_ context.Context, owner, pageID string) (PageDetail, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	pg, ok := m.pages[pageID]
	if !ok || pg.OwnerID != owner || m.kb == nil || !m.kb.OwnsKB(owner, pg.KBID) {
		return PageDetail{}, apperr.ErrNotFound
	}
	ver := m.versionByID[pg.CurrentVersionID]
	return m.buildDetailLocked(pg, ver), nil
}

func (m *MemoryStore) EditPage(_ context.Context, owner, pageID string, in UpdatePageInput) (PageDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	pg, ok := m.pages[pageID]
	if !ok || pg.OwnerID != owner || m.kb == nil || !m.kb.OwnsKB(owner, pg.KBID) {
		return PageDetail{}, apperr.ErrNotFound
	}
	if pg.CurrentVersionID != in.BaseVersionID {
		return PageDetail{}, apperr.WithDetails("VERSION_CONFLICT", "Wiki 页面已被更新，请刷新后再试", map[string]any{
			"current_version_id": pg.CurrentVersionID,
		})
	}

	reqIDs := make([]string, 0, len(in.Sources))
	unique := make(map[string]struct{}, len(in.Sources))
	for _, s := range in.Sources {
		cid := strings.TrimSpace(s.ChunkID)
		if cid == "" {
			return PageDetail{}, apperr.WithDetails("VALIDATION_ERROR", "出处切块 ID 不能为空", map[string]any{"field": "sources"})
		}
		if _, dup := unique[cid]; dup {
			continue
		}
		unique[cid] = struct{}{}
		reqIDs = append(reqIDs, cid)
	}
	snaps, err := m.kb.LookupOwnedKBChunks(owner, pg.KBID, reqIDs)
	if err != nil {
		return PageDetail{}, err
	}
	if len(snaps) != len(reqIDs) {
		return PageDetail{}, apperr.WithDetails("VALIDATION_ERROR", "包含不存在或不属于当前知识库的出处切块", map[string]any{"field": "sources"})
	}
	sources := make([]SourceRef, len(snaps))
	for i, sn := range snaps {
		sources[i] = SourceRef{
			ChunkID:       sn.ChunkID,
			DocumentID:    sn.DocumentID,
			PageStart:     sn.PageStart,
			TitleSnapshot: sn.Title,
		}
	}

	now := time.Now().UTC()
	nextVerNo := len(m.versions[pageID]) + 1
	ver := memVersion{
		ID:        uuid.NewString(),
		PageID:    pageID,
		VersionNo: nextVerNo,
		Body:      in.Body,
		Sources:   sources,
		Origin:    OriginEdited,
		CreatedAt: now,
	}
	m.versions[pageID] = append(m.versions[pageID], ver)
	m.versionByID[ver.ID] = ver
	pg.Title = in.Title
	pg.CurrentVersionID = ver.ID
	pg.UpdatedAt = now
	m.pages[pageID] = pg

	m.recomputePageLinksLocked(pageID)
	return m.buildDetailLocked(pg, ver), nil
}

func (m *MemoryStore) ListVersions(_ context.Context, owner, pageID string) ([]PageVersion, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	pg, ok := m.pages[pageID]
	if !ok || pg.OwnerID != owner || m.kb == nil || !m.kb.OwnsKB(owner, pg.KBID) {
		return nil, apperr.ErrNotFound
	}
	raw := m.versions[pageID]
	out := make([]PageVersion, 0, len(raw))
	for i := len(raw) - 1; i >= 0; i-- {
		v := raw[i]
		out = append(out, PageVersion{
			ID:        v.ID,
			PageID:    v.PageID,
			VersionNo: v.VersionNo,
			Body:      v.Body,
			Sources:   cloneSourceRefs(v.Sources),
			Origin:    v.Origin,
			CreatedAt: clock.Format(v.CreatedAt),
		})
	}
	return out, nil
}

func (m *MemoryStore) RestoreVersion(_ context.Context, owner, pageID, versionID string) (PageDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	pg, ok := m.pages[pageID]
	if !ok || pg.OwnerID != owner || m.kb == nil || !m.kb.OwnsKB(owner, pg.KBID) {
		return PageDetail{}, apperr.ErrNotFound
	}
	target, ok := m.versionByID[versionID]
	if !ok || target.PageID != pageID {
		return PageDetail{}, apperr.ErrNotFound
	}

	now := time.Now().UTC()
	nextVerNo := len(m.versions[pageID]) + 1
	ver := memVersion{
		ID:        uuid.NewString(),
		PageID:    pageID,
		VersionNo: nextVerNo,
		Body:      target.Body,
		Sources:   cloneSourceRefs(target.Sources),
		Origin:    OriginRestored,
		CreatedAt: now,
	}
	m.versions[pageID] = append(m.versions[pageID], ver)
	m.versionByID[ver.ID] = ver
	pg.CurrentVersionID = ver.ID
	pg.UpdatedAt = now
	m.pages[pageID] = pg

	m.recomputePageLinksLocked(pageID)
	return m.buildDetailLocked(pg, ver), nil
}

func (m *MemoryStore) recomputePageLinksLocked(pageID string) {
	pg, ok := m.pages[pageID]
	if !ok {
		return
	}
	ver := m.versionByID[pg.CurrentVersionID]
	targets := ExtractPageTargets(ver.Body)
	if len(targets) == 0 {
		delete(m.links, pageID)
		return
	}

	byKey := make(map[string]string)
	for id, candidate := range m.pages {
		if candidate.KBID != pg.KBID || candidate.OwnerID != pg.OwnerID || id == pageID {
			continue
		}
		byKey[strings.ToLower(candidate.Title)] = id
		byKey[strings.ToLower(candidate.Slug)] = id
	}

	var toIDs []string
	seen := make(map[string]struct{})
	for _, t := range targets {
		tid, found := byKey[strings.ToLower(t)]
		if !found {
			continue
		}
		if _, dup := seen[tid]; dup {
			continue
		}
		seen[tid] = struct{}{}
		toIDs = append(toIDs, tid)
	}
	m.links[pageID] = toIDs
}

func (m *MemoryStore) buildSummaryLocked(pg memPage, ver memVersion) PageSummary {
	backCount := 0
	for fromID, targets := range m.links {
		if fromID == pg.ID {
			continue
		}
		for _, tid := range targets {
			if tid == pg.ID {
				backCount++
				break
			}
		}
	}
	return PageSummary{
		ID:               pg.ID,
		KBID:             pg.KBID,
		Slug:             pg.Slug,
		Title:            pg.Title,
		CurrentVersionID: pg.CurrentVersionID,
		VersionNo:        ver.VersionNo,
		SourceCount:      len(ver.Sources),
		LinkCount:        len(m.links[pg.ID]),
		BacklinkCount:    backCount,
		UpdatedAt:        clock.Format(pg.UpdatedAt),
	}
}

func (m *MemoryStore) buildDetailLocked(pg memPage, ver memVersion) PageDetail {
	outgoing := make([]LinkRef, 0, len(m.links[pg.ID]))
	for _, tid := range m.links[pg.ID] {
		if target, ok := m.pages[tid]; ok {
			outgoing = append(outgoing, LinkRef{ID: target.ID, Slug: target.Slug, Title: target.Title})
		}
	}
	var backlinks []LinkRef
	for fromID, targets := range m.links {
		if fromID == pg.ID {
			continue
		}
		for _, tid := range targets {
			if tid == pg.ID {
				if src, ok := m.pages[fromID]; ok {
					backlinks = append(backlinks, LinkRef{ID: src.ID, Slug: src.Slug, Title: src.Title})
				}
				break
			}
		}
	}
	sort.Slice(backlinks, func(i, j int) bool {
		return backlinks[i].Title < backlinks[j].Title
	})
	if backlinks == nil {
		backlinks = []LinkRef{}
	}
	sources := cloneSourceRefs(ver.Sources)
	if sources == nil {
		sources = []SourceRef{}
	}
	return PageDetail{
		ID:               pg.ID,
		KBID:             pg.KBID,
		Slug:             pg.Slug,
		Title:            pg.Title,
		CurrentVersionID: pg.CurrentVersionID,
		VersionNo:        ver.VersionNo,
		Body:             ver.Body,
		Sources:          sources,
		OutgoingLinks:    outgoing,
		Backlinks:        backlinks,
		CreatedAt:        clock.Format(pg.CreatedAt),
		UpdatedAt:        clock.Format(pg.UpdatedAt),
	}
}

func toGeneration(rec memGeneration) Generation {
	var finished *string
	if rec.FinishedAt != nil {
		s := clock.Format(*rec.FinishedAt)
		finished = &s
	}
	return Generation{
		ID:             rec.ID,
		KBID:           rec.KBID,
		Status:         rec.Status,
		TotalPages:     rec.TotalPages,
		CompletedPages: rec.CompletedPages,
		ErrorMessage:   rec.ErrorMessage,
		CreatedAt:      clock.Format(rec.CreatedAt),
		FinishedAt:     finished,
	}
}
