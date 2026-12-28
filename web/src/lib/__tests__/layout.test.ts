import { describe, expect, it } from 'vitest';
import type { MindNode } from '../../types';
import { computeTreeLayout, DEFAULT_HORIZONTAL_GAP, NODE_HEIGHT } from '../layout';

function makeTree(): MindNode {
  return {
    id: 'r',
    type: 'topic',
    text: '根',
    children: [
      {
        id: 'a',
        type: 'topic',
        text: 'A',
        children: [
          { id: 'a1', type: 'question', text: 'A1', answer: '', children: [] },
          { id: 'a2', type: 'topic', text: 'A2', children: [] },
        ],
      },
      {
        id: 'b',
        type: 'topic',
        text: 'B',
        children: [{ id: 'b1', type: 'topic', text: 'B1', children: [] }],
      },
    ],
  };
}

describe('computeTreeLayout（d3 横向树布局）', () => {
  it('根在左（x=0），子节点按深度向右排列，深度 x 坐标严格递增', () => {
    const result = computeTreeLayout(makeTree());
    const byId = new Map(result.items.map((i) => [i.id, i]));

    expect(byId.get('r')!.x).toBe(0);
    expect(byId.get('a')!.x).toBeGreaterThan(byId.get('r')!.x);
    expect(byId.get('b')!.x).toBe(byId.get('a')!.x);
    expect(byId.get('a1')!.x).toBe(byId.get('b1')!.x);
    expect(byId.get('a1')!.x).toBeCloseTo(2 * DEFAULT_HORIZONTAL_GAP, 5);
  });

  it('同级及同深度节点纵向不重叠，且边与父子关系一一对应', () => {
    const result = computeTreeLayout(makeTree());
    const byDepth = new Map<number, typeof result.items>();
    for (const item of result.items) {
      const list = byDepth.get(item.depth) || [];
      list.push(item);
      byDepth.set(item.depth, list);
    }
    for (const list of byDepth.values()) {
      list.sort((m, n) => m.y - n.y);
      for (let i = 1; i < list.length; i += 1) {
        expect(list[i].y - list[i - 1].y).toBeGreaterThanOrEqual(NODE_HEIGHT);
      }
    }
    expect(result.edges).toHaveLength(5);
    expect(result.edges).toContainEqual({ id: 'e-r-a', source: 'r', target: 'a' });
    expect(result.edges).toContainEqual({ id: 'e-a-a1', source: 'a', target: 'a1' });
  });

  it('根自动垂直居中于可见叶子的纵向范围', () => {
    const result = computeTreeLayout(makeTree());
    const root = result.items.find((i) => i.id === 'r')!;
    expect(root.y).toBe(0);
    const ys = result.items.filter((i) => i.id !== 'r').map((i) => i.y);
    expect(Math.min(...ys)).toBeLessThan(0);
    expect(Math.max(...ys)).toBeGreaterThan(0);
  });

  it('折叠节点隐藏其后代并记录隐藏数量，展开的兄弟位置随之收拢', () => {
    const full = computeTreeLayout(makeTree());
    const collapsed = computeTreeLayout(makeTree(), { collapsed: ['a'] });

    expect(full.positions.has('a1')).toBe(true);
    expect(collapsed.positions.has('a1')).toBe(false);
    expect(collapsed.positions.has('a2')).toBe(false);
    expect(collapsed.positions.has('b1')).toBe(true);

    const aItem = collapsed.items.find((i) => i.id === 'a')!;
    expect(aItem.collapsed).toBe(true);
    expect(aItem.hasChildren).toBe(true);
    expect(aItem.hiddenCount).toBe(2);
    expect(collapsed.edges.some((e) => e.target === 'a1')).toBe(false);
    expect(collapsed.items.length).toBe(full.items.length - 2);
  });

  it('支持 Record<string, boolean> 形式的折叠参数', () => {
    const result = computeTreeLayout(makeTree(), { collapsed: { a: true, b: false } });
    expect(result.positions.has('a1')).toBe(false);
    expect(result.positions.has('b1')).toBe(true);
  });
});
