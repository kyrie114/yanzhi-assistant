import type { AdminLogType } from '../api/types';

export const ADMIN_LOG_PAGE_SIZE = 50;

const LOG_TYPE_LABELS: Readonly<Record<AdminLogType, string>> = {
  request: '请求日志',
  ingest: '入库任务',
  graph: '图谱抽取',
  research: '深度查阅',
  model: '模型调用',
};

const STAGE_LABELS: Readonly<Record<string, string>> = {
  fetch: '抓取',
  parse: '解析',
  recognize: '识别',
  chunk: '切块',
  embed: '向量化',
};

const STAGE_STATUS_LABELS: Readonly<Record<string, string>> = {
  pending: '待执行',
  running: '进行中',
  succeeded: '已完成',
  failed: '失败',
  skipped: '已跳过',
};

export interface AdminLogFilterInput {
  type: AdminLogType;
  userId?: string;
  from?: string;
  to?: string;
  page?: number;
}

export function logTypeLabel(kind: AdminLogType): string {
  return LOG_TYPE_LABELS[kind] ?? kind;
}

export function stageLabel(name: string): string {
  return STAGE_LABELS[name] ?? name;
}

export function stageStatusLabel(status: string): string {
  return STAGE_STATUS_LABELS[status] ?? status;
}

export function stageBadgeClass(status: string): string {
  switch (status) {
    case 'succeeded':
      return 'badge-success';
    case 'running':
      return 'badge-info';
    case 'failed':
      return 'badge-danger';
    default:
      return '';
  }
}

export function totalLogPages(total: number): number {
  if (!Number.isFinite(total) || total <= 0) {
    return 1;
  }
  return Math.max(1, Math.ceil(total / ADMIN_LOG_PAGE_SIZE));
}

export function buildAdminLogsQuery(input: AdminLogFilterInput): URLSearchParams {
  const q = new URLSearchParams();
  q.set('type', input.type);
  const uid = input.userId?.trim() ?? '';
  if (uid) {
    q.set('user_id', uid);
  }
  const from = input.from?.trim() ?? '';
  if (from) {
    q.set('from', from);
  }
  const to = input.to?.trim() ?? '';
  if (to) {
    q.set('to', to);
  }
  const page = input.page && input.page > 0 ? Math.floor(input.page) : 1;
  q.set('page', String(page));
  return q;
}
