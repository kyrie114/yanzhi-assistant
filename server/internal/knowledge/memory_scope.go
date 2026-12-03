package knowledge

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sort"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/textutil"
)

type parentChunkRecord struct {
	ID         string
	DocumentID string
	PageStart  int
	Text       string
}

type chunkQuestionRecord struct {
	Text      string
	Embedding []float32
	Terms     map[string]int
}

type chunkRecord struct {
	ID                  string
	DocumentID          string
	ParentID            string
	Kind                string
	PageStart           int
	ParagraphIndex      int
	Text                string
	VersionNo           int
	Embedding           []float32
	EmbeddingGeneration int64
	Terms               map[string]int
	TermCount           int
	Questions           []chunkQuestionRecord
}

type chunkRevisionRecord struct {
	ID        string
	ChunkID   string
	VersionNo int
	Text      string
	CreatedAt string
}

// MemoryChunkQuestion 描述切块预生成的检索问法及其向量。
type MemoryChunkQuestion struct {
	Text      string
	Embedding []float32
}

// MemoryChunkQuestionSnapshot 是供内存检索引擎只读消费的预生成问法快照。
type MemoryChunkQuestionSnapshot struct {
	Text      string
	Embedding []float32
	Terms     map[string]int
}

// MemoryParentChunk 描述注入内存知识库的父块数据。
type MemoryParentChunk struct {
	ID        string
	PageStart int
	Text      string
}

// MemoryChunkInput 描述注入内存知识库的子块数据。
type MemoryChunkInput struct {
	ID             string
	ParentID       string
	Kind           string
	PageStart      int
	ParagraphIndex int
	Text           string
	VersionNo      int
	Embedding      []float32
	Questions      []MemoryChunkQuestion
}

// MemoryChunkItem 描述内存知识库返回的分页切块摘要（不含向量）。
type MemoryChunkItem struct {
	ID             string
	Text           string
	PageStart      int
	Kind           string
	VersionNo      int
	ParagraphIndex int
}

// MemoryChunkRevision 描述内存知识库保存的切块历史修订版本。
type MemoryChunkRevision struct {
	ID        string
	VersionNo int
	Text      string
	CreatedAt string
}

// MemoryChunkSnapshot 是供内存检索引擎只读消费的切块快照，已拼接所属文档当前标题与父块文本。
type MemoryChunkSnapshot struct {
	ChunkID             string
	DocumentID          string
	Title               string
	PageStart           int
	ParagraphIndex      int
	Text                string
	ParentText          string
	Embedding           []float32
	EmbeddingGeneration int64
	Terms               map[string]int
	TermCount           int
	Questions           []MemoryChunkQuestionSnapshot
}

func (m *MemoryStore) deleteDocChunksLocked(docID string) {
	for _, cid := range m.docChunks[docID] {
		delete(m.chunks, cid)
		delete(m.revisions, cid)
	}
	delete(m.docChunks, docID)
	for _, pid := range m.docParents[docID] {
		delete(m.parents, pid)
	}
	delete(m.docParents, docID)
	delete(m.docTables, docID)
}

// SeedChunks 为测试或内存模式向指定文档写入父子切块与向量并自动统计关键词词频。
func (m *MemoryStore) SeedChunks(owner, docID string, generation int64, parents []MemoryParentChunk, chunks []MemoryChunkInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner {
		return apperr.ErrNotFound
	}
	m.deleteDocChunksLocked(docID)

	parentIDs := make([]string, 0, len(parents))
	for _, p := range parents {
		pid := p.ID
		if pid == "" {
			pid = uuid.NewString()
		}
		m.parents[pid] = parentChunkRecord{
			ID:         pid,
			DocumentID: docID,
			PageStart:  p.PageStart,
			Text:       p.Text,
		}
		parentIDs = append(parentIDs, pid)
	}
	m.docParents[docID] = parentIDs

	chunkIDs := make([]string, 0, len(chunks))
	for i, c := range chunks {
		cid := c.ID
		if cid == "" {
			cid = uuid.NewString()
		}
		termsList := textutil.Terms(c.Text)
		tf := make(map[string]int, len(termsList))
		for _, term := range termsList {
			tf[term]++
		}
		para := c.ParagraphIndex
		if para == 0 {
			para = i + 1
		}
		kind := c.Kind
		if kind == "" {
			kind = "text"
		}
		ver := c.VersionNo
		if ver <= 0 {
			ver = 1
		}
		vec := slices.Clone(c.Embedding)
		qRecs := make([]chunkQuestionRecord, 0, len(c.Questions))
		for _, q := range c.Questions {
			qTF := make(map[string]int)
			for _, term := range textutil.Terms(q.Text) {
				qTF[term]++
			}
			qRecs = append(qRecs, chunkQuestionRecord{
				Text:      q.Text,
				Embedding: slices.Clone(q.Embedding),
				Terms:     qTF,
			})
		}
		m.chunks[cid] = chunkRecord{
			ID:                  cid,
			DocumentID:          docID,
			ParentID:            c.ParentID,
			Kind:                kind,
			PageStart:           c.PageStart,
			ParagraphIndex:      para,
			Text:                c.Text,
			VersionNo:           ver,
			Embedding:           vec,
			EmbeddingGeneration: generation,
			Terms:               tf,
			TermCount:           len(termsList),
			Questions:           qRecs,
		}
		chunkIDs = append(chunkIDs, cid)
	}
	m.docChunks[docID] = chunkIDs
	return nil
}

// SetDocStatus 更新内存文档状态（供单测与 --in-memory 流水线推进 ready/pending 状态）。
func (m *MemoryStore) SetDocStatus(owner, docID, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner {
		return apperr.ErrNotFound
	}
	doc.Status = status
	doc.UpdatedAt = m.clock.Now().UTC()
	m.docs[docID] = doc
	return nil
}

// PatchKB 更新内存知识库的回答说明、检索阈值或图谱开关，校验规则与 PG Service.PatchKB 保持一致。
func (m *MemoryStore) PatchKB(ctx context.Context, owner, id string, raw map[string]json.RawMessage) (KB, error) {
	m.mu.Lock()
	kb, ok := m.kbs[id]
	if !ok || kb.OwnerID != owner {
		m.mu.Unlock()
		return KB{}, apperr.ErrNotFound
	}

	if v, exists := raw["answer_instruction"]; exists {
		if string(v) == "null" {
			kb.AnswerInstruction = nil
		} else {
			var text string
			if err := json.Unmarshal(v, &text); err != nil {
				m.mu.Unlock()
				return KB{}, apperr.WithDetails("VALIDATION_ERROR", "回答说明格式不正确", map[string]any{"field": "answer_instruction"})
			}
			if len([]rune(text)) > 2000 {
				m.mu.Unlock()
				return KB{}, apperr.WithDetails("VALIDATION_ERROR", "回答说明不能超过 2000 个字符", map[string]any{"field": "answer_instruction"})
			}
			kb.AnswerInstruction = &text
		}
	}
	if v, exists := raw["retrieval_threshold"]; exists {
		if string(v) == "null" {
			kb.RetrievalThreshold = nil
		} else {
			var n float64
			if err := json.Unmarshal(v, &n); err != nil || n < 0 || n > 1 {
				m.mu.Unlock()
				return KB{}, apperr.WithDetails("VALIDATION_ERROR", "检索阈值需要在 0 到 1 之间", map[string]any{"field": "retrieval_threshold"})
			}
			kb.RetrievalThreshold = &n
		}
	}
	if v, exists := raw["graph_enabled"]; exists {
		enabled := true
		if string(v) != "null" {
			if err := json.Unmarshal(v, &enabled); err != nil {
				m.mu.Unlock()
				return KB{}, apperr.WithDetails("VALIDATION_ERROR", "图谱开关格式不正确", map[string]any{"field": "graph_enabled"})
			}
		}
		kb.GraphEnabled = enabled
	}
	kb.UpdatedAt = m.clock.Now().UTC()
	m.kbs[id] = kb
	m.mu.Unlock()

	return m.GetKB(ctx, owner, id)
}

// ResolveScope 按参数(422) -> 目标归属(404) -> 就绪文档筛选(409) 的顺序解析内存范围。
func (m *MemoryStore) ResolveScope(ctx context.Context, owner string, rawIn ScopeInput) (ResolvedScope, error) {
	in, err := validateScopeInput(rawIn)
	if err != nil {
		return ResolvedScope{}, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	resolved := ResolvedScope{
		ownerID: owner,
		input:   in,
	}

	var matchedDocs []docRecord
	switch in.Type {
	case "kb":
		kb, ok := m.kbs[in.KBID]
		if !ok || kb.OwnerID != owner {
			return ResolvedScope{}, apperr.ErrNotFound
		}
		resolved.singleKB = true
		if kb.AnswerInstruction != nil {
			resolved.answerInstruction = *kb.AnswerInstruction
		}
		resolved.threshold = kb.RetrievalThreshold
		for _, doc := range m.docs {
			if doc.OwnerID == owner && doc.KBID == kb.ID && doc.Status == "ready" {
				matchedDocs = append(matchedDocs, doc)
			}
		}
	case "tags":
		tagSet := make(map[string]struct{}, len(in.TagIDs))
		for _, tid := range in.TagIDs {
			tag, ok := m.tags[tid]
			if !ok || tag.OwnerID != owner {
				return ResolvedScope{}, apperr.ErrNotFound
			}
			tagSet[tid] = struct{}{}
		}
		seen := make(map[string]struct{})
		for tid := range tagSet {
			for docID := range m.tagDocs[tid] {
				if _, already := seen[docID]; already {
					continue
				}
				seen[docID] = struct{}{}
				doc, ok := m.docs[docID]
				if ok && doc.OwnerID == owner && doc.Status == "ready" {
					matchedDocs = append(matchedDocs, doc)
				}
			}
		}
	case "documents":
		docSet := make(map[string]struct{}, len(in.DocumentIDs))
		for _, did := range in.DocumentIDs {
			doc, ok := m.docs[did]
			if !ok || doc.OwnerID != owner {
				return ResolvedScope{}, apperr.ErrNotFound
			}
			docSet[did] = struct{}{}
		}
		for did := range docSet {
			doc := m.docs[did]
			if doc.Status == "ready" {
				matchedDocs = append(matchedDocs, doc)
			}
		}
	default: // "all"
		for _, doc := range m.docs {
			if doc.OwnerID == owner && doc.Status == "ready" {
				matchedDocs = append(matchedDocs, doc)
			}
		}
	}

	if len(matchedDocs) == 0 {
		return ResolvedScope{}, apperr.ErrNoReadyDocs
	}
	slices.SortFunc(matchedDocs, func(a, b docRecord) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	for _, doc := range matchedDocs {
		resolved.docIDs = append(resolved.docIDs, doc.ID)
		if kb, ok := m.kbs[doc.KBID]; ok && kb.GraphEnabled {
			resolved.graphDocIDs = append(resolved.graphDocIDs, doc.ID)
		}
	}
	return resolved, nil
}

// ChunkDetail 返回指定内存文档下某个切片及其所属父块文本。
func (m *MemoryStore) ChunkDetail(ctx context.Context, owner, docID, chunkID string) (ChunkDetail, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner {
		return ChunkDetail{}, apperr.ErrNotFound
	}
	ch, ok := m.chunks[chunkID]
	if !ok || ch.DocumentID != docID {
		return ChunkDetail{}, apperr.ErrNotFound
	}
	var parentText string
	if ch.ParentID != "" {
		if p, exists := m.parents[ch.ParentID]; exists && p.DocumentID == docID {
			parentText = p.Text
		}
	}
	return ChunkDetail{
		Text:       ch.Text,
		PageStart:  ch.PageStart,
		ParentText: parentText,
	}, nil
}

// ScopedChunkSnapshots 返回允许范围且状态仍为 ready 的全部子块快照（每次读取动态取最新文档标题）。
func (m *MemoryStore) ScopedChunkSnapshots(owner string, docIDs []string) []MemoryChunkSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]MemoryChunkSnapshot, 0)
	for _, docID := range docIDs {
		doc, ok := m.docs[docID]
		if !ok || doc.OwnerID != owner || doc.Status != "ready" {
			continue
		}
		for _, cid := range m.docChunks[docID] {
			ch, ok := m.chunks[cid]
			if !ok {
				continue
			}
			var parentText string
			if ch.ParentID != "" {
				if p, exists := m.parents[ch.ParentID]; exists && p.DocumentID == docID {
					parentText = p.Text
				}
			}
			qSnaps := make([]MemoryChunkQuestionSnapshot, len(ch.Questions))
			for i, q := range ch.Questions {
				qSnaps[i] = MemoryChunkQuestionSnapshot{
					Text:      q.Text,
					Embedding: slices.Clone(q.Embedding),
					Terms:     maps.Clone(q.Terms),
				}
			}
			out = append(out, MemoryChunkSnapshot{
				ChunkID:             ch.ID,
				DocumentID:          doc.ID,
				Title:               doc.Title,
				PageStart:           ch.PageStart,
				ParagraphIndex:      ch.ParagraphIndex,
				Text:                ch.Text,
				ParentText:          parentText,
				Embedding:           slices.Clone(ch.Embedding),
				EmbeddingGeneration: ch.EmbeddingGeneration,
				Terms:               maps.Clone(ch.Terms),
				TermCount:           ch.TermCount,
				Questions:           qSnaps,
			})
		}
	}
	return out
}

func toMemoryChunkItem(ch chunkRecord) MemoryChunkItem {
	kind := ch.Kind
	if kind == "" {
		kind = "text"
	}
	ver := ch.VersionNo
	if ver <= 0 {
		ver = 1
	}
	return MemoryChunkItem{
		ID:             ch.ID,
		Text:           ch.Text,
		PageStart:      ch.PageStart,
		Kind:           kind,
		VersionNo:      ver,
		ParagraphIndex: ch.ParagraphIndex,
	}
}

// ListChunks 按段落序号分页返回内存文档下的切块摘要（不含向量）。
func (m *MemoryStore) ListChunks(owner, docID string, page, size int) ([]MemoryChunkItem, int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner {
		return nil, 0, apperr.ErrNotFound
	}
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	all := make([]chunkRecord, 0, len(m.docChunks[docID]))
	for _, cid := range m.docChunks[docID] {
		if ch, exists := m.chunks[cid]; exists {
			all = append(all, ch)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].ParagraphIndex != all[j].ParagraphIndex {
			return all[i].ParagraphIndex < all[j].ParagraphIndex
		}
		return all[i].ID < all[j].ID
	})
	total := len(all)
	offset := (page - 1) * size
	if offset >= total {
		return []MemoryChunkItem{}, total, nil
	}
	end := offset + size
	if end > total {
		end = total
	}
	out := make([]MemoryChunkItem, 0, end-offset)
	for _, ch := range all[offset:end] {
		out = append(out, toMemoryChunkItem(ch))
	}
	return out, total, nil
}

// ChunkForRevision 校验文档归属与就绪状态后返回指定切块的当前快照。
func (m *MemoryStore) ChunkForRevision(owner, docID, chunkID string) (MemoryChunkItem, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner {
		return MemoryChunkItem{}, apperr.ErrNotFound
	}
	ch, ok := m.chunks[chunkID]
	if !ok || ch.DocumentID != docID {
		return MemoryChunkItem{}, apperr.ErrNotFound
	}
	if doc.Status != "ready" {
		return MemoryChunkItem{}, apperr.ErrNotReady
	}
	return toMemoryChunkItem(ch), nil
}

// ReviseChunk 保留旧版本快照并更新内存切块正文、版本号、词频与向量，保持物理页码不变。
func (m *MemoryStore) ReviseChunk(owner, docID, chunkID, newText string, embedding []float32, generation int64) (MemoryChunkItem, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner {
		return MemoryChunkItem{}, false, apperr.ErrNotFound
	}
	ch, ok := m.chunks[chunkID]
	if !ok || ch.DocumentID != docID {
		return MemoryChunkItem{}, false, apperr.ErrNotFound
	}
	if doc.Status != "ready" {
		return MemoryChunkItem{}, false, apperr.ErrNotReady
	}
	if ch.Text == newText {
		return toMemoryChunkItem(ch), false, nil
	}
	oldVersion := ch.VersionNo
	if oldVersion <= 0 {
		oldVersion = 1
	}
	rev := chunkRevisionRecord{
		ID:        uuid.NewString(),
		ChunkID:   ch.ID,
		VersionNo: oldVersion,
		Text:      ch.Text,
		CreatedAt: clock.Format(m.clock.Now().UTC()),
	}
	m.revisions[ch.ID] = append(m.revisions[ch.ID], rev)

	termsList := textutil.Terms(newText)
	tf := make(map[string]int, len(termsList))
	for _, term := range termsList {
		tf[term]++
	}
	ch.Text = newText
	ch.VersionNo = oldVersion + 1
	ch.Terms = tf
	ch.TermCount = len(termsList)
	ch.Questions = nil
	if len(embedding) > 0 {
		ch.Embedding = slices.Clone(embedding)
	}
	if generation > 0 {
		ch.EmbeddingGeneration = generation
	}
	m.chunks[ch.ID] = ch
	return toMemoryChunkItem(ch), true, nil
}

// ListChunkRevisions 返回内存切块按版本号倒序排列的修订历史。
func (m *MemoryStore) ListChunkRevisions(owner, docID, chunkID string) ([]MemoryChunkRevision, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner {
		return nil, apperr.ErrNotFound
	}
	ch, ok := m.chunks[chunkID]
	if !ok || ch.DocumentID != docID {
		return nil, apperr.ErrNotFound
	}
	raw := m.revisions[chunkID]
	out := make([]MemoryChunkRevision, len(raw))
	for i := range raw {
		src := raw[len(raw)-1-i]
		out[i] = MemoryChunkRevision{
			ID:        src.ID,
			VersionNo: src.VersionNo,
			Text:      src.Text,
			CreatedAt: src.CreatedAt,
		}
	}
	return out, nil
}

// NoteDocChunks 按段落顺序返回属于指定所有者的文档切块只读列表，供单篇阅读要点生成与出处校验使用。
func (m *MemoryStore) NoteDocChunks(owner, docID string) ([]MemoryChunkItem, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner {
		return nil, apperr.ErrNotFound
	}
	out := make([]MemoryChunkItem, 0, len(m.docChunks[docID]))
	for _, cid := range m.docChunks[docID] {
		if ch, exists := m.chunks[cid]; exists {
			out = append(out, toMemoryChunkItem(ch))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ParagraphIndex != out[j].ParagraphIndex {
			return out[i].ParagraphIndex < out[j].ParagraphIndex
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// OwnsKB 判定指定知识库是否存在且归属于 owner，供内存 FAQ 存储做归属隔离校验。
func (m *MemoryStore) OwnsKB(owner, kbID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	kb, ok := m.kbs[kbID]
	return ok && kb.OwnerID == owner
}

// DocKBIDs 返回属于 owner 的资料列表所关联的去重知识库 ID 集合。
func (m *MemoryStore) DocKBIDs(owner string, docIDs []string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, did := range docIDs {
		doc, ok := m.docs[did]
		if !ok || doc.OwnerID != owner {
			continue
		}
		if _, dup := seen[doc.KBID]; dup {
			continue
		}
		seen[doc.KBID] = struct{}{}
		out = append(out, doc.KBID)
	}
	return out
}

// KBReadyChunks 返回属于 owner 且已就绪文档的切块快照列表，按文档与段落顺序排列，供知识库 Wiki 生成使用。
func (m *MemoryStore) KBReadyChunks(owner, kbID string) ([]MemoryChunkSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	kb, ok := m.kbs[kbID]
	if !ok || kb.OwnerID != owner {
		return nil, apperr.ErrNotFound
	}
	var docIDs []string
	for id, doc := range m.docs {
		if doc.OwnerID == owner && doc.KBID == kbID && doc.Status == "ready" {
			docIDs = append(docIDs, id)
		}
	}
	sort.Slice(docIDs, func(i, j int) bool {
		di, dj := m.docs[docIDs[i]], m.docs[docIDs[j]]
		if !di.CreatedAt.Equal(dj.CreatedAt) {
			return di.CreatedAt.Before(dj.CreatedAt)
		}
		return di.ID < dj.ID
	})
	out := make([]MemoryChunkSnapshot, 0)
	for _, did := range docIDs {
		doc := m.docs[did]
		docChunks := make([]chunkRecord, 0, len(m.docChunks[did]))
		for _, cid := range m.docChunks[did] {
			if ch, exists := m.chunks[cid]; exists {
				docChunks = append(docChunks, ch)
			}
		}
		sort.Slice(docChunks, func(i, j int) bool {
			if docChunks[i].ParagraphIndex != docChunks[j].ParagraphIndex {
				return docChunks[i].ParagraphIndex < docChunks[j].ParagraphIndex
			}
			return docChunks[i].ID < docChunks[j].ID
		})
		for _, ch := range docChunks {
			out = append(out, MemoryChunkSnapshot{
				ChunkID:        ch.ID,
				DocumentID:     doc.ID,
				Title:          doc.Title,
				PageStart:      ch.PageStart,
				ParagraphIndex: ch.ParagraphIndex,
				Text:           ch.Text,
			})
		}
	}
	return out, nil
}

// LookupOwnedKBChunks 校验切块是否全部归属于指定 owner 与 kbID，并按输入顺序去重返回快照。
func (m *MemoryStore) LookupOwnedKBChunks(owner, kbID string, chunkIDs []string) ([]MemoryChunkSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	kb, ok := m.kbs[kbID]
	if !ok || kb.OwnerID != owner {
		return nil, apperr.ErrNotFound
	}
	seen := make(map[string]struct{}, len(chunkIDs))
	out := make([]MemoryChunkSnapshot, 0, len(chunkIDs))
	for _, cid := range chunkIDs {
		if _, dup := seen[cid]; dup {
			continue
		}
		seen[cid] = struct{}{}
		ch, exists := m.chunks[cid]
		if !exists {
			continue
		}
		doc, docOK := m.docs[ch.DocumentID]
		if !docOK || doc.OwnerID != owner || doc.KBID != kbID {
			continue
		}
		out = append(out, MemoryChunkSnapshot{
			ChunkID:        ch.ID,
			DocumentID:     doc.ID,
			Title:          doc.Title,
			PageStart:      ch.PageStart,
			ParagraphIndex: ch.ParagraphIndex,
			Text:           ch.Text,
		})
	}
	return out, nil
}

// ScopedReadyDocs 返回属于 owner 且位于 allowedDocIDs 中的已就绪文档摘要列表，供深度查阅 list_documents 使用。
func (m *MemoryStore) ScopedReadyDocs(owner string, allowedDocIDs []string) []Doc {
	m.mu.RLock()
	defer m.mu.RUnlock()

	allow := make(map[string]struct{}, len(allowedDocIDs))
	for _, id := range allowedDocIDs {
		allow[id] = struct{}{}
	}
	var out []Doc
	for _, doc := range m.docs {
		if doc.OwnerID != owner || doc.Status != "ready" {
			continue
		}
		if _, ok := allow[doc.ID]; !ok {
			continue
		}
		out = append(out, m.toDoc(doc, false))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	if out == nil {
		return []Doc{}
	}
	return out
}

// ReadDocChunks 返回属于 owner 且已就绪的单个文档切块快照列表（按段落顺序），供深度查阅 read_chunks 使用。
func (m *MemoryStore) ReadDocChunks(owner, docID string, limit int) []MemoryChunkSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()

	doc, ok := m.docs[docID]
	if !ok || doc.OwnerID != owner || doc.Status != "ready" {
		return nil
	}
	raw := make([]chunkRecord, 0, len(m.docChunks[docID]))
	for _, cid := range m.docChunks[docID] {
		if ch, exists := m.chunks[cid]; exists {
			raw = append(raw, ch)
		}
	}
	sort.Slice(raw, func(i, j int) bool {
		if raw[i].ParagraphIndex != raw[j].ParagraphIndex {
			return raw[i].ParagraphIndex < raw[j].ParagraphIndex
		}
		return raw[i].ID < raw[j].ID
	})
	if limit > 0 && len(raw) > limit {
		raw = raw[:limit]
	}
	out := make([]MemoryChunkSnapshot, 0, len(raw))
	for _, ch := range raw {
		out = append(out, MemoryChunkSnapshot{
			ChunkID:        ch.ID,
			DocumentID:     doc.ID,
			Title:          doc.Title,
			PageStart:      ch.PageStart,
			ParagraphIndex: ch.ParagraphIndex,
			Text:           ch.Text,
		})
	}
	return out
}
