export type WikiBodySegment =
  | { kind: 'text'; text: string }
  | { kind: 'page-link'; target: string };

const PAGE_LINK_RE = /\[\[page:([^\[\]\n]+)\]\]/g;

export function parseWikiBodySegments(body: string): WikiBodySegment[] {
  const segments: WikiBodySegment[] = [];
  let lastIdx = 0;
  PAGE_LINK_RE.lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = PAGE_LINK_RE.exec(body)) !== null) {
    if (match.index > lastIdx) {
      segments.push({ kind: 'text', text: body.slice(lastIdx, match.index) });
    }
    const target = (match[1] ?? '').trim();
    if (target) {
      segments.push({ kind: 'page-link', target });
    }
    lastIdx = match.index + match[0].length;
  }
  if (lastIdx < body.length) {
    segments.push({ kind: 'text', text: body.slice(lastIdx) });
  }
  if (segments.length === 0 && body) {
    segments.push({ kind: 'text', text: body });
  }
  return segments;
}

export function wikiVersionOriginLabel(origin: string): string {
  switch (origin) {
    case 'generated':
      return '自动生成';
    case 'edited':
      return '手动编辑';
    case 'restored':
      return '历史恢复';
    default:
      return origin || '未知来源';
  }
}

export function isWikiConflictError(code: string | undefined): boolean {
  return code === 'VERSION_CONFLICT';
}
