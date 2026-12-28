import { describe, expect, it } from 'vitest';
import type { MindNode, TreeData } from '../../types';
import {
  canMoveNode,
  createNodeId,
  findNode,
  findParent,
  findPathIds,
  getDescendantIds,
  insertChildImmutable,
  moveNodeImmutable,
  removeNodeImmutable,
  updateNodeImmutable,
} from '../tree';

function sampleTree(): TreeData {
  return {
    root: {
      id: 'r',
      type: 'topic',
      text: '根',
      children: [
        {
          id: 'a',
          type: 'topic',
          text: 'A',
          children: [
            { id: 'a1', type: 'topic', text: 'A1', children: [] },
            { id: 'a2', type: 'question', text: 'A2', answer: '', options: ['甲', '乙'], children: [] },
          ],
        },
        { id: 'b', type: 'decision', text: 'B', children: [] },
      ],
    },
  };
}

describe('createNodeId', () => {
  it('生成 n_ + 12 位小写十六进制且互不重复', () => {
    const ids = new Set<string>();
    for (let i = 0; i < 500; i += 1) {
      const id = createNodeId();
      expect(id).toMatch(/^n_[0-9a-f]{12}$/);
      ids.add(id);
    }
    expect(ids.size).toBe(500);
  });
});

describe('tree helpers', () => {
  it('查找节点、父节点、路径与后代', () => {
    const t = sampleTree();
    expect(findNode(t.root, 'a1')?.text).toBe('A1');
    expect(findParent(t.root, 'a1')?.id).toBe('a');
    expect(findParent(t.root, 'r')).toBeNull();
    expect(findPathIds(t.root, 'a2')).toEqual(['r', 'a', 'a2']);
    expect(getDescendantIds(t.root).sort()).toEqual(['a', 'a1', 'a2', 'b']);
  });

  it('不可变更新节点且不修改原对象', () => {
    const t = sampleTree();
    const snapshot = JSON.stringify(t);
    const next = updateNodeImmutable(t.root, 'a2', { answer: '甲' });
    expect(next).not.toBe(t.root);
    expect(findNode(next, 'a2')?.answer).toBe('甲');
    expect(findNode(next, 'b')).toBe(findNode(t.root, 'b'));
    expect(JSON.stringify(t)).toBe(snapshot);
  });

  it('问题节点切换为非问题类型时清除 answer/options，切回 question 时补齐默认字段', () => {
    const t = sampleTree();
    const toTopic = updateNodeImmutable(t.root, 'a2', { type: 'topic' });
    const n = findNode(toTopic, 'a2')!;
    expect(n.type).toBe('topic');
    expect('answer' in n).toBe(false);
    expect('options' in n).toBe(false);

    const backToQuestion = updateNodeImmutable(toTopic, 'a2', { type: 'question' });
    const q = findNode(backToQuestion, 'a2')!;
    expect(q.answer).toBe('');
    expect(q.options).toEqual([]);
  });

  it('插入与删除节点（根节点删除由上层拦截）', () => {
    const t = sampleTree();
    const inserted = insertChildImmutable(t.root, 'b', { id: 'b1', type: 'note', text: 'B1', children: [] }, 0);
    expect(findNode(inserted, 'b')?.children.map((c) => c.id)).toEqual(['b1']);

    const { root, removed, parentId } = removeNodeImmutable(inserted, 'a1');
    expect(removed?.id).toBe('a1');
    expect(parentId).toBe('a');
    expect(findNode(root, 'a1')).toBeNull();
    expect(t.root.children[0].children.map((c) => c.id)).toEqual(['a1', 'a2']);
  });

  it('移动节点校验：禁止根移动、禁止移到自己或后代下', () => {
    const t = sampleTree();
    expect(canMoveNode(t.root, 'r', 'a')).toBe(false);
    expect(canMoveNode(t.root, 'a', 'a')).toBe(false);
    expect(canMoveNode(t.root, 'a', 'a1')).toBe(false);
    expect(canMoveNode(t.root, 'a', 'b')).toBe(true);

    const moved = moveNodeImmutable(t.root, 'a', 'b', 0);
    expect(moved).not.toBe(t.root);
    expect(findParent(moved, 'a')?.id).toBe('b');
    expect(findNode(moved, 'r')?.children.map((c) => c.id)).toEqual(['b']);

    const invalid = moveNodeImmutable(t.root, 'a', 'a1');
    expect(invalid).toBe(t.root);
  });

  it('同父节点内按结果数组下标重排顺序正确', () => {
    const root: MindNode = {
      id: 'r',
      type: 'topic',
      text: '根',
      children: [
        { id: '1', type: 'topic', text: '1', children: [] },
        { id: '2', type: 'topic', text: '2', children: [] },
        { id: '3', type: 'topic', text: '3', children: [] },
      ],
    };
    const down = moveNodeImmutable(root, '1', 'r', 1);
    expect(down.children.map((c) => c.id)).toEqual(['2', '1', '3']);
    const up = moveNodeImmutable(down, '3', 'r', 0);
    expect(up.children.map((c) => c.id)).toEqual(['3', '2', '1']);
  });
});
