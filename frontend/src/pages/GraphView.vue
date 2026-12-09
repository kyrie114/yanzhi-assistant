<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { RouterLink, useRoute } from 'vue-router';
import {
  getChunkDetail,
  getDocument,
  getDocumentGraph,
  getGraph,
  getGraphEdge,
  getGraphExtraction,
  getGraphNode,
  getKB,
  getUnresolvedReferences,
  retryGraphExtraction,
} from '../api/endpoints';
import { ApiError } from '../api/http';
import type {
  ChunkDetail,
  Doc,
  GraphEdge,
  GraphEdgeDetail,
  GraphExtraction,
  GraphNode,
  GraphNodeDetail,
  GraphScope,
  GraphView,
  KB,
} from '../api/types';
import GraphCanvas from '../components/graph/GraphCanvas.vue';
import {
  ENTITY_ORDER,
  filterGraph,
  getEntityMeta,
  getRelationLabel,
} from '../lib/graphLayout';

const route = useRoute();

const loading = ref(true);
const memoryMode = ref(false);
const loadError = ref('');
const kb = ref<KB | null>(null);
const doc = ref<Doc | null>(null);
const view = ref<GraphView | null>(null);
const extraction = ref<GraphExtraction | null>(null);
const unresolved = ref<string[]>([]);

const viewMode = ref<'canvas' | 'list'>('canvas');
const searchQuery = ref('');
const hiddenTypes = ref<string[]>([]);

const selectedId = ref('');
const detailLoading = ref(false);
const detailError = ref('');
const nodeDetail = ref<GraphNodeDetail | null>(null);
const edgeDetail = ref<GraphEdgeDetail | null>(null);
const chunkDetail = ref<ChunkDetail | null>(null);
const chunkError = ref('');
const retrying = ref(false);
const retryError = ref('');

let loadSeq = 0;
let pollTimer: ReturnType<typeof setInterval> | null = null;

const isDocument = computed(() => route.name === 'document-graph');
const kbId = computed(() => (route.name === 'kb-graph' ? param(route.params.kbId) : ''));
const documentId = computed(() => (isDocument.value ? param(route.params.id) : ''));
const tagIds = computed(() => readTagIds(route.query.tag_id));

const pageTitle = computed(() => {
  if (isDocument.value) {
    return doc.value?.title || '资料图谱';
  }
  if (kbId.value) {
    return kb.value?.name || '知识库图谱';
  }
  return '全部图谱';
});

const canRetry = computed(() => {
  const current = extraction.value;
  return current !== null && current.graphStatus === '失败' && current.manualRetryCount < 3;
});

const typeCounts = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {};
  for (const n of view.value?.nodes ?? []) {
    counts[n.type] = (counts[n.type] ?? 0) + 1;
  }
  return counts;
});

const presentTypes = computed(() => {
  const remaining = new Set(Object.keys(typeCounts.value).filter((t) => (typeCounts.value[t] ?? 0) > 0));
  const ordered: string[] = [];
  for (const t of ENTITY_ORDER) {
    if (remaining.has(t)) {
      ordered.push(t);
      remaining.delete(t);
    }
  }
  for (const rest of remaining) {
    ordered.push(rest);
  }
  return ordered;
});

const hasActiveFilters = computed(() => searchQuery.value.trim() !== '' || hiddenTypes.value.length > 0);

function clearFilters(): void {
  searchQuery.value = '';
  hiddenTypes.value = [];
}

const filteredGraph = computed(() => {
  const rawNodes = view.value?.nodes ?? [];
  const rawEdges = view.value?.edges ?? [];
  return filterGraph(rawNodes, rawEdges, {
    query: searchQuery.value,
    hiddenTypes: hiddenTypes.value,
  });
});

const connectedRelations = computed(() => {
  const activeNodeId = nodeDetail.value?.id;
  if (!activeNodeId) {
    return [];
  }
  const allEdges = view.value?.edges ?? [];
  const out: Array<{ edge: GraphEdge; otherNode: GraphNode | null; direction: 'out' | 'in' }> = [];
  for (const edge of allEdges) {
    if (edge.source === activeNodeId) {
      out.push({ edge, otherNode: findNodeById(edge.target), direction: 'out' });
    } else if (edge.target === activeNodeId) {
      out.push({ edge, otherNode: findNodeById(edge.source), direction: 'in' });
    }
  }
  return out;
});

function param(value: unknown): string {
  if (typeof value === 'string') {
    return value;
  }
  if (Array.isArray(value) && typeof value[0] === 'string') {
    return value[0];
  }
  return '';
}

function readTagIds(value: unknown): string[] {
  if (typeof value === 'string') {
    return value ? [value] : [];
  }
  if (!Array.isArray(value)) {
    return [];
  }
  const ids: string[] = [];
  for (const item of value) {
    if (typeof item === 'string' && item) {
      ids.push(item);
    }
  }
  return ids;
}

function entityLabel(code: string): string {
  return getEntityMeta(code).label;
}

function relationLabel(code: string): string {
  return getRelationLabel(code, false);
}

function isActive(status: string | null | undefined): boolean {
  return status === '待抽取' || status === '抽取中';
}

function isUnmountedRouteError(err: unknown): boolean {
  return err instanceof ApiError && err.status === 404 && err.code === 'HTTP_404';
}

function findNodeById(id: string): GraphNode | null {
  const nodes = view.value?.nodes ?? [];
  for (const node of nodes) {
    if (node.id === id) {
      return node;
    }
  }
  return null;
}

function nodeName(id: string): string {
  return findNodeById(id)?.name ?? id;
}

function toggleTypeFilter(type: string): void {
  if (hiddenTypes.value.includes(type)) {
    hiddenTypes.value = hiddenTypes.value.filter((item) => item !== type);
  } else {
    hiddenTypes.value = [...hiddenTypes.value, type];
  }
}

function resetDetail(): void {
  nodeDetail.value = null;
  edgeDetail.value = null;
  chunkDetail.value = null;
  detailError.value = '';
  chunkError.value = '';
  detailLoading.value = false;
}

function clearPayload(): void {
  kb.value = null;
  doc.value = null;
  view.value = null;
  extraction.value = null;
  unresolved.value = [];
  selectedId.value = '';
  retryError.value = '';
  searchQuery.value = '';
  hiddenTypes.value = [];
  resetDetail();
}

function stopPoll(): void {
  if (pollTimer !== null) {
    clearInterval(pollTimer);
    pollTimer = null;
  }
}

function syncPoll(): void {
  stopPoll();
  if (!isDocument.value || !isActive(extraction.value?.graphStatus)) {
    return;
  }
  pollTimer = setInterval(() => {
    void pollExtraction();
  }, 2000);
}

async function reloadHop(seq: number): Promise<void> {
  selectedId.value = '';
  try {
    const nextView = await getDocumentGraph(documentId.value);
    if (seq !== loadSeq) {
      return;
    }
    view.value = nextView;
    resetDetail();
  } catch (err) {
    if (seq !== loadSeq) {
      return;
    }
    view.value = null;
    resetDetail();
    loadError.value = err instanceof ApiError ? err.message : '加载图谱失败';
  }
}

async function pollExtraction(): Promise<void> {
  const id = documentId.value;
  const seq = loadSeq;
  const before = extraction.value?.graphStatus ?? null;
  try {
    const next = await getGraphExtraction(id);
    if (seq !== loadSeq) {
      return;
    }
    extraction.value = next;
    if (isActive(before) && !isActive(next.graphStatus)) {
      stopPoll();
      await reloadHop(seq);
    }
  } catch (err) {
    if (seq !== loadSeq) {
      return;
    }
    stopPoll();
    clearPayload();
    loadError.value = err instanceof ApiError ? err.message : '加载抽取状态失败';
  }
}

async function load(): Promise<void> {
  const seq = ++loadSeq;
  stopPoll();
  loading.value = true;
  memoryMode.value = false;
  loadError.value = '';
  clearPayload();
  try {
    if (isDocument.value) {
      const id = documentId.value;
      const nextDoc = await getDocument(id);
      if (seq !== loadSeq) {
        return;
      }
      doc.value = nextDoc;
      try {
        const [nextView, nextExtraction, nextUnresolved] = await Promise.all([
          getDocumentGraph(id),
          getGraphExtraction(id),
          getUnresolvedReferences(id),
        ]);
        if (seq !== loadSeq) {
          return;
        }
        view.value = nextView;
        extraction.value = nextExtraction;
        unresolved.value = nextUnresolved;
        syncPoll();
      } catch (err) {
        if (seq !== loadSeq) {
          return;
        }
        if (isUnmountedRouteError(err)) {
          memoryMode.value = true;
          return;
        }
        throw err;
      }
      return;
    }
    const scope: GraphScope = {};
    if (kbId.value) {
      scope.kbId = kbId.value;
    }
    if (tagIds.value.length > 0) {
      scope.tagIds = tagIds.value;
    }
    if (kbId.value) {
      const nextKB = await getKB(kbId.value);
      if (seq !== loadSeq) {
        return;
      }
      kb.value = nextKB;
    }
    try {
      const nextView = await getGraph(scope);
      if (seq !== loadSeq) {
        return;
      }
      view.value = nextView;
    } catch (err) {
      if (seq !== loadSeq) {
        return;
      }
      if (isUnmountedRouteError(err)) {
        memoryMode.value = true;
        return;
      }
      throw err;
    }
  } catch (err) {
    if (seq !== loadSeq) {
      return;
    }
    clearPayload();
    loadError.value = err instanceof ApiError ? err.message : '加载图谱失败';
  } finally {
    if (seq === loadSeq) {
      loading.value = false;
    }
  }
}

async function selectNode(node: GraphNode): Promise<void> {
  const id = node.id;
  selectedId.value = id;
  resetDetail();
  detailLoading.value = true;
  try {
    const detail = await getGraphNode(id);
    if (selectedId.value !== id) {
      return;
    }
    nodeDetail.value = detail;
  } catch (err) {
    if (selectedId.value !== id) {
      return;
    }
    nodeDetail.value = null;
    detailError.value = err instanceof ApiError ? err.message : '加载节点失败';
  } finally {
    if (selectedId.value === id) {
      detailLoading.value = false;
    }
  }
}

async function selectEdge(edge: GraphEdge): Promise<void> {
  const id = edge.id;
  selectedId.value = id;
  resetDetail();
  detailLoading.value = true;
  try {
    const detail = await getGraphEdge(id);
    if (selectedId.value !== id) {
      return;
    }
    edgeDetail.value = detail;
  } catch (err) {
    if (selectedId.value !== id) {
      return;
    }
    edgeDetail.value = null;
    detailError.value = err instanceof ApiError ? err.message : '加载关系失败';
  } finally {
    if (selectedId.value === id) {
      detailLoading.value = false;
    }
  }
}

async function openChunk(docId: string, chunkId: string): Promise<void> {
  chunkError.value = '';
  chunkDetail.value = null;
  try {
    chunkDetail.value = await getChunkDetail(docId, chunkId);
  } catch (err) {
    chunkDetail.value = null;
    chunkError.value = err instanceof ApiError ? err.message : '加载切块失败';
  }
}

async function onRetry(): Promise<void> {
  const id = documentId.value;
  const seq = loadSeq;
  retrying.value = true;
  retryError.value = '';
  try {
    await retryGraphExtraction(id);
    if (seq !== loadSeq) {
      return;
    }
    extraction.value = await getGraphExtraction(id);
    await reloadHop(seq);
    syncPoll();
  } catch (err) {
    if (seq !== loadSeq) {
      return;
    }
    if (err instanceof ApiError && err.status === 404) {
      clearPayload();
      loadError.value = err.message;
      return;
    }
    retryError.value = err instanceof ApiError ? err.message : '重试失败';
    try {
      const next = await getGraphExtraction(id);
      if (seq !== loadSeq) {
        return;
      }
      extraction.value = next;
      syncPoll();
    } catch (refreshErr) {
      if (seq !== loadSeq) {
        return;
      }
      if (refreshErr instanceof ApiError && refreshErr.status === 404) {
        clearPayload();
        loadError.value = refreshErr.message;
        return;
      }
      if (refreshErr instanceof ApiError) {
        retryError.value = refreshErr.message;
      }
    }
  } finally {
    retrying.value = false;
  }
}

watch(
  () => route.fullPath,
  () => {
    void load();
  },
  { immediate: true },
);

onBeforeUnmount(stopPoll);
</script>

<template>
  <div>
    <div class="breadcrumb">
      <RouterLink to="/kbs">知识库</RouterLink>
      <template v-if="!isDocument && kb">
        <span>/</span>
        <RouterLink :to="`/kbs/${kb.id}`">{{ kb.name }}</RouterLink>
      </template>
      <template v-if="isDocument && doc">
        <span>/</span>
        <RouterLink :to="`/documents/${doc.id}`">{{ doc.title }}</RouterLink>
      </template>
      <span>/</span>
      <span>图谱</span>
    </div>

    <div class="page-head">
      <div>
        <h1 class="page-title">{{ pageTitle }}</h1>
        <p class="page-subtitle">交互探索文献、方法、数据集、指标之间的引用与证据关联。</p>
      </div>
    </div>

    <div v-if="loading" class="card muted">正在加载图谱…</div>
    <div v-else-if="memoryMode" class="alert alert-warn">
      当前运行在内存模式，未提供知识图谱接口
    </div>
    <div v-else-if="loadError" class="alert alert-error">{{ loadError }}</div>
    <template v-else-if="view">
      <div v-if="isDocument && extraction" class="grid-2" style="margin-bottom: 16px">
        <section class="card" style="margin-bottom: 0">
          <h2 class="card-title">抽取状态</h2>
          <p>
            <span class="badge">{{ extraction.graphStatus ?? '尚无图谱状态' }}</span>
          </p>
          <p v-if="extraction.failureReason" class="alert alert-error">{{ extraction.failureReason }}</p>
          <p class="muted">已手动重试 {{ extraction.manualRetryCount }} 次</p>
          <button v-if="canRetry" type="button" class="btn btn-primary" :disabled="retrying" @click="onRetry">
            {{ retrying ? '正在重试…' : '重试抽取' }}
          </button>
          <p v-if="retryError" class="alert alert-error">{{ retryError }}</p>
          <ul v-if="extraction.stages.length > 0">
            <li v-for="stage in extraction.stages" :key="stage.name">{{ stage.name }} {{ stage.status }}</li>
          </ul>
          <p v-else class="muted">还没有抽取阶段</p>
        </section>

        <section class="card" style="margin-bottom: 0">
          <h2 class="card-title">未入库引用</h2>
          <p v-if="unresolved.length === 0" class="empty-state">没有未匹配的题名</p>
          <ul v-else>
            <li v-for="(title, index) in unresolved" :key="`${title}-${index}`">{{ title }}</li>
          </ul>
        </section>
      </div>

      <div v-if="view.truncated" class="alert alert-warn">节点过多，已按连接数截断</div>

      <div v-if="view.nodes.length === 0" class="card">
        <div class="empty-state">还没有可显示的节点</div>
      </div>

      <template v-else>
        <div class="graph-toolbar">
          <div class="graph-toolbar-top">
            <div class="graph-search-box">
              <svg class="graph-search-icon" width="15" height="15" viewBox="0 0 24 24" fill="none" aria-hidden="true">
                <circle cx="11" cy="11" r="6.5" stroke="currentColor" stroke-width="1.8" />
                <path d="m16 16 4.5 4.5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
              </svg>
              <input
                id="graph-search"
                v-model="searchQuery"
                class="input graph-search-input"
                placeholder="搜索实体名称或类型…"
                aria-label="搜索图谱实体"
              />
            </div>

            <div class="form-inline" style="gap: 12px">
              <div class="meta-row">
                <span>显示 {{ filteredGraph.nodes.length }} / {{ view.nodes.length }} 节点</span>
                <span>·</span>
                <span>{{ filteredGraph.edges.length }} 条关系</span>
              </div>
              <div class="segmented" role="tablist" aria-label="图谱视图模式">
                <button
                  type="button"
                  class="segmented-item"
                  :class="{ active: viewMode === 'canvas' }"
                  data-testid="graph-mode-canvas"
                  @click="viewMode = 'canvas'"
                >
                  图谱画布
                </button>
                <button
                  type="button"
                  class="segmented-item"
                  :class="{ active: viewMode === 'list' }"
                  data-testid="graph-mode-list"
                  @click="viewMode = 'list'"
                >
                  列表视图
                </button>
              </div>
            </div>
          </div>

          <div v-if="presentTypes.length > 0" class="graph-filter-row" aria-label="实体类型过滤胶囊">
            <button
              v-for="t in presentTypes"
              :key="t"
              type="button"
              class="graph-legend-pill"
              :class="{ 'is-hidden': hiddenTypes.includes(t) }"
              :data-testid="`graph-filter-${t}`"
              @click="toggleTypeFilter(t)"
            >
              <span class="entity-dot" :style="{ backgroundColor: getEntityMeta(t).color }" aria-hidden="true" />
              <span>{{ getEntityMeta(t).label }}</span>
              <span class="muted" style="font-size: 11px">{{ typeCounts[t] }}</span>
            </button>
            <button
              v-if="hasActiveFilters"
              type="button"
              class="btn btn-sm btn-ghost"
              data-testid="graph-clear-filters"
              @click="clearFilters"
            >
              清除筛选
            </button>
          </div>
        </div>

        <div class="graph-workspace">
          <GraphCanvas
            v-if="viewMode === 'canvas'"
            :nodes="filteredGraph.nodes"
            :edges="filteredGraph.edges"
            :selected-id="selectedId"
            :hidden-types="hiddenTypes"
            :type-counts="typeCounts"
            :show-legend="false"
            @select-node="selectNode"
            @select-edge="selectEdge"
            @toggle-type="toggleTypeFilter"
          />

          <section v-else class="card" style="margin-bottom: 0">
            <h2 class="card-title">节点（{{ filteredGraph.nodes.length }}）</h2>
            <div v-if="filteredGraph.nodes.length === 0" class="empty-state">没有匹配的节点</div>
            <div v-else class="qa-session-list" style="max-height: 300px">
              <button
                v-for="node in filteredGraph.nodes"
                :key="node.id"
                type="button"
                class="qa-session-item list-item-btn list-item-row"
                :class="{ active: selectedId === node.id }"
                @click="selectNode(node)"
              >
                <span class="form-inline" style="gap: 8px">
                  <span class="entity-dot" :style="{ backgroundColor: getEntityMeta(node.type).color }" aria-hidden="true" />
                  <span style="font-weight: 500">{{ node.name }}</span>
                </span>
                <span class="badge">{{ entityLabel(node.type) }}</span>
              </button>
            </div>

            <h2 class="card-title" style="margin-top: 18px">关系（{{ filteredGraph.edges.length }}）</h2>
            <div v-if="filteredGraph.edges.length === 0" class="empty-state">没有匹配的关系</div>
            <div v-else class="qa-session-list" style="max-height: 260px">
              <button
                v-for="edge in filteredGraph.edges"
                :key="edge.id"
                type="button"
                class="qa-session-item list-item-btn list-item-row"
                :class="{ active: selectedId === edge.id }"
                @click="selectEdge(edge)"
              >
                <span>{{ nodeName(edge.source) }} · {{ relationLabel(edge.type) }} · {{ nodeName(edge.target) }}</span>
                <span v-if="edge.suspended" class="badge badge-warn">已挂起</span>
              </button>
            </div>
          </section>

          <aside class="card graph-inspector" data-testid="graph-inspector">
            <h2 class="card-title">实体与证据详情</h2>
            <p v-if="detailLoading" class="muted">正在加载…</p>
            <div v-else-if="detailError" class="alert alert-error">{{ detailError }}</div>

            <template v-else-if="nodeDetail">
              <div class="form-inline" style="gap: 8px; margin-bottom: 10px">
                <span class="entity-dot" :style="{ backgroundColor: getEntityMeta(nodeDetail.type).color }" aria-hidden="true" />
                <strong style="font-size: 16px">{{ nodeDetail.name }}</strong>
              </div>
              <p style="margin-top: 0">
                <span class="badge badge-info">{{ entityLabel(nodeDetail.type) }}</span>
              </p>
              <p v-if="nodeDetail.documentId">
                <RouterLink class="btn btn-sm btn-primary" :to="`/documents/${nodeDetail.documentId}`">
                  打开原资料详情
                </RouterLink>
              </p>

              <div v-if="connectedRelations.length > 0" style="margin-bottom: 14px">
                <div class="muted" style="margin-bottom: 6px">相邻关联（{{ connectedRelations.length }}）</div>
                <div class="panel-stack" style="gap: 6px">
                  <button
                    v-for="rel in connectedRelations"
                    :key="rel.edge.id"
                    type="button"
                    class="qa-session-item list-item-btn list-item-row"
                    style="padding: 6px 10px"
                    @click="rel.otherNode ? selectNode(rel.otherNode) : selectEdge(rel.edge)"
                  >
                    <span class="form-inline" style="gap: 6px; min-width: 0">
                      <span
                        v-if="rel.otherNode"
                        class="entity-dot"
                        :style="{ backgroundColor: getEntityMeta(rel.otherNode.type).color }"
                        aria-hidden="true"
                      />
                      <span style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap">
                        {{ rel.otherNode?.name || rel.edge.target }}
                      </span>
                    </span>
                    <span class="badge">{{ getRelationLabel(rel.edge.type, true) }}</span>
                  </button>
                </div>
              </div>

              <div class="muted" style="margin-bottom: 6px">原页出处</div>
              <div v-if="nodeDetail.sources.length === 0" class="empty-state">没有来源页</div>
              <div v-else class="panel-stack" style="gap: 8px">
                <div
                  v-for="(source, index) in nodeDetail.sources"
                  :key="`${source.documentId}-${source.pageStart}-${index}`"
                  class="chunk-card"
                >
                  <div style="font-weight: 500; margin-bottom: 6px">
                    <RouterLink :to="`/documents/${source.documentId}`">{{ source.title }}</RouterLink>
                  </div>
                  <div class="form-inline" style="justify-content: space-between">
                    <span class="muted">第 {{ source.pageStart }} 页</span>
                    <RouterLink
                      class="btn btn-sm"
                      :to="`/documents/${source.documentId}/reading?page=${source.pageStart}`"
                    >
                      对照阅读
                    </RouterLink>
                  </div>
                </div>
              </div>
            </template>

            <template v-else-if="edgeDetail">
              <p style="margin-top: 0">
                <span class="badge badge-info">{{ relationLabel(edgeDetail.type) }}</span>
              </p>
              <div class="chunk-card" style="margin-bottom: 12px">
                <div class="form-inline" style="gap: 6px; font-weight: 500">
                  <span>{{ nodeName(edgeDetail.source) }}</span>
                  <span class="muted">→</span>
                  <span>{{ nodeName(edgeDetail.target) }}</span>
                </div>
              </div>
              <div class="muted" style="margin-bottom: 6px">支持证据（{{ edgeDetail.evidence.length }}）</div>
              <div v-if="edgeDetail.evidence.length === 0" class="empty-state">没有证据</div>
              <div v-else class="panel-stack" style="gap: 8px">
                <div
                  v-for="(item, index) in edgeDetail.evidence"
                  :key="`${item.chunkId}-${index}`"
                  class="chunk-card"
                >
                  <p style="margin: 0 0 8px">{{ item.sentence }}</p>
                  <div class="form-inline" style="gap: 8px">
                    <button type="button" class="btn btn-sm" @click="openChunk(item.documentId, item.chunkId)">
                      查看第 {{ item.pageStart }} 页切块
                    </button>
                    <RouterLink
                      class="btn btn-sm"
                      :to="`/documents/${item.documentId}/reading?page=${item.pageStart}`"
                    >
                      对照阅读
                    </RouterLink>
                  </div>
                </div>
              </div>
              <div v-if="chunkError" class="alert alert-error" style="margin-top: 10px">{{ chunkError }}</div>
              <div v-if="chunkDetail" class="citation-detail">{{ chunkDetail.text }}</div>
            </template>

            <div v-else class="empty-state">
              点击画布中的任意节点或关系连线，查看实体属性、相邻节点及原文页码证据。
            </div>
          </aside>
        </div>
      </template>
    </template>
  </div>
</template>
