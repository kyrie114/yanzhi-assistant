import { describe, expect, it } from 'vitest';
import { parseAdminLogPage, parseIngestProgress } from '../src/api/types';
import {
  ADMIN_LOG_PAGE_SIZE,
  buildAdminLogsQuery,
  logTypeLabel,
  stageBadgeClass,
  stageLabel,
  stageStatusLabel,
  totalLogPages,
} from '../src/lib/observe';

describe('observe log helpers and parsers (FR-23)', () => {
  it('builds admin logs query with fixed page and trimmed optional filters', () => {
    const qs = buildAdminLogsQuery({
      type: 'model',
      userId: ' user-123 ',
      from: '2026-11-20',
      to: '',
      page: 2,
    });
    expect(qs.get('type')).toBe('model');
    expect(qs.get('user_id')).toBe('user-123');
    expect(qs.get('from')).toBe('2026-11-20');
    expect(qs.has('to')).toBe(false);
    expect(qs.get('page')).toBe('2');
  });

  it('computes fixed 50-per-page pagination and stage labels', () => {
    expect(ADMIN_LOG_PAGE_SIZE).toBe(50);
    expect(totalLogPages(0)).toBe(1);
    expect(totalLogPages(50)).toBe(1);
    expect(totalLogPages(55)).toBe(2);
    expect(logTypeLabel('research')).toBe('深度查阅');
    expect(stageLabel('recognize')).toBe('识别');
    expect(stageStatusLabel('succeeded')).toBe('已完成');
    expect(stageBadgeClass('failed')).toBe('badge-danger');
  });

  it('parses admin log page and ingest progress payloads cleanly', () => {
    const page = parseAdminLogPage({
      items: [
        {
          id: 'log-1',
          type: 'request',
          request_id: 'req-1',
          user_id: 'user-1',
          method: 'GET',
          path: '/api/v1/kbs',
          status: '200',
          status_code: 200,
          elapsed_ms: 12,
          summary: 'GET /api/v1/kbs -> 200 (12ms)',
          created_at: '2026-11-20T10:00:00+08:00',
        },
      ],
      total: 1,
      page: 1,
      page_size: 50,
    });
    expect(page.pageSize).toBe(50);
    expect(page.items[0]?.method).toBe('GET');

    const prog = parseIngestProgress({
      document_id: 'doc-1',
      document_status: '解析中',
      attempt: 2,
      manual_retry_count: 1,
      heartbeat_at: '2026-11-20T10:00:00+08:00',
      stages: [
        { name: 'fetch', status: 'succeeded', started_at: '2026-11-20T09:59:50+08:00', finished_at: '2026-11-20T09:59:52+08:00' },
        { name: 'parse', status: 'running', started_at: '2026-11-20T09:59:53+08:00', finished_at: null },
      ],
    });
    expect(prog.attempt).toBe(2);
    expect(prog.manualRetryCount).toBe(1);
    expect(prog.stages).toHaveLength(2);
    expect(prog.stages[1]?.status).toBe('running');
  });
});
