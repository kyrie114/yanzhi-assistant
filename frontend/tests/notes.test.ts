import { describe, expect, it } from 'vitest';
import {
  parseDocumentNoteResponse,
  parseNoteDraft,
  parseNoteVersionList,
} from '../src/api/types';
import {
  formatNoteCitationLabel,
  isValidNoteDraft,
  readingPageTarget,
} from '../src/lib/notes';

const FIVE_SECTIONS = [
  { key: 'research_problem', title: '研究问题', content: '解决微调显存瓶颈。', citations: [{ chunk_id: 'c1', page_start: 2 }] },
  { key: 'method', title: '方法', content: '结构化稀疏低秩适配。', citations: [{ chunk_id: 'c2', page_start: 4 }] },
  { key: 'experiment_setup', title: '实验设置', content: 'GLUE 与 MMLU 评测。', citations: [{ chunk_id: 'c3', page_start: 7 }] },
  { key: 'main_conclusions', title: '主要结论', content: '精度保持且显存降低。', citations: [{ chunk_id: 'c3', page_start: 7 }] },
  { key: 'limitations', title: '局限性', content: '超长上下文受限。', citations: [{ chunk_id: 'c3', page_start: 7 }] },
];

describe('reading notes parsers and helpers', () => {
  it('parses NoteDraft with all five canonical sections and page citations', () => {
    const draft = parseNoteDraft({
      document_id: 'doc-1',
      title: 'SparseLoRA',
      sections: FIVE_SECTIONS,
      segmented: true,
    });
    expect(draft.documentId).toBe('doc-1');
    expect(draft.segmented).toBe(true);
    expect(draft.sections).toHaveLength(5);
    expect(draft.sections[0]?.citations[0]).toEqual({ chunkId: 'c1', pageStart: 2 });
    expect(isValidNoteDraft(draft.sections)).toBe(true);
  });

  it('parses nullable DocumentNoteResponse and preserves version metadata', () => {
    expect(parseDocumentNoteResponse({ note: null })).toBeNull();
    const note = parseDocumentNoteResponse({
      note: {
        id: 'note-1',
        document_id: 'doc-1',
        current_version_id: 'ver-2',
        version_no: 2,
        sections: FIVE_SECTIONS,
        created_at: '2026-12-01T11:00:00+08:00',
        updated_at: '2026-12-01T11:10:00+08:00',
      },
    });
    expect(note?.id).toBe('note-1');
    expect(note?.versionNo).toBe(2);
    expect(note?.sections[1]?.title).toBe('方法');
  });

  it('parses NoteVersionList and formats FR-29 reading links cleanly', () => {
    const versions = parseNoteVersionList({
      items: [
        { id: 'ver-2', note_id: 'note-1', version_no: 2, sections: FIVE_SECTIONS, created_at: '2026-12-01T11:10:00+08:00' },
        { id: 'ver-1', note_id: 'note-1', version_no: 1, sections: FIVE_SECTIONS, created_at: '2026-12-01T11:00:00+08:00' },
      ],
    });
    expect(versions.map((v) => v.versionNo)).toEqual([2, 1]);
    expect(formatNoteCitationLabel(4)).toBe('第 4 页');
    expect(readingPageTarget('doc/1', 4)).toBe('/documents/doc%2F1/reading?page=4');
    expect(isValidNoteDraft(versions[0]?.sections.slice(0, 4) ?? [])).toBe(false);
  });
});
