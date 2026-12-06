import { describe, expect, it } from 'vitest';
import {
  FEEDBACK_REASON_OPTIONS,
  buildFeedbackExportQuery,
  feedbackReasonLabel,
  formatFeedbackBadge,
  validateFeedbackPayload,
} from '../src/lib/feedback';
import { parseQAFeedback, parseQASession } from '../src/api/types';

describe('answer feedback helpers and parsers', () => {
  it('exposes the five canonical downvote reasons', () => {
    expect(FEEDBACK_REASON_OPTIONS.map((o) => o.label)).toEqual([
      '出处错误',
      '答非所问',
      '内容不完整',
      '关系错误',
      '其他',
    ]);
    expect(feedbackReasonLabel('wrong_relation')).toBe('关系错误');
    expect(feedbackReasonLabel('unknown')).toBe('');
  });

  it('formats feedback badges and clears reason when upvoting', () => {
    expect(formatFeedbackBadge(null)).toBe('');
    expect(formatFeedbackBadge({ rating: 'up', reason: '' })).toBe('已点赞');
    expect(formatFeedbackBadge({ rating: 'down', reason: 'wrong_relation' })).toBe('已点踩：关系错误');
    expect(formatFeedbackBadge({ rating: 'down', reason: '' })).toBe('已点踩');

    expect(validateFeedbackPayload('up', 'wrong_citation')).toEqual({ rating: 'up' });
    expect(validateFeedbackPayload('down', 'off_topic')).toEqual({ rating: 'down', reason: 'off_topic' });
    expect(validateFeedbackPayload('down', '')).toEqual({ rating: 'down' });
  });

  it('parses session turns with and without feedback', () => {
    const fb = parseQAFeedback({
      turn_id: 'turn-1',
      rating: 'down',
      reason: 'wrong_citation',
      updated_at: '2026-05-10T12:00:00+08:00',
    });
    expect(fb).toEqual({
      turnId: 'turn-1',
      rating: 'down',
      reason: 'wrong_citation',
      updatedAt: '2026-05-10T12:00:00+08:00',
    });

    const session = parseQASession({
      id: 'sess-1',
      title: '测试会话',
      created_at: '2026-05-10T10:00:00+08:00',
      updated_at: '2026-05-10T12:00:00+08:00',
      turns: [
        {
          id: 'turn-1',
          question: '问题',
          answer: '回答',
          answer_kind: 'kb',
          citations: [],
          external_sources: [],
          feedback: {
            turn_id: 'turn-1',
            rating: 'up',
            updated_at: '2026-05-10T12:05:00+08:00',
          },
        },
        {
          id: 'turn-2',
          question: '问题2',
          answer: '回答2',
          answer_kind: 'kb',
          citations: [],
          external_sources: [],
        },
      ],
    });
    expect(session.turns[0]?.feedback?.rating).toBe('up');
    expect(session.turns[1]?.feedback).toBeNull();
  });

  it('builds export query params safely', () => {
    const qs = buildFeedbackExportQuery({
      from: '2026-05-01',
      to: '2026-05-10',
      format: 'csv',
    });
    expect(qs.toString()).toBe('from=2026-05-01&to=2026-05-10&format=csv');
  });
});
