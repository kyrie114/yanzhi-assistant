import { describe, expect, it } from 'vitest';
import { parseFAQItem, parseFAQList } from '../src/api/types';
import { formatLineList, parseLineList } from '../src/lib/faq';

describe('FAQ parsers and helpers', () => {
  it('parses FAQItem and FAQList with similar and negative variants', () => {
    const item = parseFAQItem({
      id: 'faq-1',
      kb_id: 'kb-1',
      question: '服务器地址',
      answer: '10.0.0.8',
      similar: ['实验室机器在哪'],
      negative: ['服务器论文用了什么数据集'],
      created_at: '2026-12-01T11:30:00+08:00',
      updated_at: '2026-12-01T11:30:00+08:00',
    });
    expect(item.id).toBe('faq-1');
    expect(item.similar).toEqual(['实验室机器在哪']);
    expect(item.negative).toEqual(['服务器论文用了什么数据集']);

    const list = parseFAQList({ items: [item] });
    expect(list).toHaveLength(1);
    expect(list[0]?.answer).toBe('10.0.0.8');
  });

  it('normalizes and deduplicates multi-line variants cleanly', () => {
    const parsed = parseLineList(' 实验室机器在哪 \n\n实验室机器在哪\r\n测试机器 IP ');
    expect(parsed).toEqual(['实验室机器在哪', '测试机器 IP']);
    expect(formatLineList(parsed)).toBe('实验室机器在哪\n测试机器 IP');
  });
});
