<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { RouterLink } from 'vue-router';
import {
  listChunkRevisions,
  listDocumentChunks,
  patchDocumentChunk,
} from '../../api/endpoints';
import { ApiError } from '../../api/http';
import type { ChunkItem, ChunkRevision } from '../../api/types';
import { formatBeijingTime } from '../../lib/time';

const props = defineProps<{
  docId: string;
}>();

const emit = defineEmits<{
  'update:total': [total: number];
}>();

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

const chunkTotalPages = computed(() => Math.max(1, Math.ceil(chunkTotal.value / chunkPageSize)));

async function loadChunks(targetPage: number): Promise<void> {
  chunksLoading.value = true;
  chunkError.value = '';
  try {
    const res = await listDocumentChunks(props.docId, targetPage, chunkPageSize);
    chunkItems.value = res.items;
    chunkPage.value = res.page;
    chunkTotal.value = res.total;
    emit('update:total', res.total);
  } catch (err) {
    chunkError.value = err instanceof ApiError ? err.message : '加载切块列表失败';
  } finally {
    chunksLoading.value = false;
  }
}

watch(
  () => props.docId,
  () => {
    editingChunkId.value = null;
    expandedRevisionId.value = null;
    void loadChunks(1);
  },
  { immediate: true },
);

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

async function fetchRevisions(chunkId: string): Promise<void> {
  revisionLoadingId.value = chunkId;
  delete revisionErrors[chunkId];
  try {
    revisionCache[chunkId] = await listChunkRevisions(props.docId, chunkId);
  } catch (err) {
    revisionErrors[chunkId] = err instanceof ApiError ? err.message : '加载修订历史失败';
  } finally {
    if (revisionLoadingId.value === chunkId) {
      revisionLoadingId.value = null;
    }
  }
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
    const updated = await patchDocumentChunk(props.docId, item.id, trimmed);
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
</script>

<template>
  <section id="chunks" class="card">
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
    <div v-else-if="chunkItems.length === 0" class="empty-state">当前资料暂无可管理切块</div>

    <div v-else class="chunk-list">
      <article v-for="c in chunkItems" :key="c.id" class="chunk-card">
        <div class="chunk-card-head">
          <div class="meta-row">
            <strong style="color: var(--text)">段落 #{{ c.paragraphIndex }}</strong>
            <span>·</span>
            <span>第 {{ c.pageStart }} 页</span>
            <span>·</span>
            <span>v{{ c.versionNo }}</span>
            <span>·</span>
            <span>{{ c.kind }}</span>
          </div>
          <div class="form-inline" style="gap: 6px">
            <RouterLink
              class="btn btn-sm"
              :to="`/documents/${props.docId}/reading?page=${c.pageStart}`"
            >
              对照阅读第 {{ c.pageStart }} 页
            </RouterLink>
            <button
              type="button"
              class="btn btn-ghost btn-sm"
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
              class="btn btn-ghost btn-sm"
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
            <div class="meta-row" style="margin-bottom: 4px">
              <span>v{{ rev.versionNo }}</span>
              <span>·</span>
              <span>{{ formatBeijingTime(rev.createdAt) }}</span>
            </div>
            <div style="white-space: pre-wrap">{{ rev.text }}</div>
          </div>
        </div>
      </article>
    </div>
  </section>
</template>
