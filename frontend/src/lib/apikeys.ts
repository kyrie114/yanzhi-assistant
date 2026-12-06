export type APIKeyStatus = 'active' | 'revoked';

export function validateAPIKeyName(raw: string): { ok: true; value: string } | { ok: false; message: string } {
  const trimmed = raw.trim();
  const len = Array.from(trimmed).length;
  if (len === 0 || len > 60) {
    return { ok: false, message: '密钥名称需要 1 到 60 个字符' };
  }
  return { ok: true, value: trimmed };
}

export function apiKeyStatusLabel(status: APIKeyStatus): string {
  return status === 'active' ? '有效' : '已作废';
}
