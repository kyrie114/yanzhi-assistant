export type PreferenceKind = 'address' | 'language';
export type PreferenceStatus = 'pending' | 'confirmed';

export function preferenceKindLabel(kind: PreferenceKind): string {
  return kind === 'address' ? '称呼方式' : '回答语言';
}

export function preferenceStatusLabel(status: PreferenceStatus): string {
  return status === 'confirmed' ? '已生效' : '待确认';
}

export function validatePreferenceInput(input: {
  kind: PreferenceKind;
  value: string;
}): { ok: true; kind: PreferenceKind; value: string } | { ok: false; message: string } {
  const value = input.value.trim();
  const len = Array.from(value).length;
  if (len === 0 || len > 80) {
    return { ok: false, message: '偏好内容需要 1 到 80 个字符' };
  }
  return {
    ok: true,
    kind: input.kind === 'address' ? 'address' : 'language',
    value,
  };
}
