import type { Citation, ResearchCitation, ResearchStep } from '../api/types';

const ACTION_LABELS: Readonly<Record<string, string>> = {
  search_kb: '检索资料',
  read_chunks: '阅读片段',
  list_documents: '列出资料',
  query_graph: '查看图谱',
  search_wiki: '查看主题页',
  table_columns: '查看表格列说明',
  answer: '整理回答',
};

const STATUS_LABELS: Readonly<Record<string, string>> = {
  running: '进行中',
  stopped: '已停止',
  failed: '失败',
  completed: '已完成',
  succeeded: '已完成',
};

export function researchActionLabel(action: string): string {
  return ACTION_LABELS[action] ?? action;
}

export function researchStatusLabel(status: string): string {
  return STATUS_LABELS[status] ?? status;
}

export function researchStatusBadgeClass(status: string): string {
  switch (status) {
    case 'completed':
    case 'succeeded':
      return 'badge-success';
    case 'running':
      return 'badge-info';
    case 'failed':
      return 'badge-danger';
    case 'stopped':
      return 'badge-warn';
    default:
      return '';
  }
}

export function mergeResearchStep(steps: ResearchStep[], incoming: ResearchStep): ResearchStep[] {
  const next = steps.filter((s) => s.position !== incoming.position && s.id !== incoming.id);
  next.push(incoming);
  next.sort((a, b) => a.position - b.position);
  return next;
}

export function toQACitations(citations: ResearchCitation[]): Citation[] {
  return citations.map((c) => ({
    chunkId: c.chunkId || null,
    documentId: c.documentId || null,
    label: c.label,
    origin: 'kb',
    graphSupplement: false,
  }));
}
