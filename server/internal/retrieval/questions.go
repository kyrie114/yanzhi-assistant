package retrieval

import (
	"context"
	"sort"

	"github.com/pgvector/pgvector-go"

	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/textutil"
)

var (
	_ QuestionRecaller = (*PGCorpus)(nil)
	_ QuestionRecaller = (*MemoryCorpus)(nil)
)

const (
	questionVectorSQL = `
SELECT c.id::text, MAX(1 - (q.embedding <=> $1)) AS similarity
FROM chunk_questions q
JOIN chunks c ON c.id = q.chunk_id
JOIN documents d ON d.id = c.document_id
WHERE d.owner_id = $2
  AND d.status = 'ready'
  AND q.embedding_generation = $3
  AND q.embedding IS NOT NULL
  AND d.id = ANY($4::uuid[])
GROUP BY c.id
ORDER BY similarity DESC
LIMIT 20`

	questionKeywordSQL = `
SELECT p.chunk_id::text, SUM(p.tf)::int AS hits
FROM chunk_postings p
JOIN chunks c ON c.id = p.chunk_id
JOIN documents d ON d.id = c.document_id
WHERE d.owner_id = $1
  AND d.status = 'ready'
  AND c.embedding_generation = d.embedding_generation
  AND p.field = 'question'
  AND d.id = ANY($2::uuid[])
  AND p.term = ANY($3::text[])
GROUP BY p.chunk_id
ORDER BY hits DESC, p.chunk_id::text ASC
LIMIT 20`
)

// QuestionRecall recalls parent chunk IDs from pre-generated chunk_questions (vector + keyword) under strict tenant & status SQL filters.
func (c *PGCorpus) QuestionRecall(ctx context.Context, scope Scope, vec []float32, gen int64, query string, limit int) ([]string, error) {
	if scope == nil {
		return nil, nil
	}
	ownerUUID, ok := db.UUID(scope.OwnerID())
	if !ok {
		return nil, nil
	}
	docUUIDs, ok := db.UUIDs(scope.DocIDs())
	if !ok || len(docUUIDs) == 0 {
		return nil, nil
	}

	var vecIDs []string
	if len(vec) > 0 {
		rows, err := c.Pool.Query(ctx, questionVectorSQL, pgvector.NewVector(vec), ownerUUID, gen, docUUIDs)
		if err != nil {
			return nil, err
		}
		var rawIDs []string
		var scores []float64
		for rows.Next() {
			var id string
			var sim float64
			if err := rows.Scan(&id, &sim); err != nil {
				rows.Close()
				return nil, err
			}
			rawIDs = append(rawIDs, id)
			scores = append(scores, sim)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		vecIDs = FilterThreshold(rawIDs, scores, scope.ThresholdOr(0.3))
	}

	var kwIDs []string
	if terms := textutil.Terms(query); len(terms) > 0 {
		rows, err := c.Pool.Query(ctx, questionKeywordSQL, ownerUUID, docUUIDs, terms)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var hits int
			if err := rows.Scan(&id, &hits); err != nil {
				rows.Close()
				return nil, err
			}
			if hits > 0 {
				kwIDs = append(kwIDs, id)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}

	return Merge(vecIDs, kwIDs, 60, limit), nil
}

// QuestionRecall searches pre-generated questions stored in memory snapshots by vector similarity and keyword overlap.
func (m *MemoryCorpus) QuestionRecall(_ context.Context, scope Scope, vec []float32, gen int64, query string, limit int) ([]string, error) {
	if m.source == nil || scope == nil {
		return nil, nil
	}
	snapshots := m.source.ScopedChunks(scope.OwnerID(), scope.DocIDs())
	if len(snapshots) == 0 {
		return nil, nil
	}
	threshold := scope.ThresholdOr(0.3)

	var vecIDs []string
	if len(vec) > 0 {
		type scored struct {
			id  string
			sim float64
		}
		var cands []scored
		for _, snap := range snapshots {
			if snap.EmbeddingGeneration != gen || len(snap.Questions) == 0 {
				continue
			}
			best := -1.0
			for _, q := range snap.Questions {
				if len(q.Embedding) == 0 || len(q.Embedding) != len(vec) {
					continue
				}
				if sim := cosineSimilarity(vec, q.Embedding); sim > best {
					best = sim
				}
			}
			if best >= threshold {
				cands = append(cands, scored{id: snap.ChunkID, sim: best})
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].sim == cands[j].sim {
				return cands[i].id < cands[j].id
			}
			return cands[i].sim > cands[j].sim
		})
		for _, c := range cands {
			vecIDs = append(vecIDs, c.id)
		}
	}

	var kwIDs []string
	if terms := uniqueQueryTerms(query); len(terms) > 0 {
		type scored struct {
			id   string
			hits int
		}
		var cands []scored
		for _, snap := range snapshots {
			if len(snap.Questions) == 0 {
				continue
			}
			hits := 0
			for _, q := range snap.Questions {
				for _, t := range terms {
					hits += q.Terms[t]
				}
			}
			if hits > 0 {
				cands = append(cands, scored{id: snap.ChunkID, hits: hits})
			}
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].hits == cands[j].hits {
				return cands[i].id < cands[j].id
			}
			return cands[i].hits > cands[j].hits
		})
		for _, c := range cands {
			kwIDs = append(kwIDs, c.id)
		}
	}

	return Merge(vecIDs, kwIDs, 60, limit), nil
}

func uniqueQueryTerms(query string) []string {
	raw := textutil.Terms(query)
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, t := range raw {
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}
