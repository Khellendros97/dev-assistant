import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Background,
  Controls,
  MiniMap,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  type Edge,
  type NodeChangeset,
  type NodeMouseHandler,
  type NodeTypes,
  type OnNodeDrag,
} from '@xyflow/react';
import {
  AlertTriangle,
  CornerDownRight,
  Eye,
  GitCompare,
  History,
  Loader2,
  Maximize2,
  PanelRightClose,
  Plus,
  Redo2,
  RefreshCw,
  Save,
  Send,
  Trash2,
  Undo2,
  X,
} from 'lucide-react';
import { apiFetch, getErrorMessage } from '../../lib/api';
import { NODE_HEIGHT, NODE_WIDTH, computeTreeLayout } from '../../lib/layout';
import { canMoveNode, findNode, findParent } from '../../lib/tree';
import { changeKindLabel } from '../../lib/diff';
import { fetchActiveDiffView, findPreviousMinor, type ActiveDiffView } from '../../lib/mapDiff';
import type { ChangeItem, MapResponse, MindNode, Revision } from '../../types';
import { MindNodeCard, type MindFlowNode } from '../editor/MindNodeCard';
import { NodeDetailPanel } from '../editor/NodeDetailPanel';
import { PublishDialog } from '../editor/PublishDialog';
import { DIFF_VISUAL, TYPE_VISUAL } from '../editor/nodeTypeConfig';
import { VersionView } from '../VersionView';
import { Badge, ErrorState, LoadingState } from '../ui/StateViews';
import { SummaryChips } from '../ui/SummaryChips';
import { MarkdownView } from '../ui/MarkdownView';
import { Dialog } from '../ui/Dialog';
import { ConfirmDialog } from '../ui/ConfirmDialog';
import { toast } from '../../store/toastStore';
import { useMapStore } from '../../store/mapStore';

const nodeTypes: NodeTypes = { mindNode: MindNodeCard };

function countDescendants(node: MindNode): number {
  let sum = 0;
  for (const c of node.children || []) {
    sum += 1 + countDescendants(c);
  }
  return sum;
}

function isTypingTarget(target: EventTarget | null): boolean {
  if (!target || !(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  if (target.isContentEditable) return true;
  return Boolean(target.closest('[contenteditable="true"]'));
}

function overlapArea(a: { x: number; y: number }, b: { x: number; y: number }): number {
  const w = Math.max(0, Math.min(a.x + NODE_WIDTH, b.x + NODE_WIDTH) - Math.max(a.x, b.x));
  const h = Math.max(0, Math.min(a.y + NODE_HEIGHT, b.y + NODE_HEIGHT) - Math.max(a.y, b.y));
  return w * h;
}

function formatChangeValue(v: unknown): string {
  if (v === null || v === undefined || v === '') return '（空）';
  if (Array.isArray(v)) return v.map((x) => String(x)).join(' / ') || '（空）';
  return typeof v === 'string' ? v : JSON.stringify(v);
}

function describeChangeLine(c: ChangeItem): string {
  switch (c.kind) {
    case 'text_changed':
      return `文本：「${formatChangeValue(c.old)}」→「${formatChangeValue(c.new)}」`;
    case 'answer_set':
      return `回答了问题：${formatChangeValue(c.new)}`;
    case 'answer_changed':
      return `修改回答：「${formatChangeValue(c.old)}」→「${formatChangeValue(c.new)}」`;
    case 'type_changed':
      return `类型变更：${formatChangeValue(c.old)} → ${formatChangeValue(c.new)}`;
    case 'note_changed':
      return '备注发生变化';
    case 'options_changed':
      return '建议选项发生变化';
    case 'node_moved':
      return '移动了位置或父节点';
    default:
      return changeKindLabel(c.kind);
  }
}

export interface ShareMapWorkspaceProps {
  base: string;
  mapId: string;
  canWrite: boolean;
  onMapDeleted: (deletedMapId: string) => void;
  onOpenCreateMap?: () => void;
  onLinkInvalid?: (err: unknown) => boolean;
}

export function ShareMapWorkspace(props: ShareMapWorkspaceProps) {
  return (
    <ReactFlowProvider>
      <ShareMapWorkspaceInner {...props} />
    </ReactFlowProvider>
  );
}

function ShareMapWorkspaceInner({
  base,
  mapId,
  canWrite,
  onMapDeleted,
  onOpenCreateMap,
  onLinkInvalid,
}: ShareMapWorkspaceProps) {
  const { fitView, getIntersectingNodes } = useReactFlow<MindFlowNode>();

  const mapBasePath = useMemo(() => `${base}/maps/${encodeURIComponent(mapId)}`, [base, mapId]);

  // ---- store 订阅 ----
  const title = useMapStore((s) => s.title);
  const projectTitle = useMapStore((s) => s.projectTitle);
  const root = useMapStore((s) => s.tree.root);
  const dirty = useMapStore((s) => s.dirty);
  const saveState = useMapStore((s) => s.saveState);
  const saveError = useMapStore((s) => s.saveError);
  const conflictActive = useMapStore((s) => s.conflictActive);
  const conflictDraftRev = useMapStore((s) => s.conflictDraftRev);
  const nextVersion = useMapStore((s) => s.nextVersion);
  const latestMinor = useMapStore((s) => s.latestMinor);
  const major = useMapStore((s) => s.major);
  const hasUnpublishedChanges = useMapStore((s) => s.hasUnpublishedChanges);
  const openQuestions = useMapStore((s) => s.openQuestions);
  const selectedNodeId = useMapStore((s) => s.selectedNodeId);
  const collapsedIds = useMapStore((s) => s.collapsedIds);
  const editingNodeId = useMapStore((s) => s.editingNodeId);
  const undoCount = useMapStore((s) => s.undoStack.length);
  const redoCount = useMapStore((s) => s.redoStack.length);

  // ---- 本地状态 ----
  const [mapProjectId, setMapProjectId] = useState('');
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [reloadNonce, setReloadNonce] = useState(0);
  const [detailOpen, setDetailOpen] = useState(true);
  const [dropTargetId, setDropTargetId] = useState<string | null>(null);
  const [publishOpen, setPublishOpen] = useState(false);
  const [deleteMapOpen, setDeleteMapOpen] = useState(false);
  const [deleteBusy, setDeleteBusy] = useState(false);
  const [overwriteConfirmOpen, setOverwriteConfirmOpen] = useState(false);
  const [conflictBusy, setConflictBusy] = useState(false);

  const [versionsDrawerOpen, setVersionsDrawerOpen] = useState(false);
  const [selectedVersionMinor, setSelectedVersionMinor] = useState<number | null>(null);
  const [revisions, setRevisions] = useState<Revision[]>([]);
  const [activeDiff, setActiveDiff] = useState<ActiveDiffView | null>(null);
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffError, setDiffError] = useState<string | null>(null);
  const [diffChangelogOpen, setDiffChangelogOpen] = useState(false);

  // refs 避免闭包过期
  const dirtyRef = useRef(dirty);
  dirtyRef.current = dirty;
  const saveStateRef = useRef(saveState);
  saveStateRef.current = saveState;
  const editingNodeRef = useRef(editingNodeId);
  editingNodeRef.current = editingNodeId;
  const activeDiffRef = useRef(activeDiff);
  activeDiffRef.current = activeDiff;
  const mapIdRef = useRef(mapId);
  mapIdRef.current = mapId;
  const canWriteRef = useRef(canWrite);
  canWriteRef.current = canWrite;
  const dropTargetRef = useRef<string | null>(null);
  dropTargetRef.current = dropTargetId;
  const draggingRef = useRef(false);

  // ---- 分享侧接口适配 ----
  const getViewFn = useCallback(
    async (mid: string): Promise<MapResponse> => {
      return apiFetch<MapResponse>(`${base}/maps/${encodeURIComponent(mid)}/view`);
    },
    [base],
  );

  const putDraftFn = useCallback(
    async (_ignoredPath: string, init?: { method?: string; body?: unknown }) => {
      return apiFetch(`${mapBasePath}/draft`, {
        method: init?.method || 'PUT',
        body: init?.body,
      });
    },
    [mapBasePath],
  );

  const getMetaFn = useCallback(
    async (mid: string) => {
      const res = await getViewFn(mid);
      return {
        draft_rev: res.map.draft_rev,
        latest_minor: res.map.latest_minor,
        latest_published_at: res.map.latest_published_at,
        open_questions: res.map.open_questions,
        has_unpublished_changes: res.map.has_unpublished_changes,
      };
    },
    [getViewFn],
  );

  const loadRevisionsList = useCallback(async (): Promise<Revision[]> => {
    try {
      const res = await apiFetch<{ revisions: Revision[] }>(`${mapBasePath}/revisions`);
      const list = res.revisions || [];
      setRevisions(list);
      return list;
    } catch {
      return [];
    }
  }, [mapBasePath]);

  // ---- 首次加载与切换导图 ----
  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError(null);
    setActiveDiff(null);
    setVersionsDrawerOpen(false);
    setPublishOpen(false);
    void (async () => {
      try {
        const res = await getViewFn(mapId);
        if (cancelled) return;
        setMapProjectId(res.map.project_id);
        useMapStore.getState().loadMapData({ map: res.map, draft: res.draft }, { preserveView: false });
        setDetailOpen(true);
        window.setTimeout(() => {
          void fitView({ padding: 0.2, maxZoom: 1.05, duration: 350 });
        }, 80);
      } catch (err) {
        if (cancelled) return;
        if (onLinkInvalid?.(err)) return;
        setLoadError(getErrorMessage(err, '加载导图失败'));
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    void loadRevisionsList();
    return () => {
      cancelled = true;
    };
  }, [mapId, getViewFn, loadRevisionsList, fitView, reloadNonce, onLinkInvalid]);

  // 离开工作区时清理 editing 状态，避免下次进入残留
  useEffect(() => {
    return () => {
      useMapStore.getState().setEditingNode(null);
    };
  }, [mapId]);

  const currentVersionLabel = latestMinor === null ? '尚未发布' : `v${major}.${latestMinor}`;

  // ---- 保存 / 冲突 ----
  const handleSaveDraft = useCallback(async (): Promise<boolean> => {
    if (!canWriteRef.current) return false;
    if (activeDiffRef.current) return false;
    const st = useMapStore.getState();
    if (st.saveState === 'saving') return false;
    if (st.saveState === 'conflict') {
      toast.error('存在版本冲突，请先选择重新加载或覆盖');
      return false;
    }
    if (!st.dirty) {
      toast.info('没有需要保存的修改');
      return true;
    }
    const result = await useMapStore.getState().saveDraft({ mapId, putFn: putDraftFn });
    if (result.ok) {
      toast.success('草稿已保存');
      return true;
    }
    if (result.kind === 'conflict') {
      toast.error('导图已被他人修改，发生版本冲突');
      return false;
    }
    toast.error(result.message || '保存草稿失败');
    return false;
  }, [mapId, putDraftFn]);

  const handleReloadLatest = useCallback(async (force = false) => {
    const st = useMapStore.getState();
    if (!force && st.dirty && !window.confirm('重新加载将丢弃本地尚未保存的修改，确定继续吗？')) {
      return;
    }
    setConflictBusy(true);
    try {
      const data = await st.reloadFromServer({ mapId, getFn: getViewFn });
      setMapProjectId(data.map.project_id);
      setActiveDiff(null);
      await loadRevisionsList();
      toast.success('已加载最新草稿');
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      toast.error(getErrorMessage(err, '重新加载失败'));
    } finally {
      setConflictBusy(false);
    }
  }, [mapId, getViewFn, loadRevisionsList, onLinkInvalid]);

  const handleOverwriteWithLocal = useCallback(async () => {
    if (!canWriteRef.current) return;
    setConflictBusy(true);
    try {
      const result = await useMapStore.getState().overwriteWithLocal({
        mapId,
        getMetaFn,
        putFn: putDraftFn,
      });
      if (result.ok) {
        setOverwriteConfirmOpen(false);
        toast.success('已用你的内容覆盖服务端草稿');
      } else {
        toast.error(result.message || '覆盖保存失败，请重试');
      }
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      toast.error(getErrorMessage(err, '覆盖保存失败'));
    } finally {
      setConflictBusy(false);
    }
  }, [mapId, getMetaFn, putDraftFn, onLinkInvalid]);

  const handleOpenPublish = useCallback(async () => {
    if (!canWriteRef.current) return;
    if (activeDiffRef.current) exitDiff();
    if (dirtyRef.current && saveStateRef.current !== 'conflict') {
      const ok = await handleSaveDraft();
      if (!ok) return;
    }
    setPublishOpen(true);
  }, [handleSaveDraft]);

  const handlePublished = useCallback((rev: Revision) => {
    void useMapStore
      .getState()
      .reloadFromServer({ mapId, getFn: getViewFn })
      .catch(() => {
        useMapStore.setState((s) => ({
          latestMinor: Math.max(s.latestMinor ?? -1, rev.minor),
          nextVersion: `v${s.major}.${Math.max(s.latestMinor ?? -1, rev.minor) + 1}`,
          hasUnpublishedChanges: false,
          dirty: false,
          newVersionAvailable: null,
        }));
      });
    void loadRevisionsList();
  }, [mapId, getViewFn, loadRevisionsList]);

  // ---- 删除导图 ----
  async function handleDeleteMap() {
    setDeleteBusy(true);
    try {
      await apiFetch(mapBasePath, { method: 'DELETE' });
      toast.success('导图已删除');
      setDeleteMapOpen(false);
      onMapDeleted(mapId);
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      throw err;
    } finally {
      setDeleteBusy(false);
    }
  }

  // ---- 版本对比 ----
  const runDiff = useCallback(
    async (from: number | null, to: number | 'draft') => {
      if (diffLoading) return;
      setDiffLoading(true);
      setDiffError(null);
      try {
        void loadRevisionsList();
        const m = major || 1;
        const fromLabel = from === null || from < 0 ? '初始（全部新增）' : `v${m}.${from}`;
        const toLabel = to === 'draft' ? '当前草稿' : `v${m}.${to}`;
        const localRoot = useMapStore.getState().tree.root;
        const view = await fetchActiveDiffView({
          mapId,
          from,
          to,
          draftTree: { root: structuredClone(localRoot) },
          fromLabel,
          toLabel,
          basePath: mapBasePath,
        });
        setActiveDiff(view);
        setVersionsDrawerOpen(false);
        setDetailOpen(true);
        useMapStore.getState().setEditingNode(null);
        useMapStore.getState().expandAll();
        window.setTimeout(() => {
          void fitView({ padding: 0.16, duration: 450 });
        }, 100);
      } catch (err) {
        if (onLinkInvalid?.(err)) return;
        const msg = getErrorMessage(err, '获取版本对比失败');
        setDiffError(msg);
        toast.error(msg);
      } finally {
        setDiffLoading(false);
      }
    },
    [diffLoading, loadRevisionsList, major, mapId, mapBasePath, fitView, onLinkInvalid],
  );

  const exitDiff = useCallback(() => {
    setActiveDiff(null);
    setDiffError(null);
    setDiffChangelogOpen(false);
    window.setTimeout(() => {
      void fitView({ padding: 0.2, duration: 350 });
    }, 60);
  }, [fitView]);

  async function handleCompareInEditorFromVersions(minor: number) {
    const revs = (await loadRevisionsList()) || revisions;
    const descMinors = revs.map((r) => r.minor).sort((a, b) => b - a);
    const prev = findPreviousMinor(descMinors, minor);
    await runDiff(prev, minor);
  }

  const handleRestored = useCallback(async () => {
    exitDiff();
    await handleReloadLatest(true);
  }, [exitDiff, handleReloadLatest]);

  // ---- 画布派生节点与边 ----
  const layoutRoot = activeDiff ? activeDiff.viewTree.root : root;

  const layoutNodes = useMemo(() => {
    const result = computeTreeLayout(layoutRoot, { collapsed: collapsedIds });
    return result.items.map((item) => {
      const meta = activeDiff ? activeDiff.metaById.get(item.node.id) : undefined;
      const isCollapsed = !activeDiff && collapsedIds.includes(item.node.id);
      return {
        id: item.node.id,
        type: 'mindNode' as const,
        position: { x: item.x, y: item.y },
        data: {
          mindNode: item.node,
          isRoot: item.node.id === layoutRoot.id,
          hasChildren: (item.node.children?.length || 0) > 0,
          collapsed: isCollapsed,
          hiddenCount: isCollapsed ? countDescendants(item.node) : 0,
          dropTarget: dropTargetId === item.node.id,
          diffStatus: meta?.status ?? null,
          ghost: Boolean(meta?.ghost),
          readOnly: !canWrite || Boolean(activeDiff),
        },
        draggable: canWrite && !activeDiff,
      };
    });
  }, [layoutRoot, activeDiff, collapsedIds, dropTargetId, canWrite]);

  const layoutEdges = useMemo(() => {
    return computeTreeLayout(layoutRoot, { collapsed: collapsedIds }).edges;
  }, [layoutRoot, activeDiff, collapsedIds]);

  const flowEdges = useMemo<Edge[]>(() => {
    return layoutEdges.map((e) => {
      let stroke = '#cbd5e1';
      let animated = false;
      let width = 1.5;
      if (activeDiff) {
        const meta = activeDiff.metaById.get(e.target);
        if (meta) {
          stroke = DIFF_VISUAL[meta.status].edgeColor;
          animated = meta.status !== 'removed';
          width = 2;
        }
      }
      return {
        id: e.id,
        source: e.source,
        target: e.target,
        type: 'default',
        animated,
        style: { stroke, strokeWidth: width },
      };
    });
  }, [layoutEdges, activeDiff]);

  const [flowNodes, setFlowNodes] = useState<MindFlowNode[]>(layoutNodes);
  const layoutNodesRef = useRef(layoutNodes);
  layoutNodesRef.current = layoutNodes;
  useEffect(() => {
    if (!draggingRef.current) {
      setFlowNodes(layoutNodes);
    }
  }, [layoutNodes]);

  const onNodesChange = useCallback((changes: NodeChangeset<MindFlowNode>) => {
    const posChanges = changes.getByType('position').filter((c) => c.position);
    if (posChanges.length) {
      const posMap = new Map(posChanges.map((c) => [c.id, c.position!]));
      setFlowNodes((prev) =>
        prev.map((n) => {
          const pos = posMap.get(n.id);
          return pos ? { ...n, position: { x: pos.x, y: pos.y } } : n;
        }),
      );
    }
  }, []);

  // ---- 画布交互 ----
  const handleNodeClick = useCallback<NodeMouseHandler<MindFlowNode>>((_event, node) => {
    useMapStore.getState().setSelectedNode(node.id);
    setDetailOpen(true);
  }, []);

  const findDropTarget = useCallback(
    (node: MindFlowNode): string | null => {
      const st = useMapStore.getState();
      const candidates = getIntersectingNodes(
        { x: node.position.x, y: node.position.y, width: NODE_WIDTH, height: NODE_HEIGHT },
        true,
      ).filter((n) => n.id !== node.id && canMoveNode(st.tree.root, node.id, n.id));
      if (!candidates.length) return null;
      let best: MindFlowNode | null = null;
      let bestArea = -1;
      for (const c of candidates) {
        const area = overlapArea(node.position, c.position);
        if (area > bestArea) {
          bestArea = area;
          best = c as MindFlowNode;
        }
      }
      return best ? best.id : null;
    },
    [getIntersectingNodes],
  );

  const onNodeDragStart = useCallback(() => {
    if (!canWriteRef.current || activeDiffRef.current) return;
    draggingRef.current = true;
  }, []);

  const onNodeDrag = useCallback<OnNodeDrag<MindFlowNode>>(
    (_event, node) => {
      if (!canWriteRef.current || activeDiffRef.current) return;
      setDropTargetId(findDropTarget(node));
    },
    [findDropTarget],
  );

  const onNodeDragStop = useCallback<OnNodeDrag<MindFlowNode>>(
    (_event, node) => {
      draggingRef.current = false;
      const targetId = dropTargetRef.current;
      setDropTargetId(null);
      if (!canWriteRef.current || activeDiffRef.current || !targetId || targetId === node.id) {
        setFlowNodes(layoutNodesRef.current);
        return;
      }
      const st = useMapStore.getState();
      const curParent = findParent(st.tree.root, node.id);
      if (curParent?.id === targetId) {
        setFlowNodes(layoutNodesRef.current);
        return;
      }
      const ok = st.moveNode(node.id, targetId);
      setFlowNodes(layoutNodesRef.current.map((n) => ({ ...n })));
      if (ok) {
        const targetNode = findNode(useMapStore.getState().tree.root, targetId);
        toast.success(`已移动到「${(targetNode?.text || '').slice(0, 20)}」下`, {
          actions: [{ label: '撤销', onClick: () => { useMapStore.getState().undo(); } }],
        });
      }
    },
    [],
  );

  // ---- 节点操作 ----
  const doAddChild = useCallback(
    (parentId?: string | null) => {
      if (!canWriteRef.current || activeDiffRef.current) return;
      const st = useMapStore.getState();
      const pid = parentId ?? st.selectedNodeId ?? st.tree.root.id;
      const newId = st.addChild(pid);
      if (newId) {
        st.expandAncestors(newId);
        st.setSelectedNode(newId);
        st.setEditingNode(newId);
        setDetailOpen(true);
        window.setTimeout(() => {
          void fitView({ nodes: [{ id: newId }], padding: 0.5, duration: 300, maxZoom: 1.2, minZoom: 0.5 });
        }, 60);
      }
    },
    [fitView],
  );

  const doAddSibling = useCallback(() => {
    if (!canWriteRef.current || activeDiffRef.current) return;
    const st = useMapStore.getState();
    const sid = st.selectedNodeId;
    if (!sid || sid === st.tree.root.id) {
      toast.info('根节点没有同级节点，请添加子节点');
      doAddChild(st.tree.root.id);
      return;
    }
    const newId = st.addSibling(sid);
    if (newId) {
      st.setSelectedNode(newId);
      st.setEditingNode(newId);
      setDetailOpen(true);
    }
  }, [doAddChild]);

  const doDeleteNode = useCallback((id?: string | null) => {
    if (!canWriteRef.current || activeDiffRef.current) return;
    const st = useMapStore.getState();
    const targetId = id ?? st.selectedNodeId;
    if (!targetId || targetId === st.tree.root.id) {
      if (targetId === st.tree.root.id) toast.info('根节点不可删除');
      return;
    }
    const target = findNode(st.tree.root, targetId);
    const ok = st.deleteNode(targetId);
    if (ok) {
      toast.info(`已删除「${(target?.text || '节点').slice(0, 20)}」`, {
        actions: [{ label: '撤销', onClick: () => { useMapStore.getState().undo(); } }],
      });
    }
  }, []);

  const doUndo = useCallback(() => {
    if (!canWriteRef.current || activeDiffRef.current) return;
    useMapStore.getState().undo();
  }, []);

  const doRedo = useCallback(() => {
    if (!canWriteRef.current || activeDiffRef.current) return;
    useMapStore.getState().redo();
  }, []);

  // ---- 键盘快捷键 ----
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!mapIdRef.current) return;
      const mod = e.metaKey || e.ctrlKey;
      if (e.key === 'Escape' && activeDiffRef.current && !document.querySelector('[role="dialog"]')) {
        exitDiff();
        return;
      }
      if (!canWriteRef.current) return;
      const typing = isTypingTarget(e.target) || Boolean(editingNodeRef.current);
      if (mod && e.key.toLowerCase() === 's' && !typing && !document.querySelector('[role="dialog"]')) {
        e.preventDefault();
        void handleSaveDraft();
        return;
      }
      if (typing || document.querySelector('[role="dialog"]') || activeDiffRef.current) return;
      if (mod && e.key.toLowerCase() === 'z') {
        e.preventDefault();
        if (e.shiftKey) doRedo();
        else doUndo();
      } else if (e.key === 'Tab') {
        e.preventDefault();
        doAddChild();
      } else if (e.key === 'Enter') {
        e.preventDefault();
        doAddSibling();
      } else if (e.key === 'Delete' || e.key === 'Backspace') {
        e.preventDefault();
        doDeleteNode();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [doAddChild, doAddSibling, doDeleteNode, doUndo, doRedo, exitDiff, handleSaveDraft]);

  // ---- 对比详情 ----
  const selectedDiffMeta = useMemo(() => {
    if (!activeDiff || !selectedNodeId) return null;
    return activeDiff.metaById.get(selectedNodeId) || null;
  }, [activeDiff, selectedNodeId]);

  const selectedViewNode = useMemo(() => {
    if (!activeDiff || !selectedNodeId) return null;
    return findNode(activeDiff.viewTree.root, selectedNodeId);
  }, [activeDiff, selectedNodeId]);

  if (loading) {
    return (
      <div className="rounded-xl border border-slate-200 bg-white shadow-sm">
        <LoadingState text="正在加载导图…" />
      </div>
    );
  }

  if (loadError) {
    return (
      <div className="rounded-xl border border-slate-200 bg-white shadow-sm">
        <ErrorState message={loadError} onRetry={() => setReloadNonce((n) => n + 1)} />
      </div>
    );
  }

  const isConflict = saveState === 'conflict' || conflictActive;
  const canModifyNow = canWrite && !activeDiff && !isConflict;

  return (
    <div className="space-y-3" data-testid="share-map-workspace">
      {/* 工具栏卡片 */}
      <div className="rounded-xl border border-slate-200 bg-white shadow-sm">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-4 py-3">
          <div className="min-w-0 flex-1">
            {canWrite ? (
              <input
                type="text"
                value={title}
                aria-label="导图标题"
                data-testid="share-map-title-input"
                placeholder={projectTitle || '输入导图标题'}
                title="留空则继承项目标题"
                readOnly={Boolean(activeDiff)}
                onChange={(e) => useMapStore.getState().setTitle(e.target.value)}
                className="w-full max-w-md truncate rounded-md border border-slate-200 bg-white px-2.5 py-1 text-sm font-semibold text-slate-900 focus:border-indigo-400 focus:outline-none"
              />
            ) : (
              <h3 className="text-base font-semibold text-slate-900" data-testid="share-map-title">
                {title.trim() || projectTitle || '导图'}
              </h3>
            )}
            <div className="mt-1 flex flex-wrap items-center gap-2 px-0.5 text-xs text-slate-500">
              <span>当前版本 {currentVersionLabel}</span>
              <Badge tone={canWrite ? 'indigo' : 'gray'}>{canWrite ? '读写模式' : '只读模式'}</Badge>
              {hasUnpublishedChanges && <span className="text-amber-700">有未发布修改</span>}
              {openQuestions > 0 && <span className="text-amber-700">待澄清 {openQuestions}</span>}
              {canWrite && dirty && !isConflict && (
                <span className="font-medium text-amber-700" data-testid="share-dirty-badge">未保存</span>
              )}
              {canWrite && saveState === 'saving' && <span className="text-indigo-600">保存中…</span>}
              {canWrite && saveState === 'saved' && !dirty && (
                <span className="text-emerald-600">已同步草稿</span>
              )}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              data-testid="share-versions-button"
              onClick={() => {
                setSelectedVersionMinor(null);
                setVersionsDrawerOpen(true);
                void loadRevisionsList();
              }}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              <History className="h-3.5 w-3.5" />
              版本记录
            </button>
            {latestMinor !== null && (
              <button
                type="button"
                data-testid="share-diff-draft-button"
                disabled={diffLoading}
                onClick={() => void runDiff(latestMinor, 'draft')}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
              >
                <GitCompare className="h-3.5 w-3.5" />
                对比草稿
              </button>
            )}
            <button
              type="button"
              data-testid="share-map-reload-button"
              disabled={conflictBusy}
              onClick={() => void handleReloadLatest(false)}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${conflictBusy ? 'animate-spin' : ''}`} />
              重新加载
            </button>
            {canWrite && (
              <>
                {onOpenCreateMap && (
                  <button
                    type="button"
                    data-testid="share-new-map-button"
                    onClick={onOpenCreateMap}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    新建导图
                  </button>
                )}
                <button
                  type="button"
                  data-testid="share-save-draft-button"
                  disabled={saveState === 'saving' || isConflict}
                  onClick={() => void handleSaveDraft()}
                  className="inline-flex items-center gap-1 rounded-lg border border-indigo-200 bg-indigo-50 px-3 py-1.5 text-xs font-medium text-indigo-700 hover:bg-indigo-100 disabled:opacity-60"
                >
                  {saveState === 'saving' ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Save className="h-3.5 w-3.5" />
                  )}
                  保存草稿
                </button>
                <button
                  type="button"
                  data-testid="share-publish-button"
                  onClick={() => void handleOpenPublish()}
                  className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-700"
                >
                  <Send className="h-3.5 w-3.5" />
                  发布版本{nextVersion ? ` ${nextVersion}` : ''}
                </button>
                <button
                  type="button"
                  data-testid="share-delete-map-button"
                  onClick={() => setDeleteMapOpen(true)}
                  title="删除当前导图"
                  className="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-white px-2.5 py-1.5 text-xs font-medium text-red-600 hover:bg-red-50"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  删除导图
                </button>
              </>
            )}
          </div>
        </div>

        {/* 只读提示 / 读写节点工具 */}
        {!canWrite ? (
          <div className="flex items-center gap-2 bg-slate-50 px-4 py-2 text-xs text-slate-600" data-testid="share-readonly-banner">
            <Eye className="h-3.5 w-3.5 text-slate-400" />
            <span>只读模式：你可以浏览导图结构、版本记录与产物，所有修改入口均已关闭。</span>
          </div>
        ) : (
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 bg-slate-50/60 px-4 py-2">
            <div className="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                data-testid="share-add-child-button"
                disabled={!canModifyNow}
                onClick={() => doAddChild()}
                className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-slate-700 hover:bg-white disabled:opacity-40"
              >
                <Plus className="h-3.5 w-3.5" /> 子节点
              </button>
              <button
                type="button"
                data-testid="share-add-sibling-button"
                disabled={!canModifyNow}
                onClick={doAddSibling}
                className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-slate-700 hover:bg-white disabled:opacity-40"
              >
                <CornerDownRight className="h-3.5 w-3.5" /> 同级节点
              </button>
              <button
                type="button"
                data-testid="share-delete-node-button"
                disabled={!canModifyNow}
                onClick={() => doDeleteNode()}
                className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-red-600 hover:bg-red-50 disabled:opacity-40"
              >
                <Trash2 className="h-3.5 w-3.5" /> 删除节点
              </button>
              <span className="mx-1 text-slate-300">|</span>
              <button
                type="button"
                data-testid="share-undo-button"
                disabled={!canModifyNow || undoCount === 0}
                onClick={doUndo}
                title="撤销 (Ctrl+Z)"
                className="rounded-md p-1 text-slate-600 hover:bg-white disabled:opacity-40"
              >
                <Undo2 className="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                data-testid="share-redo-button"
                disabled={!canModifyNow || redoCount === 0}
                onClick={doRedo}
                title="重做 (Ctrl+Shift+Z)"
                className="rounded-md p-1 text-slate-600 hover:bg-white disabled:opacity-40"
              >
                <Redo2 className="h-3.5 w-3.5" />
              </button>
            </div>
            <div className="flex items-center gap-3 text-[11px] text-slate-500">
              <span>Tab 子节点 · Enter 同级 · Delete 删除 · Ctrl+S 保存</span>
              <button
                type="button"
                onClick={() => void fitView({ padding: 0.2, duration: 300 })}
                className="inline-flex items-center gap-1 text-indigo-600 hover:text-indigo-700"
              >
                <Maximize2 className="h-3 w-3" /> 适应画布
              </button>
            </div>
          </div>
        )}

        {/* 冲突横幅 */}
        {isConflict && (
          <div
            data-testid="share-map-conflict"
            className="flex flex-wrap items-center justify-between gap-3 border-b border-red-200 bg-red-50 px-4 py-3 text-xs text-red-800"
          >
            <div className="flex items-start gap-2">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-red-600" />
              <div>
                <p className="font-semibold">版本冲突（base_rev 不一致），你的修改尚未保存</p>
                <p className="mt-0.5 text-red-700">
                  {saveError || '其他协作者已修改了导图草稿'}{
                    conflictDraftRev !== null ? `（服务端最新 draft_rev：${conflictDraftRev}）` : ''
                  }
                </p>
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                data-testid="share-conflict-reload-button"
                disabled={conflictBusy}
                onClick={() => void handleReloadLatest(true)}
                className="inline-flex items-center gap-1 rounded-lg border border-red-300 bg-white px-3 py-1.5 font-medium text-red-700 hover:bg-red-100"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                重新加载最新草稿
              </button>
              <button
                type="button"
                data-testid="share-conflict-overwrite-button"
                disabled={conflictBusy}
                onClick={() => setOverwriteConfirmOpen(true)}
                className="rounded-lg bg-red-600 px-3 py-1.5 font-medium text-white hover:bg-red-700"
              >
                用我的版本覆盖
              </button>
            </div>
          </div>
        )}

        {!isConflict && saveState === 'error' && saveError && (
          <div className="flex items-center justify-between gap-2 border-b border-amber-200 bg-amber-50 px-4 py-2 text-xs text-amber-800">
            <span>保存失败：{saveError}（可点击「保存草稿」重试）</span>
            <button
              type="button"
              onClick={() => void handleSaveDraft()}
              className="font-medium text-amber-900 underline"
            >
              重试保存
            </button>
          </div>
        )}

        {diffError && (
          <div className="flex items-center justify-between gap-2 border-b border-red-100 bg-red-50 px-4 py-2 text-xs text-red-700">
            <span>{diffError}</span>
            <button type="button" onClick={() => setDiffError(null)}>关闭</button>
          </div>
        )}

        {/* 对比工具条 */}
        {activeDiff && (
          <div className="border-t border-indigo-100 bg-indigo-50/70 px-4 py-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-2 text-xs font-medium text-indigo-800">
                <GitCompare className="h-3.5 w-3.5" />
                <span>{activeDiff.fromLabel}</span>
                <span className="text-indigo-400">→</span>
                <span>{activeDiff.toLabel}</span>
                {diffLoading && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                <SummaryChips summary={activeDiff.data.summary} compact />
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={() => setDiffChangelogOpen(true)}
                  className="rounded-lg border border-indigo-200 bg-white px-2.5 py-1 text-xs font-medium text-indigo-700 hover:bg-indigo-100"
                >
                  查看变更记录
                </button>
                <button
                  type="button"
                  data-testid="share-exit-diff-button"
                  onClick={exitDiff}
                  className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-indigo-700"
                >
                  <X className="h-3.5 w-3.5" /> 退出对比
                </button>
              </div>
            </div>
          </div>
        )}
      </div>

      {/* 画布 + 详情面板 */}
      <div className="flex overflow-hidden rounded-xl border border-slate-200 bg-white shadow-sm">
        <div data-testid="map-canvas" className="relative h-[540px] min-w-0 flex-1 bg-slate-50">
          {diffLoading && (
            <div className="absolute left-1/2 top-4 z-20 flex -translate-x-1/2 items-center gap-2 rounded-full bg-white/95 px-4 py-2 text-xs font-medium text-indigo-700 shadow-md ring-1 ring-indigo-100">
              <Loader2 className="h-3.5 w-3.5 animate-spin" /> 正在计算版本差异…
            </div>
          )}
          <ReactFlow<MindFlowNode>
            nodes={flowNodes}
            edges={flowEdges}
            nodeTypes={nodeTypes}
            onNodesChange={onNodesChange}
            onNodeClick={handleNodeClick}
            onNodeDragStart={onNodeDragStart}
            onNodeDrag={onNodeDrag}
            onNodeDragStop={onNodeDragStop}
            onPaneClick={() => {
              if (!activeDiffRef.current) useMapStore.getState().setSelectedNode(null);
            }}
            nodesConnectable={false}
            elementsSelectable
            minZoom={0.15}
            maxZoom={2.5}
            fitView
            fitViewOptions={{ padding: 0.2, maxZoom: 1.05 }}
            className="mind-editor-flow"
          >
            <Background gap={20} size={1} color="#e2e8f0" />
            <MiniMap
              pannable
              zoomable
              className="!h-24 !w-36 !rounded-lg !border !border-slate-200 !bg-white/90"
              nodeColor={(n) => {
                const d = (n as MindFlowNode).data;
                if (d?.diffStatus) return DIFF_VISUAL[d.diffStatus].edgeColor;
                const nt = d?.mindNode?.type || 'topic';
                return TYPE_VISUAL[nt as keyof typeof TYPE_VISUAL]?.bar || '#94a3b8';
              }}
            />
            <Controls
              showInteractive={false}
              position="bottom-left"
              className="!rounded-lg !border !border-slate-200 !shadow-sm"
            />
          </ReactFlow>
          {!activeDiff && selectedNodeId && (
            <div className="pointer-events-none absolute bottom-3 left-14 z-10 hidden rounded-full bg-white/85 px-3 py-1 text-[11px] text-slate-500 shadow-sm ring-1 ring-slate-200/70 lg:block">
              {canWrite ? '单击查看详情 · 拖拽节点到目标节点上移动' : '单击节点查看详情（只读浏览）'}
            </div>
          )}
        </div>

        {detailOpen && (selectedNodeId || selectedViewNode) && (
          <NodeDetailPanel
            selectedId={activeDiff ? (selectedNodeId || layoutRoot.id) : selectedNodeId}
            viewRoot={activeDiff ? activeDiff.viewTree.root : null}
            viewNode={activeDiff ? selectedViewNode || findNode(activeDiff.viewTree.root, layoutRoot.id) : undefined}
            diffMeta={selectedDiffMeta ? { status: selectedDiffMeta.status, ghost: selectedDiffMeta.ghost } : null}
            diffChangesText={selectedDiffMeta ? selectedDiffMeta.changes.map(describeChangeLine) : undefined}
            readOnly={!canWrite || Boolean(activeDiff) || isConflict}
            onClose={() => setDetailOpen(false)}
            onRequestDelete={(id) => doDeleteNode(id)}
          />
        )}
      </div>

      {!detailOpen && selectedNodeId && (
        <button
          type="button"
          onClick={() => setDetailOpen(true)}
          className="inline-flex items-center gap-1 text-xs font-medium text-indigo-600 hover:text-indigo-700"
        >
          <PanelRightClose className="h-3.5 w-3.5" /> 展开右侧节点详情
        </button>
      )}

      {/* 发布弹窗 */}
      {canWrite && (
        <PublishDialog
          open={publishOpen}
          mapId={mapId}
          mapBasePath={mapBasePath}
          fallbackNextVersion={nextVersion}
          onClose={() => setPublishOpen(false)}
          onPublished={handlePublished}
          onViewRevision={(minor) => {
            setSelectedVersionMinor(minor);
            setVersionsDrawerOpen(true);
          }}
        />
      )}

      {/* 版本抽屉 */}
      <Dialog
        open={versionsDrawerOpen}
        onClose={() => setVersionsDrawerOpen(false)}
        title={`版本记录${(title.trim() || projectTitle) ? ` · ${title.trim() || projectTitle}` : ''}`}
        subtitle={canWrite ? '查看历史版本、恢复版本快照，或在画布中按颜色对比差异' : '查看历史版本与变更记录（只读）'}
        size="xl"
        testId="share-versions-dialog"
      >
        <div className="max-h-[68vh] overflow-y-auto pr-1">
          <VersionView
            mapId={mapId}
            projectId={mapProjectId}
            mapTitle={title.trim() || projectTitle}
            initialMinor={selectedVersionMinor}
            onCompareInEditor={(minor) => handleCompareInEditorFromVersions(minor)}
            onRestored={() => void handleRestored()}
            activeDiffMinor={activeDiff && typeof activeDiff.to === 'number' ? activeDiff.to : null}
            basePath={mapBasePath}
            readOnly={!canWrite}
          />
        </div>
      </Dialog>

      {/* 对比变更记录弹窗 */}
      <Dialog
        open={diffChangelogOpen && Boolean(activeDiff)}
        onClose={() => setDiffChangelogOpen(false)}
        title={activeDiff ? `变更记录：${activeDiff.fromLabel} → ${activeDiff.toLabel}` : '变更记录'}
        size="lg"
      >
        {activeDiff && (
          <div className="max-h-[65vh] space-y-4 overflow-y-auto">
            <SummaryChips summary={activeDiff.data.summary} />
            <div className="rounded-lg border border-slate-100 bg-slate-50/60 p-4">
              <MarkdownView markdown={activeDiff.data.changelog_md || '*该区间暂无变更记录*'} />
            </div>
            {activeDiff.data.changes?.length ? (
              <div>
                <p className="mb-2 text-xs font-semibold text-slate-700">节点变更明细（{activeDiff.data.changes.length}）</p>
                <ul className="space-y-1.5 text-xs">
                  {activeDiff.data.changes.map((c, i) => (
                    <li key={`${c.node_id}-${i}`} className="flex flex-wrap items-center gap-2 rounded-lg bg-slate-50 px-3 py-2">
                      <Badge tone={c.kind === 'node_added' ? 'green' : c.kind === 'node_removed' ? 'red' : 'indigo'}>
                        {changeKindLabel(c.kind)}
                      </Badge>
                      <span className="text-slate-700">{c.text || describeChangeLine(c)}</span>
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
          </div>
        )}
      </Dialog>

      {/* 删除导图确认 */}
      <ConfirmDialog
        open={deleteMapOpen}
        title="删除导图"
        message={
          <p>
            确定要删除导图「{(title.trim() || projectTitle) || ''}」吗？导图内的问题、草稿和发布历史都会删除，此操作不可恢复。
          </p>
        }
        confirmText={deleteBusy ? '删除中…' : '确认删除导图'}
        onConfirm={handleDeleteMap}
        onClose={() => setDeleteMapOpen(false)}
        confirmTestId="share-delete-map-confirm"
      />

      {/* 覆盖确认 */}
      <ConfirmDialog
        open={overwriteConfirmOpen}
        title="用我的内容覆盖服务端草稿"
        message={<p>这会用你当前的本地草稿覆盖其他协作者刚保存的修改。确定继续吗？</p>}
        confirmText="确认覆盖"
        danger={false}
        onConfirm={handleOverwriteWithLocal}
        onClose={() => setOverwriteConfirmOpen(false)}
        confirmTestId="share-conflict-overwrite-confirm"
      />
    </div>
  );
}
