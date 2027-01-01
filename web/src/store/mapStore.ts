import { create } from 'zustand';
import type {
  MapInfo,
  MapMeta,
  MapResponse,
  MindNode,
  NodeType,
  SaveState,
  TreeData,
} from '../types';
import {
  canMoveNode,
  cloneTree,
  createNodeId,
  findNode,
  findParent,
  findPathIds,
  getDescendantIds,
  insertChildImmutable,
  moveNodeImmutable,
  normalizeTree,
  removeNodeImmutable,
  updateNodeImmutable,
} from '../lib/tree';
import { decideMetaSync, overwriteDraftRequest, saveDraftRequest, type SaveDraftResult } from '../lib/sync';
import { apiFetch } from '../lib/api';

const MAX_HISTORY = 50;
const COALESCE_MS = 800;

export interface MapStoreState {
  mapId: string | null;
  projectId: string | null;
  major: number;
  /** 导图自己的标题，可编辑；为空表示继承项目标题 */
  title: string;
  /** 项目标题，title 为空时的有效标题 */
  projectTitle: string;
  nextVersion: string;
  latestMinor: number | null;
  hasUnpublishedChanges: boolean;
  openQuestions: number;

  tree: TreeData;
  base_rev: number;
  dirty: boolean;
  saveState: SaveState;
  saveError: string | null;
  conflictDraftRev: number | null;
  conflictActive: boolean;
  newVersionAvailable: string | null;
  lastSavedAt: string | null;
  localVersion: number;

  undoStack: TreeData[];
  redoStack: TreeData[];
  selectedNodeId: string | null;
  collapsedIds: string[];
  editingNodeId: string | null;

  loadMapData: (data: { map: MapInfo; draft: TreeData }, options?: { preserveView?: boolean }) => void;
  setSelectedNode: (id: string | null) => void;
  setEditingNode: (id: string | null) => void;
  setTitle: (title: string) => void;
  toggleCollapse: (id: string) => void;
  expandAll: () => void;
  collapseAll: () => void;
  expandAncestors: (id: string) => void;

  addChild: (parentId: string, text?: string, type?: NodeType) => string | null;
  addSibling: (nodeId: string, text?: string) => string | null;
  updateNode: (id: string, patch: Partial<MindNode>) => void;
  deleteNode: (id: string) => boolean;
  moveNode: (nodeId: string, newParentId: string, index?: number) => boolean;
  reorderNode: (nodeId: string, direction: 'up' | 'down') => boolean;

  undo: () => boolean;
  redo: () => boolean;

  applyMeta: (meta: MapMeta) => 'none' | 'reload' | 'conflict';
  clearNewVersionNotice: () => void;
  dismissConflictNotice: () => void;

  markSaving: () => void;
  markSaveSuccess: (
    draftRev: number,
    extra?: { hasUnpublishedChanges?: boolean; openQuestions?: number },
    expectedLocalVersion?: number,
  ) => void;
  markSaveError: (message: string) => void;
  markConflict: (message?: string, draftRev?: number | null) => void;

  saveDraft: (opts?: { mapId?: string; force?: boolean; putFn?: Parameters<typeof saveDraftRequest>[0]['putFn'] }) => Promise<SaveDraftResult>;
  reloadFromServer: (opts?: { mapId?: string; getFn?: (mapId: string) => Promise<MapResponse> }) => Promise<MapResponse>;
  overwriteWithLocal: (opts?: { mapId?: string; getMetaFn?: Parameters<typeof overwriteDraftRequest>[0]['getMetaFn']; putFn?: Parameters<typeof overwriteDraftRequest>[0]['putFn'] }) => Promise<SaveDraftResult>;
}

function defaultTextForType(type: NodeType): string {
  switch (type) {
    case 'question':
      return '新问题';
    case 'decision':
      return '新决策';
    case 'note':
      return '新备注';
    default:
      return '新主题';
  }
}

function makeNode(type: NodeType, text?: string): MindNode {
  const node: MindNode = {
    id: createNodeId(),
    type,
    text: text !== undefined && text !== '' ? text : defaultTextForType(type),
    note: '',
    children: [],
  };
  if (type === 'question') {
    node.answer = '';
    node.options = [];
  }
  return node;
}

interface HistoryMeta {
  key: string | null;
  time: number;
}

let historyMeta: HistoryMeta = { key: null, time: 0 };

function pushUndoSnapshot(stack: TreeData[], snapshot: TreeData, coalesceKey: string | null): TreeData[] {
  const now = Date.now();
  if (coalesceKey && historyMeta.key === coalesceKey && now - historyMeta.time < COALESCE_MS) {
    historyMeta = { key: coalesceKey, time: now };
    return stack;
  }
  historyMeta = { key: coalesceKey, time: now };
  return [...stack.slice(-(MAX_HISTORY - 1)), snapshot];
}

function selectionAfterTreeChange(root: MindNode, currentSelected: string | null): string {
  if (currentSelected && findNode(root, currentSelected)) return currentSelected;
  return root.id;
}

export const useMapStore = create<MapStoreState>((set, get) => ({
  mapId: null,
  projectId: null,
  major: 1,
  title: '',
  projectTitle: '',
  nextVersion: 'v1.0',
  latestMinor: null,
  hasUnpublishedChanges: false,
  openQuestions: 0,

  tree: { root: { id: 'root', type: 'topic', text: '', note: '', children: [] } },
  base_rev: 0,
  dirty: false,
  saveState: 'saved',
  saveError: null,
  conflictDraftRev: null,
  conflictActive: false,
  newVersionAvailable: null,
  lastSavedAt: null,
  localVersion: 0,

  undoStack: [],
  redoStack: [],
  selectedNodeId: null,
  collapsedIds: [],
  editingNodeId: null,

  loadMapData: (data, options) => {
    const normalized = normalizeTree(data.draft);
    const prev = get();
    const preserve = options?.preserveView !== false;
    const allIds = new Set<string>();
    const collect = (n: MindNode) => {
      allIds.add(n.id);
      n.children.forEach(collect);
    };
    collect(normalized.root);
    historyMeta = { key: null, time: 0 };

    set((state) => ({
      mapId: data.map.id,
      projectId: data.map.project_id,
      major: data.map.major,
      title: data.map.own_title ?? '',
      projectTitle: data.map.project_name ?? '',
      nextVersion: data.map.next_version,
      latestMinor: data.map.latest_minor,
      hasUnpublishedChanges: data.map.has_unpublished_changes,
      openQuestions: data.map.open_questions,
      tree: normalized,
      base_rev: data.map.draft_rev,
      dirty: false,
      saveState: 'saved',
      saveError: null,
      conflictDraftRev: null,
      conflictActive: false,
      newVersionAvailable: null,
      lastSavedAt: null,
      localVersion: state.localVersion + 1,
      undoStack: [],
      redoStack: [],
      selectedNodeId:
        preserve && prev.selectedNodeId && allIds.has(prev.selectedNodeId)
          ? prev.selectedNodeId
          : normalized.root.id,
      collapsedIds: preserve ? state.collapsedIds.filter((id) => allIds.has(id)) : [],
      editingNodeId: null,
    }));
  },

  setSelectedNode: (id) => set((state) => ({ selectedNodeId: id, editingNodeId: state.editingNodeId === id ? state.editingNodeId : null })),
  setEditingNode: (id) => set({ editingNodeId: id }),

  setTitle: (title) =>
    set((state) => ({
      title,
      dirty: true,
      localVersion: state.localVersion + 1,
    })),

  toggleCollapse: (id) =>
    set((state) => {
      const node = findNode(state.tree.root, id);
      if (!node || !(node.children || []).length) return state;
      const exists = state.collapsedIds.includes(id);
      return {
        collapsedIds: exists ? state.collapsedIds.filter((c) => c !== id) : [...state.collapsedIds, id],
      };
    }),

  expandAll: () => set({ collapsedIds: [] }),

  collapseAll: () =>
    set((state) => {
      const ids: string[] = [];
      const walk = (n: MindNode) => {
        if (n.id !== state.tree.root.id && (n.children || []).length > 0) ids.push(n.id);
        n.children.forEach(walk);
      };
      walk(state.tree.root);
      return { collapsedIds: ids };
    }),

  expandAncestors: (id) =>
    set((state) => {
      const path = findPathIds(state.tree.root, id);
      if (!path || path.length <= 1) return state;
      const ancestors = new Set(path.slice(0, -1));
      const nextCollapsed = state.collapsedIds.filter((c) => !ancestors.has(c));
      return nextCollapsed.length === state.collapsedIds.length ? state : { collapsedIds: nextCollapsed };
    }),

  addChild: (parentId, text, type = 'topic') => {
    const s = get();
    const parent = findNode(s.tree.root, parentId);
    if (!parent) return null;
    const node = makeNode(type, text);
    const nextTree: TreeData = { root: insertChildImmutable(s.tree.root, parentId, node) };
    historyMeta = { key: null, time: 0 };
    set((state) => ({
      tree: nextTree,
      dirty: true,
      localVersion: state.localVersion + 1,
      undoStack: pushUndoSnapshot(state.undoStack, cloneTree(state.tree), null),
      redoStack: [],
      selectedNodeId: node.id,
      collapsedIds: state.collapsedIds.filter((id) => id !== parentId),
    }));
    return node.id;
  },

  addSibling: (nodeId, text) => {
    const s = get();
    if (nodeId === s.tree.root.id) return null;
    const parent = findParent(s.tree.root, nodeId);
    const target = findNode(s.tree.root, nodeId);
    if (!parent || !target) return null;
    const idx = (parent.children || []).findIndex((c) => c.id === nodeId);
    if (idx === -1) return null;
    const node = makeNode(target.type, text);
    const nextTree: TreeData = {
      root: insertChildImmutable(s.tree.root, parent.id, node, idx + 1),
    };
    historyMeta = { key: null, time: 0 };
    set((state) => ({
      tree: nextTree,
      dirty: true,
      localVersion: state.localVersion + 1,
      undoStack: pushUndoSnapshot(state.undoStack, cloneTree(state.tree), null),
      redoStack: [],
      selectedNodeId: node.id,
    }));
    return node.id;
  },

  updateNode: (id, patch) => {
    const s = get();
    const existing = findNode(s.tree.root, id);
    if (!existing) return;
    const structural = 'type' in patch || 'children' in patch || 'options' in patch;
    const coalesceKey = structural ? null : `update:${id}:${Object.keys(patch).sort().join(',')}`;
    const nextRoot = updateNodeImmutable(s.tree.root, id, patch);
    if (nextRoot === s.tree.root) return;
    set((state) => ({
      tree: { root: nextRoot },
      dirty: true,
      localVersion: state.localVersion + 1,
      undoStack: pushUndoSnapshot(state.undoStack, cloneTree(state.tree), coalesceKey),
      redoStack: [],
    }));
  },

  deleteNode: (id) => {
    const s = get();
    if (id === s.tree.root.id) return false;
    const { root: nextRoot, removed, parentId } = removeNodeImmutable(s.tree.root, id);
    if (!removed || !parentId) return false;
    const descendants = new Set([removed.id, ...getDescendantIds(removed)]);
    historyMeta = { key: null, time: 0 };
    set((state) => ({
      tree: { root: nextRoot },
      dirty: true,
      localVersion: state.localVersion + 1,
      undoStack: pushUndoSnapshot(state.undoStack, cloneTree(state.tree), null),
      redoStack: [],
      selectedNodeId:
        state.selectedNodeId && descendants.has(state.selectedNodeId) ? parentId : state.selectedNodeId,
      editingNodeId: state.editingNodeId && descendants.has(state.editingNodeId) ? null : state.editingNodeId,
    }));
    return true;
  },

  moveNode: (nodeId, newParentId, index) => {
    const s = get();
    if (!canMoveNode(s.tree.root, nodeId, newParentId)) return false;
    const currentParent = findParent(s.tree.root, nodeId);
    const targetParent = findNode(s.tree.root, newParentId);
    if (!currentParent || !targetParent) return false;
    const currentIdx = currentParent.children.findIndex((c) => c.id === nodeId);
    if (currentParent.id === newParentId && index !== undefined) {
      // 目标下标按“移动后的 children 数组”解释
      if (currentIdx === index) return false;
    }
    if (index === undefined && currentParent.id === newParentId) {
      if (currentIdx === currentParent.children.length - 1) return false;
    }

    const nextRoot = moveNodeImmutable(s.tree.root, nodeId, newParentId, index);
    if (nextRoot === s.tree.root) return false;
    historyMeta = { key: null, time: 0 };
    set((state) => ({
      tree: { root: nextRoot },
      dirty: true,
      localVersion: state.localVersion + 1,
      undoStack: pushUndoSnapshot(state.undoStack, cloneTree(state.tree), null),
      redoStack: [],
    }));
    return true;
  },

  reorderNode: (nodeId, direction) => {
    const s = get();
    if (nodeId === s.tree.root.id) return false;
    const parent = findParent(s.tree.root, nodeId);
    if (!parent) return false;
    const idx = parent.children.findIndex((c) => c.id === nodeId);
    const targetIdx = direction === 'up' ? idx - 1 : idx + 1;
    if (idx === -1 || targetIdx < 0 || targetIdx >= parent.children.length) return false;
    return get().moveNode(nodeId, parent.id, targetIdx);
  },

  undo: () => {
    const s = get();
    if (!s.undoStack.length) return false;
    const prevTree = s.undoStack[s.undoStack.length - 1];
    historyMeta = { key: null, time: 0 };
    set((state) => ({
      tree: prevTree,
      undoStack: state.undoStack.slice(0, -1),
      redoStack: [...state.redoStack.slice(-(MAX_HISTORY - 1)), cloneTree(state.tree)],
      dirty: true,
      localVersion: state.localVersion + 1,
      selectedNodeId: selectionAfterTreeChange(prevTree.root, state.selectedNodeId),
      editingNodeId: null,
    }));
    return true;
  },

  redo: () => {
    const s = get();
    if (!s.redoStack.length) return false;
    const nextTree = s.redoStack[s.redoStack.length - 1];
    historyMeta = { key: null, time: 0 };
    set((state) => ({
      tree: nextTree,
      undoStack: [...state.undoStack.slice(-(MAX_HISTORY - 1)), cloneTree(state.tree)],
      redoStack: state.redoStack.slice(0, -1),
      dirty: true,
      localVersion: state.localVersion + 1,
      selectedNodeId: selectionAfterTreeChange(nextTree.root, state.selectedNodeId),
      editingNodeId: null,
    }));
    return true;
  },

  applyMeta: (meta) => {
    const s = get();
    const decision = decideMetaSync({
      localBaseRev: s.base_rev,
      serverDraftRev: meta.draft_rev,
      dirty: s.dirty,
      saveState: s.saveState,
      localLatestMinor: s.latestMinor,
      serverLatestMinor: meta.latest_minor,
    });
    if (decision.action === 'conflict' && s.saveState !== 'conflict') {
      set({
        saveState: 'conflict',
        conflictActive: true,
        conflictDraftRev: meta.draft_rev,
        saveError: '导图已被其他方修改',
      });
    } else if (s.conflictActive && meta.draft_rev > s.base_rev) {
      set({ conflictDraftRev: meta.draft_rev });
    }
    if (decision.newPublishedVersion) {
      set({
        newVersionAvailable: `v${s.major}.${meta.latest_minor}`,
        hasUnpublishedChanges: meta.has_unpublished_changes,
        openQuestions: meta.open_questions,
      });
    } else if (!s.dirty) {
      set({ hasUnpublishedChanges: meta.has_unpublished_changes, openQuestions: meta.open_questions });
    }
    return decision.action;
  },

  clearNewVersionNotice: () => set({ newVersionAvailable: null }),
  dismissConflictNotice: () => set({ saveError: null }),

  markSaving: () => set({ saveState: 'saving', saveError: null }),

  markSaveSuccess: (draftRev, extra, expectedLocalVersion) =>
    set((state) => {
      const stillDirty =
        expectedLocalVersion !== undefined && state.localVersion !== expectedLocalVersion;
      return {
        base_rev: draftRev,
        dirty: stillDirty,
        saveState: 'saved',
        saveError: null,
        conflictActive: false,
        conflictDraftRev: null,
        hasUnpublishedChanges:
          extra?.hasUnpublishedChanges !== undefined
            ? extra.hasUnpublishedChanges
            : state.hasUnpublishedChanges,
        openQuestions: extra?.openQuestions !== undefined ? extra.openQuestions : state.openQuestions,
        lastSavedAt: new Date().toISOString(),
      };
    }),

  markSaveError: (message) => set({ saveState: 'error', saveError: message }),

  markConflict: (message, draftRev) =>
    set((state) => ({
      saveState: 'conflict',
      saveError: message || '导图已被其他方修改',
      conflictActive: true,
      conflictDraftRev: draftRev !== undefined ? draftRev : state.conflictDraftRev,
      dirty: true,
    })),

  saveDraft: async (opts) => {
    const s = get();
    const mapId = opts?.mapId ?? s.mapId;
    if (!mapId) return { ok: false, kind: 'error', message: '未加载导图', draftRev: null };
    if (s.saveState === 'conflict' && !opts?.force) {
      return {
        ok: false,
        kind: 'conflict',
        message: s.saveError || '导图已被其他方修改',
        draftRev: s.conflictDraftRev,
      };
    }
    if (!s.dirty && !opts?.force) {
      return {
        ok: true,
        draftRev: s.base_rev,
        hasUnpublishedChanges: s.hasUnpublishedChanges,
        openQuestions: s.openQuestions,
      };
    }

    const snapshotTree = cloneTree(s.tree);
    const snapshotVersion = s.localVersion;
    const snapshotTitle = s.title;
    s.markSaving();

    const result = await saveDraftRequest({
      mapId,
      tree: snapshotTree,
      baseRev: s.base_rev,
      title: snapshotTitle,
      putFn: opts?.putFn,
    });

    if (result.ok) {
      get().markSaveSuccess(
        result.draftRev,
        { hasUnpublishedChanges: result.hasUnpublishedChanges, openQuestions: result.openQuestions },
        snapshotVersion,
      );
    } else if (result.kind === 'conflict') {
      get().markConflict(result.message, result.draftRev);
    } else {
      get().markSaveError(result.message);
    }
    return result;
  },

  reloadFromServer: async (opts) => {
    const mapId = opts?.mapId ?? get().mapId;
    if (!mapId) throw new Error('未加载导图');
    const data = opts?.getFn
      ? await opts.getFn(mapId)
      : await apiFetch<MapResponse>(`/api/maps/${mapId}`);
    get().loadMapData(data, { preserveView: true });
    return data;
  },

  overwriteWithLocal: async (opts) => {
    const s = get();
    const mapId = opts?.mapId ?? s.mapId;
    if (!mapId) return { ok: false, kind: 'error', message: '未加载导图', draftRev: null };

    const result = await overwriteDraftRequest({
      mapId,
      tree: cloneTree(s.tree),
      title: s.title,
      getMetaFn: opts?.getMetaFn,
      putFn: opts?.putFn,
    });

    if (result.ok) {
      get().markSaveSuccess(
        result.draftRev,
        {
          hasUnpublishedChanges: result.hasUnpublishedChanges,
          openQuestions: result.openQuestions,
        },
        s.localVersion,
      );
    } else if (result.kind === 'conflict') {
      get().markConflict(result.message, result.draftRev);
    } else {
      get().markSaveError(result.message);
    }
    return result;
  },
}));
