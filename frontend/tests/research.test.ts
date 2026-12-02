import { describe, expect, it } from 'vitest';
import { parseResearchTask } from '../src/api/types';
import {
  mergeResearchStep,
  researchActionLabel,
  researchStatusBadgeClass,
  researchStatusLabel,
  toQACitations,
} from '../src/lib/research';

describe('research helpers and parsers (FR-14)', () => {
  it('maps action and status labels cleanly', () => {
    expect(researchActionLabel('search_kb')).toBe('检索资料');
    expect(researchActionLabel('table_columns')).toBe('查看表格列说明');
    expect(researchActionLabel('answer')).toBe('整理回答');
    expect(researchStatusLabel('stopped')).toBe('已停止');
    expect(researchStatusBadgeClass('completed')).toBe('badge-success');
  });

  it('merges SSE step events idempotently ordered by position', () => {
    const s1Run = {
      id: 'st-1',
      taskId: 't-1',
      position: 1,
      action: 'list_documents',
      actionLabel: '列出资料',
      paramsSummary: {},
      resultRefs: [],
      status: 'running',
      startedAt: '2026-12-02T10:00:00+08:00',
      elapsedMs: null,
    };
    const s1Done = { ...s1Run, status: 'succeeded', elapsedMs: 18 };
    const s2Run = { ...s1Run, id: 'st-2', position: 2, action: 'search_kb', actionLabel: '检索资料' };

    let list = mergeResearchStep([], s2Run);
    list = mergeResearchStep(list, s1Run);
    list = mergeResearchStep(list, s1Done);
    expect(list).toHaveLength(2);
    expect(list[0]?.position).toBe(1);
    expect(list[0]?.status).toBe('succeeded');
    expect(list[1]?.position).toBe(2);
  });

  it('parses task payload and maps citations for CitationList', () => {
    const task = parseResearchTask({
      id: 't-1',
      question: '比较三篇论文的实验设置',
      status: 'completed',
      status_label: '已完成',
      step_limit: 8,
      failed_step: null,
      answer: '汇总结论。',
      citations: [
        {
          id: 'cit-1',
          chunk_id: 'c-1',
          document_id: 'd-1',
          title_snapshot: 'Paper A',
          page_start: 3,
          label: 'Paper A, 第 3 页',
        },
      ],
      steps: [],
      created_at: '2026-12-02T10:00:00+08:00',
      finished_at: '2026-12-02T10:00:05+08:00',
    });
    expect(task.status).toBe('completed');
    const cits = toQACitations(task.citations);
    expect(cits[0]?.label).toBe('Paper A, 第 3 页');
    expect(cits[0]?.documentId).toBe('d-1');
  });
});
