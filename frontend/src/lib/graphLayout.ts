import type { GraphEdge, GraphNode } from '../api/types';

export interface EntityMeta {
  type: string;
  label: string;
  color: string;
}

export const ENTITY_ORDER = ['paper', 'method', 'dataset', 'metric', 'problem', 'author'] as const;

export const ENTITY_META: Record<string, EntityMeta> = {
  paper: { type: 'paper', label: '文献', color: '#6366f1' },
  method: { type: 'method', label: '方法', color: '#10b981' },
  dataset: { type: 'dataset', label: '数据集', color: '#f59e0b' },
  metric: { type: 'metric', label: '指标', color: '#ec4899' },
  problem: { type: 'problem', label: '研究问题', color: '#06b6d4' },
  author: { type: 'author', label: '作者', color: '#8b5cf6' },
};

const FALLBACK_ENTITY_META: EntityMeta = {
  type: 'other',
  label: '实体',
  color: '#71717a',
};

export const RELATION_LABELS: Record<string, string> = {
  author_of: '作者属于文献',
  proposes: '文献提出方法',
  uses_dataset: '使用数据集',
  reports_metric: '报告指标',
  addresses: '针对研究问题',
  compares_with: '对比',
  cites: '文献引用文献',
};

export const RELATION_SHORT_LABELS: Record<string, string> = {
  author_of: '作者',
  proposes: '提出',
  uses_dataset: '使用',
  reports_metric: '指标',
  addresses: '针对',
  compares_with: '对比',
  cites: '引用',
};

export interface NodePosition {
  x: number;
  y: number;
  r: number;
  degree: number;
}

export interface GraphTransform {
  tx: number;
  ty: number;
  scale: number;
}

export interface EdgeCurve {
  d: string;
  labelX: number;
  labelY: number;
}

export function getEntityMeta(type: string): EntityMeta {
  return ENTITY_META[type] ?? { ...FALLBACK_ENTITY_META, type, label: type || '实体' };
}

export function getRelationLabel(type: string, short = false): string {
  if (short) {
    return RELATION_SHORT_LABELS[type] ?? RELATION_LABELS[type] ?? type;
  }
  return RELATION_LABELS[type] ?? type;
}

export function truncateGraphLabel(name: string, maxChars = 16): string {
  const chars = Array.from(name.trim());
  if (chars.length <= maxChars) {
    return name.trim();
  }
  return `${chars.slice(0, maxChars - 1).join('')}…`;
}

export function filterGraph(
  nodes: GraphNode[],
  edges: GraphEdge[],
  opts: { query?: string; hiddenTypes?: string[] },
): { nodes: GraphNode[]; edges: GraphEdge[] } {
  const hidden = new Set(opts.hiddenTypes ?? []);
  const q = (opts.query ?? '').trim().toLowerCase();

  const filteredNodes = nodes.filter((node) => {
    if (hidden.has(node.type)) {
      return false;
    }
    if (!q) {
      return true;
    }
    return node.name.toLowerCase().includes(q) || getEntityMeta(node.type).label.toLowerCase().includes(q);
  });

  const visibleIds = new Set(filteredNodes.map((n) => n.id));
  const filteredEdges = edges.filter((e) => visibleIds.has(e.source) && visibleIds.has(e.target));
  return { nodes: filteredNodes, edges: filteredEdges };
}

export function getNeighborNodeIds(selectedNodeId: string, edges: GraphEdge[]): Set<string> {
  const result = new Set<string>();
  if (!selectedNodeId) {
    return result;
  }
  result.add(selectedNodeId);
  for (const edge of edges) {
    if (edge.source === selectedNodeId) {
      result.add(edge.target);
    } else if (edge.target === selectedNodeId) {
      result.add(edge.source);
    }
  }
  return result;
}

export function getIncidentEdgeIds(selectedNodeId: string, edges: GraphEdge[]): Set<string> {
  const result = new Set<string>();
  if (!selectedNodeId) {
    return result;
  }
  for (const edge of edges) {
    if (edge.source === selectedNodeId || edge.target === selectedNodeId) {
      result.add(edge.id);
    }
  }
  return result;
}

function hashSeed(text: string): number {
  let h = 2166136261;
  for (let i = 0; i < text.length; i += 1) {
    h ^= text.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return (h >>> 0) / 4294967295;
}

export function computeGraphLayout(
  nodes: GraphNode[],
  edges: GraphEdge[],
  width = 820,
  height = 560,
): Record<string, NodePosition> {
  if (nodes.length === 0) {
    return {};
  }

  const cx = width / 2;
  const cy = height / 2;
  const degreeMap = new Map<string, number>();
  for (const node of nodes) {
    degreeMap.set(node.id, 0);
  }
  for (const edge of edges) {
    if (degreeMap.has(edge.source)) {
      degreeMap.set(edge.source, (degreeMap.get(edge.source) ?? 0) + 1);
    }
    if (degreeMap.has(edge.target)) {
      degreeMap.set(edge.target, (degreeMap.get(edge.target) ?? 0) + 1);
    }
  }

  const count = nodes.length;
  const baseRadius = Math.min(width, height) * (count <= 6 ? 0.25 : 0.34);

  interface SimNode {
    id: string;
    x: number;
    y: number;
    vx: number;
    vy: number;
    r: number;
    degree: number;
  }

  const sortedNodes = [...nodes].sort((a, b) => {
    const typeDiff = a.type.localeCompare(b.type);
    if (typeDiff !== 0) return typeDiff;
    return a.id.localeCompare(b.id);
  });

  const simNodes: SimNode[] = sortedNodes.map((node, index) => {
    const deg = degreeMap.get(node.id) ?? 0;
    const typeIdx = Math.max(0, ENTITY_ORDER.indexOf(node.type as (typeof ENTITY_ORDER)[number]));
    const angle = (index / Math.max(1, count)) * Math.PI * 2 + typeIdx * 0.35;
    const radialJitter = 0.72 + hashSeed(node.id) * 0.45;
    const rFactor = deg >= 4 ? 0.45 : radialJitter;
    return {
      id: node.id,
      x: cx + Math.cos(angle) * baseRadius * rFactor,
      y: cy + Math.sin(angle) * baseRadius * rFactor,
      vx: 0,
      vy: 0,
      r: Math.min(23, 14 + Math.round(Math.sqrt(deg) * 3)),
      degree: deg,
    };
  });

  const byId = new Map(simNodes.map((n) => [n.id, n]));
  const linkEdges = edges
    .map((e) => ({ src: byId.get(e.source), dst: byId.get(e.target) }))
    .filter((pair): pair is { src: SimNode; dst: SimNode } => Boolean(pair.src && pair.dst && pair.src !== pair.dst));

  const iterations = count > 60 ? 90 : 140;
  const repulsion = count > 40 ? 11000 : 18500;
  const idealLen = count > 30 ? 148 : 196;

  for (let iter = 0; iter < iterations; iter += 1) {
    const alpha = 1 - iter / iterations;

    for (let i = 0; i < simNodes.length; i += 1) {
      const a = simNodes[i];
      if (!a) continue;
      for (let j = i + 1; j < simNodes.length; j += 1) {
        const b = simNodes[j];
        if (!b) continue;
        let dx = a.x - b.x;
        let dy = a.y - b.y;
        let distSq = dx * dx + dy * dy;
        if (distSq < 1) {
          dx = (hashSeed(a.id + b.id) - 0.5) * 4;
          dy = (hashSeed(b.id + a.id) - 0.5) * 4;
          distSq = dx * dx + dy * dy + 1;
        }
        const dist = Math.sqrt(distSq);
        const force = (repulsion / distSq) * alpha;
        const fx = (dx / dist) * force;
        const fy = (dy / dist) * force;
        a.vx += fx;
        a.vy += fy;
        b.vx -= fx;
        b.vy -= fy;
      }
    }

    for (const { src, dst } of linkEdges) {
      const dx = dst.x - src.x;
      const dy = dst.y - src.y;
      const dist = Math.max(1, Math.sqrt(dx * dx + dy * dy));
      const diff = (dist - idealLen) * 0.045 * alpha;
      const fx = (dx / dist) * diff;
      const fy = (dy / dist) * diff;
      src.vx += fx;
      src.vy += fy;
      dst.vx -= fx;
      dst.vy -= fy;
    }

    for (const n of simNodes) {
      n.vx += (cx - n.x) * 0.016 * alpha;
      n.vy += (cy - n.y) * 0.016 * alpha;
      n.vx *= 0.82;
      n.vy *= 0.82;
      n.x += n.vx;
      n.y += n.vy;
    }
  }

  // Deterministic collision resolution so node circles and subtitles stay readable.
  const minDist = count > 35 ? 84 : 114;
  for (let pass = 0; pass < 12; pass += 1) {
    for (let i = 0; i < simNodes.length; i += 1) {
      const a = simNodes[i];
      if (!a) continue;
      for (let j = i + 1; j < simNodes.length; j += 1) {
        const b = simNodes[j];
        if (!b) continue;
        const dx = b.x - a.x;
        const dy = b.y - a.y;
        const dist = Math.max(0.5, Math.sqrt(dx * dx + dy * dy));
        if (dist < minDist) {
          const push = (minDist - dist) * 0.5;
          const px = (dx / dist) * push;
          const py = (dy / dist) * push;
          a.x -= px;
          a.y -= py;
          b.x += px;
          b.y += py;
        }
      }
    }
  }

  const out: Record<string, NodePosition> = {};
  for (const n of simNodes) {
    out[n.id] = {
      x: Math.round(n.x * 10) / 10,
      y: Math.round(n.y * 10) / 10,
      r: n.r,
      degree: n.degree,
    };
  }
  return out;
}

export function computeFitTransform(
  positions: Record<string, NodePosition>,
  viewportW: number,
  viewportH: number,
  padding = 54,
): GraphTransform {
  const vals = Object.values(positions);
  if (vals.length === 0 || viewportW <= 0 || viewportH <= 0) {
    return { tx: 0, ty: 0, scale: 1 };
  }

  let minX = Infinity;
  let maxX = -Infinity;
  let minY = Infinity;
  let maxY = -Infinity;

  for (const p of vals) {
    minX = Math.min(minX, p.x - p.r - 36);
    maxX = Math.max(maxX, p.x + p.r + 36);
    minY = Math.min(minY, p.y - p.r - 12);
    maxY = Math.max(maxY, p.y + p.r + 28);
  }

  const spanX = Math.max(120, maxX - minX);
  const spanY = Math.max(120, maxY - minY);
  const availW = Math.max(120, viewportW - padding * 2);
  const availH = Math.max(120, viewportH - padding * 2);
  const scale = Math.min(1.25, Math.max(0.45, Math.min(availW / spanX, availH / spanY)));

  const midX = (minX + maxX) / 2;
  const midY = (minY + maxY) / 2;
  return {
    scale,
    tx: viewportW / 2 - midX * scale,
    ty: viewportH / 2 - midY * scale,
  };
}

export function computeEdgeCurve(
  src: NodePosition,
  dst: NodePosition,
  curveIndex = 0,
): EdgeCurve {
  const dx = dst.x - src.x;
  const dy = dst.y - src.y;
  const dist = Math.max(1, Math.sqrt(dx * dx + dy * dy));
  const ux = dx / dist;
  const uy = dy / dist;

  const startX = src.x + ux * (src.r + 3);
  const startY = src.y + uy * (src.r + 3);
  const endX = dst.x - ux * (dst.r + 7);
  const endY = dst.y - uy * (dst.r + 7);

  // Perpendicular normal for clean curvature on bidirectional / parallel edges.
  const nx = -uy;
  const ny = ux;
  const curveOffset = curveIndex === 0 ? 18 : curveIndex * 34;

  const midX = (startX + endX) / 2 + nx * curveOffset;
  const midY = (startY + endY) / 2 + ny * curveOffset;

  // Point on quadratic Bezier at t = 0.5
  const labelX = 0.25 * startX + 0.5 * midX + 0.25 * endX;
  const labelY = 0.25 * startY + 0.5 * midY + 0.25 * endY;

  return {
    d: `M ${startX.toFixed(1)} ${startY.toFixed(1)} Q ${midX.toFixed(1)} ${midY.toFixed(1)} ${endX.toFixed(1)} ${endY.toFixed(1)}`,
    labelX,
    labelY,
  };
}
