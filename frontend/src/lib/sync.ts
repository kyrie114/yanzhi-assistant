export type SyncKind = 'webpage' | 'rss';
export type SyncStatus = 'idle' | 'ok' | 'failed';

export function syncKindLabel(kind: SyncKind): string {
  return kind === 'rss' ? 'RSS 订阅' : '网页地址';
}

export function syncStatusLabel(status: SyncStatus): string {
  switch (status) {
    case 'ok':
      return '正常';
    case 'failed':
      return '失败';
    default:
      return '未同步';
  }
}

export function validateSyncSourceInput(input: {
  kind: SyncKind;
  url: string;
  title?: string;
}): { ok: true; kind: SyncKind; url: string; title: string } | { ok: false; message: string } {
  const url = input.url.trim();
  if (!url) {
    return { ok: false, message: '请输入网页或 RSS 地址' };
  }
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return { ok: false, message: '请输入有效的 http(s) 地址' };
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    return { ok: false, message: '仅支持 http 或 https 地址' };
  }
  const title = (input.title ?? '').trim();
  if (Array.from(title).length > 120) {
    return { ok: false, message: '名称不能超过 120 个字符' };
  }
  return {
    ok: true,
    kind: input.kind === 'rss' ? 'rss' : 'webpage',
    url,
    title,
  };
}
