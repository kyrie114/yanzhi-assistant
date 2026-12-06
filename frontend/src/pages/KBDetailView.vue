<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { RouterLink, useRoute } from 'vue-router';
import {
  createKBFAQ,
  createSyncSource,
  deleteFAQ,
  deleteSyncSource,
  exportCitations,
  getKB,
  importFile,
  importText,
  importURL,
  listDocuments,
  listKBFAQs,
  listSyncSources,
  listTags,
  runSyncSource,
  updateFAQ,
  uploadDocument,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type {
  CitationExportResult,
  CitationStyle,
  Doc,
  FAQItem,
  GBTVersion,
  KB,
  SyncSource,
  Tag,
} from '../api/types';
import IngestStatus from '../components/IngestStatus.vue';
import TagManager from '../components/TagManager.vue';
import { downloadTextFile, formatMissingCitation } from '../lib/citation';
import { formatLineList, parseLineList } from '../lib/faq';
import {
  syncKindLabel,
  syncStatusLabel,
  validateSyncSourceInput,
  type SyncKind,
} from '../lib/sync';
import {
  deriveTitleFromFileName,
  sourceTypeLabel,
  summarizeFolderImport,
  SUPPORTED_IMPORT_ACCEPT,
  validateImportFile,
  type FolderImportOutcome,
} from '../lib/imports';
import { needsPolling } from '../lib/status';
import { formatBeijingTime } from '../lib/time';
import { parseOptionalInt } from '../lib/validate';

const route = useRoute();
const kbId = computed(() => String(route.params.kbId ?? ''));

const kb = ref<KB | null>(null);
const docs = ref<Doc[]>([]);
const tags = ref<Tag[]>([]);
const total = ref(0);
const page = ref(1);
const pageSize = 20;

const searchQuery = ref('');
const activeQuery = ref('');
const selectedTagIds = ref<string[]>([]);

function tagQuery(ids: string[]): { tag_id: string[] } | Record<string, never> {
  if (ids.length === 0) {
    return {};
  }
  return { tag_id: ids };
}

const loading = ref(true);
const loadError = ref('');

type ImportTab = 'file' | 'folder' | 'url' | 'text';
const importTab = ref<ImportTab>('file');

const fileInput = ref<HTMLInputElement | null>(null);
const selectedFile = ref<File | null>(null);
const uploadTitle = ref('');
const uploadAuthors = ref('');
const uploadYear = ref<string | number>('');
const uploadVenue = ref('');
const uploading = ref(false);
const uploadError = ref('');
const duplicateDocId = ref<string | null>(null);
const uploadSuccess = ref('');

const folderInput = ref<HTMLInputElement | null>(null);
const folderFiles = ref<File[]>([]);
const folderUploading = ref(false);
const folderOutcomes = ref<FolderImportOutcome[]>([]);

const importUrlValue = ref('');
const importUrlTitle = ref('');
const importUrlSubmitting = ref(false);

const manualTextTitle = ref('');
const manualTextBody = ref('');
const manualTextSubmitting = ref(false);

const selectedFileIsPDF = computed(
  () => selectedFile.value !== null && selectedFile.value.name.trim().toLowerCase().endsWith('.pdf'),
);

let pollTimer: number | null = null;
let pollInFlight = false;
let alive = true;

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / pageSize)));

const selectedDocIds = ref<string[]>([]);
const exportStyle = ref<CitationStyle>('bibtex');
const exportGbtVersion = ref<GBTVersion>('2025');
const exporting = ref(false);
const exportError = ref('');
const exportResult = ref<CitationExportResult | null>(null);
const exportCopied = ref(false);

const faqs = ref<FAQItem[]>([]);
const faqLoading = ref(false);
const faqQuestion = ref('');
const faqAnswer = ref('');
const faqSimilarText = ref('');
const faqNegativeText = ref('');
const editingFaqId = ref<string | null>(null);
const deletingFaqId = ref<string | null>(null);

const syncSources = ref<SyncSource[]>([]);
const syncLoading = ref(false);
const syncKind = ref<SyncKind>('rss');
const syncUrl = ref('');
const syncTitle = ref('');
const syncSubmitting = ref(false);
const syncingId = ref<string | null>(null);
const syncError = ref('');
const syncMsg = ref('');
const faqSaving = ref(false);
const faqError = ref('');
const faqMsg = ref('');

const allVisibleSelected = computed(
  () => docs.value.length > 0 && docs.value.every((d) => selectedDocIds.value.includes(d.id)),
);

function clearPoll(): void {
  if (pollTimer !== null) {
    window.clearTimeout(pollTimer);
    pollTimer = null;
  }
}

function schedulePoll(): void {
  clearPoll();
  if (!alive || !needsPolling(docs.value)) {
    return;
  }
  pollTimer = window.setTimeout(async () => {
    if (!alive) {
      return;
    }
    await fetchDocuments(true);
  }, 2000);
}

async function fetchDocuments(silent = false): Promise<void> {
  if (silent && pollInFlight) {
    return;
  }
  if (silent) {
    pollInFlight = true;
  }
  try {
    const res = await listDocuments({
      kbId: kbId.value,
      q: activeQuery.value,
      tagIds: selectedTagIds.value,
      page: page.value,
      pageSize,
    });
    docs.value = res.items;
    total.value = res.total;
    if (!silent) {
      loadError.value = '';
    }
    schedulePoll();
  } catch (err) {
    if (!silent) {
      loadError.value = err instanceof ApiError ? err.message : '加载资料列表失败';
    }
  } finally {
    if (silent) {
      pollInFlight = false;
    }
  }
}

async function loadInitial(): Promise<void> {
  clearPoll();
  loading.value = true;
  loadError.value = '';
  try {
    const [kbData, tagList] = await Promise.all([getKB(kbId.value), listTags()]);
    kb.value = kbData;
    tags.value = tagList;
    await Promise.all([fetchDocuments(false), fetchFAQs(), fetchSyncSources()]);
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : '加载知识库失败';
  } finally {
    loading.value = false;
  }
}

function onFileChange(event: Event): void {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0] ?? null;
  selectedFile.value = file;
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
  if (file && !uploadTitle.value.trim()) {
    uploadTitle.value = deriveTitleFromFileName(file.name);
  }
}

async function onUpload(): Promise<void> {
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';

  const fileErr = validateImportFile(selectedFile.value);
  if (fileErr) {
    uploadError.value = fileErr;
    return;
  }
  const file = selectedFile.value;
  if (!file) {
    return;
  }

  const title = uploadTitle.value.trim();
  if (!title || Array.from(title).length > 500) {
    uploadError.value = '题名不能为空，且不超过 500 个字符';
    return;
  }

  const yearResult = parseOptionalInt(uploadYear.value, 0, 3000);
  if (!yearResult.ok) {
    uploadError.value = '年份需要是 0 到 3000 之间的整数';
    return;
  }
  const year = yearResult.value;

  const authors = uploadAuthors.value
    .split(/[,，]/)
    .map((s) => s.trim())
    .filter(Boolean);

  uploading.value = true;
  try {
    const created = selectedFileIsPDF.value
      ? await uploadDocument(kbId.value, {
          file,
          title,
          authors,
          year,
          venue: uploadVenue.value,
        })
      : await importFile(kbId.value, {
          file,
          title,
        });
    uploadSuccess.value = `已提交资料「${created.title}」（当前状态：${created.status}）`;
    selectedFile.value = null;
    uploadTitle.value = '';
    uploadAuthors.value = '';
    uploadYear.value = '';
    uploadVenue.value = '';
    if (fileInput.value) {
      fileInput.value.value = '';
    }
    page.value = 1;
    await fetchDocuments(false);
    kb.value = await getKB(kbId.value);
  } catch (err) {
    if (err instanceof ApiError) {
      uploadError.value = err.message;
      if (err.code === 'DUPLICATE_DOCUMENT' && typeof err.details.document_id === 'string') {
        duplicateDocId.value = err.details.document_id;
      }
    } else {
      uploadError.value = '上传资料失败';
    }
  } finally {
    uploading.value = false;
  }
}

function onFolderChange(event: Event): void {
  const input = event.target as HTMLInputElement;
  folderFiles.value = Array.from(input.files ?? []);
  folderOutcomes.value = [];
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
}

async function onFolderUpload(): Promise<void> {
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
  if (folderFiles.value.length === 0) {
    uploadError.value = '请先选择包含资料的文件夹';
    return;
  }
  folderUploading.value = true;
  const outcomes: FolderImportOutcome[] = [];
  const batchId = `folder-${Date.now()}`;
  try {
    for (const file of folderFiles.value) {
      const relPath =
        (file as File & { webkitRelativePath?: string }).webkitRelativePath?.trim() || file.name;
      const errMsg = validateImportFile(file);
      if (errMsg) {
        outcomes.push({ relativePath: relPath, ok: false, message: errMsg });
        continue;
      }
      try {
        const created = await importFile(kbId.value, {
          file,
          title: deriveTitleFromFileName(file.name),
          relativePath: relPath,
          folderBatchId: batchId,
        });
        outcomes.push({
          relativePath: relPath,
          ok: true,
          message: `已提交（${created.status}）`,
          documentId: created.id,
        });
      } catch (err) {
        const msg = err instanceof ApiError ? err.message : '导入失败';
        outcomes.push({ relativePath: relPath, ok: false, message: msg });
      }
    }
    folderOutcomes.value = outcomes;
    const summary = summarizeFolderImport(outcomes);
    uploadSuccess.value = `文件夹共 ${summary.total} 个文件：成功 ${summary.succeeded}，跳过/失败 ${summary.failed}`;
    if (summary.succeeded > 0) {
      page.value = 1;
      await fetchDocuments(false);
      kb.value = await getKB(kbId.value);
    }
    if (folderInput.value) {
      folderInput.value.value = '';
    }
    folderFiles.value = [];
  } finally {
    folderUploading.value = false;
  }
}

async function onImportURL(): Promise<void> {
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
  const url = importUrlValue.value.trim();
  if (!url) {
    uploadError.value = '请输入公开的 http:// 或 https:// 网页地址';
    return;
  }
  importUrlSubmitting.value = true;
  try {
    const created = await importURL(kbId.value, {
      url,
      title: importUrlTitle.value,
    });
    uploadSuccess.value =
      created.status === '失败'
        ? `网页抓取失败：${created.failureReason ?? '无法访问'}`
        : `已提交网页资料「${created.title}」（当前状态：${created.status}）`;
    if (created.status === '失败' && created.failureReason) {
      uploadError.value = created.failureReason;
      uploadSuccess.value = '';
    }
    importUrlValue.value = '';
    importUrlTitle.value = '';
    page.value = 1;
    await fetchDocuments(false);
    kb.value = await getKB(kbId.value);
  } catch (err) {
    uploadError.value = err instanceof ApiError ? err.message : '网页导入失败';
  } finally {
    importUrlSubmitting.value = false;
  }
}

async function onImportText(): Promise<void> {
  uploadError.value = '';
  duplicateDocId.value = null;
  uploadSuccess.value = '';
  const title = manualTextTitle.value.trim();
  const text = manualTextBody.value.trim();
  if (!title || Array.from(title).length > 500) {
    uploadError.value = '题名不能为空，且不超过 500 个字符';
    return;
  }
  if (!text) {
    uploadError.value = '请输入正文内容';
    return;
  }
  manualTextSubmitting.value = true;
  try {
    const created = await importText(kbId.value, { title, text });
    uploadSuccess.value = `已保存手工资料「${created.title}」（当前状态：${created.status}）`;
    manualTextTitle.value = '';
    manualTextBody.value = '';
    page.value = 1;
    await fetchDocuments(false);
    kb.value = await getKB(kbId.value);
  } catch (err) {
    if (err instanceof ApiError) {
      uploadError.value = err.message;
      if (err.code === 'DUPLICATE_DOCUMENT' && typeof err.details.document_id === 'string') {
        duplicateDocId.value = err.details.document_id;
      }
    } else {
      uploadError.value = '保存手工资料失败';
    }
  } finally {
    manualTextSubmitting.value = false;
  }
}

function onSearch(): void {
  activeQuery.value = searchQuery.value.trim();
  page.value = 1;
  void fetchDocuments(false);
}

function onResetFilter(): void {
  searchQuery.value = '';
  activeQuery.value = '';
  selectedTagIds.value = [];
  page.value = 1;
  void fetchDocuments(false);
}

function toggleTagFilter(tagId: string): void {
  if (selectedTagIds.value.includes(tagId)) {
    selectedTagIds.value = selectedTagIds.value.filter((id) => id !== tagId);
  } else {
    selectedTagIds.value = [...selectedTagIds.value, tagId];
  }
  page.value = 1;
  void fetchDocuments(false);
}

function changePage(nextPage: number): void {
  if (nextPage < 1 || nextPage > totalPages.value) {
    return;
  }
  page.value = nextPage;
  void fetchDocuments(false);
}

function toggleSelectDoc(docId: string): void {
  if (selectedDocIds.value.includes(docId)) {
    selectedDocIds.value = selectedDocIds.value.filter((id) => id !== docId);
  } else {
    selectedDocIds.value = [...selectedDocIds.value, docId];
  }
}

function toggleSelectAll(): void {
  const visibleIds = docs.value.map((d) => d.id);
  if (allVisibleSelected.value) {
    const visibleSet = new Set(visibleIds);
    selectedDocIds.value = selectedDocIds.value.filter((id) => !visibleSet.has(id));
  } else {
    const next = new Set(selectedDocIds.value);
    for (const id of visibleIds) {
      next.add(id);
    }
    selectedDocIds.value = Array.from(next);
  }
}

async function onBatchExport(): Promise<void> {
  if (selectedDocIds.value.length === 0) {
    return;
  }
  exporting.value = true;
  exportError.value = '';
  exportCopied.value = false;
  try {
    exportResult.value = await exportCitations({
      documentIds: selectedDocIds.value,
      style: exportStyle.value,
      gbtVersion: exportGbtVersion.value,
    });
  } catch (err) {
    exportError.value = err instanceof ApiError ? err.message : '批量导出引用失败';
  } finally {
    exporting.value = false;
  }
}

async function onCopyBatchExport(): Promise<void> {
  if (!exportResult.value?.content) {
    return;
  }
  try {
    await navigator.clipboard.writeText(exportResult.value.content);
    exportCopied.value = true;
  } catch {
    exportError.value = '浏览器剪贴板写入失败，请手动复制';
  }
}

function onDownloadBatchExport(): void {
  if (!exportResult.value?.content) {
    return;
  }
  downloadTextFile(exportResult.value.content, exportResult.value.fileName);
}

async function fetchFAQs(): Promise<void> {
  faqLoading.value = true;
  faqError.value = '';
  try {
    faqs.value = await listKBFAQs(kbId.value);
  } catch (err) {
    faqError.value = err instanceof ApiError ? err.message : '加载 FAQ 列表失败';
  } finally {
    faqLoading.value = false;
  }
}

function startEditFAQ(item: FAQItem): void {
  editingFaqId.value = item.id;
  deletingFaqId.value = null;
  faqQuestion.value = item.question;
  faqAnswer.value = item.answer;
  faqSimilarText.value = formatLineList(item.similar);
  faqNegativeText.value = formatLineList(item.negative);
  faqError.value = '';
  faqMsg.value = '';
}

function resetFAQForm(): void {
  editingFaqId.value = null;
  faqQuestion.value = '';
  faqAnswer.value = '';
  faqSimilarText.value = '';
  faqNegativeText.value = '';
}

async function onSubmitFAQ(): Promise<void> {
  faqError.value = '';
  faqMsg.value = '';
  const question = faqQuestion.value.trim();
  const answer = faqAnswer.value.trim();
  if (!question || !answer) {
    faqError.value = '请填写标准问与标准答案';
    return;
  }
  const payload = {
    question,
    answer,
    similar: parseLineList(faqSimilarText.value),
    negative: parseLineList(faqNegativeText.value),
  };
  faqSaving.value = true;
  try {
    if (editingFaqId.value) {
      const updated = await updateFAQ(editingFaqId.value, payload);
      faqs.value = faqs.value.map((f) => (f.id === updated.id ? updated : f));
      faqMsg.value = `已更新 FAQ「${updated.question}」`;
    } else {
      const created = await createKBFAQ(kbId.value, payload);
      faqs.value = [created, ...faqs.value];
      faqMsg.value = `已新增 FAQ「${created.question}」`;
    }
    resetFAQForm();
  } catch (err) {
    faqError.value = err instanceof ApiError ? err.message : '保存 FAQ 失败';
  } finally {
    faqSaving.value = false;
  }
}

async function onConfirmDeleteFAQ(id: string): Promise<void> {
  faqError.value = '';
  faqMsg.value = '';
  faqSaving.value = true;
  try {
    await deleteFAQ(id);
    faqs.value = faqs.value.filter((f) => f.id !== id);
    if (editingFaqId.value === id) {
      resetFAQForm();
    }
    deletingFaqId.value = null;
    faqMsg.value = 'FAQ 已删除';
  } catch (err) {
    faqError.value = err instanceof ApiError ? err.message : '删除 FAQ 失败';
  } finally {
    faqSaving.value = false;
  }
}

async function fetchSyncSources(): Promise<void> {
  syncLoading.value = true;
  syncError.value = '';
  try {
    syncSources.value = await listSyncSources(kbId.value);
  } catch (err) {
    syncError.value = err instanceof ApiError ? err.message : '加载来源同步列表失败';
  } finally {
    syncLoading.value = false;
  }
}

async function onCreateSyncSource(): Promise<void> {
  syncError.value = '';
  syncMsg.value = '';
  const v = validateSyncSourceInput({
    kind: syncKind.value,
    url: syncUrl.value,
    title: syncTitle.value,
  });
  if (!v.ok) {
    syncError.value = v.message;
    return;
  }
  syncSubmitting.value = true;
  try {
    const created = await createSyncSource(kbId.value, {
      kind: v.kind,
      url: v.url,
      title: v.title,
    });
    syncSources.value = [created, ...syncSources.value];
    syncUrl.value = '';
    syncTitle.value = '';
    syncMsg.value = `已添加来源「${created.title}」`;
  } catch (err) {
    syncError.value = err instanceof ApiError ? err.message : '添加来源失败';
  } finally {
    syncSubmitting.value = false;
  }
}

async function onRunSync(sourceId: string): Promise<void> {
  syncError.value = '';
  syncMsg.value = '';
  syncingId.value = sourceId;
  try {
    const res = await runSyncSource(sourceId);
    syncSources.value = syncSources.value.map((s) => (s.id === sourceId ? res.source : s));
    if (res.source.status === 'failed') {
      syncError.value = res.source.lastError || res.message || '同步失败';
    } else if (res.skipped) {
      syncMsg.value = res.message || '今日已同步过，每天最多同步一次';
    } else {
      syncMsg.value = `同步完成，新增 ${res.createdCount} 份资料`;
      await fetchDocuments(false);
    }
  } catch (err) {
    syncError.value = err instanceof ApiError ? err.message : '同步来源失败';
  } finally {
    syncingId.value = null;
  }
}

async function onDeleteSyncSource(sourceId: string): Promise<void> {
  syncError.value = '';
  syncMsg.value = '';
  syncingId.value = sourceId;
  try {
    await deleteSyncSource(sourceId);
    syncSources.value = syncSources.value.filter((s) => s.id !== sourceId);
    syncMsg.value = '已移除来源同步';
  } catch (err) {
    syncError.value = err instanceof ApiError ? err.message : '移除来源失败';
  } finally {
    syncingId.value = null;
  }
}

async function onTagsChanged(): Promise<void> {
  try {
    const latestTags = await listTags();
    tags.value = latestTags;
    const validIds = new Set(latestTags.map((t) => t.id));
    selectedTagIds.value = selectedTagIds.value.filter((id) => validIds.has(id));
    await fetchDocuments(false);
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : '刷新标签失败';
  }
}

watch(kbId, () => {
  page.value = 1;
  searchQuery.value = '';
  activeQuery.value = '';
  selectedTagIds.value = [];
  selectedDocIds.value = [];
  exportResult.value = null;
  exportError.value = '';
  void loadInitial();
});

onMounted(loadInitial);

onBeforeUnmount(() => {
  alive = false;
  clearPoll();
});
</script>

<template>
  <div>
    <div class="breadcrumb">
      <RouterLink to="/kbs">知识库</RouterLink>
      <span>/</span>
      <span>{{ kb?.name || '知识库详情' }}</span>
    </div>

    <div class="page-head">
      <div>
        <h1 class="page-title">{{ kb?.name || '知识库详情' }}</h1>
        <div v-if="kb" class="muted" style="margin-top: 4px">
          共 {{ kb.documentCount }} 篇资料 · 已完成 {{ kb.readyCount }} 篇 ·
          {{ kb.graphEnabled ? '图谱已启用' : '图谱已关闭' }}
        </div>
      </div>
      <div class="form-inline">
        <RouterLink class="btn" :to="{ path: '/qa', query: { kbId } }">在此库提问</RouterLink>
        <RouterLink class="btn" :to="{ path: `/kbs/${kbId}/graph`, query: tagQuery(selectedTagIds) }">
          查看图谱
        </RouterLink>
        <RouterLink class="btn" :to="`/kbs/${kbId}/wiki`">知识库 Wiki</RouterLink>
        <RouterLink class="btn" :to="`/kbs/${kbId}/settings`">知识库设置</RouterLink>
      </div>
    </div>

    <div v-if="loadError" class="alert alert-error">{{ loadError }}</div>

    <div class="grid-2">
      <section class="card">
        <div class="page-head" style="margin-bottom: 10px">
          <h2 class="card-title" style="margin: 0">导入资料</h2>
          <div class="form-inline" style="gap: 6px; flex-wrap: wrap">
            <button
              type="button"
              class="btn btn-sm"
              :class="{ 'btn-primary': importTab === 'file' }"
              @click="importTab = 'file'"
            >
              文件上传
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :class="{ 'btn-primary': importTab === 'folder' }"
              @click="importTab = 'folder'"
            >
              文件夹上传
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :class="{ 'btn-primary': importTab === 'url' }"
              @click="importTab = 'url'"
            >
              网页导入
            </button>
            <button
              type="button"
              class="btn btn-sm"
              :class="{ 'btn-primary': importTab === 'text' }"
              @click="importTab = 'text'"
            >
              手工录入
            </button>
          </div>
        </div>
        <div class="alert alert-info">
          支持 PDF、docx、pptx、xlsx、csv、epub、html、md、txt、图片及常见录音；单文件不超过 50 MB。无 PDF 页码的资料在问答与要点中统一标注「第 1 页」。
        </div>

        <div v-if="uploadError" class="alert alert-error">
          {{ uploadError }}
          <RouterLink v-if="duplicateDocId" :to="`/documents/${duplicateDocId}`" style="margin-left: 8px">
            查看已有资料
          </RouterLink>
        </div>
        <div v-if="uploadSuccess" class="alert alert-success">{{ uploadSuccess }}</div>

        <form v-if="importTab === 'file'" @submit.prevent="onUpload">
          <div class="form-row">
            <label for="pdf-file">选择文件（PDF / 文档 / 表格 / 图片 / 录音）</label>
            <input
              id="pdf-file"
              ref="fileInput"
              type="file"
              :accept="SUPPORTED_IMPORT_ACCEPT"
              :disabled="uploading"
              @change="onFileChange"
            />
          </div>

          <div class="form-row">
            <label for="doc-title">题名（必填）</label>
            <input
              id="doc-title"
              v-model="uploadTitle"
              class="input"
              maxlength="500"
              placeholder="论文或资料标题"
              :disabled="uploading"
            />
          </div>

          <template v-if="selectedFileIsPDF">
            <div class="form-row">
              <label for="doc-authors">作者（可选，多个作者用逗号分隔）</label>
              <input
                id="doc-authors"
                v-model="uploadAuthors"
                class="input"
                placeholder="例如：张三, 李四"
                :disabled="uploading"
              />
            </div>

            <div class="form-inline">
              <div class="form-row" style="flex: 1; min-width: 120px">
                <label for="doc-year">年份（可选）</label>
                <input
                  id="doc-year"
                  v-model="uploadYear"
                  class="input"
                  type="number"
                  min="0"
                  max="3000"
                  placeholder="2026"
                  :disabled="uploading"
                />
              </div>

              <div class="form-row" style="flex: 2; min-width: 180px">
                <label for="doc-venue">期刊 / 会议（可选）</label>
                <input
                  id="doc-venue"
                  v-model="uploadVenue"
                  class="input"
                  placeholder="例如：ACL / NeurIPS"
                  :disabled="uploading"
                />
              </div>
            </div>
          </template>

          <button type="submit" class="btn btn-primary" :disabled="uploading">
            {{ uploading ? '正在上传…' : '提交资料' }}
          </button>
        </form>

        <form v-else-if="importTab === 'folder'" @submit.prevent="onFolderUpload">
          <div class="form-row">
            <label for="folder-input">选择文件夹（保留相对路径，超 50 MB 文件将单独跳过）</label>
            <input
              id="folder-input"
              ref="folderInput"
              type="file"
              webkitdirectory
              multiple
              :disabled="folderUploading"
              @change="onFolderChange"
            />
          </div>
          <div v-if="folderFiles.length > 0" class="muted" style="margin-bottom: 10px">
            已选中 {{ folderFiles.length }} 个文件
          </div>
          <button type="submit" class="btn btn-primary" :disabled="folderUploading || folderFiles.length === 0">
            {{ folderUploading ? '正在批量导入…' : '开始导入文件夹' }}
          </button>
          <ul v-if="folderOutcomes.length > 0" style="margin-top: 10px; padding-left: 18px; font-size: 13px">
            <li
              v-for="item in folderOutcomes"
              :key="item.relativePath"
              :style="{ color: item.ok ? 'var(--text)' : 'var(--danger)' }"
            >
              <code>{{ item.relativePath }}</code> — {{ item.message }}
            </li>
          </ul>
        </form>

        <form v-else-if="importTab === 'url'" @submit.prevent="onImportURL">
          <div class="form-row">
            <label for="import-url">公开网页地址（http:// 或 https://）</label>
            <input
              id="import-url"
              v-model="importUrlValue"
              class="input"
              type="url"
              placeholder="https://example.org/paper.html"
              :disabled="importUrlSubmitting"
            />
          </div>
          <div class="form-row">
            <label for="import-url-title">标题（可选，留空自动从地址提取）</label>
            <input
              id="import-url-title"
              v-model="importUrlTitle"
              class="input"
              maxlength="500"
              placeholder="网页资料标题"
              :disabled="importUrlSubmitting"
            />
          </div>
          <button type="submit" class="btn btn-primary" :disabled="importUrlSubmitting">
            {{ importUrlSubmitting ? '正在抓取…' : '抓取并导入网页' }}
          </button>
        </form>

        <form v-else @submit.prevent="onImportText">
          <div class="form-row">
            <label for="manual-title">资料题名（必填）</label>
            <input
              id="manual-title"
              v-model="manualTextTitle"
              class="input"
              maxlength="500"
              placeholder="例如：实验记录"
              :disabled="manualTextSubmitting"
            />
          </div>
          <div class="form-row">
            <label for="manual-body">手工录入正文（必填）</label>
            <textarea
              id="manual-body"
              v-model="manualTextBody"
              class="textarea"
              rows="5"
              placeholder="输入笔记、实验观察或摘录内容…"
              :disabled="manualTextSubmitting"
            />
          </div>
          <button type="submit" class="btn btn-primary" :disabled="manualTextSubmitting">
            {{ manualTextSubmitting ? '正在保存…' : '保存录入内容' }}
          </button>
        </form>
      </section>

      <TagManager :tags="tags" @changed="onTagsChanged" />
    </div>

    <section class="card">
      <div class="page-head" style="margin-bottom: 12px">
        <h2 class="card-title" style="margin: 0">资料列表</h2>
        <span v-if="needsPolling(docs)" class="badge badge-info">正在处理资料，每 2 秒自动刷新状态…</span>
      </div>

      <form class="form-inline" style="margin-bottom: 10px" @submit.prevent="onSearch">
        <input
          v-model="searchQuery"
          class="input"
          style="max-width: 280px"
          placeholder="按题名检索"
        />
        <button type="submit" class="btn">检索</button>
        <button
          v-if="activeQuery || selectedTagIds.length > 0"
          type="button"
          class="btn"
          @click="onResetFilter"
        >
          重置筛选
        </button>
      </form>

      <div class="form-inline" style="justify-content: space-between; flex-wrap: wrap; gap: 10px; margin-bottom: 12px">
        <div v-if="tags.length > 0" class="tag-chip-list">
          <span class="muted" style="align-self: center">按标签筛选：</span>
          <label
            v-for="tag in tags"
            :key="tag.id"
            class="checkbox-chip"
            :class="{ active: selectedTagIds.includes(tag.id) }"
          >
            <input
              type="checkbox"
              :checked="selectedTagIds.includes(tag.id)"
              style="display: none"
              @change="toggleTagFilter(tag.id)"
            />
            <span>{{ tag.name }}</span>
          </label>
        </div>

        <div class="form-inline" style="gap: 8px">
          <select v-model="exportStyle" class="select" aria-label="批量导出格式">
            <option value="bibtex">BibTeX (.bib)</option>
            <option value="gbt7714">GB/T 7714 (.txt)</option>
          </select>
          <select
            v-if="exportStyle === 'gbt7714'"
            v-model="exportGbtVersion"
            class="select"
            aria-label="批量导出 GB/T 版本"
          >
            <option value="2025">2025 版</option>
            <option value="2015">2015 版</option>
          </select>
          <button
            type="button"
            class="btn btn-sm btn-primary"
            :disabled="exporting || selectedDocIds.length === 0"
            @click="onBatchExport"
          >
            {{ exporting ? '导出中…' : `导出引用（已选 ${selectedDocIds.length}）` }}
          </button>
        </div>
      </div>

      <div v-if="exportError" class="alert alert-error">{{ exportError }}</div>
      <div v-if="exportResult" style="margin-bottom: 12px">
        <div
          v-for="miss in exportResult.missing"
          :key="miss.documentId"
          class="alert alert-warn"
        >
          {{ formatMissingCitation(miss) }}
        </div>
        <div v-if="exportResult.content" class="card" style="padding: 12px">
          <div class="form-inline" style="justify-content: space-between; margin-bottom: 8px">
            <strong>导出结果（{{ exportResult.fileName }}）</strong>
            <div class="form-inline" style="gap: 8px">
              <button type="button" class="btn btn-sm" @click="onCopyBatchExport">
                {{ exportCopied ? '已复制' : '复制' }}
              </button>
              <button type="button" class="btn btn-sm" @click="onDownloadBatchExport">
                下载 {{ exportResult.fileName }}
              </button>
            </div>
          </div>
          <pre class="citation-detail" style="margin: 0; max-height: 220px; overflow-y: auto">{{ exportResult.content }}</pre>
        </div>
      </div>

      <div v-if="loading" class="muted">正在加载资料…</div>
      <div v-else-if="docs.length === 0" class="muted">暂无符合条件的资料。</div>
      <div v-else class="table-wrap">
        <table>
          <thead>
            <tr>
              <th style="width: 36px">
                <input
                  type="checkbox"
                  aria-label="全选当前页资料"
                  :checked="allVisibleSelected"
                  @change="toggleSelectAll"
                />
              </th>
              <th>题名</th>
              <th>状态</th>
              <th>标签</th>
              <th>创建时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="doc in docs" :key="doc.id">
              <td>
                <input
                  type="checkbox"
                  :aria-label="`选择 ${doc.title}`"
                  :checked="selectedDocIds.includes(doc.id)"
                  @change="toggleSelectDoc(doc.id)"
                />
              </td>
              <td>
                <div class="form-inline" style="gap: 6px; flex-wrap: wrap">
                  <RouterLink :to="`/documents/${doc.id}`" style="font-weight: 600">
                    {{ doc.title }}
                  </RouterLink>
                  <span v-if="doc.sourceType && doc.sourceType !== 'pdf'" class="badge">
                    {{ sourceTypeLabel(doc.sourceType) }}
                  </span>
                </div>
                <div v-if="doc.relativePath" class="muted" style="font-size: 12px">
                  路径：{{ doc.relativePath }}
                </div>
                <div v-if="doc.authors.length > 0 || doc.year" class="muted" style="font-size: 12px">
                  {{ doc.authors.join('、') }}
                  <span v-if="doc.year">（{{ doc.year }}）</span>
                </div>
              </td>
              <td>
                <IngestStatus :status="doc.status" />
                <div v-if="doc.failureReason" class="muted" style="color: var(--danger); font-size: 12px; margin-top: 4px">
                  {{ doc.failureReason }}
                </div>
              </td>
              <td>
                <div v-if="doc.tags.length > 0" class="tag-chip-list">
                  <span v-for="t in doc.tags" :key="t.id" class="badge badge-primary">{{ t.name }}</span>
                </div>
                <span v-else class="muted">—</span>
              </td>
              <td class="muted">{{ formatBeijingTime(doc.createdAt) }}</td>
              <td>
                <RouterLink class="btn btn-sm" :to="`/documents/${doc.id}`">详情</RouterLink>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="total > pageSize" class="pagination">
        <span class="muted">第 {{ page }} / {{ totalPages }} 页（共 {{ total }} 篇）</span>
        <button type="button" class="btn btn-sm" :disabled="page <= 1" @click="changePage(page - 1)">
          上一页
        </button>
        <button
          type="button"
          class="btn btn-sm"
          :disabled="page >= totalPages"
          @click="changePage(page + 1)"
        >
          下一页
        </button>
      </div>
    </section>

    <section id="faqs" class="card" style="margin-top: 16px">
      <div class="page-head" style="margin-bottom: 12px">
        <h2 class="card-title" style="margin: 0">FAQ 问答库（共 {{ faqs.length }} 条）</h2>
      </div>
      <div v-if="faqError" class="alert alert-error">{{ faqError }}</div>
      <div v-if="faqMsg" class="alert alert-success">{{ faqMsg }}</div>

      <form class="form-stack" style="margin-bottom: 16px" @submit.prevent="onSubmitFAQ">
        <div class="grid-2" style="gap: 12px">
          <div class="form-row">
            <label for="faq-question">标准问</label>
            <input
              id="faq-question"
              v-model="faqQuestion"
              class="input"
              maxlength="500"
              placeholder="例如：服务器地址"
              :disabled="faqSaving"
            />
          </div>
          <div class="form-row">
            <label for="faq-answer">标准答案</label>
            <input
              id="faq-answer"
              v-model="faqAnswer"
              class="input"
              maxlength="4000"
              placeholder="例如：10.0.0.8"
              :disabled="faqSaving"
            />
          </div>
        </div>
        <div class="grid-2" style="gap: 12px">
          <div class="form-row">
            <label for="faq-similar">相似问法（每行一条，可选）</label>
            <textarea
              id="faq-similar"
              v-model="faqSimilarText"
              class="textarea"
              rows="2"
              placeholder="例如：实验室机器在哪"
              :disabled="faqSaving"
            />
          </div>
          <div class="form-row">
            <label for="faq-negative">不应命中的问法（每行一条，可选）</label>
            <textarea
              id="faq-negative"
              v-model="faqNegativeText"
              class="textarea"
              rows="2"
              placeholder="例如：服务器论文用了什么数据集"
              :disabled="faqSaving"
            />
          </div>
        </div>
        <div class="form-inline" style="gap: 8px">
          <button type="submit" class="btn btn-primary" :disabled="faqSaving">
            {{ faqSaving ? '保存中…' : editingFaqId ? '保存修改' : '新增 FAQ' }}
          </button>
          <button
            v-if="editingFaqId"
            type="button"
            class="btn"
            :disabled="faqSaving"
            @click="resetFAQForm"
          >
            取消编辑
          </button>
        </div>
      </form>

      <div v-if="faqLoading" class="muted">正在加载 FAQ 列表…</div>
      <div v-else-if="faqs.length === 0" class="muted">暂无 FAQ 条目。</div>
      <div v-else style="display: flex; flex-direction: column; gap: 10px">
        <article v-for="item in faqs" :key="item.id" class="chunk-card">
          <div class="chunk-meta" style="justify-content: space-between; flex-wrap: wrap">
            <strong>{{ item.question }}</strong>
            <div class="form-inline" style="gap: 8px">
              <template v-if="deletingFaqId === item.id">
                <span class="muted">确认删除？</span>
                <button
                  type="button"
                  class="btn btn-danger btn-sm"
                  :disabled="faqSaving"
                  @click="onConfirmDeleteFAQ(item.id)"
                >
                  确认删除
                </button>
                <button
                  type="button"
                  class="btn btn-sm"
                  :disabled="faqSaving"
                  @click="deletingFaqId = null"
                >
                  取消
                </button>
              </template>
              <template v-else>
                <button type="button" class="btn btn-sm" :disabled="faqSaving" @click="startEditFAQ(item)">
                  编辑
                </button>
                <button
                  type="button"
                  class="btn btn-danger-outline btn-sm"
                  :disabled="faqSaving"
                  @click="deletingFaqId = item.id"
                >
                  删除
                </button>
              </template>
            </div>
          </div>
          <div class="chunk-body">{{ item.answer }}</div>
          <div v-if="item.similar.length > 0" class="form-inline" style="gap: 6px; margin-top: 6px; flex-wrap: wrap">
            <span class="muted" style="font-size: 12px">相似问法：</span>
            <span v-for="s in item.similar" :key="s" class="badge badge-info">{{ s }}</span>
          </div>
          <div v-if="item.negative.length > 0" class="form-inline" style="gap: 6px; margin-top: 6px; flex-wrap: wrap">
            <span class="muted" style="font-size: 12px">不应命中：</span>
            <span v-for="n in item.negative" :key="n" class="badge badge-warn">{{ n }}</span>
          </div>
        </article>
      </div>
    </section>

    <section class="card">
      <div class="page-head" style="margin-bottom: 10px">
        <div>
          <h2 class="card-title" style="margin-bottom: 4px">来源同步（网页 / RSS）</h2>
          <p class="muted" style="margin: 0">
            添加公开网页或 RSS/Atom 订阅，系统每日最多同步一次；需要登录的页面会记为失败且不会保存成资料。
          </p>
        </div>
      </div>

      <form class="form-inline" style="flex-wrap: wrap; gap: 10px; align-items: flex-end; margin-bottom: 12px" @submit.prevent="onCreateSyncSource">
        <div>
          <label for="sync-kind">来源类型</label>
          <select id="sync-kind" v-model="syncKind" class="select" style="min-width: 120px" :disabled="syncSubmitting">
            <option value="rss">RSS 订阅</option>
            <option value="webpage">网页地址</option>
          </select>
        </div>
        <div style="flex: 1 1 260px">
          <label for="sync-url">来源地址</label>
          <input
            id="sync-url"
            v-model="syncUrl"
            class="input"
            placeholder="https://example.edu.cn/feed.xml"
            :disabled="syncSubmitting"
          />
        </div>
        <div style="flex: 0 1 200px">
          <label for="sync-title">备注名称（可选）</label>
          <input
            id="sync-title"
            v-model="syncTitle"
            class="input"
            maxlength="120"
            placeholder="默认取域名"
            :disabled="syncSubmitting"
          />
        </div>
        <button type="submit" class="btn btn-primary" :disabled="syncSubmitting" data-testid="add-sync-btn">
          {{ syncSubmitting ? '添加中…' : '添加来源' }}
        </button>
      </form>

      <div v-if="syncError" class="alert alert-error">{{ syncError }}</div>
      <div v-if="syncMsg" class="alert alert-info">{{ syncMsg }}</div>

      <div v-if="syncLoading" class="muted">正在加载来源列表…</div>
      <div v-else-if="syncSources.length === 0" class="muted">暂无来源同步配置。</div>
      <div v-else style="display: flex; flex-direction: column; gap: 10px">
        <article v-for="item in syncSources" :key="item.id" class="chunk-card" :data-testid="`sync-row-${item.id}`">
          <div class="chunk-meta" style="justify-content: space-between; flex-wrap: wrap">
            <div class="form-inline" style="gap: 8px; flex-wrap: wrap">
              <strong>{{ item.title }}</strong>
              <span class="badge">{{ syncKindLabel(item.kind) }}</span>
              <span
                class="badge"
                :class="item.status === 'ok' ? 'badge-info' : item.status === 'failed' ? 'badge-warn' : ''"
                :data-testid="`sync-status-${item.id}`"
              >
                {{ syncStatusLabel(item.status) }}
              </span>
            </div>
            <div class="form-inline" style="gap: 8px">
              <button
                type="button"
                class="btn btn-sm"
                :disabled="syncingId === item.id"
                :data-testid="`run-sync-${item.id}`"
                @click="onRunSync(item.id)"
              >
                {{ syncingId === item.id ? '同步中…' : '立即同步' }}
              </button>
              <button
                type="button"
                class="btn btn-danger-outline btn-sm"
                :disabled="syncingId === item.id"
                :data-testid="`delete-sync-${item.id}`"
                @click="onDeleteSyncSource(item.id)"
              >
                删除
              </button>
            </div>
          </div>
          <div class="muted" style="font-size: 12px; margin-top: 4px; word-break: break-all">{{ item.url }}</div>
          <div v-if="item.lastError" class="alert alert-error" style="margin-top: 8px; margin-bottom: 0">
            {{ item.lastError }}
          </div>
        </article>
      </div>
    </section>
  </div>
</template>
