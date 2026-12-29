import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useMapStore } from '../mapStore';
import { ApiError } from '../../lib/api';
import { findNode, findParent } from '../../lib/tree';
import type { MapInfo, TreeData } from '../../types';

function makeDraft(): TreeData {
  return {
    root: {
      id: 'r',
      type: 'topic',
      text: '根主题',
      note: '',
      children: [
        {
          id: 'a',
          type: 'topic',
          text: '分支 A',
          note: '',
          children: [
            { id: 'a1', type: 'question', text: 'A 的问题', answer: '', options: ['选项一', '选项二'], children: [] },
            { id: 'a2', type: 'topic', text: 'A 的子题', note: '', children: [] },
          ],
        },
        { id: 'b', type: 'note', text: '分支 B', note: '备注', children: [] },
      ],
    },
  };
}

function makeMapInfo(overrides: Partial<MapInfo> = {}): MapInfo {
  return {
    id: 'map_test',
    project_id: 'prj_test',
    major: 1,
    title: '测试导图',
    own_title: '测试导图',
    project_name: '测试项目',
    version: 'v1.0',
    latest_minor: 0,
    latest_published_at: null,
    draft_rev: 5,
    draft_updated_at: null,
    has_unpublished_changes: true,
    open_questions: 1,
    next_version: 'v1.1',
    ...overrides,
  };
}

describe('mapStore 编辑器状态管理', () => {
  beforeEach(() => {
    useMapStore.getState().loadMapData({ map: makeMapInfo(), draft: makeDraft() }, { preserveView: false });
  });

  it('初始加载重置 dirty、base_rev 与撤销栈', () => {
    const s = useMapStore.getState();
    expect(s.dirty).toBe(false);
    expect(s.base_rev).toBe(5);
    expect(s.saveState).toBe('saved');
    expect(s.undoStack).toHaveLength(0);
    expect(s.selectedNodeId).toBe('r');
  });

  it('loadMapData 以自有标题为可编辑标题，并保留项目标题用于继承', () => {
    useMapStore
      .getState()
      .loadMapData(
        { map: makeMapInfo({ title: '测试项目', own_title: '', project_name: '测试项目' }), draft: makeDraft() },
        { preserveView: false },
      );
    expect(useMapStore.getState().title).toBe('');
    expect(useMapStore.getState().projectTitle).toBe('测试项目');

    useMapStore.getState().loadMapData({ map: makeMapInfo(), draft: makeDraft() }, { preserveView: false });
    expect(useMapStore.getState().title).toBe('测试导图');
    expect(useMapStore.getState().projectTitle).toBe('测试项目');
  });

  it('addChild 新建合法 ID 子节点、置 dirty 并展开父节点', () => {
    useMapStore.getState().toggleCollapse('a');
    expect(useMapStore.getState().collapsedIds).toContain('a');

    const id = useMapStore.getState().addChild('a');
    expect(id).toMatch(/^n_[0-9a-f]{12}$/);
    const s = useMapStore.getState();
    expect(findParent(s.tree.root, id!)?.id).toBe('a');
    expect(s.dirty).toBe(true);
    expect(s.selectedNodeId).toBe(id);
    expect(s.collapsedIds).not.toContain('a');
  });

  it('addSibling 插入到目标节点之后；根节点不允许添加同级', () => {
    const id = useMapStore.getState().addSibling('a')!;
    expect(id).toBeTruthy();
    const root = useMapStore.getState().tree.root;
    expect(root.children.map((c) => c.id)).toEqual(['a', id, 'b']);

    expect(useMapStore.getState().addSibling('r')).toBeNull();
  });

  it('deleteNode 删除子树并在选中节点被删时回选父节点；根节点不可删除', () => {
    useMapStore.getState().setSelectedNode('a1');
    expect(useMapStore.getState().deleteNode('a')).toBe(true);
    const s = useMapStore.getState();
    expect(findNode(s.tree.root, 'a')).toBeNull();
    expect(findNode(s.tree.root, 'a1')).toBeNull();
    expect(s.selectedNodeId).toBe('r');

    expect(s.deleteNode('r')).toBe(false);
  });

  it('moveNode 变更父节点并禁止循环移动（禁止移到自身或自身后代下）', () => {
    expect(useMapStore.getState().moveNode('a', 'a1')).toBe(false);
    expect(useMapStore.getState().moveNode('r', 'a')).toBe(false);
    expect(useMapStore.getState().moveNode('a', 'a1', 0)).toBe(false);

    expect(useMapStore.getState().moveNode('b', 'a1', 0)).toBe(true);
    expect(findParent(useMapStore.getState().tree.root, 'b')?.id).toBe('a1');
    // 从父分支 a 中移到另一个分支 a1 下后，再把 b 移到 a 下
    expect(useMapStore.getState().moveNode('b', 'a', 0)).toBe(true);
    const root = useMapStore.getState().tree.root;
    expect(findParent(root, 'b')?.id).toBe('a');
    expect(findNode(root, 'a')!.children[0].id).toBe('b');
  });

  it('reorderNode 上移/下移调整同级顺序', () => {
    expect(useMapStore.getState().reorderNode('a', 'up')).toBe(false);
    expect(useMapStore.getState().reorderNode('b', 'up')).toBe(true);
    expect(useMapStore.getState().tree.root.children.map((c) => c.id)).toEqual(['b', 'a']);
    expect(useMapStore.getState().reorderNode('b', 'down')).toBe(true);
    expect(useMapStore.getState().tree.root.children.map((c) => c.id)).toEqual(['a', 'b']);
  });

  it('updateNode 修改文本/回答/选项、清除回答及建议选项回填', () => {
    useMapStore.getState().updateNode('a1', { answer: '选项一' });
    expect(findNode(useMapStore.getState().tree.root, 'a1')?.answer).toBe('选项一');
    useMapStore.getState().updateNode('a1', { answer: '' });
    expect(findNode(useMapStore.getState().tree.root, 'a1')?.answer).toBe('');
  });

  it('undo / redo 恢复增删改移，新增编辑清空 redo 栈', () => {
    const original = JSON.stringify(useMapStore.getState().tree);
    const newId = useMapStore.getState().addChild('a', '临时节点')!;
    expect(findNode(useMapStore.getState().tree.root, newId)).not.toBeNull();

    expect(useMapStore.getState().undo()).toBe(true);
    expect(JSON.stringify(useMapStore.getState().tree)).toBe(original);
    expect(useMapStore.getState().redoStack).toHaveLength(1);

    expect(useMapStore.getState().redo()).toBe(true);
    expect(findNode(useMapStore.getState().tree.root, newId)).not.toBeNull();

    expect(useMapStore.getState().undo()).toBe(true);
    useMapStore.getState().deleteNode('b');
    expect(useMapStore.getState().redoStack).toHaveLength(0);
    expect(useMapStore.getState().redo()).toBe(false);
  });

  it('撤销栈上限不超过 50', () => {
    for (let i = 0; i < 65; i += 1) {
      useMapStore.getState().addChild('a', `节点 ${i}`);
    }
    expect(useMapStore.getState().undoStack.length).toBeLessThanOrEqual(50);
    expect(useMapStore.getState().undoStack).toHaveLength(50);
  });

  it('连续文本输入合并为一次撤销记录', () => {
    useMapStore.getState().updateNode('b', { text: '备' });
    useMapStore.getState().updateNode('b', { text: '备注' });
    useMapStore.getState().updateNode('b', { text: '备注文字' });
    expect(useMapStore.getState().undoStack).toHaveLength(1);
    useMapStore.getState().undo();
    expect(findNode(useMapStore.getState().tree.root, 'b')?.text).toBe('分支 B');
  });

  it('saveDraft 成功更新 base_rev 并清除 dirty，409 进入 conflict 保留本地树', async () => {
    useMapStore.getState().updateNode('b', { text: '本地新文本' });
    const putOk = vi.fn().mockResolvedValue({ draft_rev: 6, has_unpublished_changes: true, open_questions: 1 });
    const okRes = await useMapStore.getState().saveDraft({ putFn: putOk });
    expect(okRes.ok).toBe(true);
    expect(useMapStore.getState().base_rev).toBe(6);
    expect(useMapStore.getState().dirty).toBe(false);
    expect(useMapStore.getState().saveState).toBe('saved');

    useMapStore.getState().updateNode('b', { text: '本地冲突文本' });
    const put409 = vi.fn().mockRejectedValue(new ApiError('导图已被其他方修改', 409, { draft_rev: 9 }));
    const conflictRes = await useMapStore.getState().saveDraft({ force: true, putFn: put409 });
    expect(conflictRes.ok).toBe(false);
    expect(useMapStore.getState().saveState).toBe('conflict');
    expect(useMapStore.getState().conflictActive).toBe(true);
    expect(findNode(useMapStore.getState().tree.root, 'b')?.text).toBe('本地冲突文本');
  });

  it('applyMeta：服务端 draft_rev 超前时按本地 dirty 决定自动重载或冲突', () => {
    const action1 = useMapStore.getState().applyMeta({
      draft_rev: 8,
      latest_minor: 0,
      open_questions: 1,
      has_unpublished_changes: true,
    });
    expect(action1).toBe('reload');

    useMapStore.getState().updateNode('b', { text: '未保存编辑' });
    const action2 = useMapStore.getState().applyMeta({
      draft_rev: 8,
      latest_minor: 1,
      open_questions: 0,
      has_unpublished_changes: false,
    });
    expect(action2).toBe('conflict');
    expect(useMapStore.getState().saveState).toBe('conflict');
    expect(useMapStore.getState().newVersionAvailable).toBe('v1.1');
  });

  it('overwriteWithLocal 以服务端最新 draft_rev 覆盖保存本地修改', async () => {
    useMapStore.getState().markConflict('导图已被其他方修改', 8);
    useMapStore.getState().updateNode('b', { text: '我要保留的内容' });
    const getMetaFn = vi.fn().mockResolvedValue({ draft_rev: 10 });
    const putFn = vi.fn().mockResolvedValue({ draft_rev: 11, has_unpublished_changes: true, open_questions: 0 });

    const res = await useMapStore.getState().overwriteWithLocal({ getMetaFn, putFn });
    expect(res.ok).toBe(true);
    const s = useMapStore.getState();
    expect(s.base_rev).toBe(11);
    expect(s.dirty).toBe(false);
    expect(s.saveState).toBe('saved');
    expect(s.conflictActive).toBe(false);
    expect(findNode(s.tree.root, 'b')?.text).toBe('我要保留的内容');
  });
});
