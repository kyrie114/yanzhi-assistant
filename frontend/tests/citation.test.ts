import { describe, expect, it } from 'vitest';
import {
  parseCitationExportResult,
  parseDoc,
} from '../src/api/types';
import { formatMissingCitation } from '../src/lib/citation';

describe('citation export types and helpers', () => {
  it('parses Doc extra_meta safely and defaults to empty object', () => {
    const withMeta = parseDoc({
      id: 'd1',
      kb_id: 'k1',
      title: 'Paper X',
      status: '已完成',
      extra_meta: { entry_type: 'conference', city: 'Vienna' },
    });
    expect(withMeta.extraMeta).toEqual({ entry_type: 'conference', city: 'Vienna' });

    const withoutMeta = parseDoc({
      id: 'd2',
      kb_id: 'k1',
      title: 'Paper Y',
      status: '已完成',
    });
    expect(withoutMeta.extraMeta).toEqual({});
  });

  it('parses CitationExportResult and formats missing field banner exact copy', () => {
    const result = parseCitationExportResult({
      missing: [{ document_id: 'd2', title: '论文 Y', fields: ['年份', '期刊'] }],
      file_name: 'citations.bib',
      content: '@article{zhang2025paper,\n  author = {Zhang}\n}',
    });
    expect(result.fileName).toBe('citations.bib');
    expect(result.missing).toHaveLength(1);
    expect(formatMissingCitation(result.missing[0]!)).toBe(
      '论文 Y 缺少：年份、期刊，请补全后导出',
    );
  });
});
