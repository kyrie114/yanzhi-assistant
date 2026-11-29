import type { CitationMissing } from '../api/types';

export function formatMissingCitation(item: CitationMissing): string {
  const title = item.title.trim() || '该资料';
  const fields = item.fields.length > 0 ? item.fields.join('、') : '必需书目字段';
  return `${title} 缺少：${fields}，请补全后导出`;
}

export function downloadTextFile(content: string, filename: string): void {
  const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
}
