import type { NoteSection } from '../api/types';

export const NOTE_SECTIONS_ORDER = [
  { key: 'research_problem', title: '研究问题' },
  { key: 'method', title: '方法' },
  { key: 'experiment_setup', title: '实验设置' },
  { key: 'main_conclusions', title: '主要结论' },
  { key: 'limitations', title: '局限性' },
] as const;

export function formatNoteCitationLabel(pageStart: number): string {
  const safePage = Number.isFinite(pageStart) && pageStart >= 1 ? Math.floor(pageStart) : 1;
  return `第 ${safePage} 页`;
}

export function readingPageTarget(docId: string, pageStart: number): string {
  const safePage = Number.isFinite(pageStart) && pageStart >= 1 ? Math.floor(pageStart) : 1;
  return `/documents/${encodeURIComponent(docId)}/reading?page=${safePage}`;
}

export function isValidNoteDraft(sections: NoteSection[]): boolean {
  const byKey = new Map<string, NoteSection>();
  for (const s of sections) {
    byKey.set(s.key, s);
  }
  return NOTE_SECTIONS_ORDER.every((spec) => {
    const found = byKey.get(spec.key);
    return (
      found !== undefined &&
      found.content.trim().length > 0 &&
      found.citations.length > 0 &&
      found.citations.every((c) => c.chunkId.trim().length > 0 && c.pageStart >= 1)
    );
  });
}
