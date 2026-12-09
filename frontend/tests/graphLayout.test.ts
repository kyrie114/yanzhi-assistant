import { describe, expect, it } from 'vitest';
import type { GraphEdge, GraphNode } from '../src/api/types';
import {
  computeEdgeCurve,
  computeFitTransform,
  computeGraphLayout,
  filterGraph,
  getIncidentEdgeIds,
  getNeighborNodeIds,
  truncateGraphLabel,
} from '../src/lib/graphLayout';

const SAMPLE_NODES: GraphNode[] = [
  { id: 'n1', name: 'RAG 架构综述', type: 'paper', documentId: 'd1' },
  { id: 'n2', name: '混合检索', type: 'method', documentId: null },
  { id: 'n3', name: 'MS MARCO', type: 'dataset', documentId: null },
  { id: 'n4', name: 'MRR@10', type: 'metric', documentId: null },
];

const SAMPLE_EDGES: GraphEdge[] = [
  { id: 'e1', type: 'proposes', source: 'n1', target: 'n2', suspended: false },
  { id: 'e2', type: 'uses_dataset', source: 'n1', target: 'n3', suspended: false },
  { id: 'e3', type: 'reports_metric', source: 'n2', target: 'n4', suspended: true },
];

describe('graphLayout', () => {
  it('computes deterministic non-overlapping coordinates for nodes', () => {
    const first = computeGraphLayout(SAMPLE_NODES, SAMPLE_EDGES, 820, 560);
    const second = computeGraphLayout(SAMPLE_NODES, SAMPLE_EDGES, 820, 560);
    expect(first).toEqual(second);

    const coords = Object.values(first);
    expect(coords).toHaveLength(4);
    for (const c of coords) {
      expect(Number.isFinite(c.x)).toBe(true);
      expect(Number.isFinite(c.y)).toBe(true);
      expect(c.r).toBeGreaterThanOrEqual(14);
    }

    for (let i = 0; i < coords.length; i += 1) {
      const a = coords[i];
      if (!a) continue;
      for (let j = i + 1; j < coords.length; j += 1) {
        const b = coords[j];
        if (!b) continue;
        const dist = Math.hypot(a.x - b.x, a.y - b.y);
        expect(dist).toBeGreaterThan(40);
      }
    }
  });

  it('filters nodes by query and hidden types while pruning dangling edges', () => {
    const byType = filterGraph(SAMPLE_NODES, SAMPLE_EDGES, { hiddenTypes: ['paper'] });
    expect(byType.nodes.map((n) => n.id)).toEqual(['n2', 'n3', 'n4']);
    expect(byType.edges.map((e) => e.id)).toEqual(['e3']);

    const byQuery = filterGraph(SAMPLE_NODES, SAMPLE_EDGES, { query: '混合' });
    expect(byQuery.nodes.map((n) => n.id)).toEqual(['n2']);
    expect(byQuery.edges).toEqual([]);
  });

  it('computes 1-hop neighborhood and incident edges', () => {
    const neighbors = getNeighborNodeIds('n1', SAMPLE_EDGES);
    expect([...neighbors].sort()).toEqual(['n1', 'n2', 'n3']);
    const incident = getIncidentEdgeIds('n1', SAMPLE_EDGES);
    expect([...incident].sort()).toEqual(['e1', 'e2']);
  });

  it('fits graph coordinates inside bounded transform scale and builds curved edge paths', () => {
    const pos = computeGraphLayout(SAMPLE_NODES, SAMPLE_EDGES, 820, 560);
    const tf = computeFitTransform(pos, 820, 560);
    expect(tf.scale).toBeGreaterThanOrEqual(0.45);
    expect(tf.scale).toBeLessThanOrEqual(1.25);

    const n1 = pos.n1;
    const n2 = pos.n2;
    expect(n1).toBeDefined();
    expect(n2).toBeDefined();
    if (!n1 || !n2) return;
    const curve = computeEdgeCurve(n1, n2, 0);
    expect(curve.d.startsWith('M ')).toBe(true);
    expect(curve.d).toContain(' Q ');
    expect(Number.isFinite(curve.labelX)).toBe(true);
    expect(truncateGraphLabel('非常长的学术论文标题测试截取长度超过十六字符')).toHaveLength(16);
  });
});
