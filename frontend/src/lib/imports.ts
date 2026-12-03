import { MAX_PDF_BYTES } from './validate';

export const SUPPORTED_IMPORT_EXTENSIONS = [
  '.pdf',
  '.docx',
  '.pptx',
  '.xlsx',
  '.csv',
  '.epub',
  '.html',
  '.htm',
  '.md',
  '.markdown',
  '.txt',
  '.png',
  '.jpg',
  '.jpeg',
  '.webp',
  '.mp3',
  '.wav',
  '.m4a',
] as const;

export const SUPPORTED_IMPORT_ACCEPT = SUPPORTED_IMPORT_EXTENSIONS.join(',');

interface ImportFileLike {
  name: string;
  size: number;
}

export function fileExtension(fileName: string): string {
  const base = fileName.trim().split(/[\\/]/).pop() ?? '';
  const idx = base.lastIndexOf('.');
  if (idx <= 0) {
    return '';
  }
  return base.slice(idx).toLowerCase();
}

export function isSupportedImportFile(fileName: string): boolean {
  const ext = fileExtension(fileName);
  return (SUPPORTED_IMPORT_EXTENSIONS as readonly string[]).includes(ext);
}

export function validateImportFile(file: ImportFileLike | null | undefined): string | null {
  if (!file) {
    return '请选择要上传的文件';
  }
  if (file.size <= 0) {
    return '文件不能为空';
  }
  if (!isSupportedImportFile(file.name)) {
    return '不支持的文件格式（支持 pdf/docx/pptx/xlsx/csv/epub/html/md/txt/png/jpg/webp/mp3/wav/m4a）';
  }
  if (file.size > MAX_PDF_BYTES) {
    return '文件大小不能超过 50 MB';
  }
  return null;
}

export function deriveTitleFromFileName(fileName: string): string {
  const base = fileName.trim().split(/[\\/]/).pop() ?? '';
  const idx = base.lastIndexOf('.');
  const stem = idx > 0 ? base.slice(0, idx) : base;
  return stem.trim() || base || '未命名资料';
}

export function sourceTypeLabel(sourceType: string | null | undefined): string {
  switch ((sourceType ?? 'pdf').toLowerCase()) {
    case 'pdf':
      return 'PDF';
    case 'docx':
      return 'Word (DOCX)';
    case 'pptx':
      return 'PPT (PPTX)';
    case 'xlsx':
      return 'Excel (XLSX)';
    case 'csv':
      return 'CSV 表格';
    case 'epub':
      return 'EPUB';
    case 'html':
      return 'HTML';
    case 'markdown':
      return 'Markdown';
    case 'text':
      return '文本';
    case 'url':
      return '网页';
    case 'image':
      return '图片';
    case 'audio':
      return '录音';
    default:
      return sourceType || 'PDF';
  }
}

export interface FolderImportOutcome {
  relativePath: string;
  ok: boolean;
  message: string;
  documentId?: string;
}

export function summarizeFolderImport(outcomes: FolderImportOutcome[]): {
  total: number;
  succeeded: number;
  failed: number;
} {
  let succeeded = 0;
  let failed = 0;
  for (const item of outcomes) {
    if (item.ok) {
      succeeded += 1;
    } else {
      failed += 1;
    }
  }
  return { total: outcomes.length, succeeded, failed };
}
