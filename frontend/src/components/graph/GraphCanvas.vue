<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import type { GraphEdge, GraphNode } from '../../api/types';
import {
  computeEdgeCurve,
  computeFitTransform,
  computeGraphLayout,
  ENTITY_ORDER,
  getEntityMeta,
  getIncidentEdgeIds,
  getNeighborNodeIds,
  getRelationLabel,
  truncateGraphLabel,
  type GraphTransform,
  type NodePosition,
} from '../../lib/graphLayout';

const props = withDefaults(
  defineProps<{
    nodes: GraphNode[];
    edges: GraphEdge[];
    selectedId: string;
    hiddenTypes: string[];
    typeCounts: Record<string, number>;
    showLegend?: boolean;
  }>(),
  {
    showLegend: true,
  },
);

const emit = defineEmits<{
  selectNode: [node: GraphNode];
  selectEdge: [edge: GraphEdge];
  toggleType: [type: string];
}>();

const stageEl = ref<HTMLElement | null>(null);
const stageSize = ref({ width: 820, height: 560 });
const positions = ref<Record<string, NodePosition>>({});
const transform = ref<GraphTransform>({ tx: 0, ty: 0, scale: 1 });
const hoveredNodeId = ref('');

let resizeObserver: ResizeObserver | null = null;
let dragState:
  | { kind: 'pan'; startX: number; startY: number; originTx: number; originTy: number }
  | { kind: 'node'; nodeId: string; startX: number; startY: number; originNodeX: number; originNodeY: number; moved: boolean }
  | null = null;

const isPanning = ref(false);

const hiddenSet = computed(() => new Set(props.hiddenTypes));

const legendTypes = computed(() => {
  const keys = new Set<string>(Object.keys(props.typeCounts).filter((k) => (props.typeCounts[k] ?? 0) > 0));
  const ordered: string[] = [];
  for (const t of ENTITY_ORDER) {
    if (keys.has(t)) {
      ordered.push(t);
      keys.delete(t);
    }
  }
  for (const rest of keys) {
    ordered.push(rest);
  }
  return ordered;
});

const nodeById = computed(() => {
  const map = new Map<string, GraphNode>();
  for (const n of props.nodes) {
    map.set(n.id, n);
  }
  return map;
});

const focusNodeId = computed(() => {
  if (hoveredNodeId.value && nodeById.value.has(hoveredNodeId.value)) {
    return hoveredNodeId.value;
  }
  if (props.selectedId && nodeById.value.has(props.selectedId)) {
    return props.selectedId;
  }
  return '';
});

const highlightedNodes = computed(() => getNeighborNodeIds(focusNodeId.value, props.edges));
const highlightedEdges = computed(() => getIncidentEdgeIds(focusNodeId.value, props.edges));

const edgeCurves = computed(() => {
  const pairSeen = new Map<string, number>();
  return props.edges.map((edge) => {
    const src = positions.value[edge.source];
    const dst = positions.value[edge.target];
    if (!src || !dst) {
      return { edge, d: '', labelX: 0, labelY: 0, visible: false };
    }
    const pairKey = edge.source < edge.target ? `${edge.source}::${edge.target}` : `${edge.target}::${edge.source}`;
    const idx = pairSeen.get(pairKey) ?? 0;
    pairSeen.set(pairKey, idx + 1);
    const signedIdx = idx === 0 ? 0 : idx % 2 === 1 ? Math.ceil(idx / 2) : -Math.ceil(idx / 2);
    const curve = computeEdgeCurve(src, dst, signedIdx);
    return {
      edge,
      d: curve.d,
      labelX: curve.labelX,
      labelY: curve.labelY,
      visible: true,
    };
  });
});

function fitView(): void {
  transform.value = computeFitTransform(positions.value, stageSize.value.width, stageSize.value.height);
}

function rebuildLayout(): void {
  positions.value = computeGraphLayout(
    props.nodes,
    props.edges,
    stageSize.value.width,
    stageSize.value.height,
  );
  fitView();
}

watch(
  () => [props.nodes, props.edges] as const,
  () => {
    rebuildLayout();
  },
  { immediate: true },
);

onMounted(() => {
  if (stageEl.value && typeof ResizeObserver !== 'undefined') {
    const rect = stageEl.value.getBoundingClientRect();
    if (rect.width > 0 && rect.height > 0) {
      stageSize.value = { width: rect.width, height: rect.height };
      rebuildLayout();
    }
    resizeObserver = new ResizeObserver((entries) => {
      const entry = entries[0];
      if (!entry) return;
      const { width, height } = entry.contentRect;
      if (width > 40 && height > 40) {
        stageSize.value = { width, height };
        fitView();
      }
    });
    resizeObserver.observe(stageEl.value);
  }
});

onBeforeUnmount(() => {
  resizeObserver?.disconnect();
  resizeObserver = null;
});

function clampScale(next: number): number {
  return Math.min(2.5, Math.max(0.35, next));
}

function zoomBy(factor: number): void {
  const nextScale = clampScale(transform.value.scale * factor);
  const cx = stageSize.value.width / 2;
  const cy = stageSize.value.height / 2;
  const ratio = nextScale / transform.value.scale;
  transform.value = {
    scale: nextScale,
    tx: cx - (cx - transform.value.tx) * ratio,
    ty: cy - (cy - transform.value.ty) * ratio,
  };
}

function onWheel(event: WheelEvent): void {
  event.preventDefault();
  const rect = stageEl.value?.getBoundingClientRect();
  const cx = rect ? event.clientX - rect.left : stageSize.value.width / 2;
  const cy = rect ? event.clientY - rect.top : stageSize.value.height / 2;
  const factor = event.deltaY < 0 ? 1.12 : 0.89;
  const nextScale = clampScale(transform.value.scale * factor);
  const ratio = nextScale / transform.value.scale;
  transform.value = {
    scale: nextScale,
    tx: cx - (cx - transform.value.tx) * ratio,
    ty: cy - (cy - transform.value.ty) * ratio,
  };
}

function onStagePointerDown(event: PointerEvent): void {
  const target = event.target as HTMLElement | null;
  if (target?.closest('[data-graph-node]') || target?.closest('[data-graph-edge]')) {
    return;
  }
  dragState = {
    kind: 'pan',
    startX: event.clientX,
    startY: event.clientY,
    originTx: transform.value.tx,
    originTy: transform.value.ty,
  };
  isPanning.value = true;
}

function onNodePointerDown(node: GraphNode, event: PointerEvent): void {
  event.stopPropagation();
  const pos = positions.value[node.id];
  if (!pos) {
    emit('selectNode', node);
    return;
  }
  dragState = {
    kind: 'node',
    nodeId: node.id,
    startX: event.clientX,
    startY: event.clientY,
    originNodeX: pos.x,
    originNodeY: pos.y,
    moved: false,
  };
}

function onPointerMove(event: PointerEvent): void {
  if (!dragState) {
    return;
  }
  const dx = event.clientX - dragState.startX;
  const dy = event.clientY - dragState.startY;
  if (dragState.kind === 'pan') {
    transform.value = {
      ...transform.value,
      tx: dragState.originTx + dx,
      ty: dragState.originTy + dy,
    };
    return;
  }
  if (!dragState.moved && Math.hypot(dx, dy) > 4) {
    dragState.moved = true;
  }
  if (dragState.moved) {
    const pos = positions.value[dragState.nodeId];
    if (pos) {
      positions.value = {
        ...positions.value,
        [dragState.nodeId]: {
          ...pos,
          x: dragState.originNodeX + dx / transform.value.scale,
          y: dragState.originNodeY + dy / transform.value.scale,
        },
      };
    }
  }
}

function onPointerUp(): void {
  if (!dragState) {
    return;
  }
  const current = dragState;
  dragState = null;
  isPanning.value = false;
  if (current.kind === 'node' && !current.moved) {
    const node = nodeById.value.get(current.nodeId);
    if (node) {
      emit('selectNode', node);
    }
  }
}
</script>

<template>
  <div
    ref="stageEl"
    class="graph-stage"
    data-testid="graph-canvas"
    @pointerdown="onStagePointerDown"
    @pointermove="onPointerMove"
    @pointerup="onPointerUp"
    @pointerleave="onPointerUp"
    @wheel="onWheel"
  >
    <div v-if="props.nodes.length === 0" class="empty-state" style="margin: 24px">
      当前筛选条件下没有可显示的图谱节点
    </div>

    <svg v-else class="graph-svg" :class="{ 'is-panning': isPanning }">
      <defs>
        <marker
          id="graph-arrow"
          viewBox="0 0 10 10"
          refX="8"
          refY="5"
          markerWidth="6"
          markerHeight="6"
          orient="auto-start-reverse"
        >
          <path d="M 1 1.5 L 9 5 L 1 8.5 z" fill="var(--text-muted)" />
        </marker>
        <marker
          id="graph-arrow-active"
          viewBox="0 0 10 10"
          refX="8"
          refY="5"
          markerWidth="6"
          markerHeight="6"
          orient="auto-start-reverse"
        >
          <path d="M 1 1.5 L 9 5 L 1 8.5 z" fill="var(--primary)" />
        </marker>
      </defs>

      <g :transform="`translate(${transform.tx.toFixed(1)}, ${transform.ty.toFixed(1)}) scale(${transform.scale.toFixed(3)})`">
        <g v-for="item in edgeCurves" :key="item.edge.id">
          <g
            v-if="item.visible"
            data-graph-edge
            class="graph-edge-group"
            :class="{
              'is-selected': props.selectedId === item.edge.id,
              'is-dimmed':
                (focusNodeId !== '' && !highlightedEdges.has(item.edge.id)) ||
                (focusNodeId === '' && props.selectedId !== '' && props.selectedId !== item.edge.id),
            }"
            @click.stop="emit('selectEdge', item.edge)"
          >
            <path class="graph-edge-hit" :d="item.d" />
            <path
              class="graph-edge-path"
              :d="item.d"
              :stroke-dasharray="item.edge.suspended ? '5 4' : undefined"
              :marker-end="props.selectedId === item.edge.id ? 'url(#graph-arrow-active)' : 'url(#graph-arrow)'"
            />
            <g :transform="`translate(${item.labelX.toFixed(1)}, ${item.labelY.toFixed(1)})`">
              <rect
                class="graph-edge-label-bg"
                x="-22"
                y="-10"
                width="44"
                height="20"
                rx="6"
              />
              <text class="graph-edge-label-text" text-anchor="middle" dominant-baseline="central">
                {{ getRelationLabel(item.edge.type, true) }}
              </text>
            </g>
          </g>
        </g>

        <g
          v-for="node in props.nodes"
          :key="node.id"
          data-graph-node
          :data-testid="`graph-node-${node.id}`"
          class="graph-node-group"
          :class="{
            'is-selected': props.selectedId === node.id,
            'is-dimmed': focusNodeId !== '' && !highlightedNodes.has(node.id),
          }"
          :transform="`translate(${(positions[node.id]?.x ?? 0).toFixed(1)}, ${(positions[node.id]?.y ?? 0).toFixed(1)})`"
          @pointerdown="onNodePointerDown(node, $event)"
          @mouseenter="hoveredNodeId = node.id"
          @mouseleave="hoveredNodeId = ''"
        >
          <title>{{ node.name }}（{{ getEntityMeta(node.type).label }}）</title>
          <circle
            class="graph-node-halo"
            :r="(positions[node.id]?.r ?? 16) + 6"
            :stroke="getEntityMeta(node.type).color"
          />
          <circle
            class="graph-node-circle"
            :r="positions[node.id]?.r ?? 16"
            :fill="getEntityMeta(node.type).color"
          />
          <text
            class="graph-node-label"
            text-anchor="middle"
            :y="(positions[node.id]?.r ?? 16) + 15"
          >
            {{ truncateGraphLabel(node.name, 16) }}
          </text>
        </g>
      </g>
    </svg>

    <div class="graph-controls" aria-label="画布缩放控制">
      <button
        type="button"
        class="icon-btn"
        data-testid="graph-zoom-out"
        aria-label="缩小画布"
        title="缩小画布"
        @click="zoomBy(0.85)"
      >
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <path d="M5 12h14" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
        </svg>
      </button>
      <span class="graph-zoom-pct">{{ Math.round(transform.scale * 100) }}%</span>
      <button
        type="button"
        class="icon-btn"
        data-testid="graph-zoom-in"
        aria-label="放大画布"
        title="放大画布"
        @click="zoomBy(1.18)"
      >
        <svg width="14" height="14" viewBox="0 0 24 24" fill="none" aria-hidden="true">
          <path d="M12 5v14M5 12h14" stroke="currentColor" stroke-width="2" stroke-linecap="round" />
        </svg>
      </button>
      <button
        type="button"
        class="btn btn-sm btn-ghost"
        data-testid="graph-fit"
        @click="fitView"
      >
        重置
      </button>
    </div>

    <div v-if="props.showLegend && legendTypes.length > 0" class="graph-legend" aria-label="实体类型筛选">
      <button
        v-for="t in legendTypes"
        :key="t"
        type="button"
        class="graph-legend-pill"
        :class="{ 'is-hidden': hiddenSet.has(t) }"
        :data-testid="`graph-legend-${t}`"
        @click="emit('toggleType', t)"
      >
        <span class="entity-dot" :style="{ backgroundColor: getEntityMeta(t).color }" aria-hidden="true" />
        <span>{{ getEntityMeta(t).label }}</span>
        <span class="muted" style="font-size: 11px">{{ props.typeCounts[t] }}</span>
      </button>
    </div>
  </div>
</template>
