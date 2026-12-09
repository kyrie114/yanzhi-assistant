<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { RouterLink, useRoute, useRouter } from 'vue-router';
import {
  exportCitations,
  getKB,
  listDocuments,
  listKBFAQs,
  listSyncSources,
  listTags,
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
import KBFaqPanel from '../components/kb/KBFaqPanel.vue';
import KBImportPanel from '../components/kb/KBImportPanel.vue';
import KBSyncPanel from '../components/kb/KBSyncPanel.vue';
import TagManager from '../components/TagManager.vue';
import { downloadTextFile, formatMissingCitation } from '../lib/citation';
import { sourceTypeLabel } from '../lib/imports';
import { needsPolling } from '../lib/status';
import { formatBeijingTime } from '../lib/time';

const route = useRoute();
const router = useRouter();
const kbId = computed(() => String(route.params.kbId ?? ''));

type WorkspaceTab = 'docs' | 'faq' | 'sync';
function parseWorkspaceTab(raw: unknown): WorkspaceTab {
  if (raw === 'faq' || raw === 'sync') {
    return raw;
  }
  return 'docs';
}
const activeTab = ref<WorkspaceTab>(parseWorkspaceTab(route.query.tab));

function selectTab(next: WorkspaceTab): void {
  activeTab.value = next;
  const query = { ...route.query };
  if (next === 'docs') {
    delete query.tab;
  } else {
    query.tab = next;
  }
  void router.replace({ query });
}

watch(
  () => route.query.tab,
  (next) => {
    activeTab.value = parseWorkspaceTab(next);
  },
);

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
const syncSources = ref<SyncSource[]>([]);
const syncLoading = ref(false);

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

async function fetchFAQs(): Promise<void> {
  faqLoading.value = true;
  try {
    faqs.value = await listKBFAQs(kbId.value);
  } catch {
    // Error handled inside FAQ panel if retried
  } finally {
    faqLoading.value = false;
  }
}

async function fetchSyncSources(): Promise<void> {
  syncLoading.value = true;
  try {
    syncSources.value = await listSyncSources(kbId.value);
  } catch {
    // Error handled inside Sync panel if retried
  } finally {
    syncLoading.value = false;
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

async function onDocsChanged(): Promise<void> {
  page.value = 1;
  await fetchDocuments(false);
  kb.value = await getKB(kbId.value);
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
        <div v-if="kb" class="meta-row" style="margin-top: 6px">
          <span>共 {{ kb.documentCount }} 篇资料</span>
          <span>·</span>
          <span>已完成 {{ kb.readyCount }} 篇</span>
          <span>·</span>
          <span>{{ kb.graphEnabled ? '图谱已启用' : '图谱已关闭' }}</span>
        </div>
      </div>
      <div class="form-inline">
        <RouterLink class="btn btn-primary" :to="{ path: '/qa', query: { kbId } }">在此库提问</RouterLink>
        <RouterLink class="btn" :to="{ path: `/kbs/${kbId}/graph`, query: tagQuery(selectedTagIds) }">
          查看图谱
        </RouterLink>
        <RouterLink class="btn" :to="`/kbs/${kbId}/wiki`">知识库 Wiki</RouterLink>
        <RouterLink class="btn" :to="`/kbs/${kbId}/settings`">知识库设置</RouterLink>
      </div>
    </div>

    <div v-if="loadError" class="alert alert-error">{{ loadError }}</div>

    <nav class="workspace-tabs" aria-label="知识库工作区切换">
      <button
        type="button"
        class="workspace-tab"
        :class="{ active: activeTab === 'docs' }"
        data-testid="kb-tab-docs"
        @click="selectTab('docs')"
      >
        <span>资料与导入</span>
        <span class="tab-count">({{ total }})</span>
      </button>
      <button
        type="button"
        class="workspace-tab"
        :class="{ active: activeTab === 'faq' }"
        data-testid="kb-tab-faq"
        @click="selectTab('faq')"
      >
        <span>FAQ 问答</span>
        <span class="tab-count">({{ faqs.length }})</span>
      </button>
      <button
        type="button"
        class="workspace-tab"
        :class="{ active: activeTab === 'sync' }"
        data-testid="kb-tab-sync"
        @click="selectTab('sync')"
      >
        <span>来源同步</span>
        <span class="tab-count">({{ syncSources.length }})</span>
      </button>
    </nav>

    <template v-if="activeTab === 'docs'">
      <div class="grid-2" style="margin-bottom: 18px">
        <KBImportPanel :kb-id="kbId" @imported="onDocsChanged" />
        <TagManager :tags="tags" @changed="onTagsChanged" />
      </div>

      <section class="card">
        <div class="page-head" style="margin-bottom: 12px">
          <h2 class="card-title" style="margin: 0">资料列表</h2>
          <span v-if="needsPolling(docs)" class="badge badge-info">正在处理资料，每 2 秒自动刷新</span>
        </div>

        <form class="form-inline" style="margin-bottom: 12px" @submit.prevent="onSearch">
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
            class="btn btn-ghost"
            @click="onResetFilter"
          >
            重置筛选
          </button>
        </form>

        <div class="form-inline" style="justify-content: space-between; gap: 10px; margin-bottom: 12px">
          <div v-if="tags.length > 0" class="tag-chip-list">
            <span class="muted" style="align-self: center">按标签筛选</span>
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
            <select v-model="exportStyle" class="select" style="width: auto" aria-label="批量导出格式">
              <option value="bibtex">BibTeX (.bib)</option>
              <option value="gbt7714">GB/T 7714 (.txt)</option>
            </select>
            <select
              v-if="exportStyle === 'gbt7714'"
              v-model="exportGbtVersion"
              class="select"
              style="width: auto"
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
          <div v-if="exportResult.content" class="chunk-card" style="padding: 14px">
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
        <div v-else-if="docs.length === 0" class="empty-state">暂无符合条件的资料</div>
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
                <th style="text-align: right">操作</th>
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
                  <RouterLink :to="`/documents/${doc.id}`" style="font-weight: 600">
                    {{ doc.title }}
                  </RouterLink>
                  <div
                    v-if="(doc.sourceType && doc.sourceType !== 'pdf') || doc.relativePath || doc.authors.length > 0 || doc.year"
                    class="meta-row"
                    style="margin-top: 3px"
                  >
                    <span v-if="doc.sourceType && doc.sourceType !== 'pdf'">{{ sourceTypeLabel(doc.sourceType) }}</span>
                    <span v-if="doc.relativePath">{{ doc.relativePath }}</span>
                    <span v-if="doc.authors.length > 0">
                      {{ doc.authors.join('、') }}<template v-if="doc.year">（{{ doc.year }}）</template>
                    </span>
                    <span v-else-if="doc.year">{{ doc.year }}</span>
                  </div>
                </td>
                <td>
                  <IngestStatus :status="doc.status" />
                  <div v-if="doc.failureReason" class="muted" style="color: var(--danger); margin-top: 4px">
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
                <td style="text-align: right">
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
    </template>

    <KBFaqPanel
      v-else-if="activeTab === 'faq'"
      :kb-id="kbId"
      :items="faqs"
      :loading="faqLoading"
      @update:items="faqs = $event"
    />

    <KBSyncPanel
      v-else
      :kb-id="kbId"
      :items="syncSources"
      :loading="syncLoading"
      @update:items="syncSources = $event"
      @synced="onDocsChanged"
    />
  </div>
</template>
