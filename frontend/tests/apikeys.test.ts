import { describe, expect, it } from 'vitest';
import { apiKeyStatusLabel, validateAPIKeyName } from '../src/lib/apikeys';
import { parseAPIKeyList, parseCreatedAPIKey } from '../src/api/types';

describe('external retrieval API key helpers and parsers', () => {
  it('validates key names and formats status labels', () => {
    expect(validateAPIKeyName('  ')).toEqual({
      ok: false,
      message: '密钥名称需要 1 到 60 个字符',
    });
    expect(validateAPIKeyName('a'.repeat(61)).ok).toBe(false);
    expect(validateAPIKeyName('  本地检索脚本  ')).toEqual({
      ok: true,
      value: '本地检索脚本',
    });
    expect(apiKeyStatusLabel('active')).toBe('有效');
    expect(apiKeyStatusLabel('revoked')).toBe('已作废');
  });

  it('parses created keys and listed key metadata', () => {
    const created = parseCreatedAPIKey({
      id: 'k-1',
      name: 'CLI 密钥',
      prefix: 'yzk_abcdefgh...',
      status: 'active',
      created_at: '2026-05-10T10:00:00+08:00',
      api_key: 'yzk_secret_value_123456',
    });
    expect(created.apiKey).toBe('yzk_secret_value_123456');
    expect(created.status).toBe('active');

    const listed = parseAPIKeyList({
      items: [
        {
          id: 'k-1',
          name: 'CLI 密钥',
          prefix: 'yzk_abcdefgh...',
          status: 'revoked',
          created_at: '2026-05-10T10:00:00+08:00',
          last_used_at: '2026-05-10T11:00:00+08:00',
          revoked_at: '2026-05-10T12:00:00+08:00',
        },
      ],
    });
    expect(listed).toHaveLength(1);
    expect(listed[0]?.status).toBe('revoked');
    expect(listed[0]?.lastUsedAt).toBe('2026-05-10T11:00:00+08:00');
  });
});
