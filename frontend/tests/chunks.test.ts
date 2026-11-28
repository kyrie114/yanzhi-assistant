import { describe, expect, it } from 'vitest';
import {
  parseChunkItem,
  parseChunkPage,
  parseChunkRevisionList,
} from '../src/api/types';

describe('chunk management parsers', () => {
  it('parses ChunkItem and ChunkPage cleanly without requiring embeddings', () => {
    const page = parseChunkPage({
      items: [
        {
          id: 'c1',
          text: 'NEW-CHUNK',
          page_start: 4,
          kind: 'text',
          version_no: 2,
          paragraph_index: 3,
        },
      ],
      page: 1,
      page_size: 10,
      total: 1,
    });
    expect(page.total).toBe(1);
    expect(page.items[0]).toEqual({
      id: 'c1',
      text: 'NEW-CHUNK',
      pageStart: 4,
      kind: 'text',
      versionNo: 2,
      paragraphIndex: 3,
    });
  });

  it('clamps missing numeric metadata safely in parseChunkItem', () => {
    expect(parseChunkItem({ id: 'c2', text: 'text' })).toEqual({
      id: 'c2',
      text: 'text',
      pageStart: 1,
      kind: 'text',
      versionNo: 1,
      paragraphIndex: 1,
    });
  });

  it('parses ChunkRevisionList in version order', () => {
    const revs = parseChunkRevisionList({
      items: [
        {
          id: 'r1',
          version_no: 1,
          text: 'OLD-CHUNK',
          created_at: '2026-11-28T20:00:00+08:00',
        },
      ],
    });
    expect(revs).toEqual([
      {
        id: 'r1',
        versionNo: 1,
        text: 'OLD-CHUNK',
        createdAt: '2026-11-28T20:00:00+08:00',
      },
    ]);
  });
});
