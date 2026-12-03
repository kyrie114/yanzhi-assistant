<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { RouterLink, useRoute, useRouter } from 'vue-router';
import {
  deleteDocument,
  downloadDocumentFile,
  exportCitations,
  generateNoteDraft,
  getDocument,
  getDocumentIngest,
  getDocumentNote,
  listChunkRevisions,
  listDocumentChunks,
  listNoteVersions,
  listTags,
  patchDocument,
  patchDocumentChunk,
  putDocumentTags,
  retryDocumentIngest,
  saveDocumentNote,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type {
  ChunkItem,
  ChunkRevision,
  CitationExportResult,
  CitationStyle,
  Doc,
  DocumentNote,
  GBTVersion,
  IngestProgress,
  NoteDraft,
  NoteVersion,
  Tag,
} from '../api/types';
import IngestStatus from '../components/IngestStatus.vue';
import { downloadTextFile, formatMissingCitation } from '../lib/citation';
import { sourceTypeLabel } from '../lib/imports';
import { formatNoteCitationLabel, readingPageTarget } from '../lib/notes';
import { stageBadgeClass, stageLabel, stageStatusLabel } from '../lib/observe';
import { formatBeijingTime, formatBytes } from '../lib/time';
import { parseOptionalInt } from '../lib/validate';

const route = useRoute();
const router = useRouter();
const docId = computed(() => String(route.params.id ?? ''));

const doc = ref<Doc | null>(null);
const ingestProgress = ref<IngestProgress | null>(null);
const tags = ref<Tag[]>([]);
const loading = ref(true);
const loadError = ref('');

const title = ref('');
const authorsText = ref('');
const yearText = ref<string | number>('');
const venue = ref('');
const volume = ref('');
const issue = ref('');
const pages = ref('');
const doi = ref('');
const entryType = ref('journal');
const publisher = ref('');
const institution = ref('');
const city = ref('');
const arxivId = ref('');

const selectedTagIds = ref<string[]>([]);

const savingMeta = ref(false);
const metaMsg = ref('');
const metaError = ref('');

const citeStyle = ref<CitationStyle>('bibtex');
const citeGbtVersion = ref<GBTVersion>('2025');
const citeExporting = ref(false);
const citeError = ref('');
const citeResult = ref<CitationExportResult | null>(null);
const citeCopied = ref(false);

const savingTags = ref(false);
const tagMsg = ref('');
const tagError = ref('');

const downloading = ref(false);
const retrying = ref(false);
const actionError = ref('');

const confirmDelete = ref(false);
const deleting = ref(false);

const chunkItems = ref<ChunkItem[]>([]);
const chunkPage = ref(1);
const chunkTotal = ref(0);
const chunkPageSize = 10;
const chunksLoading = ref(false);
const chunkError = ref('');
const chunkMsg = ref('');

const editingChunkId = ref<string | null>(null);
const editingChunkText = ref('');
const savingChunk = ref(false);

const expandedRevisionId = ref<string | null>(null);
const revisionLoadingId = ref<string | null>(null);
const revisionCache = reactive<Record<string, ChunkRevision[]>>({});
const revisionErrors = reactive<Record<string, string>>({});

const savedNote = ref<DocumentNote | null>(null);
const noteDraft = ref<NoteDraft | null>(null);
const noteLoading = ref(false);
const noteGenerating = ref(false);
const noteSaving = ref(false);
const noteError = ref('');
const noteMsg = ref('');
const showNoteHistory = ref(false);
const noteVersions = ref<NoteVersion[]>([]);
const noteVersionsLoading = ref(false);

const chunkTotalPages = computed(() => Math.max(1, Math.ceil(chunkTotal.value / chunkPageSize)));

const canRetryIngest = computed(() => {
  return doc.value !== null && doc.value.status === '失败' && (doc.value.manualRetryCount ?? 0) < 3;
});

function syncForm(d: Doc): void {
  title.value = d.title;
  authorsText.value = d.authors.join(', ');
  yearText.value = d.year !== null ? String(d.year) : '';
  venue.value = d.venue ?? '';
  volume.value = d.volume ?? '';
  issue.value = d.issue ?? '';
  pages.value = d.pages ?? '';
  doi.value = d.doi ?? '';
  entryType.value = d.extraMeta.entry_type || 'journal';
  publisher.value = d.extraMeta.publisher ?? '';
  institution.value = d.extraMeta.institution ?? '';
  city.value = d.extraMeta.city ?? '';
  arxivId.value = d.extraMeta.arxiv_id ?? '';
  selectedTagIds.value = d.tags.map((t) => t.id);
}

onMounted(async () => {
  loading.value = true;
  loadError.value = '';
  try {
    const [d, tagList, prog] = await Promise.all([
      getDocument(docId.value),
      listTags(),
      getDocumentIngest(docId.value).catch(() => null),
    ]);
    doc.value = d;
    tags.value = tagList;
    ingestProgress.value = prog;
    syncForm(d);
    if (d.status === '已完成') {
      void loadChunks(1);
      void loadNote();
    }
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : '加载资料详情失败';
  } finally {
    loading.value = false;
  }
});

function nullableText(val: string): string | null {
  const trimmed = val.trim();
  return trimmed ? trimmed : null;
}

async function onSaveMetadata(): Promise<void> {
  metaError.value = '';
  metaMsg.value = '';

  const cleanTitle = title.value.trim();
  if (!cleanTitle || Array.from(cleanTitle).length > 500) {
    metaError.value = '题名不能为空，且不超过 500 个字符';
    return;
  }

  const yearResult = parseOptionalInt(yearText.value, 0, 3000);
  if (!yearResult.ok) {
    metaError.value = '年份需要是 0 到 3000 之间的整数';
    return;
  }
  const year = yearResult.value;

  const authors = authorsText.value
    .split(/[,，]/)
    .map((s) => s.trim())
    .filter(Boolean);

  savingMeta.value = true;
  const nextExtra: Record<string, string> = {};
  if (entryType.value) nextExtra.entry_type = entryType.value;
  if (publisher.value.trim()) nextExtra.publisher = publisher.value.trim();
  if (institution.value.trim()) nextExtra.institution = institution.value.trim();
  if (city.value.trim()) nextExtra.city = city.value.trim();
  if (arxivId.value.trim()) nextExtra.arxiv_id = arxivId.value.trim();
  try {
    const updated = await patchDocument(docId.value, {
      title: cleanTitle,
      authors,
      year,
      venue: nullableText(venue.value),
      volume: nullableText(volume.value),
      issue: nullableText(issue.value),
      pages: nullableText(pages.value),
      doi: nullableText(doi.value),
      extraMeta: nextExtra,
    });
    doc.value = updated;
    syncForm(updated);
    metaMsg.value = '书目信息已保存';
  } catch (err) {
    metaError.value = err instanceof ApiError ? err.message : '保存书目信息失败';
  } finally {
    savingMeta.value = false;
  }
}

function toggleTag(tagId: string): void {
  if (selectedTagIds.value.includes(tagId)) {
    selectedTagIds.value = selectedTagIds.value.filter((id) => id !== tagId);
  } else {
    selectedTagIds.value = [...selectedTagIds.value, tagId];
  }
}

async function onSaveTags(): Promise<void> {
  tagError.value = '';
  tagMsg.value = '';
  savingTags.value = true;
  try {
    const updated = await putDocumentTags(docId.value, selectedTagIds.value);
    doc.value = updated;
    selectedTagIds.value = updated.tags.map((t) => t.id);
    tagMsg.value = '标签已更新';
  } catch (err) {
    tagError.value = err instanceof ApiError ? err.message : '更新标签失败';
  } finally {
    savingTags.value = false;
  }
}

async function onDownload(): Promise<void> {
  actionError.value = '';
  downloading.value = true;
  let objectUrl = '';
  try {
    const { blob, filename } = await downloadDocumentFile(docId.value);
    objectUrl = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = objectUrl;
    link.download = filename;
    document.body.appendChild(link);
    link.click();
    link.remove();
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : '下载原件失败';
  } finally {
    if (objectUrl) {
      URL.revokeObjectURL(objectUrl);
    }
    downloading.value = false;
  }
}

async function onConfirmDelete(): Promise<void> {
  if (!doc.value) {
    return;
  }
  actionError.value = '';
  deleting.value = true;
  const targetKbId = doc.value.kbId;
  try {
    await deleteDocument(docId.value);
    await router.push(`/kbs/${targetKbId}`);
  } catch (err) {
    actionError.value = err instanceof ApiError ? err.message : '删除资料失败';
    deleting.value = false;
  }
}

async function onRetryIngest(): Promise<void> {
  actionError.value = '';
  retrying.value = true;
  try {
    await retryDocumentIngest(docId.value);
    doc.value = await getDocument(docId.value);
  } catch (err) {
    if (err instanceof ApiError && err.status === 404 && err.code === 'HTTP_404') {
      actionError.value = '当前运行在内存模式，未提供入库重试接口';
    } else {
      actionError.value = err instanceof ApiError ? err.message : '重试处理失败';
    }
  } finally {
    retrying.value = false;
  }
}

async function loadChunks(page: number): Promise<void> {
  chunksLoading.value = true;
  chunkError.value = '';
  try {
    const res = await listDocumentChunks(docId.value, page, chunkPageSize);
    chunkItems.value = res.items;
    chunkPage.value = res.page;
    chunkTotal.value = res.total;
  } catch (err) {
    chunkError.value = err instanceof ApiError ? err.message : '加载切块列表失败';
  } finally {
    chunksLoading.value = false;
  }
}

function startEditChunk(item: ChunkItem): void {
  editingChunkId.value = item.id;
  editingChunkText.value = item.text;
  chunkError.value = '';
  chunkMsg.value = '';
}

function cancelEditChunk(): void {
  editingChunkId.value = null;
  editingChunkText.value = '';
}

async function onSaveChunk(item: ChunkItem): Promise<void> {
  const trimmed = editingChunkText.value.trim();
  if (!trimmed || Array.from(trimmed).length > 10000) {
    chunkError.value = '切块正文需要 1 到 10000 个字符';
    return;
  }
  savingChunk.value = true;
  chunkError.value = '';
  chunkMsg.value = '';
  try {
    const updated = await patchDocumentChunk(docId.value, item.id, trimmed);
    chunkItems.value = chunkItems.value.map((c) => (c.id === updated.id ? updated : c));
    editingChunkId.value = null;
    editingChunkText.value = '';
    delete revisionCache[item.id];
    if (expandedRevisionId.value === item.id) {
      await fetchRevisions(item.id);
    }
    chunkMsg.value = `已保存 v${updated.versionNo}：检索索引已更新，相关图谱关系已暂停并将重新抽取，第 ${updated.pageStart} 页译文缓存已失效。`;
  } catch (err) {
    chunkError.value = err instanceof ApiError ? err.message : '保存切块修订失败';
  } finally {
    savingChunk.value = false;
  }
}

async function fetchRevisions(chunkId: string): Promise<void> {
  revisionLoadingId.value = chunkId;
  delete revisionErrors[chunkId];
  try {
    revisionCache[chunkId] = await listChunkRevisions(docId.value, chunkId);
  } catch (err) {
    revisionErrors[chunkId] = err instanceof ApiError ? err.message : '加载修订历史失败';
  } finally {
    if (revisionLoadingId.value === chunkId) {
      revisionLoadingId.value = null;
    }
  }
}

async function toggleRevisions(chunkId: string): Promise<void> {
  if (expandedRevisionId.value === chunkId) {
    expandedRevisionId.value = null;
    return;
  }
  expandedRevisionId.value = chunkId;
  if (!revisionCache[chunkId]) {
    await fetchRevisions(chunkId);
  }
}

async function onExportCitation(): Promise<void> {
  if (!doc.value) {
    return;
  }
  citeExporting.value = true;
  citeError.value = '';
  citeCopied.value = false;
  try {
    citeResult.value = await exportCitations({
      documentIds: [doc.value.id],
      style: citeStyle.value,
      gbtVersion: citeGbtVersion.value,
    });
  } catch (err) {
    citeError.value = err instanceof ApiError ? err.message : '导出引用失败';
  } finally {
    citeExporting.value = false;
  }
}

async function onCopyCitation(): Promise<void> {
  if (!citeResult.value?.content) {
    return;
  }
  try {
    await navigator.clipboard.writeText(citeResult.value.content);
    citeCopied.value = true;
  } catch {
    citeError.value = '浏览器剪贴板写入失败，请手动复制';
  }
}

function onDownloadCitation(): void {
  if (!citeResult.value?.content) {
    return;
  }
  downloadTextFile(citeResult.value.content, citeResult.value.fileName);
}

async function loadNote(): Promise<void> {
  if (!doc.value) {
    return;
  }
  noteLoading.value = true;
  noteError.value = '';
  try {
    savedNote.value = await getDocumentNote(doc.value.id);
  } catch (err) {
    noteError.value = err instanceof ApiError ? err.message : '加载阅读要点失败';
  } finally {
    noteLoading.value = false;
  }
}

async function onGenerateNoteDraft(): Promise<void> {
  if (!doc.value) {
    return;
  }
  noteGenerating.value = true;
  noteError.value = '';
  noteMsg.value = '';
  try {
    noteDraft.value = await generateNoteDraft(doc.value.id);
  } catch (err) {
    noteError.value = err instanceof ApiError ? err.message : '生成阅读要点失败';
  } finally {
    noteGenerating.value = false;
  }
}

async function onSaveNoteDraft(): Promise<void> {
  if (!doc.value || !noteDraft.value) {
    return;
  }
  noteSaving.value = true;
  noteError.value = '';
  noteMsg.value = '';
  try {
    const saved = await saveDocumentNote(doc.value.id, noteDraft.value.sections);
    savedNote.value = saved;
    noteDraft.value = null;
    noteMsg.value = `阅读要点已保存为 v${saved.versionNo}`;
    if (showNoteHistory.value) {
      noteVersions.value = await listNoteVersions(saved.id);
    }
  } catch (err) {
    noteError.value = err instanceof ApiError ? err.message : '保存阅读要点失败';
  } finally {
    noteSaving.value = false;
  }
}

function onDiscardNoteDraft(): void {
  noteDraft.value = null;
  noteError.value = '';
}

async function toggleNoteHistory(): Promise<void> {
  if (!savedNote.value) {
    return;
  }
  if (showNoteHistory.value) {
    showNoteHistory.value = false;
    return;
  }
  showNoteHistory.value = true;
  noteVersionsLoading.value = true;
  noteError.value = '';
  try {
    noteVersions.value = await listNoteVersions(savedNote.value.id);
  } catch (err) {
    noteError.value = err instanceof ApiError ? err.message : '加载要点历史版本失败';
  } finally {
    noteVersionsLoading.value = false;
  }
}
</script>

<template>
  <div>
    <div class="breadcrumb">
      <RouterLink to="/kbs">知识库</RouterLink>
      <span>/</span>
      <RouterLink v-if="doc" :to="`/kbs/${doc.kbId}`">返回知识库</RouterLink>
      <span v-if="doc">/</span>
      <span>资料详情</span>
    </div>

    <div v-if="loading" class="card muted">正在加载资料…</div>
    <div v-else-if="loadError" class="alert alert-error">{{ loadError }}</div>
    <template v-else-if="doc">
      <div class="page-head">
        <div class="form-inline">
          <h1 class="page-title">{{ doc.title }}</h1>
          <IngestStatus :status="doc.status" />
          <RouterLink class="badge" :to="`/documents/${doc.id}/graph`">
            {{ doc.graphStatus ? `图谱：${doc.graphStatus}` : '图谱' }}
          </RouterLink>
        </div>
        <div class="form-inline">
          <RouterLink
            v-if="doc.status === '已完成'"
            class="btn"
            :to="`/documents/${doc.id}/reading?page=1`"
          >
            对照阅读
          </RouterLink>
          <button
            v-else
            type="button"
            class="btn"
            disabled
            title="资料尚未完成，暂不可对照阅读"
          >
            对照阅读（未就绪）
          </button>
          <button
            v-if="canRetryIngest"
            type="button"
            class="btn"
            :disabled="retrying"
            @click="onRetryIngest"
          >
            {{ retrying ? '正在重试…' : '重试处理' }}
          </button>
          <button
            v-if="doc.sourceType !== 'url'"
            type="button"
            class="btn btn-primary"
            :disabled="downloading"
            @click="onDownload"
          >
            {{ downloading ? '下载中…' : doc.sourceType === 'pdf' ? '下载原件 PDF' : '下载原件' }}
          </button>
          <button
            v-if="!confirmDelete"
            type="button"
            class="btn btn-danger-outline"
            @click="confirmDelete = true"
          >
            删除资料
          </button>
        </div>
      </div>

      <div v-if="actionError" class="alert alert-error">{{ actionError }}</div>

      <div v-if="confirmDelete" class="alert alert-warn form-inline" style="justify-content: space-between">
        <span>确认永久删除资料「{{ doc.title }}」？删除后切块、向量与标签关联将一并移除。</span>
        <div class="form-inline">
          <button type="button" class="btn btn-danger btn-sm" :disabled="deleting" @click="onConfirmDelete">
            {{ deleting ? '删除中…' : '确认删除' }}
          </button>
          <button type="button" class="btn btn-sm" :disabled="deleting" @click="confirmDelete = false">
            取消
          </button>
        </div>
      </div>

      <div v-if="doc.failureReason" class="alert alert-error">
        处理失败原因：{{ doc.failureReason }}
        <span
          v-if="doc.status === '失败' && (doc.manualRetryCount ?? 0) >= 3"
          class="muted"
          style="margin-left: 8px"
        >
          （已达到 3 次手动重试上限，请联系管理员）
        </span>
      </div>

      <div v-if="doc.skippedPages.length > 0" class="alert alert-warn">
        部分物理页未提取到文本层，已跳过：第 {{ doc.skippedPages.join('、') }} 页
      </div>

      <div v-if="doc.hasPhysicalPages === false" class="alert alert-info">
        该资料没有 PDF 页码，问答与要点出处统一标注为「第 1 页」。
      </div>

      <section class="card">
        <h2 class="card-title">基础信息</h2>
        <div class="grid-auto muted" style="color: var(--text)">
          <div>来源类型：{{ sourceTypeLabel(doc.sourceType) }}</div>
          <div>文件大小：{{ formatBytes(doc.sizeBytes) }}</div>
          <div>总页数：{{ doc.pageCount ?? '—' }}</div>
          <div>物理页码：{{ doc.hasPhysicalPages === false ? '无' : doc.hasPhysicalPages ? '有' : '—' }}</div>
          <div>手动重试次数：{{ doc.manualRetryCount ?? 0 }}</div>
          <div>创建时间：{{ formatBeijingTime(doc.createdAt) }}</div>
          <div v-if="doc.relativePath">相对路径：{{ doc.relativePath }}</div>
          <div v-if="doc.sourceUrl">
            来源网址：<code>{{ doc.sourceUrl }}</code>
          </div>
        </div>
        <div v-if="ingestProgress" style="margin-top: 12px; padding-top: 12px; border-top: 1px solid var(--border)">
          <div class="form-inline" style="justify-content: space-between; margin-bottom: 8px">
            <span class="muted">
              入库阶段进度（第 {{ ingestProgress.attempt }} 次尝试
              <template v-if="ingestProgress.heartbeatAt"> · 最近心跳 {{ formatBeijingTime(ingestProgress.heartbeatAt) }}</template>
              ）
            </span>
          </div>
          <div class="form-inline" style="flex-wrap: wrap; gap: 8px">
            <span
              v-for="st in ingestProgress.stages"
              :key="st.name"
              :class="['badge', stageBadgeClass(st.status)]"
            >
              {{ stageLabel(st.name) }}：{{ stageStatusLabel(st.status) }}
            </span>
          </div>
        </div>
      </section>

      <div class="grid-2">
        <section class="card">
          <h2 class="card-title">编辑书目</h2>
          <div v-if="metaError" class="alert alert-error">{{ metaError }}</div>
          <div v-if="metaMsg" class="alert alert-success">{{ metaMsg }}</div>

          <form @submit.prevent="onSaveMetadata">
            <div class="form-row">
              <label for="edit-title">题名</label>
              <input id="edit-title" v-model="title" class="input" maxlength="500" :disabled="savingMeta" />
            </div>

            <div class="form-row">
              <label for="edit-authors">作者（逗号分隔）</label>
              <input id="edit-authors" v-model="authorsText" class="input" :disabled="savingMeta" />
            </div>

            <div class="form-inline">
              <div class="form-row" style="flex: 1">
                <label for="edit-year">年份</label>
                <input
                  id="edit-year"
                  v-model="yearText"
                  class="input"
                  type="number"
                  min="0"
                  max="3000"
                  :disabled="savingMeta"
                />
              </div>
              <div class="form-row" style="flex: 2">
                <label for="edit-venue">期刊 / 会议</label>
                <input id="edit-venue" v-model="venue" class="input" :disabled="savingMeta" />
              </div>
            </div>

            <div class="form-inline">
              <div class="form-row" style="flex: 1">
                <label for="edit-volume">卷 (Volume)</label>
                <input id="edit-volume" v-model="volume" class="input" :disabled="savingMeta" />
              </div>
              <div class="form-row" style="flex: 1">
                <label for="edit-issue">期 (Issue)</label>
                <input id="edit-issue" v-model="issue" class="input" :disabled="savingMeta" />
              </div>
              <div class="form-row" style="flex: 1">
                <label for="edit-pages">页码范围</label>
                <input id="edit-pages" v-model="pages" class="input" :disabled="savingMeta" />
              </div>
            </div>

            <div class="form-row">
              <label for="edit-doi">DOI</label>
              <input id="edit-doi" v-model="doi" class="input" :disabled="savingMeta" />
            </div>

            <div class="form-inline">
              <div class="form-row" style="flex: 1">
                <label for="edit-entry-type">文献类型</label>
                <select id="edit-entry-type" v-model="entryType" class="select" :disabled="savingMeta">
                  <option value="journal">期刊论文 (journal)</option>
                  <option value="conference">会议论文 (conference)</option>
                  <option value="thesis">学位论文 (thesis)</option>
                  <option value="book">专著 (book)</option>
                  <option value="preprint">预印本 (preprint)</option>
                </select>
              </div>
              <div class="form-row" style="flex: 1">
                <label for="edit-city">出版地 / 城市</label>
                <input id="edit-city" v-model="city" class="input" :disabled="savingMeta" />
              </div>
            </div>

            <div class="form-inline">
              <div class="form-row" style="flex: 1">
                <label for="edit-publisher">出版社 (专著/会议)</label>
                <input id="edit-publisher" v-model="publisher" class="input" :disabled="savingMeta" />
              </div>
              <div class="form-row" style="flex: 1">
                <label for="edit-institution">授予单位 (学位论文)</label>
                <input id="edit-institution" v-model="institution" class="input" :disabled="savingMeta" />
              </div>
              <div class="form-row" style="flex: 1">
                <label for="edit-arxiv">arXiv 编号 (预印本)</label>
                <input id="edit-arxiv" v-model="arxivId" class="input" placeholder="例如 2601.01234" :disabled="savingMeta" />
              </div>
            </div>

            <button type="submit" class="btn btn-primary" :disabled="savingMeta">
              {{ savingMeta ? '保存中…' : '保存书目' }}
            </button>
          </form>
        </section>

        <div style="display: flex; flex-direction: column; gap: 16px">
          <section class="card">
            <h2 class="card-title">资料标签</h2>
            <div v-if="tagError" class="alert alert-error">{{ tagError }}</div>
            <div v-if="tagMsg" class="alert alert-success">{{ tagMsg }}</div>

            <div v-if="tags.length === 0" class="muted">
              暂无可用标签，请先在 <RouterLink :to="`/kbs/${doc.kbId}`">知识库页面</RouterLink> 创建标签。
            </div>
            <template v-else>
              <div class="tag-chip-list" style="margin-bottom: 14px">
                <label
                  v-for="t in tags"
                  :key="t.id"
                  class="checkbox-chip"
                  :class="{ active: selectedTagIds.includes(t.id) }"
                >
                  <input
                    type="checkbox"
                    :checked="selectedTagIds.includes(t.id)"
                    @change="toggleTag(t.id)"
                  />
                  <span>{{ t.name }}</span>
                </label>
              </div>
              <button type="button" class="btn btn-primary" :disabled="savingTags" @click="onSaveTags">
                {{ savingTags ? '保存中…' : '保存标签' }}
              </button>
            </template>
          </section>

          <section class="card">
            <h2 class="card-title">引用导出</h2>
            <div class="form-inline" style="gap: 8px; margin-bottom: 10px">
              <select v-model="citeStyle" class="select" aria-label="引用格式">
                <option value="bibtex">BibTeX (.bib)</option>
                <option value="gbt7714">GB/T 7714 (.txt)</option>
              </select>
              <select
                v-if="citeStyle === 'gbt7714'"
                v-model="citeGbtVersion"
                class="select"
                aria-label="GB/T 7714 版本"
              >
                <option value="2025">2025 版（默认）</option>
                <option value="2015">2015 版</option>
              </select>
              <button
                type="button"
                class="btn btn-primary"
                :disabled="citeExporting"
                @click="onExportCitation"
              >
                {{ citeExporting ? '生成中…' : '导出引用' }}
              </button>
            </div>

            <div v-if="citeError" class="alert alert-error">{{ citeError }}</div>
            <template v-if="citeResult">
              <div
                v-for="miss in citeResult.missing"
                :key="miss.documentId"
                class="alert alert-warn"
              >
                {{ formatMissingCitation(miss) }}
              </div>
              <template v-if="citeResult.content">
                <pre class="citation-detail" style="margin-bottom: 10px">{{ citeResult.content }}</pre>
                <div class="form-inline" style="gap: 8px">
                  <button type="button" class="btn btn-sm" @click="onCopyCitation">
                    {{ citeCopied ? '已复制' : '复制条目' }}
                  </button>
                  <button type="button" class="btn btn-sm" @click="onDownloadCitation">
                    下载 {{ citeResult.fileName }}
                  </button>
                </div>
              </template>
            </template>
          </section>
        </div>
      </div>

      <section id="notes" class="card" style="margin-top: 16px">
        <div class="page-head" style="margin-bottom: 12px">
          <div class="form-inline" style="gap: 8px; flex-wrap: wrap">
            <h2 class="card-title" style="margin: 0">阅读要点</h2>
            <span v-if="savedNote" class="badge badge-success">v{{ savedNote.versionNo }}</span>
          </div>
          <div class="form-inline" style="gap: 8px; flex-wrap: wrap">
            <button
              v-if="doc.status !== '已完成'"
              type="button"
              class="btn"
              disabled
              title="资料尚未完成，暂不可生成阅读要点"
            >
              生成要点（未就绪）
            </button>
            <template v-else>
              <button
                type="button"
                class="btn btn-primary"
                :disabled="noteGenerating || noteSaving"
                @click="onGenerateNoteDraft"
              >
                {{ noteGenerating ? '正在生成要点…' : savedNote ? '重新生成' : '生成要点' }}
              </button>
              <button
                v-if="savedNote"
                type="button"
                class="btn btn-sm"
                :disabled="noteVersionsLoading"
                @click="toggleNoteHistory"
              >
                {{ showNoteHistory ? '收起历史' : '历史版本' }}
              </button>
            </template>
          </div>
        </div>

        <div v-if="noteError" class="alert alert-error" style="margin-bottom: 10px">{{ noteError }}</div>
        <div v-if="noteMsg" class="alert alert-success" style="margin-bottom: 10px">{{ noteMsg }}</div>

        <p v-if="doc.status !== '已完成'" class="muted">
          资料尚未完成，完成后可生成研究问题、方法、实验设置、主要结论与局限性五小节阅读要点。
        </p>
        <p v-else-if="noteLoading" class="muted">正在加载已保存的阅读要点…</p>

        <template v-else-if="noteDraft">
          <div class="alert alert-info" style="margin-bottom: 12px; display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap">
            <span>
              已生成五小节草稿（未保存）{{ noteDraft.segmented ? '· 已自动分段汇总长文' : '' }}
            </span>
            <div class="form-inline" style="gap: 8px">
              <button
                type="button"
                class="btn btn-primary btn-sm"
                :disabled="noteSaving"
                @click="onSaveNoteDraft"
              >
                {{ noteSaving ? '保存中…' : '保存要点' }}
              </button>
              <button
                type="button"
                class="btn btn-sm"
                :disabled="noteSaving"
                @click="onDiscardNoteDraft"
              >
                放弃草稿
              </button>
            </div>
          </div>

          <div style="display: flex; flex-direction: column; gap: 12px">
            <article v-for="sec in noteDraft.sections" :key="sec.key" class="chunk-card">
              <div class="chunk-meta" style="justify-content: space-between; flex-wrap: wrap">
                <strong>{{ sec.title }}</strong>
                <div class="form-inline" style="gap: 6px; flex-wrap: wrap">
                  <RouterLink
                    v-for="(cite, idx) in sec.citations"
                    :key="`${cite.chunkId}-${idx}`"
                    class="badge"
                    :to="readingPageTarget(doc.id, cite.pageStart)"
                  >
                    {{ formatNoteCitationLabel(cite.pageStart) }}
                  </RouterLink>
                </div>
              </div>
              <div class="chunk-body">{{ sec.content }}</div>
            </article>
          </div>
        </template>

        <template v-else-if="savedNote">
          <p class="muted" style="margin-bottom: 12px">
            当前版本：v{{ savedNote.versionNo }} · 保存于 {{ formatBeijingTime(savedNote.updatedAt) }}
          </p>
          <div style="display: flex; flex-direction: column; gap: 12px">
            <article v-for="sec in savedNote.sections" :key="sec.key" class="chunk-card">
              <div class="chunk-meta" style="justify-content: space-between; flex-wrap: wrap">
                <strong>{{ sec.title }}</strong>
                <div class="form-inline" style="gap: 6px; flex-wrap: wrap">
                  <RouterLink
                    v-for="(cite, idx) in sec.citations"
                    :key="`${cite.chunkId}-${idx}`"
                    class="badge"
                    :to="readingPageTarget(doc.id, cite.pageStart)"
                  >
                    {{ formatNoteCitationLabel(cite.pageStart) }}
                  </RouterLink>
                </div>
              </div>
              <div class="chunk-body">{{ sec.content }}</div>
            </article>
          </div>
        </template>

        <p v-else class="muted">
          点击「生成要点」提取研究问题、方法、实验设置、主要结论与局限性。
        </p>

        <div v-if="showNoteHistory && savedNote" class="chunk-revision-list" style="margin-top: 14px">
          <p v-if="noteVersionsLoading" class="muted">正在加载历史版本…</p>
          <div
            v-for="ver in noteVersions"
            v-else
            :key="ver.id"
            class="chunk-revision-item"
          >
            <div class="muted" style="font-size: 12px; margin-bottom: 6px">
              v{{ ver.versionNo }} · {{ formatBeijingTime(ver.createdAt) }}
            </div>
            <div v-for="sec in ver.sections" :key="sec.key" style="margin-bottom: 6px">
              <strong>{{ sec.title }}：</strong>{{ sec.content }}
              <span v-for="(c, idx) in sec.citations" :key="`${c.chunkId}-${idx}`" class="muted">
                [{{ formatNoteCitationLabel(c.pageStart) }}]
              </span>
            </div>
          </div>
        </div>
      </section>

      <section v-if="doc.status === '已完成'" id="chunks" class="card" style="margin-top: 16px">
        <div class="page-head" style="margin-bottom: 12px">
          <h2 class="card-title" style="margin: 0">切块管理与修订（共 {{ chunkTotal }} 段）</h2>
          <div class="form-inline" style="gap: 8px">
            <button
              type="button"
              class="btn btn-sm"
              :disabled="chunksLoading || chunkPage <= 1"
              @click="loadChunks(chunkPage - 1)"
            >
              上一页
            </button>
            <span class="muted">第 {{ chunkPage }} / {{ chunkTotalPages }} 页</span>
            <button
              type="button"
              class="btn btn-sm"
              :disabled="chunksLoading || chunkPage >= chunkTotalPages"
              @click="loadChunks(chunkPage + 1)"
            >
              下一页
            </button>
          </div>
        </div>

        <div v-if="chunkError" class="alert alert-error">{{ chunkError }}</div>
        <div v-if="chunkMsg" class="alert alert-success">{{ chunkMsg }}</div>

        <p v-if="chunksLoading && chunkItems.length === 0" class="muted">正在加载切块列表…</p>
        <p v-else-if="chunkItems.length === 0" class="muted">当前资料暂无可管理切块。</p>

        <div v-else class="chunk-list">
          <article v-for="c in chunkItems" :key="c.id" class="chunk-card">
            <div class="chunk-card-head">
              <div class="form-inline" style="gap: 8px">
                <span class="badge">段落 #{{ c.paragraphIndex }}</span>
                <span class="badge">第 {{ c.pageStart }} 页</span>
                <span class="badge">v{{ c.versionNo }}</span>
                <span class="badge">{{ c.kind }}</span>
              </div>
              <div class="form-inline" style="gap: 6px">
                <RouterLink
                  class="btn btn-sm"
                  :to="`/documents/${doc.id}/reading?page=${c.pageStart}`"
                >
                  对照阅读第 {{ c.pageStart }} 页
                </RouterLink>
                <button
                  type="button"
                  class="btn btn-sm"
                  @click="toggleRevisions(c.id)"
                >
                  {{ expandedRevisionId === c.id ? '收起历史' : '修订历史' }}
                </button>
                <button
                  v-if="editingChunkId !== c.id"
                  type="button"
                  class="btn btn-sm btn-primary"
                  @click="startEditChunk(c)"
                >
                  编辑
                </button>
              </div>
            </div>

            <div v-if="editingChunkId === c.id" style="margin-top: 8px">
              <textarea
                v-model="editingChunkText"
                class="textarea"
                rows="4"
                :disabled="savingChunk"
              />
              <div class="form-inline" style="gap: 8px; margin-top: 8px">
                <button
                  type="button"
                  class="btn btn-sm btn-primary"
                  :disabled="savingChunk"
                  @click="onSaveChunk(c)"
                >
                  {{ savingChunk ? '保存中…' : '保存修订' }}
                </button>
                <button
                  type="button"
                  class="btn btn-sm"
                  :disabled="savingChunk"
                  @click="cancelEditChunk"
                >
                  取消
                </button>
              </div>
            </div>
            <div v-else class="chunk-body">{{ c.text }}</div>

            <div v-if="expandedRevisionId === c.id" class="chunk-revision-list">
              <p v-if="revisionLoadingId === c.id" class="muted">正在加载修订历史…</p>
              <div v-else-if="revisionErrors[c.id]" class="alert alert-error">{{ revisionErrors[c.id] }}</div>
              <p v-else-if="!(revisionCache[c.id]?.length)" class="muted">
                暂无历史修订版本
              </p>
              <div
                v-for="rev in revisionCache[c.id] ?? []"
                v-else
                :key="rev.id"
                class="chunk-revision-item"
              >
                <div class="muted" style="font-size: 12px; margin-bottom: 4px">
                  v{{ rev.versionNo }} · {{ formatBeijingTime(rev.createdAt) }}
                </div>
                <div style="white-space: pre-wrap">{{ rev.text }}</div>
              </div>
            </div>
          </article>
        </div>
      </section>
    </template>
  </div>
</template>
