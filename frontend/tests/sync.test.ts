import { describe, expect, it } from 'vitest';
import {
  syncKindLabel,
  syncStatusLabel,
  validateSyncSourceInput,
} from '../src/lib/sync';
import { parseSyncRunResult, parseSyncSourceList } from '../src/api/types';

describe('source sync helpers and parsers', () => {
  it('validates source URLs and renders labels', () => {
    expect(validateSyncSourceInput({ kind: 'rss', url: '' }).ok).toBe(false);
    expect(validateSyncSourceInput({ kind: 'webpage', url: 'ftp://example.com' }).ok).toBe(false);
    expect(validateSyncSourceInput({
      kind: 'rss',
      url: '  https://blog.example.com/feed.xml  ',
      title: '  研究博客  ',
    })).toEqual({
      ok: true,
      kind: 'rss',
      url: 'https://blog.example.com/feed.xml',
      title: '研究博客',
    });
    expect(syncKindLabel('rss')).toBe('RSS 订阅');
    expect(syncKindLabel('webpage')).toBe('网页地址');
    expect(syncStatusLabel('idle')).toBe('未同步');
    expect(syncStatusLabel('ok')).toBe('正常');
    expect(syncStatusLabel('failed')).toBe('失败');
  });

  it('parses sync source list and sync run result', () => {
    const sources = parseSyncSourceList({
      items: [
        {
          id: 'src-1',
          kb_id: 'kb-1',
          kind: 'webpage',
          url: 'https://private.example.com/auth',
          title: '受保护页面',
          status: 'failed',
          last_error: '需要登录才能访问该地址',
          created_at: '2026-06-02T10:00:00+08:00',
          updated_at: '2026-06-02T10:05:00+08:00',
        },
      ],
    });
    expect(sources).toHaveLength(1);
    expect(sources[0]?.status).toBe('failed');
    expect(sources[0]?.lastError).toBe('需要登录才能访问该地址');

    const run = parseSyncRunResult({
      source: sources[0],
      created_count: 1,
      skipped_count: 0,
      document_ids: ['doc-1'],
      skipped: false,
    });
    expect(run.createdCount).toBe(1);
    expect(run.documentIds).toEqual(['doc-1']);
  });
});
