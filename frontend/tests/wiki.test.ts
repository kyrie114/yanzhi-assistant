import { describe, expect, it } from 'vitest';
import {
  parseWikiGeneration,
  parseWikiPageDetail,
  parseWikiPageSummaryList,
  parseWikiPageVersionList,
} from '../src/api/types';
import {
  isWikiConflictError,
  parseWikiBodySegments,
  wikiVersionOriginLabel,
} from '../src/lib/wiki';

describe('wiki helpers and parsers (FR-16)', () => {
  it('parses [[page:...]] tokens inside wiki body without dropping text', () => {
    const segs = parseWikiBodySegments('LoRA 通过低秩矩阵微调 [c1]，详见 [[page:QLoRA 量化]] 与 [[page:Transformer]]。');
    expect(segs).toEqual([
      { kind: 'text', text: 'LoRA 通过低秩矩阵微调 [c1]，详见 ' },
      { kind: 'page-link', target: 'QLoRA 量化' },
      { kind: 'text', text: ' 与 ' },
      { kind: 'page-link', target: 'Transformer' },
      { kind: 'text', text: '。' },
    ]);
  });

  it('maps version origin labels and version conflict detection', () => {
    expect(wikiVersionOriginLabel('generated')).toBe('自动生成');
    expect(wikiVersionOriginLabel('edited')).toBe('手动编辑');
    expect(wikiVersionOriginLabel('restored')).toBe('历史恢复');
    expect(isWikiConflictError('VERSION_CONFLICT')).toBe(true);
    expect(isWikiConflictError('VALIDATION_ERROR')).toBe(false);
  });

  it('parses wiki generation, summary list, detail, and version history payloads', () => {
    const gen = parseWikiGeneration({
      id: 'gen-1',
      kb_id: 'kb-1',
      status: 'succeeded',
      total_pages: 2,
      completed_pages: 2,
      error_message: null,
      created_at: '2026-12-01T12:00:00+08:00',
      finished_at: '2026-12-01T12:00:02+08:00',
    });
    expect(gen.status).toBe('succeeded');
    expect(gen.completedPages).toBe(2);

    const list = parseWikiPageSummaryList({
      items: [
        {
          id: 'pg-1',
          kb_id: 'kb-1',
          slug: 'lora',
          title: 'LoRA 微调',
          current_version_id: 'ver-2',
          version_no: 2,
          source_count: 1,
          link_count: 1,
          backlink_count: 1,
          updated_at: '2026-12-01T12:00:00+08:00',
        },
      ],
    });
    expect(list).toHaveLength(1);
    expect(list[0]?.versionNo).toBe(2);

    const detail = parseWikiPageDetail({
      id: 'pg-1',
      kb_id: 'kb-1',
      slug: 'lora',
      title: 'LoRA 微调',
      current_version_id: 'ver-2',
      version_no: 2,
      body: '正文 [[page:QLoRA 量化]]',
      sources: [{ chunk_id: 'c1', document_id: 'd1', page_start: 2, title_snapshot: 'LoRA' }],
      outgoing_links: [{ id: 'pg-2', slug: 'qlora', title: 'QLoRA 量化' }],
      backlinks: [{ id: 'pg-2', slug: 'qlora', title: 'QLoRA 量化' }],
      created_at: '2026-12-01T12:00:00+08:00',
      updated_at: '2026-12-01T12:00:00+08:00',
    });
    expect(detail.sources[0]?.pageStart).toBe(2);
    expect(detail.backlinks[0]?.title).toBe('QLoRA 量化');

    const vers = parseWikiPageVersionList({
      items: [
        {
          id: 'ver-2',
          page_id: 'pg-1',
          version_no: 2,
          body: 'v2',
          sources: [{ chunk_id: 'c1', document_id: 'd1', page_start: 2, title_snapshot: 'LoRA' }],
          origin: 'restored',
          created_at: '2026-12-01T12:01:00+08:00',
        },
      ],
    });
    expect(vers[0]?.origin).toBe('restored');
  });
});
