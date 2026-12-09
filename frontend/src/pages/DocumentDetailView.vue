<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { RouterLink, useRoute, useRouter } from 'vue-router';
import {
  deleteDocument,
  downloadDocumentFile,
  exportCitations,
  getDocument,
  getDocumentIngest,
  listTags,
  patchDocument,
  putDocumentTags,
  retryDocumentIngest,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type {
  CitationExportResult,
  CitationStyle,
  Doc,
  GBTVersion,
  IngestProgress,
  Tag,
} from '../api/types';
import DocumentChunksPanel from '../components/document/DocumentChunksPanel.vue';
import DocumentNotesPanel from '../components/document/DocumentNotesPanel.vue';
import IngestStatus from '../components/IngestStatus.vue';
import { downloadTextFile, formatMissingCitation } from '../lib/citation';
import { sourceTypeLabel } from '../lib/imports';
import { stageBadgeClass, stageLabel, stageStatusLabel } from '../lib/observe';
import { formatBeijingTime, formatBytes } from '../lib/time';
import { parseOptionalInt } from '../lib/validate';

const route = useRoute();
const router = useRouter();
const docId = computed(() => String(route.params.id ?? ''));

type DocTab = 'overview' | 'notes' | 'chunks';
function resolveInitialTab(): DocTab {
  if (route.query.tab === 'notes' || route.hash === '#notes') {
    return 'notes';
  }
  if (route.query.tab === 'chunks' || route.hash === '#chunks') {
    return 'chunks';
  }
  return 'overview';
}
const activeTab = ref<DocTab>(resolveInitialTab());

function selectTab(next: DocTab): void {
  activeTab.value = next;
  const query = { ...route.query };
  if (next === 'overview') {
    delete query.tab;
  } else {
    query.tab = next;
  }
  void router.replace({ query });
}

watch(
  () => [route.query.tab, route.hash] as const,
  () => {
    activeTab.value = resolveInitialTab();
  },
);

const doc = ref<Doc | null>(null);
const ingestProgress = ref<IngestProgress | null>(null);
const tags = ref<Tag[]>([]);
const chunkTotal = ref(0);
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
    if (d.status !== '已完成' && activeTab.value === 'chunks') {
      activeTab.value = 'overview';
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
      year: yearResult.value,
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
        <div>
          <div class="form-inline" style="gap: 10px">
            <h1 class="page-title">{{ doc.title }}</h1>
            <IngestStatus :status="doc.status" />
          </div>
          <div class="meta-row" style="margin-top: 6px">
            <span>{{ sourceTypeLabel(doc.sourceType) }}</span>
            <span>·</span>
            <span>{{ formatBytes(doc.sizeBytes) }}</span>
            <template v-if="doc.pageCount">
              <span>·</span>
              <span>{{ doc.pageCount }} 页</span>
            </template>
            <span>·</span>
            <RouterLink :to="`/documents/${doc.id}/graph`">
              {{ doc.graphStatus ? `图谱（${doc.graphStatus}）` : '查看图谱' }}
            </RouterLink>
          </div>
        </div>
        <div class="form-inline">
          <RouterLink
            v-if="doc.status === '已完成'"
            class="btn btn-primary"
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
            class="btn"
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

      <nav class="workspace-tabs" aria-label="资料详情工作区切换">
        <button
          type="button"
          class="workspace-tab"
          :class="{ active: activeTab === 'overview' }"
          data-testid="doc-tab-overview"
          @click="selectTab('overview')"
        >
          <span>书目与标签</span>
        </button>
        <button
          type="button"
          class="workspace-tab"
          :class="{ active: activeTab === 'notes' }"
          data-testid="doc-tab-notes"
          @click="selectTab('notes')"
        >
          <span>阅读要点</span>
        </button>
        <button
          v-if="doc.status === '已完成'"
          type="button"
          class="workspace-tab"
          :class="{ active: activeTab === 'chunks' }"
          data-testid="doc-tab-chunks"
          @click="selectTab('chunks')"
        >
          <span>切块管理</span>
          <span v-if="chunkTotal > 0" class="tab-count">({{ chunkTotal }})</span>
        </button>
      </nav>

      <template v-if="activeTab === 'overview'">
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
          <div v-if="ingestProgress" style="margin-top: 14px; padding-top: 14px; border-top: 1px solid var(--border)">
            <div class="meta-row" style="margin-bottom: 8px">
              <span>入库阶段进度（第 {{ ingestProgress.attempt }} 次尝试）</span>
              <template v-if="ingestProgress.heartbeatAt">
                <span>·</span>
                <span>最近心跳 {{ formatBeijingTime(ingestProgress.heartbeatAt) }}</span>
              </template>
            </div>
            <div class="form-inline" style="gap: 8px">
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
                <div class="form-row" style="flex: 1; min-width: 120px">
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
                <div class="form-row" style="flex: 2; min-width: 180px">
                  <label for="edit-venue">期刊 / 会议</label>
                  <input id="edit-venue" v-model="venue" class="input" :disabled="savingMeta" />
                </div>
              </div>

              <div class="form-inline">
                <div class="form-row" style="flex: 1; min-width: 100px">
                  <label for="edit-volume">卷 (Volume)</label>
                  <input id="edit-volume" v-model="volume" class="input" :disabled="savingMeta" />
                </div>
                <div class="form-row" style="flex: 1; min-width: 100px">
                  <label for="edit-issue">期 (Issue)</label>
                  <input id="edit-issue" v-model="issue" class="input" :disabled="savingMeta" />
                </div>
                <div class="form-row" style="flex: 1; min-width: 120px">
                  <label for="edit-pages">页码范围</label>
                  <input id="edit-pages" v-model="pages" class="input" :disabled="savingMeta" />
                </div>
              </div>

              <div class="form-row">
                <label for="edit-doi">DOI</label>
                <input id="edit-doi" v-model="doi" class="input" :disabled="savingMeta" />
              </div>

              <div class="form-inline">
                <div class="form-row" style="flex: 1; min-width: 150px">
                  <label for="edit-entry-type">文献类型</label>
                  <select id="edit-entry-type" v-model="entryType" class="select" :disabled="savingMeta">
                    <option value="journal">期刊论文 (journal)</option>
                    <option value="conference">会议论文 (conference)</option>
                    <option value="thesis">学位论文 (thesis)</option>
                    <option value="book">专著 (book)</option>
                    <option value="preprint">预印本 (preprint)</option>
                  </select>
                </div>
                <div class="form-row" style="flex: 1; min-width: 140px">
                  <label for="edit-city">出版地 / 城市</label>
                  <input id="edit-city" v-model="city" class="input" :disabled="savingMeta" />
                </div>
              </div>

              <div class="form-inline">
                <div class="form-row" style="flex: 1; min-width: 140px">
                  <label for="edit-publisher">出版社 (专著/会议)</label>
                  <input id="edit-publisher" v-model="publisher" class="input" :disabled="savingMeta" />
                </div>
                <div class="form-row" style="flex: 1; min-width: 140px">
                  <label for="edit-institution">授予单位 (学位论文)</label>
                  <input id="edit-institution" v-model="institution" class="input" :disabled="savingMeta" />
                </div>
                <div class="form-row" style="flex: 1; min-width: 140px">
                  <label for="edit-arxiv">arXiv 编号 (预印本)</label>
                  <input id="edit-arxiv" v-model="arxivId" class="input" placeholder="例如 2601.01234" :disabled="savingMeta" />
                </div>
              </div>

              <button type="submit" class="btn btn-primary" :disabled="savingMeta">
                {{ savingMeta ? '保存中…' : '保存书目' }}
              </button>
            </form>
          </section>

          <div class="panel-stack">
            <section class="card" style="margin-bottom: 0">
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
                      style="display: none"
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

            <section class="card" style="margin-bottom: 0">
              <h2 class="card-title">引用导出</h2>
              <div class="form-inline" style="gap: 8px; margin-bottom: 10px">
                <select v-model="citeStyle" class="select" style="width: auto" aria-label="引用格式">
                  <option value="bibtex">BibTeX (.bib)</option>
                  <option value="gbt7714">GB/T 7714 (.txt)</option>
                </select>
                <select
                  v-if="citeStyle === 'gbt7714'"
                  v-model="citeGbtVersion"
                  class="select"
                  style="width: auto"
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
      </template>

      <DocumentNotesPanel
        v-else-if="activeTab === 'notes'"
        :doc-id="doc.id"
        :doc-status="doc.status"
      />

      <DocumentChunksPanel
        v-else-if="activeTab === 'chunks' && doc.status === '已完成'"
        :doc-id="doc.id"
        @update:total="chunkTotal = $event"
      />
    </template>
  </div>
</template>
