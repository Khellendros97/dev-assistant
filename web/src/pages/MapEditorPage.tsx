import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router';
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
  ArrowLeft,
  CornerDownRight,
  Expand,
  GitCompare,
  History,
  Loader2,
  Maximize2,
  PanelRightClose,
  Plus,
  Redo2,
  RefreshCw,
  Shrink,
  Trash2,
  Undo2,
  X,
} from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { NODE_HEIGHT, NODE_WIDTH, computeTreeLayout } from '../lib/layout';
import { canMoveNode, findNode, findParent } from '../lib/tree';
import { changeKindLabel, type NodeDiffMeta } from '../lib/diff';
import { fetchActiveDiffView, findPreviousMinor, type ActiveDiffView } from '../lib/mapDiff';
import type { ChangeItem, MapMeta, MapResponse, MindNode, Revision } from '../types';
import { MindNodeCard, type MindFlowNode } from '../components/editor/MindNodeCard';
import { NodeDetailPanel } from '../components/editor/NodeDetailPanel';
import { PublishDialog } from '../components/editor/PublishDialog';
import { DIFF_VISUAL, TYPE_VISUAL } from '../components/editor/nodeTypeConfig';
import { VersionView } from '../components/VersionView';
import { Badge, ErrorState, LoadingState } from '../components/ui/StateViews';
import { SummaryChips } from '../components/ui/SummaryChips';
import { MarkdownView } from '../components/ui/MarkdownView';
import { Dialog } from '../components/ui/Dialog';
import { toast } from '../store/toastStore';
import { refreshInboxSummary } from '../store/inboxStore';
import { useMapStore } from '../store/mapStore';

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

export function MapEditorPage() {
  return (
    <ReactFlowProvider>
      <MapEditorWorkspace />
    </ReactFlowProvider>
  );
}

function MapEditorWorkspace() {
  const { projectId = '', mapId = '' } = useParams<{ projectId: string; mapId: string }>();
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const { fitView, setCenter, getIntersectingNodes } = useReactFlow<MindFlowNode>();

  // ---- store 订阅 ----
  const title = useMapStore((s) => s.title);
  const projectTitle = useMapStore((s) => s.projectTitle);
  const displayTitle = title.trim() || projectTitle;
  const root = useMapStore((s) => s.tree.root);
  const baseRev = useMapStore((s) => s.base_rev);
  const dirty = useMapStore((s) => s.dirty);
  const saveState = useMapStore((s) => s.saveState);
  const saveError = useMapStore((s) => s.saveError);
  const lastSavedAt = useMapStore((s) => s.lastSavedAt);
  const conflictActive = useMapStore((s) => s.conflictActive);
  const conflictDraftRev = useMapStore((s) => s.conflictDraftRev);
  const newVersionAvailable = useMapStore((s) => s.newVersionAvailable);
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

  // ---- 本地视图状态 ----
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [reloadNonce, setReloadNonce] = useState(0);
  const [detailOpen, setDetailOpen] = useState(true);
  const [dropTargetId, setDropTargetId] = useState<string | null>(null);
  const [publishOpen, setPublishOpen] = useState(false);

  // 版本与对比
  const [versionsDrawerOpen, setVersionsDrawerOpen] = useState(false);
  const [selectedVersionMinor, setSelectedVersionMinor] = useState<number | null>(null);
  const [revisions, setRevisions] = useState<Revision[]>([]);
  const [activeDiff, setActiveDiff] = useState<ActiveDiffView | null>(null);
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffError, setDiffError] = useState<string | null>(null);
  const [diffChangelogOpen, setDiffChangelogOpen] = useState(false);

  // ---- refs 避免闭包过期 ----
  const dirtyRef = useRef(dirty);
  dirtyRef.current = dirty;
  const saveStateRef = useRef(saveState);
  saveStateRef.current = saveState;
  const editingNodeRef = useRef(editingNodeId);
  editingNodeRef.current = editingNodeId;
  const selectedNodeRef = useRef(selectedNodeId);
  selectedNodeRef.current = selectedNodeId;
  const activeDiffRef = useRef(activeDiff);
  activeDiffRef.current = activeDiff;
  const mapIdRef = useRef(mapId);
  mapIdRef.current = mapId;
  const dropTargetRef = useRef<string | null>(null);
  dropTargetRef.current = dropTargetId;
  const draggingRef = useRef(false);
  const conflictBusyRef = useRef(false);

  const loadRevisionsList = useCallback(async () => {
    if (!mapIdRef.current) return;
    try {
      const res = await apiFetch<{ revisions: Revision[] }>(
        `/api/maps/${encodeURIComponent(mapIdRef.current)}/revisions`,
      );
      const sorted = [...(res.revisions || [])].sort((a, b) => b.minor - a.minor);
      setRevisions(sorted);
      return sorted;
    } catch {
      return undefined;
    }
  }, []);

  // ---- 初始化 / 切换导图加载 ----
  const initialQueryHandledRef = useRef<string>('');
  useEffect(() => {
    if (!mapId) return undefined;
    let cancelled = false;
    setLoading(true);
    setLoadError(null);
    setActiveDiff(null);
    setDiffError(null);
    setVersionsDrawerOpen(false);
    setPublishOpen(false);
    setSelectedVersionMinor(null);

    apiFetch<MapResponse>(`/api/maps/${encodeURIComponent(mapId)}`)
      .then((res) => {
        if (cancelled) return;
        useMapStore.getState().loadMapData(
          { map: res.map, draft: res.draft },
          { preserveView: false },
        );
        void loadRevisionsList();
        void refreshInboxSummary();
        setLoading(false);
      })
      .catch((err) => {
        if (cancelled) return;
        setLoadError(getErrorMessage(err, '加载导图失败'));
        setLoading(false);
      });

    return () => {
      cancelled = true;
      // 离开页面时若有未保存修改且未冲突，尽力立即提交一次
      const st = useMapStore.getState();
      if (st.dirty && st.saveState !== 'conflict') {
        void st.saveDraft({ mapId });
      }
    };
  }, [mapId, reloadNonce, loadRevisionsList]);

  // 初次加载完成后处理 ?node= 与 ?diff=
  useEffect(() => {
    if (loading || loadError) return;
    const key = `${mapId}|${searchParams.get('node') || ''}|${searchParams.get('diff') || ''}|${reloadNonce}`;
    if (initialQueryHandledRef.current === key) return;
    initialQueryHandledRef.current = key;

    const nodeParam = searchParams.get('node');
    const diffParam = searchParams.get('diff');
    const tabParam = searchParams.get('tab');

    if (nodeParam) {
      const st = useMapStore.getState();
      const target = findNode(st.tree.root, nodeParam);
      if (target) {
        st.expandAncestors(nodeParam);
        st.setSelectedNode(nodeParam);
        setDetailOpen(true);
        // 等画布渲染后直接对焦到该节点
        window.setTimeout(() => {
          const found = layoutNodesRef.current.find((n) => n.id === nodeParam);
          const cx = found ? found.position.x + NODE_WIDTH / 2 : 0;
          const cy = found ? found.position.y + NODE_HEIGHT / 2 : 0;
          if (found) {
            void setCenter(cx, cy, { zoom: 0.88, duration: 450 });
          } else {
            void fitView({ nodes: [{ id: nodeParam }], padding: 0.3, duration: 450, maxZoom: 0.88, minZoom: 0.4 });
          }
        }, 120);
      } else {
        toast.info('未在当前草稿中找到指定节点（可能已被删除）');
      }
    } else {
      window.setTimeout(() => {
        void fitView({ padding: 0.2, duration: 400, maxZoom: 1.05 });
      }, 80);
    }

    if (tabParam === 'versions') {
      const revParam = searchParams.get('rev');
      if (revParam && !Number.isNaN(Number(revParam))) {
        setSelectedVersionMinor(Number(revParam));
      }
      setVersionsDrawerOpen(true);
    }

    if (diffParam && !Number.isNaN(Number(diffParam))) {
      void startDiffToNumber(Number(diffParam));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loading, loadError, mapId, searchParams, reloadNonce, fitView, setCenter]);

  // ---- 从服务端重新加载（冲突加载最新 / 轮询自动同步 / 恢复后刷新） ----
  const reloadLatest = useCallback(
    async (silent = false) => {
      try {
        await useMapStore.getState().reloadFromServer({ mapId });
        if (!silent) toast.success('已加载服务端最新草稿');
        void loadRevisionsList();
        void refreshInboxSummary();
      } catch (err) {
        toast.error(getErrorMessage(err, '加载最新草稿失败'));
      }
    },
    [mapId, loadRevisionsList],
  );

  // ---- 冲突操作 ----
  const handleConflictReload = useCallback(async () => {
    if (conflictBusyRef.current) return;
    conflictBusyRef.current = true;
    try {
      await reloadLatest(false);
    } finally {
      conflictBusyRef.current = false;
    }
  }, [reloadLatest]);

  const handleConflictOverwrite = useCallback(async () => {
    if (conflictBusyRef.current) return;
    conflictBusyRef.current = true;
    try {
      const res = await useMapStore.getState().overwriteWithLocal({ mapId });
      if (res.ok) {
        toast.success('已保留本地修改并覆盖服务端草稿');
        void refreshInboxSummary();
      } else if (res.kind === 'conflict') {
        toast.error('覆盖时再次遇到冲突，请重试或加载最新');
      } else {
        toast.error(res.message || '保存失败');
      }
    } catch (err) {
      toast.error(getErrorMessage(err, '覆盖保存失败'));
    } finally {
      conflictBusyRef.current = false;
    }
  }, [mapId]);

  // ---- 自动保存：停止操作 800ms 后保存 ----
  const localVersion = useMapStore((s) => s.localVersion);
  useEffect(() => {
    if (!dirty || loading) return undefined;
    if (saveState !== 'saved' && saveState !== 'error') return undefined;
    const timer = window.setTimeout(() => {
      void useMapStore.getState().saveDraft({ mapId }).then((r) => {
        if (r.ok) void refreshInboxSummary();
      });
    }, 800);
    return () => window.clearTimeout(timer);
  }, [dirty, localVersion, saveState, loading, mapId]);

  // ---- 每 10 秒轮询 meta ----
  const pollReloadingRef = useRef(false);
  useEffect(() => {
    if (!mapId || loading) return undefined;
    const timer = window.setInterval(async () => {
      if (pollReloadingRef.current) return;
      try {
        const meta = await apiFetch<MapMeta>(`/api/maps/${encodeURIComponent(mapId)}/meta`);
        const decision = useMapStore.getState().applyMeta(meta);
        if (decision === 'reload' && !pollReloadingRef.current) {
          pollReloadingRef.current = true;
          try {
            await reloadLatest(true);
            void loadRevisionsList();
          } finally {
            pollReloadingRef.current = false;
          }
        }
      } catch {
        // 轮询网络抖动静默忽略，不打断编辑
      }
    }, 10000);
    return () => window.clearInterval(timer);
  }, [mapId, loading, reloadLatest, loadRevisionsList]);

  // ---- 版本对比 ----
  const applyLabels = useCallback((view: ActiveDiffView, revs: Revision[], maj: number): ActiveDiffView => {
    const versionMap = new Map<number, string>();
    revs.forEach((r) => versionMap.set(r.minor, r.version));
    return {
      ...view,
      fromLabel: view.from < 0 ? '初始（全部新增）' : versionMap.get(view.from) || `v${maj}.${view.from}`,
      toLabel: view.to === 'draft' ? '当前草稿' : versionMap.get(view.to) || `v${maj}.${view.to}`,
    };
  }, []);

  const runDiff = useCallback(
    async (from: number | null, to: number | 'draft', keepExistingLabels = false) => {
      if (diffLoading) return;
      setDiffLoading(true);
      setDiffError(null);
      try {
        let revs = revisions;
        if (!revs.length) {
          revs = (await loadRevisionsList()) || [];
        }
        // 对比草稿前先保存本地未保存修改，保证 diff 基准一致
        if (to === 'draft' && dirtyRef.current && saveStateRef.current !== 'conflict') {
          await useMapStore.getState().saveDraft({ mapId });
        }
        const localRoot = useMapStore.getState().tree.root;
        const view = await fetchActiveDiffView({
          mapId,
          from,
          to,
          draftTree: { root: structuredClone(localRoot) },
        });
        const finalView = keepExistingLabels ? view : applyLabels(view, revs, major || 1);
        setActiveDiff(finalView);
        setVersionsDrawerOpen(false);
        useMapStore.getState().setEditingNode(null);
        useMapStore.getState().expandAll();
        window.setTimeout(() => {
          void fitView({ padding: 0.16, duration: 450 });
        }, 100);
      } catch (err) {
        const msg = getErrorMessage(err, '获取版本对比失败');
        setDiffError(msg);
        toast.error(msg);
      } finally {
        setDiffLoading(false);
      }
    },
    [diffLoading, revisions, loadRevisionsList, mapId, major, applyLabels, fitView],
  );

  async function startDiffToNumber(minor: number) {
    const revs = (await loadRevisionsList()) || revisions;
    const descMinors = revs.map((r) => r.minor).sort((a, b) => b - a);
    const prev = findPreviousMinor(descMinors, minor);
    await runDiff(prev, minor);
  }

  const exitDiff = useCallback(() => {
    setActiveDiff(null);
    setDiffError(null);
    setDiffChangelogOpen(false);
    window.setTimeout(() => {
      void fitView({ padding: 0.2, duration: 350 });
    }, 60);
  }, [fitView]);

  // 对比期间外部刷新 / 恢复后需要退出或刷新对比
  const handleRestored = useCallback(async () => {
    exitDiff();
    await reloadLatest(true);
  }, [exitDiff, reloadLatest]);

  // ---- 画布派生节点与边 ----
  const layoutRoot = activeDiff ? activeDiff.viewTree.root : root;

  const layoutNodes = useMemo(() => {
    const result = computeTreeLayout(layoutRoot, { collapsed: collapsedIds });
    return result.items.map((item) => {
      const meta = activeDiff ? activeDiff.metaById.get(item.node.id) : undefined;
      const isCollapsed = collapsedIds.includes(item.node.id);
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
          readOnly: Boolean(activeDiff),
        },
        draggable: !activeDiff,
      };
    });
  }, [layoutRoot, activeDiff, collapsedIds, dropTargetId]);

  const layoutEdges = useMemo(() => {
    const result = computeTreeLayout(layoutRoot, { collapsed: collapsedIds });
    return result.edges;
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

  const onNodesChange = useCallback(
    (changes: NodeChangeset<MindFlowNode>) => {
      // xyflow v13：changes 为 NodeChangeset；只应用位置变化，数据与增删由 store 驱动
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
    },
    [],
  );

  // ---- 交互回调 ----
  const handleNodeClick = useCallback<NodeMouseHandler<MindFlowNode>>((_event, node) => {
    if (activeDiffRef.current) {
      // 对比模式下也可在详情面板查看只读信息
      setDetailOpen(true);
      useMapStore.getState().setSelectedNode(node.id);
      return;
    }
    useMapStore.getState().setSelectedNode(node.id);
    setDetailOpen(true);
  }, []);

  const handleNodeDoubleClick = useCallback<NodeMouseHandler<MindFlowNode>>(() => {
    // 双击编辑由 MindNodeCard 内部的 onDoubleClick 处理并 stopPropagation
  }, []);

  const findDropTarget = useCallback(
    (node: MindFlowNode): string | null => {
      const st = useMapStore.getState();
      const candidates = getIntersectingNodes(
        { x: node.position.x, y: node.position.y, width: NODE_WIDTH, height: NODE_HEIGHT },
        true,
      ).filter(
        (n) =>
          n.id !== node.id &&
          canMoveNode(st.tree.root, node.id, n.id),
      );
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
    draggingRef.current = true;
  }, []);

  const onNodeDrag = useCallback<OnNodeDrag<MindFlowNode>>(
    (_event, node) => {
      const target = findDropTarget(node);
      setDropTargetId(target);
    },
    [findDropTarget],
  );

  const onNodeDragStop = useCallback<OnNodeDrag<MindFlowNode>>(
    (_event, node) => {
      draggingRef.current = false;
      const targetId = dropTargetRef.current;
      setDropTargetId(null);
      if (!targetId || targetId === node.id) {
        // 强制重排回原位置（使用最新 layoutNodesRef，避免陈旧闭包覆盖节点）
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
      setFlowNodes(layoutNodesForFresh(layoutNodesRef.current, useMapStore.getState().tree.root));
      if (ok) {
        const targetNode = findNode(useMapStore.getState().tree.root, targetId);
        toast.success(`已移动到「${(targetNode?.text || '').slice(0, 20)}」下`, {
          actions: [
            {
              label: '撤销',
              onClick: () => {
                useMapStore.getState().undo();
              },
            },
          ],
        });
      }
    },
    [],
  );

  // ---- 节点操作（工具栏与快捷键共用） ----
  const doAddChild = useCallback((parentId?: string | null) => {
    const st = useMapStore.getState();
    if (activeDiffRef.current) return;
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
  }, [fitView]);

  const doAddSibling = useCallback(() => {
    const st = useMapStore.getState();
    if (activeDiffRef.current) return;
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
    const st = useMapStore.getState();
    if (activeDiffRef.current) return;
    const targetId = id ?? st.selectedNodeId;
    if (!targetId || targetId === st.tree.root.id) {
      if (targetId === st.tree.root.id) toast.info('根节点不可删除');
      return;
    }
    const target = findNode(st.tree.root, targetId);
    const ok = st.deleteNode(targetId);
    if (ok) {
      toast.info(`已删除「${(target?.text || '节点').slice(0, 20)}」`, {
        actions: [
          {
            label: '撤销',
            onClick: () => {
              useMapStore.getState().undo();
            },
          },
        ],
      });
    }
  }, []);

  const doUndo = useCallback(() => {
    if (activeDiffRef.current) return;
    useMapStore.getState().undo();
  }, []);

  const doRedo = useCallback(() => {
    if (activeDiffRef.current) return;
    useMapStore.getState().redo();
  }, []);

  // ---- 全局快捷键 ----
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!mapIdRef.current) return;
      const typing = isTypingTarget(e.target) || Boolean(editingNodeRef.current);
      const mod = e.metaKey || e.ctrlKey;

      if (mod && !typing && e.key.toLowerCase() === 'z' && !activeDiffRef.current) {
        e.preventDefault();
        if (e.shiftKey) doRedo();
        else doUndo();
        return;
      }

      if (typing) return;
      // 对话框打开时不拦截快捷键
      if (document.querySelector('[role="dialog"]')) return;

      if (activeDiffRef.current) {
        if (e.key === 'Escape') exitDiff();
        return;
      }

      if (e.key === 'Tab') {
        e.preventDefault();
        doAddChild();
      } else if (e.key === 'Enter') {
        if (selectedNodeRef.current) {
          e.preventDefault();
          doAddSibling();
        }
      } else if (e.key === 'Delete' || e.key === 'Backspace') {
        if (selectedNodeRef.current) {
          e.preventDefault();
          doDeleteNode();
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [doAddChild, doAddSibling, doDeleteNode, doUndo, doRedo, exitDiff]);

  // ---- 发布成功回调 ----
  const handlePublished = useCallback(
    (rev: Revision) => {
      // 重新拉取服务端元数据（draft_rev / next_version / has_unpublished_changes / open_questions）
      void useMapStore.getState().reloadFromServer({ mapId }).then(() => {
        void loadRevisionsList();
      }).catch(() => {
        useMapStore.setState((s) => ({
          latestMinor: Math.max(s.latestMinor ?? -1, rev.minor),
          nextVersion: `v${s.major}.${Math.max(s.latestMinor ?? -1, rev.minor) + 1}`,
          hasUnpublishedChanges: false,
          dirty: false,
          newVersionAvailable: null,
        }));
      });
      void loadRevisionsList();
      void refreshInboxSummary();
    },
    [mapId, loadRevisionsList],
  );

  const handleViewRevisionFromToast = useCallback((minor: number) => {
    setVersionsDrawerOpen(true);
    setSelectedVersionMinor(minor);
    const next = new URLSearchParams(window.location.search);
    next.set('tab', 'versions');
    next.set('rev', String(minor));
    setSearchParams(next, { replace: true });
  }, [setSearchParams]);

  // 编辑器内嵌版本面板视图：跳转对比前关闭抽屉
  const handleCompareInEditorFromVersions = useCallback(
    async (minor: number) => {
      await startDiffToNumber(minor);
      const next = new URLSearchParams(searchParams);
      next.delete('tab');
      next.set('diff', String(minor));
      setSearchParams(next, { replace: true });
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [revisions, runDiff, searchParams, setSearchParams],
  );

  // ---- 详情面板 diff 数据 ----
  const selectedDiffMeta: NodeDiffMeta | undefined = activeDiff && selectedNodeId
    ? activeDiff.metaById.get(selectedNodeId)
    : undefined;
  const selectedViewNode: MindNode | null = useMemo(() => {
    if (!activeDiff || !selectedNodeId) return null;
    return findNode(activeDiff.viewTree.root, selectedNodeId);
  }, [activeDiff, selectedNodeId]);

  // ---- 渲染 ----
  if (loading) {
    return (
      <div className="flex flex-1 flex-col bg-white">
        <LoadingState text="正在加载导图…" className="py-24" />
      </div>
    );
  }

  if (loadError) {
    return (
      <div className="flex flex-1 flex-col bg-slate-50 p-6">
        <button
          type="button"
          onClick={() => navigate(`/p/${projectId}`)}
          className="mb-4 inline-flex w-fit items-center gap-1.5 text-sm text-slate-600 hover:text-indigo-600"
        >
          <ArrowLeft className="h-4 w-4" /> 返回项目
        </button>
        <div className="rounded-xl border border-slate-200 bg-white">
          <ErrorState message={loadError} onRetry={() => setReloadNonce((n) => n + 1)} />
        </div>
      </div>
    );
  }

  const isConflict = saveState === 'conflict' || conflictActive;
  const publishDisabled = activeDiff !== null || isConflict || (!dirty && !hasUnpublishedChanges);

  const saveStatusNode = (() => {
    if (isConflict) {
      return <Badge tone="red">版本冲突</Badge>;
    }
    if (saveState === 'saving') {
      return (
        <span className="inline-flex items-center gap-1 text-xs text-slate-500">
          <Loader2 className="h-3.5 w-3.5 animate-spin text-indigo-500" /> 保存中…
        </span>
      );
    }
    if (saveState === 'error') {
      return <Badge tone="red">保存失败</Badge>;
    }
    if (dirty) {
      return <Badge tone="amber">有未保存修改</Badge>;
    }
    return (
      <span className="inline-flex items-center gap-1 text-xs text-emerald-700">
        <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
        已保存{lastSavedAt ? ` · ${new Date(lastSavedAt).toLocaleTimeString('zh-CN', { hour12: false })}` : ''}
      </span>
    );
  })();

  const currentVersionLabel =
    latestMinor !== null && latestMinor !== undefined ? `v${major}.${latestMinor}` : '尚未发布';

  return (
    <div className="flex h-[calc(100vh-56px)] min-h-[520px] w-full flex-col overflow-hidden bg-slate-50">
      {/* 顶部工具栏 */}
      <div className="shrink-0 border-b border-slate-200 bg-white">
        <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 sm:px-4">
          <div className="flex min-w-0 items-center gap-2.5">
            <button
              type="button"
              onClick={() => {
                if (dirty && !isConflict) {
                  void useMapStore.getState().saveDraft({ mapId });
                }
                navigate(`/p/${projectId}`);
              }}
              className="inline-flex shrink-0 items-center gap-1 rounded-lg px-2 py-1.5 text-xs text-slate-600 hover:bg-slate-100 hover:text-indigo-600"
              title="返回项目详情"
            >
              <ArrowLeft className="h-4 w-4" />
              <span className="hidden sm:inline">项目</span>
            </button>
            <div className="min-w-0">
              <input
                type="text"
                value={title}
                aria-label="导图标题"
                data-testid="map-title-input"
                placeholder={displayTitle}
                title="留空则继承项目标题"
                readOnly={Boolean(activeDiff)}
                onChange={(e) => useMapStore.getState().setTitle(e.target.value)}
                className="w-40 max-w-full truncate rounded-md border border-transparent bg-transparent px-1.5 py-0.5 text-sm font-semibold text-slate-900 hover:border-slate-200 focus:border-indigo-400 focus:bg-white focus:outline-none sm:w-64"
              />
              <div className="flex items-center gap-2 px-1.5 text-[11px] text-slate-500">
                <span>当前版本 {currentVersionLabel}</span>
                {hasUnpublishedChanges && !activeDiff ? (
                  <span className="text-amber-700">有未发布修改</span>
                ) : null}
                {openQuestions > 0 ? (
                  <span className="text-amber-700">待澄清 {openQuestions}</span>
                ) : null}
              </div>
            </div>
            <div data-testid="save-status" className="ml-1 shrink-0" aria-live="polite">
              {saveStatusNode}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button"
              data-testid="node-add-child"
              disabled={Boolean(activeDiff)}
              onClick={() => doAddChild()}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:border-indigo-300 hover:text-indigo-700 disabled:opacity-40"
              title="Tab：为选中节点添加子节点"
            >
              <Plus className="h-3.5 w-3.5" /> 子节点
            </button>
            <button
              type="button"
              data-testid="node-add-sibling"
              disabled={Boolean(activeDiff)}
              onClick={doAddSibling}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:border-indigo-300 hover:text-indigo-700 disabled:opacity-40"
              title="Enter：为选中节点添加同级节点"
            >
              <CornerDownRight className="h-3.5 w-3.5" /> 同级
            </button>
            <button
              type="button"
              data-testid="node-delete"
              disabled={Boolean(activeDiff) || !selectedNodeId || selectedNodeId === root.id}
              onClick={() => doDeleteNode()}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-red-600 hover:border-red-300 hover:bg-red-50 disabled:opacity-40"
              title="Delete / Backspace：删除选中节点（可撤销）"
            >
              <Trash2 className="h-3.5 w-3.5" /> 删除
            </button>

            <span className="mx-0.5 hidden h-5 w-px bg-slate-200 sm:block" />

            <button
              type="button"
              data-testid="undo-button"
              disabled={Boolean(activeDiff) || undoCount === 0}
              onClick={doUndo}
              title="撤销（Ctrl/Cmd+Z）"
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 disabled:opacity-35"
            >
              <Undo2 className="h-4 w-4" />
            </button>
            <button
              type="button"
              data-testid="redo-button"
              disabled={Boolean(activeDiff) || redoCount === 0}
              onClick={doRedo}
              title="重做（Ctrl/Cmd+Shift+Z）"
              className="rounded-lg p-1.5 text-slate-600 hover:bg-slate-100 disabled:opacity-35"
            >
              <Redo2 className="h-4 w-4" />
            </button>

            <button
              type="button"
              data-testid="editor-versions-button"
              onClick={() => {
                setVersionsDrawerOpen(true);
                const next = new URLSearchParams(searchParams);
                next.set('tab', 'versions');
                setSearchParams(next, { replace: true });
              }}
              className={`inline-flex items-center gap-1 rounded-lg border px-2.5 py-1.5 text-xs font-medium ${
                versionsDrawerOpen
                  ? 'border-indigo-300 bg-indigo-50 text-indigo-700'
                  : 'border-slate-200 bg-white text-slate-700 hover:border-indigo-300 hover:text-indigo-700'
              }`}
            >
              <History className="h-3.5 w-3.5" /> 版本
            </button>
            <button
              type="button"
              data-testid="editor-diff-draft-button"
              disabled={diffLoading}
              onClick={() => {
                const targetMinor = revisions.length > 0 ? revisions[0].minor : latestMinor;
                void runDiff(targetMinor ?? null, 'draft');
              }}
              title="对比最近发布版本与当前草稿"
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:border-indigo-300 hover:text-indigo-700 disabled:opacity-50"
            >
              <GitCompare className="h-3.5 w-3.5" /> 对比草稿
            </button>

            <button
              type="button"
              data-testid="publish-button"
              disabled={publishDisabled}
              onClick={() => setPublishOpen(true)}
              className="ml-1 inline-flex items-center gap-1 rounded-lg bg-indigo-600 px-3 py-1.5 text-xs font-semibold text-white shadow-sm hover:bg-indigo-700 disabled:cursor-not-allowed disabled:opacity-40"
              title={isConflict ? '请先解决草稿冲突后再发布' : !dirty && !hasUnpublishedChanges ? '当前没有未发布的修改' : undefined}
            >
              发布 {nextVersion}
            </button>
          </div>
        </div>

        {/* 子工具条：快捷操作提示 + 画布视图控制 */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 bg-slate-50/80 px-3 py-1 text-[11px] text-slate-500 sm:px-4">
          <div className="hidden flex-wrap items-center gap-x-3 gap-y-0.5 lg:flex">
            <span><kbd className="rounded border border-slate-200 bg-white px-1 font-mono">Tab</kbd> 子节点</span>
            <span><kbd className="rounded border border-slate-200 bg-white px-1 font-mono">Enter</kbd> 同级</span>
            <span><kbd className="rounded border border-slate-200 bg-white px-1 font-mono">Del</kbd> 删除</span>
            <span>双击行内编辑 · 拖拽到目标节点上移动父子关系</span>
            <span className="ml-2 inline-flex items-center gap-2">
              {Object.values(TYPE_VISUAL).map((v) => (
                <span key={v.label} className="inline-flex items-center gap-1">
                  <span className="h-2 w-2 rounded-full" style={{ backgroundColor: v.bar }} />
                  {v.label}
                </span>
              ))}
            </span>
          </div>
          <div className="flex items-center gap-1.5 lg:ml-auto">
            <button
              type="button"
              onClick={() => useMapStore.getState().expandAll()}
              className="inline-flex items-center gap-1 rounded px-1.5 py-1 hover:bg-slate-200/60 hover:text-slate-800"
            >
              <Expand className="h-3 w-3" /> 展开全部
            </button>
            <button
              type="button"
              onClick={() => {
                const ids: string[] = [];
                const walk = (n: MindNode, depth: number) => {
                  if (depth > 0 && (n.children?.length || 0) > 0) ids.push(n.id);
                  n.children?.forEach((c) => walk(c, depth + 1));
                };
                walk(layoutRoot, 0);
                useMapStore.setState({ collapsedIds: ids });
              }}
              className="inline-flex items-center gap-1 rounded px-1.5 py-1 hover:bg-slate-200/60 hover:text-slate-800"
            >
              <Shrink className="h-3 w-3" /> 折叠分支
            </button>
            <button
              type="button"
              onClick={() => void fitView({ padding: 0.2, duration: 350 })}
              className="inline-flex items-center gap-1 rounded px-1.5 py-1 hover:bg-slate-200/60 hover:text-slate-800"
            >
              <Maximize2 className="h-3 w-3" /> 适应画布
            </button>
            <button
              type="button"
              onClick={() => {
                if (!detailOpen && !selectedNodeId) {
                  useMapStore.getState().setSelectedNode(layoutRoot.id);
                }
                setDetailOpen((v) => !v);
              }}
              className="inline-flex items-center gap-1 rounded px-1.5 py-1 hover:bg-slate-200/60 hover:text-slate-800"
            >
              <PanelRightClose className="h-3 w-3" /> {detailOpen ? '收起详情' : '打开详情'}
            </button>
          </div>
        </div>

        {/* 冲突横幅 */}
        {isConflict && (
          <div
            data-testid="conflict-banner"
            role="alert"
            className="flex flex-wrap items-center justify-between gap-3 border-t border-red-200 bg-red-50 px-4 py-2.5"
          >
            <div className="flex items-start gap-2 text-sm text-red-800">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-red-600" />
              <div>
                <p className="font-semibold">Agent 已更新了导图</p>
                <p className="text-xs text-red-700">
                  当前草稿基线为 draft_rev={baseRev}，服务端已更新
                  {conflictDraftRev ? `（draft_rev=${conflictDraftRev}）` : ''}。为避免覆盖彼此修改，自动保存已暂停。
                </p>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                data-testid="conflict-reload"
                onClick={() => void handleConflictReload()}
                className="inline-flex items-center gap-1 rounded-lg border border-red-300 bg-white px-3 py-1.5 text-xs font-medium text-red-700 hover:bg-red-100"
              >
                <RefreshCw className="h-3.5 w-3.5" /> 加载最新（丢弃本地修改）
              </button>
              <button
                type="button"
                data-testid="conflict-overwrite"
                onClick={() => void handleConflictOverwrite()}
                className="inline-flex items-center gap-1 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-700"
              >
                保留我的并覆盖
              </button>
            </div>
          </div>
        )}

        {/* 保存错误横幅 */}
        {!isConflict && saveState === 'error' && (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-red-200 bg-red-50 px-4 py-2 text-xs text-red-700">
            <span>自动保存失败：{saveError || '网络或服务异常'}（修改仍保留在本地）</span>
            <button
              type="button"
              data-testid="save-retry"
              onClick={() => void useMapStore.getState().saveDraft({ mapId, force: true })}
              className="rounded-md border border-red-300 bg-white px-2.5 py-1 font-medium text-red-700 hover:bg-red-100"
            >
              重试保存
            </button>
          </div>
        )}

        {/* 新版本提示 */}
        {newVersionAvailable && !isConflict && !activeDiff && (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-indigo-200 bg-indigo-50 px-4 py-2 text-xs text-indigo-800">
            <span>服务端已发布新版本 {newVersionAvailable}（当前界面基于 {currentVersionLabel}）。</span>
            <div className="flex items-center gap-2">
              <button
                type="button"
                data-testid="refresh-version-info"
                onClick={() => {
                  void loadRevisionsList();
                  useMapStore.getState().clearNewVersionNotice();
                  if (!dirty) {
                    void reloadLatest(true);
                    toast.success('已刷新版本信息');
                  } else {
                    toast.info('已更新版本列表；本地有未保存修改，暂不覆盖画布');
                  }
                }}
                className="rounded-md bg-indigo-600 px-2.5 py-1 font-medium text-white hover:bg-indigo-700"
              >
                刷新版本信息
              </button>
              <button
                type="button"
                onClick={() => useMapStore.getState().clearNewVersionNotice()}
                className="rounded-md px-2 py-1 text-indigo-600 hover:bg-indigo-100"
              >
                知道了
              </button>
            </div>
          </div>
        )}

        {/* 对比模式横幅 */}
        {(activeDiff || diffLoading) && (
          <div className="border-t border-indigo-200 bg-indigo-50/90 px-4 py-2.5" data-testid="diff-banner">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-2 text-xs text-indigo-900">
                <GitCompare className="h-4 w-4 text-indigo-600" />
                <span className="font-semibold">版本对比（只读预览）</span>
                <select
                  aria-label="对比起始版本"
                  value={activeDiff ? (activeDiff.from < 0 ? 'init' : String(activeDiff.from)) : ''}
                  disabled={diffLoading}
                  onChange={(e) => {
                    const val = e.target.value;
                    if (activeDiff) void runDiff(val === 'init' ? null : Number(val), activeDiff.to);
                  }}
                  className="rounded-md border border-indigo-200 bg-white px-2 py-1 text-xs text-slate-800"
                >
                  <option value="init">初始（全部新增）</option>
                  {revisions
                    .filter((r) => !activeDiff || (activeDiff.to !== 'draft' ? r.minor < activeDiff.to : true))
                    .map((r) => (
                      <option key={r.minor} value={r.minor}>
                        {r.version}
                      </option>
                    ))}
                </select>
                <span className="text-indigo-500">→</span>
                <select
                  aria-label="对比目标版本"
                  value={activeDiff ? String(activeDiff.to) : ''}
                  disabled={diffLoading}
                  onChange={(e) => {
                    const val = e.target.value;
                    const to: number | 'draft' = val === 'draft' ? 'draft' : Number(val);
                    if (activeDiff) {
                      let nextFrom = activeDiff.from;
                      if (to !== 'draft' && nextFrom >= 0 && nextFrom >= to) {
                        const candidates = revisions
                          .map((r) => r.minor)
                          .filter((m) => m < to)
                          .sort((a, b) => b - a);
                        nextFrom = candidates.length > 0 ? candidates[0] : -1;
                      }
                      void runDiff(nextFrom < 0 ? null : nextFrom, to);
                    }
                  }}
                  className="rounded-md border border-indigo-200 bg-white px-2 py-1 text-xs text-slate-800"
                >
                  <option value="draft">当前草稿</option>
                  {revisions.map((r) => (
                    <option key={r.minor} value={r.minor}>
                      {r.version}
                    </option>
                  ))}
                </select>
                {diffLoading && <Loader2 className="h-3.5 w-3.5 animate-spin text-indigo-600" />}
                {activeDiff && <SummaryChips summary={activeDiff.data.summary} compact />}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <button
                  type="button"
                  onClick={() => setDiffChangelogOpen(true)}
                  disabled={!activeDiff}
                  className="rounded-lg border border-indigo-200 bg-white px-2.5 py-1 text-xs font-medium text-indigo-700 hover:bg-indigo-100 disabled:opacity-50"
                >
                  查看变更记录
                </button>
                <button
                  type="button"
                  data-testid="exit-diff-button"
                  onClick={exitDiff}
                  className="inline-flex items-center gap-1 rounded-lg bg-indigo-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-indigo-700"
                >
                  <X className="h-3.5 w-3.5" /> 退出对比
                </button>
              </div>
            </div>
            <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-600">
              {(['added', 'modified', 'answered', 'removed'] as const).map((k) => (
                <span key={k} className="inline-flex items-center gap-1.5">
                  <span
                    className={`inline-block h-2.5 w-2.5 rounded-sm ${
                      k === 'removed' ? 'border border-dashed border-red-500 bg-red-50' : ''
                    }`}
                    style={{ backgroundColor: k === 'removed' ? undefined : DIFF_VISUAL[k].edgeColor }}
                  />
                  {DIFF_VISUAL[k].label}
                </span>
              ))}
            </div>
            {diffError && <p className="mt-1 text-xs text-red-600">{diffError}</p>}
          </div>
        )}
      </div>

      {/* 画布 + 详情面板 */}
      <div className="relative flex min-h-0 flex-1 overflow-hidden">
        <div data-testid="map-canvas" className="relative min-w-0 flex-1 bg-slate-50">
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
            onNodeDoubleClick={handleNodeDoubleClick}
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
            proOptions={{ hideAttribution: false }}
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
              单击查看详情 · 拖拽节点到目标节点上重排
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
            readOnly={Boolean(activeDiff) || isConflict}
            onClose={() => setDetailOpen(false)}
            onRequestDelete={(id) => doDeleteNode(id)}
          />
        )}
      </div>

      {/* 发布弹窗 */}
      <PublishDialog
        open={publishOpen}
        mapId={mapId}
        fallbackNextVersion={nextVersion}
        onClose={() => setPublishOpen(false)}
        onPublished={handlePublished}
        onViewRevision={handleViewRevisionFromToast}
      />

      {/* 编辑器内版本抽屉 / 对话框 */}
      <Dialog
        open={versionsDrawerOpen}
        onClose={() => {
          setVersionsDrawerOpen(false);
          if (searchParams.get('tab') === 'versions') {
            const next = new URLSearchParams(searchParams);
            next.delete('tab');
            next.delete('rev');
            setSearchParams(next, { replace: true });
          }
        }}
        title={`版本记录${displayTitle ? ` · ${displayTitle}` : ''}`}
        subtitle="查看历史版本的变更记录，恢复版本快照，或在画布中按颜色对比差异"
        size="xl"
        testId="editor-versions-dialog"
      >
        <div className="max-h-[68vh] overflow-y-auto pr-1">
          <VersionView
            mapId={mapId}
            projectId={projectId}
            mapTitle={displayTitle}
            initialMinor={selectedVersionMinor}
            onCompareInEditor={handleCompareInEditorFromVersions}
            onRestored={() => void handleRestored()}
            activeDiffMinor={activeDiff && typeof activeDiff.to === 'number' ? activeDiff.to : null}
          />
        </div>
      </Dialog>

      {/* 对比中的变更记录弹窗 */}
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

    </div>
  );
}

// 辅助：拖拽结束后立即按最新 store 树重算布局坐标，避免视觉跳动
function layoutNodesForFresh(prevNodes: MindFlowNode[], freshRoot: MindNode): MindFlowNode[] {
  const byId = new Map(prevNodes.map((n) => [n.id, n]));
  const next: MindFlowNode[] = [];
  const st = useMapStore.getState();
  const collapsed = st.collapsedIds;
  const res = computeTreeLayout(freshRoot, { collapsed });
  for (const item of res.items) {
    const old = byId.get(item.node.id);
    if (!old) continue;
    const isCollapsed = collapsed.includes(item.node.id);
    next.push({
      ...old,
      position: { x: item.x, y: item.y },
      data: {
        ...old.data,
        mindNode: item.node,
        isRoot: item.node.id === freshRoot.id,
        hasChildren: (item.node.children?.length || 0) > 0,
        collapsed: isCollapsed,
        hiddenCount: isCollapsed ? countDescendants(item.node) : 0,
      },
    });
  }
  return next;
}
