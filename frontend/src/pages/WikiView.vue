<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { RouterLink, useRoute } from 'vue-router';
import {
  getKB,
  getWikiGeneration,
  getWikiPage,
  listWikiPages,
  listWikiVersions,
  restoreWikiVersion,
  startWikiGeneration,
  updateWikiPage,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type { KB, WikiGeneration, WikiPageDetail, WikiPageSummary, WikiPageVersion } from '../api/types';
import { formatBeijingTime } from '../lib/time';
import { isWikiConflictError, parseWikiBodySegments, wikiVersionOriginLabel } from '../lib/wiki';

const route = useRoute();
const kbId = computed(() => String(route.params.kbId ?? ''));

const kb = ref<KB | null>(null);
const pages = ref<WikiPageSummary[]>([]);
const activePageId = ref('');
const activePage = ref<WikiPageDetail | null>(null);

const loading = ref(true);
const loadError = ref('');
const generating = ref(false);
const generation = ref<WikiGeneration | null>(null);
const genError = ref('');

const editing = ref(false);
const editTitle = ref('');
const editBody = ref('');
const selectedChunkIds = ref<string[]>([]);
const savingEdit = ref(false);
const editError = ref('');
const editConflict = ref(false);
const editMsg = ref('');

const showHistory = ref(false);
const versions = ref<WikiPageVersion[]>([]);
const versionsLoading = ref(false);
const restoringId = ref('');

let pollTimer: ReturnType<typeof setInterval> | null = null;

function stopPolling(): void {
  if (pollTimer !== null) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
}

const bodySegments = computed(() => parseWikiBodySegments(activePage.value?.body ?? ''));

async function selectPage(pageId: string): Promise<void> {
  activePageId.value = pageId;
  editing.value = false;
  editError.value = '';
  editConflict.value = false;
  editMsg.value = '';
  try {
    const detail = await getWikiPage(pageId);
    activePage.value = detail;
    if (showHistory.value) {
      versionsLoading.value = true;
      versions.value = await listWikiVersions(pageId);
      versionsLoading.value = false;
    }
  } catch (err) {
    editError.value = err instanceof ApiError ? err.message : '加载 Wiki 页面失败';
  }
}

function jumpToPageByTarget(target: string): void {
  const norm = target.trim().toLowerCase();
  const match = pages.value.find(
    (p) => p.title.toLowerCase() === norm || p.slug.toLowerCase() === norm,
  );
  if (match) {
    void selectPage(match.id);
  }
}

async function refreshPages(preferredPageId?: string): Promise<void> {
  const list = await listWikiPages(kbId.value);
  pages.value = list;
  const targetId =
    preferredPageId && list.some((p) => p.id === preferredPageId)
      ? preferredPageId
      : activePageId.value && list.some((p) => p.id === activePageId.value)
        ? activePageId.value
        : (list[0]?.id ?? '');
  if (targetId) {
    await selectPage(targetId);
  } else {
    activePageId.value = '';
    activePage.value = null;
  }
}

onMounted(async () => {
  loading.value = true;
  loadError.value = '';
  try {
    const [kbInfo, list] = await Promise.all([getKB(kbId.value), listWikiPages(kbId.value)]);
    kb.value = kbInfo;
    pages.value = list;
    if (list[0]) {
      await selectPage(list[0].id);
    }
  } catch (err) {
    loadError.value = err instanceof ApiError ? err.message : '加载知识库 Wiki 失败';
  } finally {
    loading.value = false;
  }
});

onUnmounted(() => {
  stopPolling();
});

async function onStartGeneration(): Promise<void> {
  genError.value = '';
  editMsg.value = '';
  generating.value = true;
  stopPolling();
  try {
    const started = await startWikiGeneration(kbId.value);
    generation.value = started;
    if (started.status !== 'running') {
      generating.value = false;
      await refreshPages();
      return;
    }
    pollTimer = setInterval(() => {
      void pollGeneration(started.id);
    }, 800);
  } catch (err) {
    genError.value = err instanceof ApiError ? err.message : '触发 Wiki 生成失败';
    generating.value = false;
  }
}

async function pollGeneration(genId: string): Promise<void> {
  try {
    const g = await getWikiGeneration(kbId.value, genId);
    generation.value = g;
    if (g.status === 'succeeded') {
      stopPolling();
      generating.value = false;
      await refreshPages();
      editMsg.value = `Wiki 生成完成，共 ${g.completedPages} 个主题页。`;
    } else if (g.status === 'failed') {
      stopPolling();
      generating.value = false;
      genError.value = g.errorMessage || 'Wiki 生成失败，请稍后重试';
    }
  } catch (err) {
    stopPolling();
    generating.value = false;
    genError.value = err instanceof ApiError ? err.message : '轮询 Wiki 生成状态失败';
  }
}

function startEdit(): void {
  if (!activePage.value) {
    return;
  }
  editTitle.value = activePage.value.title;
  editBody.value = activePage.value.body;
  selectedChunkIds.value = activePage.value.sources.map((s) => s.chunkId);
  editError.value = '';
  editConflict.value = false;
  editMsg.value = '';
  editing.value = true;
}

function toggleSourceChunk(chunkId: string): void {
  if (selectedChunkIds.value.includes(chunkId)) {
    selectedChunkIds.value = selectedChunkIds.value.filter((id) => id !== chunkId);
  } else {
    selectedChunkIds.value = [...selectedChunkIds.value, chunkId];
  }
}

async function onSaveEdit(): Promise<void> {
  if (!activePage.value) {
    return;
  }
  editError.value = '';
  editConflict.value = false;
  editMsg.value = '';
  if (!editTitle.value.trim() || !editBody.value.trim()) {
    editError.value = '标题与正文均不能为空';
    return;
  }
  if (selectedChunkIds.value.length === 0) {
    editError.value = '至少需要保留一条原文出处引用';
    return;
  }
  savingEdit.value = true;
  try {
    const updated = await updateWikiPage(activePage.value.id, {
      title: editTitle.value.trim(),
      body: editBody.value.trim(),
      baseVersionId: activePage.value.currentVersionId,
      chunkIds: selectedChunkIds.value,
    });
    activePage.value = updated;
    editing.value = false;
    editMsg.value = `已保存为新版本 v${updated.versionNo}`;
    pages.value = await listWikiPages(kbId.value);
    if (showHistory.value) {
      versions.value = await listWikiVersions(updated.id);
    }
  } catch (err) {
    if (err instanceof ApiError && isWikiConflictError(err.code)) {
      editConflict.value = true;
      editError.value = err.message;
    } else {
      editError.value = err instanceof ApiError ? err.message : '保存 Wiki 页面失败';
    }
  } finally {
    savingEdit.value = false;
  }
}

async function onRefreshLatestAfterConflict(): Promise<void> {
  if (!activePage.value) {
    return;
  }
  await selectPage(activePage.value.id);
}

async function toggleHistory(): Promise<void> {
  if (!activePage.value) {
    return;
  }
  if (showHistory.value) {
    showHistory.value = false;
    return;
  }
  showHistory.value = true;
  versionsLoading.value = true;
  try {
    versions.value = await listWikiVersions(activePage.value.id);
  } catch (err) {
    editError.value = err instanceof ApiError ? err.message : '加载版本历史失败';
  } finally {
    versionsLoading.value = false;
  }
}

async function onRestoreVersion(versionId: string): Promise<void> {
  if (!activePage.value) {
    return;
  }
  restoringId.value = versionId;
  editError.value = '';
  editMsg.value = '';
  try {
    const restored = await restoreWikiVersion(activePage.value.id, versionId);
    activePage.value = restored;
    editing.value = false;
    editMsg.value = `已恢复为新版本 v${restored.versionNo}（历史版本完整保留）`;
    pages.value = await listWikiPages(kbId.value);
    versions.value = await listWikiVersions(restored.id);
  } catch (err) {
    editError.value = err instanceof ApiError ? err.message : '恢复历史版本失败';
  } finally {
    restoringId.value = '';
  }
}
</script>

<template>
  <div>
    <div class="breadcrumb">
      <RouterLink to="/kbs">知识库</RouterLink>
      <span>/</span>
      <RouterLink :to="`/kbs/${kbId}`">{{ kb?.name || '返回知识库' }}</RouterLink>
      <span>/</span>
      <span>知识库 Wiki</span>
    </div>

    <div class="page-head">
      <div>
        <h1 class="page-title">知识库 Wiki</h1>
        <p class="muted">基于已就绪资料综合主题条目，支持互链跳转、冲突保护编辑与不可变版本恢复。</p>
      </div>
      <div class="form-inline">
        <button id="wiki-generate-btn" type="button" class="btn btn-primary" :disabled="generating" @click="onStartGeneration">
          {{ generating ? '生成中…' : '生成 Wiki' }}
        </button>
      </div>
    </div>

    <div v-if="genError" class="alert alert-error">{{ genError }}</div>
    <div v-if="generation && generation.status === 'running'" class="alert alert-info">
      正在生成知识库 Wiki（已完成 {{ generation.completedPages }} / {{ generation.totalPages }} 页）…
    </div>
    <div v-if="loading" class="card muted">正在加载 Wiki 页面…</div>
    <div v-else-if="loadError" class="alert alert-error">{{ loadError }}</div>

    <div v-else-if="pages.length === 0" class="card">
      <p class="muted">当前知识库尚未生成 Wiki 页面。请确认库内存在状态为「已完成」的资料后点击右上角「生成 Wiki」。</p>
    </div>

    <div v-else class="grid-2" style="grid-template-columns: minmax(220px, 280px) 1fr; align-items: start">
      <aside class="card">
        <h2 class="card-title">主题目录（{{ pages.length }}）</h2>
        <div style="display: flex; flex-direction: column; gap: 6px">
          <button
            v-for="p in pages"
            :key="p.id"
            type="button"
            class="btn btn-sm"
            :class="{ 'btn-primary': p.id === activePageId }"
            style="justify-content: space-between; text-align: left"
            @click="selectPage(p.id)"
          >
            <span style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap">{{ p.title }}</span>
            <span class="badge">v{{ p.versionNo }}</span>
          </button>
        </div>
      </aside>

      <section v-if="activePage" class="card">
        <div class="page-head" style="margin-bottom: 12px">
          <div>
            <h2 class="card-title" style="margin-bottom: 4px">{{ activePage.title }}</h2>
            <span class="muted">当前版本 v{{ activePage.versionNo }} · 更新于 {{ formatBeijingTime(activePage.updatedAt) }}</span>
          </div>
          <div class="form-inline">
            <button v-if="!editing" type="button" class="btn btn-sm" @click="startEdit">编辑此页</button>
            <button type="button" class="btn btn-sm" @click="toggleHistory">
              {{ showHistory ? '收起历史' : '版本历史' }}
            </button>
          </div>
        </div>

        <div v-if="editMsg" class="alert alert-success">{{ editMsg }}</div>
        <div v-if="editError" class="alert alert-error form-inline" style="justify-content: space-between">
          <span>{{ editError }}</span>
          <button v-if="editConflict" type="button" class="btn btn-sm" @click="onRefreshLatestAfterConflict">
            刷新最新版本
          </button>
        </div>

        <form v-if="editing" @submit.prevent="onSaveEdit">
          <div class="form-row">
            <label for="wiki-edit-title">页面标题</label>
            <input id="wiki-edit-title" v-model="editTitle" class="input" maxlength="200" :disabled="savingEdit" />
          </div>
          <div class="form-row">
            <label for="wiki-edit-body">正文内容（支持 [[page:主题名]] 互链与 [c1] 出处标记）</label>
            <textarea
              id="wiki-edit-body"
              v-model="editBody"
              class="input"
              rows="10"
              :disabled="savingEdit"
            />
          </div>
          <div class="form-row">
            <span class="muted">保留出处切块（至少选择 1 条）：</span>
            <div style="display: flex; flex-wrap: wrap; gap: 8px; margin-top: 6px">
              <label
                v-for="src in activePage.sources"
                :key="src.chunkId"
                class="badge"
                style="cursor: pointer; display: inline-flex; align-items: center; gap: 4px"
              >
                <input
                  type="checkbox"
                  :checked="selectedChunkIds.includes(src.chunkId)"
                  @change="toggleSourceChunk(src.chunkId)"
                />
                <span>{{ src.titleSnapshot }} · 第 {{ src.pageStart }} 页</span>
              </label>
            </div>
          </div>
          <div class="form-inline">
            <button type="submit" class="btn btn-primary" :disabled="savingEdit">
              {{ savingEdit ? '保存中…' : '保存新版本' }}
            </button>
            <button type="button" class="btn" :disabled="savingEdit" @click="editing = false">取消</button>
          </div>
        </form>

        <template v-else>
          <div style="white-space: pre-wrap; line-height: 1.7; margin-bottom: 16px">
            <template v-for="(seg, idx) in bodySegments" :key="idx">
              <template v-if="seg.kind === 'text'">{{ seg.text }}</template>
              <button
                v-else
                type="button"
                class="badge"
                style="cursor: pointer; vertical-align: baseline; margin: 0 2px"
                @click="jumpToPageByTarget(seg.target)"
              >
                [[page:{{ seg.target }}]]
              </button>
            </template>
          </div>

          <div
            v-if="activePage.outgoingLinks.length > 0 || activePage.backlinks.length > 0"
            style="padding-top: 12px; border-top: 1px solid var(--border); margin-bottom: 12px"
          >
            <div v-if="activePage.outgoingLinks.length > 0" class="form-inline" style="flex-wrap: wrap; gap: 6px; margin-bottom: 6px">
              <span class="muted">链向主题：</span>
              <button
                v-for="l in activePage.outgoingLinks"
                :key="l.id"
                type="button"
                class="btn btn-sm"
                @click="selectPage(l.id)"
              >
                {{ l.title }}
              </button>
            </div>
            <div v-if="activePage.backlinks.length > 0" class="form-inline" style="flex-wrap: wrap; gap: 6px">
              <span class="muted">被提及于：</span>
              <button
                v-for="l in activePage.backlinks"
                :key="l.id"
                type="button"
                class="btn btn-sm"
                @click="selectPage(l.id)"
              >
                {{ l.title }}
              </button>
            </div>
          </div>

          <div style="padding-top: 12px; border-top: 1px solid var(--border)">
            <div class="muted" style="margin-bottom: 6px">原文出处（{{ activePage.sources.length }}）</div>
            <div class="form-inline" style="flex-wrap: wrap; gap: 8px">
              <RouterLink
                v-for="(src, idx) in activePage.sources"
                :key="src.chunkId"
                class="badge"
                :to="{ path: `/documents/${src.documentId}/reading`, query: { page: String(Math.max(1, src.pageStart)) } }"
              >
                [c{{ idx + 1 }}] {{ src.titleSnapshot || '原资料' }} · 第 {{ src.pageStart }} 页
              </RouterLink>
            </div>
          </div>
        </template>

        <div v-if="showHistory" style="margin-top: 16px; padding-top: 12px; border-top: 1px solid var(--border)">
          <h3 class="card-title">版本历史</h3>
          <div v-if="versionsLoading" class="muted">正在加载版本历史…</div>
          <div v-else style="display: flex; flex-direction: column; gap: 8px">
            <div
              v-for="v in versions"
              :key="v.id"
              class="form-inline"
              style="justify-content: space-between; padding: 8px; border: 1px solid var(--border); border-radius: 6px"
            >
              <div>
                <strong>v{{ v.versionNo }}</strong>
                <span class="badge" style="margin-left: 6px">{{ wikiVersionOriginLabel(v.origin) }}</span>
                <span class="muted" style="margin-left: 8px">{{ formatBeijingTime(v.createdAt) }}</span>
              </div>
              <button
                v-if="v.id !== activePage.currentVersionId"
                type="button"
                class="btn btn-sm"
                :disabled="restoringId !== ''"
                @click="onRestoreVersion(v.id)"
              >
                {{ restoringId === v.id ? '恢复中…' : '恢复此版本' }}
              </button>
              <span v-else class="badge badge-success">当前版本</span>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
