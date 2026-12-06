import { describe, expect, it } from 'vitest';
import {
  preferenceKindLabel,
  preferenceStatusLabel,
  validatePreferenceInput,
} from '../src/lib/preferences';
import { parseUserPreferenceList } from '../src/api/types';

describe('user preference helpers and parsers', () => {
  it('validates preference values and renders labels', () => {
    expect(validatePreferenceInput({ kind: 'language', value: '   ' }).ok).toBe(false);
    expect(validatePreferenceInput({ kind: 'address', value: 'x'.repeat(81) }).ok).toBe(false);
    expect(validatePreferenceInput({ kind: 'language', value: '  英文  ' })).toEqual({
      ok: true,
      kind: 'language',
      value: '英文',
    });
    expect(preferenceKindLabel('address')).toBe('称呼方式');
    expect(preferenceKindLabel('language')).toBe('回答语言');
    expect(preferenceStatusLabel('pending')).toBe('待确认');
    expect(preferenceStatusLabel('confirmed')).toBe('已生效');
  });

  it('parses preference lists with pending and confirmed statuses', () => {
    const items = parseUserPreferenceList({
      items: [
        {
          id: 'p-1',
          kind: 'language',
          value: '英文',
          status: 'pending',
          source_text: '以后用英文回答',
          created_at: '2026-06-02T10:00:00+08:00',
          updated_at: '2026-06-02T10:00:00+08:00',
        },
        {
          id: 'p-2',
          kind: 'address',
          value: 'Alice',
          status: 'confirmed',
          created_at: '2026-06-02T10:00:00+08:00',
          confirmed_at: '2026-06-02T10:01:00+08:00',
          updated_at: '2026-06-02T10:01:00+08:00',
        },
      ],
    });
    expect(items).toHaveLength(2);
    expect(items[0]?.status).toBe('pending');
    expect(items[0]?.sourceText).toBe('以后用英文回答');
    expect(items[1]?.status).toBe('confirmed');
    expect(items[1]?.confirmedAt).toBe('2026-06-02T10:01:00+08:00');
  });
});
