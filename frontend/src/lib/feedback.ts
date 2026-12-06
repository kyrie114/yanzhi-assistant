import type { FeedbackRating, FeedbackReason, QAFeedback } from '../api/types';

export interface FeedbackReasonOption {
  value: FeedbackReason;
  label: string;
}

export const FEEDBACK_REASON_OPTIONS: ReadonlyArray<FeedbackReasonOption> = [
  { value: 'wrong_citation', label: '出处错误' },
  { value: 'off_topic', label: '答非所问' },
  { value: 'incomplete', label: '内容不完整' },
  { value: 'wrong_relation', label: '关系错误' },
  { value: 'other', label: '其他' },
];

export function feedbackReasonLabel(reason: string): string {
  const found = FEEDBACK_REASON_OPTIONS.find((item) => item.value === reason);
  return found ? found.label : '';
}

export function formatFeedbackBadge(
  feedback: Pick<QAFeedback, 'rating' | 'reason'> | null | undefined,
): string {
  if (!feedback) {
    return '';
  }
  if (feedback.rating === 'up') {
    return '已点赞';
  }
  const label = feedbackReasonLabel(feedback.reason);
  return label ? `已点踩：${label}` : '已点踩';
}

export function buildFeedbackExportQuery(filter?: {
  from?: string;
  to?: string;
  format?: 'csv' | 'json';
}): URLSearchParams {
  const qs = new URLSearchParams();
  if (filter?.from?.trim()) {
    qs.set('from', filter.from.trim());
  }
  if (filter?.to?.trim()) {
    qs.set('to', filter.to.trim());
  }
  if (filter?.format) {
    qs.set('format', filter.format);
  }
  return qs;
}

export function validateFeedbackPayload(
  rating: FeedbackRating,
  reason = '',
): { rating: FeedbackRating; reason?: FeedbackReason } {
  if (rating === 'up') {
    return { rating: 'up' };
  }
  const trimmed = reason.trim();
  const matched = FEEDBACK_REASON_OPTIONS.find((opt) => opt.value === trimmed);
  if (matched) {
    return { rating: 'down', reason: matched.value };
  }
  return { rating: 'down' };
}
