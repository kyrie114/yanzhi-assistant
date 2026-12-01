package notes

import (
	"context"
	"sort"
	"sync"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
)

// MemoryStore 基于 knowledge.MemoryStore 与内存 map 实现单篇阅读要点与版本历史存储。
type MemoryStore struct {
	kb             *knowledge.MemoryStore
	clock          clock.Clock
	mu             sync.RWMutex
	notesByDoc     map[string]Note
	docByNoteID    map[string]string
	versionsByNote map[string][]Version
}

// NewMemoryStore 创建内存阅读要点存储。
func NewMemoryStore(kb *knowledge.MemoryStore) *MemoryStore {
	return &MemoryStore{
		kb:             kb,
		clock:          clock.System{},
		notesByDoc:     make(map[string]Note),
		docByNoteID:    make(map[string]string),
		versionsByNote: make(map[string][]Version),
	}
}

func (m *MemoryStore) GetDocMeta(_ context.Context, owner, docID string) (DocMeta, error) {
	if m.kb == nil {
		return DocMeta{}, apperr.ErrNotFound
	}
	meta, ok := m.kb.ReadingDocMeta(owner, docID)
	if !ok {
		return DocMeta{}, apperr.ErrNotFound
	}
	return DocMeta{
		ID:               meta.ID,
		OwnerID:          meta.OwnerID,
		Title:            meta.Title,
		Status:           meta.Status,
		HasPhysicalPages: meta.HasPhysicalPages,
	}, nil
}

func (m *MemoryStore) ListDocChunks(_ context.Context, owner, docID string) ([]ChunkSource, error) {
	if m.kb == nil {
		return nil, apperr.ErrNotFound
	}
	raw, err := m.kb.NoteDocChunks(owner, docID)
	if err != nil {
		return nil, err
	}
	out := make([]ChunkSource, len(raw))
	for i, ch := range raw {
		out[i] = ChunkSource{
			ID:             ch.ID,
			PageStart:      ch.PageStart,
			ParagraphIndex: ch.ParagraphIndex,
			Text:           ch.Text,
		}
	}
	return out, nil
}

func (m *MemoryStore) GetNote(ctx context.Context, owner, docID string) (*Note, error) {
	if _, err := m.GetDocMeta(ctx, owner, docID); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	rec, ok := m.notesByDoc[docID]
	if !ok {
		return nil, nil
	}
	copyNote := rec
	copyNote.Sections = CloneSections(rec.Sections)
	return &copyNote, nil
}

func (m *MemoryStore) SaveVersion(ctx context.Context, owner, docID string, sections []Section) (Note, error) {
	if _, err := m.GetDocMeta(ctx, owner, docID); err != nil {
		return Note{}, err
	}
	now := clock.Format(m.clock.Now().UTC())

	m.mu.Lock()
	defer m.mu.Unlock()

	note, exists := m.notesByDoc[docID]
	if !exists {
		note = Note{
			ID:         uuid.NewString(),
			DocumentID: docID,
			CreatedAt:  now,
		}
	}
	nextVer := note.VersionNo + 1
	verID := uuid.NewString()
	cloned := CloneSections(sections)

	ver := Version{
		ID:        verID,
		NoteID:    note.ID,
		VersionNo: nextVer,
		Sections:  cloned,
		CreatedAt: now,
	}
	m.versionsByNote[note.ID] = append(m.versionsByNote[note.ID], ver)

	note.CurrentVersionID = verID
	note.VersionNo = nextVer
	note.Sections = CloneSections(sections)
	note.UpdatedAt = now

	m.notesByDoc[docID] = note
	m.docByNoteID[note.ID] = docID

	out := note
	out.Sections = CloneSections(note.Sections)
	return out, nil
}

func (m *MemoryStore) ListVersions(ctx context.Context, owner, noteID string) ([]Version, error) {
	m.mu.RLock()
	docID, ok := m.docByNoteID[noteID]
	raw := m.versionsByNote[noteID]
	m.mu.RUnlock()

	if !ok {
		return nil, apperr.ErrNotFound
	}
	if _, err := m.GetDocMeta(ctx, owner, docID); err != nil {
		return nil, apperr.ErrNotFound
	}

	out := make([]Version, len(raw))
	for i, v := range raw {
		out[i] = Version{
			ID:        v.ID,
			NoteID:    v.NoteID,
			VersionNo: v.VersionNo,
			Sections:  CloneSections(v.Sections),
			CreatedAt: v.CreatedAt,
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].VersionNo > out[j].VersionNo
	})
	return out, nil
}
