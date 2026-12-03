import { describe, expect, it } from 'vitest';
import { parseDoc } from '../src/api/types';
import {
  deriveTitleFromFileName,
  isSupportedImportFile,
  sourceTypeLabel,
  summarizeFolderImport,
  validateImportFile,
} from '../src/lib/imports';
import { MAX_PDF_BYTES } from '../src/lib/validate';

describe('imports helpers', () => {
  it('accepts all documented non-PDF and multimodal extensions', () => {
    const names = [
      'paper.pdf',
      'report.docx',
      'slides.pptx',
      'sheet.xlsx',
      'table.csv',
      'book.epub',
      'index.html',
      'page.htm',
      'notes.md',
      'notes.markdown',
      'readme.txt',
      'diagram.png',
      'scan.jpg',
      'photo.jpeg',
      'figure.webp',
      'clip.mp3',
      'recording.wav',
      'meeting.m4a',
    ];
    for (const name of names) {
      expect(isSupportedImportFile(name)).toBe(true);
      expect(validateImportFile({ name, size: 1024 })).toBeNull();
    }
    expect(isSupportedImportFile('payload.exe')).toBe(false);
    expect(validateImportFile({ name: 'payload.exe', size: 100 })).toContain('不支持的文件格式');
  });

  it('rejects files exceeding 50 MB and empty files', () => {
    expect(validateImportFile({ name: 'big.pdf', size: MAX_PDF_BYTES + 1 })).toContain('50 MB');
    expect(validateImportFile({ name: 'exact.md', size: MAX_PDF_BYTES })).toBeNull();
    expect(validateImportFile({ name: 'empty.txt', size: 0 })).toContain('不能为空');
  });

  it('derives clean titles and source labels', () => {
    expect(deriveTitleFromFileName('notes/a.md')).toBe('a');
    expect(deriveTitleFromFileName('C:\\docs\\实验记录.docx')).toBe('实验记录');
    expect(sourceTypeLabel('markdown')).toBe('Markdown');
    expect(sourceTypeLabel('xlsx')).toBe('Excel (XLSX)');
    expect(sourceTypeLabel('audio')).toBe('录音');
    expect(sourceTypeLabel('url')).toBe('网页');
  });

  it('summarizes folder batch outcomes cleanly', () => {
    const summary = summarizeFolderImport([
      { relativePath: 'notes/a.pdf', ok: true, message: 'ok', documentId: '1' },
      { relativePath: 'papers/b.pdf', ok: true, message: 'ok', documentId: '2' },
      { relativePath: 'big.pdf', ok: false, message: '文件大小不能超过 50 MB' },
    ]);
    expect(summary).toEqual({ total: 3, succeeded: 2, failed: 1 });
  });

  it('parses source_type, source_url, and has_physical_pages from Doc JSON', () => {
    const doc = parseDoc({
      id: 'd1',
      kb_id: 'kb1',
      source_type: 'markdown',
      title: 'notes',
      status: '已完成',
      graph_status: null,
      year: null,
      authors: [],
      tags: [],
      failure_reason: null,
      skipped_pages: [],
      relative_path: 'notes/a.md',
      source_url: 'https://example.org/notes',
      has_physical_pages: false,
    });
    expect(doc.sourceType).toBe('markdown');
    expect(doc.hasPhysicalPages).toBe(false);
    expect(doc.relativePath).toBe('notes/a.md');
    expect(doc.sourceUrl).toBe('https://example.org/notes');
  });
});
