import { useCallback, useEffect, useMemo, useState, type FormEvent, type ReactNode } from 'react';
import { useParams } from 'react-router';
import {
  AlertCircle,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  FolderKanban,
  FolderOpen,
  HelpCircle,
  Layers,
  Link2Off,
  Loader2,
  Map as MapIcon,
  Package,
  Plus,
  RefreshCw,
  Send,
} from 'lucide-react';
import { ApiError, apiFetch, getErrorMessage } from '../lib/api';
import { formatDateTime } from '../lib/format';
import type {
  MapResponse,
  ShareMapItem,
  ShareMapView,
  ShareOverview,
  ShareProjectView,
  ShareQuestion,
  ShareSubmitResponse,
} from '../types';
import { Badge, EmptyState, ErrorState, LoadingState } from '../components/ui/StateViews';
import { Dialog } from '../components/ui/Dialog';
import { ShareMapWorkspace } from '../components/share/ShareMapWorkspace';
import { ShareArtifactPanel } from '../components/share/ShareArtifactPanel';
import { ShareMcpPanel } from '../components/share/ShareMcpPanel';
import { toast } from '../store/toastStore';
import { useMapStore } from '../store/mapStore';

function ShareHeader({
  badgeLabel = '协作填写',
  badgeTone = 'indigo' as 'indigo' | 'blue' | 'amber',
  children,
}: {
  badgeLabel?: string;
  badgeTone?: 'indigo' | 'blue' | 'amber';
  children?: ReactNode;
}) {
  return (
    <header className="sticky top-0 z-30 border-b border-slate-200 bg-white/95 backdrop-blur">
      <div className="mx-auto flex max-w-[1440px] flex-wrap items-center gap-2.5 px-4 py-3 sm:px-6">
        <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600 text-sm font-bold text-white">
          开
        </span>
        <span className="text-sm font-semibold text-slate-900">开发助手</span>
        <Badge tone={badgeTone}>{badgeLabel}</Badge>
        {children && <div className="ml-auto flex flex-wrap items-center gap-2.5">{children}</div>}
      </div>
    </header>
  );
}

function QaShareHeader({ children }: { children?: ReactNode }) {
  return (
    <header className="border-b border-slate-200 bg-white">
      <div className="mx-auto flex max-w-5xl items-center gap-2.5 px-4 py-3 sm:px-6">
        <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600 text-sm font-bold text-white">
          开
        </span>
        <span className="text-sm font-semibold text-slate-900">开发助手</span>
        <Badge tone="indigo">协作填写</Badge>
        {children}
      </div>
    </header>
  );
}

interface QuestionCardProps {
  question: ShareQuestion;
  value: string;
  onChange: (nodeId: string, text: string) => void;
}

function QuestionCard({ question, value, onChange }: QuestionCardProps) {
  const saved = (question.answer ?? '').trim();
  const current = value.trim();
  const changed = current !== '' && current !== saved;
  const options = question.options || [];

  return (
    <section
      data-testid="share-question"
      data-node-id={question.node_id}
      className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm"
    >
      <div className="flex flex-wrap items-center gap-2 text-xs text-slate-400">
        <HelpCircle className="h-3.5 w-3.5 text-amber-500" />
        {question.path.length > 0 && <span className="truncate">{question.path.join(' / ')}</span>}
        {changed ? (
          <Badge tone="amber">未提交</Badge>
        ) : saved ? (
          <Badge tone="green">
            <CheckCircle2 className="h-3 w-3" />
            已有回答
          </Badge>
        ) : (
          <Badge tone="gray">待回答</Badge>
        )}
      </div>

      <h2 className="mt-2 text-sm font-semibold text-slate-900">{question.text}</h2>
      {question.note && (
        <p className="mt-1.5 whitespace-pre-wrap text-xs leading-relaxed text-slate-500">{question.note}</p>
      )}

      {options.length > 0 && (
        <div className="mt-3 flex flex-wrap gap-2">
          {options.map((option) => (
            <button
              key={option}
              type="button"
              data-testid="share-option"
              data-node-id={question.node_id}
              data-option={option}
              onClick={() => onChange(question.node_id, option)}
              className={`rounded-full border px-3 py-1 text-xs font-medium transition-colors ${
                current === option
                  ? 'border-indigo-300 bg-indigo-50 text-indigo-700'
                  : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'
              }`}
            >
              {option}
            </button>
          ))}
        </div>
      )}

      <textarea
        data-testid="share-answer-input"
        data-node-id={question.node_id}
        value={value}
        onChange={(e) => onChange(question.node_id, e.target.value)}
        rows={3}
        placeholder="填写你的回答…"
        className="mt-3 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
      />
    </section>
  );
}

interface QaContentProps {
  base: string;
  overview: ShareOverview;
  onFatal: (message: string, status: number | null) => void;
}

function QaContent({ base, overview, onFatal }: QaContentProps) {
  const overviewMaps = overview.maps ?? overview.projects?.[0]?.maps ?? [];
  const project = overview.project ?? overview.projects?.[0]?.project;

  const [mapId, setMapId] = useState(() => overviewMaps[0]?.id || '');
  const [detail, setDetail] = useState<ShareMapView | null>(null);
  const [mapLoading, setMapLoading] = useState(false);
  const [mapError, setMapError] = useState<string | null>(null);

  const [answers, setAnswers] = useState<Record<string, string>>({});
  const [submitting, setSubmitting] = useState(false);
  const [conflict, setConflict] = useState(false);

  const applyDetail = useCallback((view: ShareMapView, keepEdits: Record<string, string> | null) => {
    setDetail(view);
    const next: Record<string, string> = {};
    for (const q of view.questions) {
      const kept = keepEdits?.[q.node_id];
      next[q.node_id] = kept !== undefined ? kept : q.answer ?? '';
    }
    setAnswers(next);
  }, []);

  useEffect(() => {
    setMapId((current) => (overviewMaps.some((m) => m.id === current) ? current : overviewMaps[0]?.id || ''));
    // 仅在概览里的导图集合变化时校正选中项
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [overviewMaps.map((m) => m.id).join(',')]);

  const loadMap = useCallback(
    async (id: string, keepEdits: Record<string, string> | null): Promise<boolean> => {
      if (!id) {
        setDetail(null);
        setAnswers({});
        return true;
      }
      setMapLoading(true);
      setMapError(null);
      try {
        const res = await apiFetch<ShareMapView>(`${base}/maps/${encodeURIComponent(id)}`);
        applyDetail(res, keepEdits);
        return true;
      } catch (err) {
        if (err instanceof ApiError && (err.status === 404 || err.status === 410)) {
          onFatal(getErrorMessage(err, '分享链接无效'), err.status);
        } else {
          setMapError(getErrorMessage(err, '加载导图失败'));
        }
        return false;
      } finally {
        setMapLoading(false);
      }
    },
    [base, applyDetail, onFatal],
  );

  useEffect(() => {
    if (mapId) void loadMap(mapId, null);
  }, [mapId, loadMap]);

  const questions = detail?.questions ?? [];
  const changed = questions.filter((q) => {
    const current = (answers[q.node_id] ?? '').trim();
    return current !== '' && current !== (q.answer ?? '').trim();
  });

  function setAnswer(nodeId: string, text: string) {
    setAnswers((prev) => ({ ...prev, [nodeId]: text }));
  }

  async function handleSubmit() {
    if (!detail || submitting) return;
    if (changed.length === 0) {
      toast.info('没有需要提交的回答');
      return;
    }
    const mapID = detail.map.id;
    const edits = answers;
    setSubmitting(true);
    setConflict(false);
    try {
      await apiFetch<ShareSubmitResponse>(`${base}/maps/${encodeURIComponent(mapID)}/answers`, {
        method: 'PUT',
        body: {
          base_rev: detail.map.draft_rev,
          answers: changed.map((q) => ({ node_id: q.node_id, answer: (edits[q.node_id] ?? '').trim() })),
        },
      });
      toast.success(`已提交 ${changed.length} 条回答`);
      await loadMap(mapID, null);
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setConflict(true);
        if (await loadMap(mapID, edits)) {
          toast.warning('导图刚被其他人修改，已保留你的输入，请确认后再次提交');
        }
      } else if (err instanceof ApiError && (err.status === 404 || err.status === 410)) {
        const message = getErrorMessage(err, '提交失败');
        if (await loadMap(mapID, edits)) toast.error(message);
      } else {
        toast.error(getErrorMessage(err, '提交失败'));
      }
    } finally {
      setSubmitting(false);
    }
  }

  const stale = detail !== null && detail.map.id !== mapId;

  return (
    <div className="min-h-screen bg-slate-50">
      <QaShareHeader />
      <main className="mx-auto max-w-3xl px-4 py-8 sm:px-6" data-testid="share-page">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <h1 className="text-xl font-bold text-slate-900" data-testid="share-project-name">
              {project?.name || '协作项目'}
            </h1>
            {project?.description && (
              <p className="mt-1 text-sm text-slate-500">{project.description}</p>
            )}
          </div>
          <span
            className="inline-flex items-center gap-1.5 rounded-full bg-slate-100 px-3 py-1 text-xs text-slate-600"
            data-testid="share-expires"
          >
            <Clock className="h-3.5 w-3.5 text-slate-400" />
            有效期至 {formatDateTime(overview.expires_at)}
          </span>
        </div>

        <p className="mt-3 text-xs leading-relaxed text-slate-500">
          你正在协助填写这份需求导图中的问题。填写后点击底部的「提交回答」即可保存；你只能填写回答，不能修改导图结构。
        </p>

        {overviewMaps.length > 1 && (
          <div className="mt-5 flex items-center gap-2">
            <label htmlFor="share-map" className="text-xs font-medium text-slate-500">
              导图
            </label>
            <select
              id="share-map"
              data-testid="share-map-select"
              value={mapId}
              onChange={(e) => setMapId(e.target.value)}
              className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-sm text-slate-800 focus:border-indigo-500 focus:outline-none"
            >
              {overviewMaps.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.title}（{m.question_count} 个问题）
                </option>
              ))}
            </select>
          </div>
        )}

        {conflict && (
          <div
            role="alert"
            data-testid="share-conflict"
            className="mt-4 flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800"
          >
            <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            导图刚被其他人修改，已为你载入最新内容并保留你的输入。请确认后再次提交。
          </div>
        )}

        <div className="mt-5 space-y-4">
          {overviewMaps.length === 0 ? (
            <EmptyState title="这个项目还没有导图" description="项目所有者创建导图后，问题会出现在这里。" />
          ) : mapError ? (
            <ErrorState message={mapError} onRetry={() => void loadMap(mapId, answers)} />
          ) : stale || (mapLoading && !detail) ? (
            <LoadingState text="正在加载问题…" />
          ) : questions.length === 0 ? (
            <div data-testid="share-empty">
              <EmptyState
                title="这张导图暂时没有需要填写的问题"
                description="项目所有者添加问题后，刷新页面即可看到。"
              />
            </div>
          ) : (
            questions.map((q) => (
              <QuestionCard
                key={q.node_id}
                question={q}
                value={answers[q.node_id] ?? ''}
                onChange={setAnswer}
              />
            ))
          )}
        </div>

        {overviewMaps.length > 0 && (
          <div className="sticky bottom-4 mt-6 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-white/95 p-3 shadow-lg backdrop-blur">
            <div className="text-xs text-slate-500">
              {mapLoading
                ? '正在同步…'
                : changed.length > 0
                  ? `有 ${changed.length} 条回答待提交`
                  : '修改回答后点击提交'}
              {detail && <span className="ml-2 text-slate-400">导图：{detail.map.title}</span>}
            </div>
            <div className="flex items-center gap-2">
              <button
                type="button"
                data-testid="share-refresh-button"
                disabled={mapLoading || submitting || !detail}
                onClick={() => detail && void loadMap(detail.map.id, answers)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                刷新
              </button>
              <button
                type="button"
                data-testid="share-submit-button"
                disabled={submitting || changed.length === 0 || stale}
                onClick={() => void handleSubmit()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
              >
                {submitting ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Send className="h-3.5 w-3.5" />}
                提交回答
              </button>
            </div>
          </div>
        )}
      </main>
    </div>
  );
}

interface BrowseContentProps {
  base: string;
  overview: ShareOverview;
  onLinkInvalid: (err: unknown) => boolean;
  onRefreshOverview: () => Promise<boolean>;
}

function BrowseContent({ base, overview, onLinkInvalid, onRefreshOverview }: BrowseContentProps) {
  const mode = overview.mode === 'readwrite' ? 'readwrite' : 'readonly';
  const canWrite = mode === 'readwrite' && (overview.can_write ?? true);
  const isCollection = overview.scope === 'collection' || Boolean(overview.collection);

  const projects = useMemo<ShareProjectView[]>(() => {
    if (overview.projects && overview.projects.length > 0) return overview.projects;
    if (overview.project) {
      return [{ project: overview.project, maps: overview.maps || [], artifacts: [] }];
    }
    return [];
  }, [overview]);

  const [selectedProjectId, setSelectedProjectId] = useState(
    () => overview.project?.id || overview.projects?.[0]?.project.id || '',
  );
  const [mapByProject, setMapByProject] = useState<Record<string, string>>({});
  const [deletedIds, setDeletedIds] = useState<Set<string>>(() => new Set());
  const [tab, setTab] = useState<'maps' | 'artifacts'>('maps');
  const [refreshing, setRefreshing] = useState(false);
  const [sidebarOpen, setSidebarOpen] = useState(true);

  const [createOpen, setCreateOpen] = useState(false);
  const [newTitle, setNewTitle] = useState('');
  const [newRootText, setNewRootText] = useState('');
  const [creating, setCreating] = useState(false);

  // 当项目列表因集合成员变动而变化时，保证选中项目有效
  useEffect(() => {
    if (projects.length === 0) {
      setSelectedProjectId('');
      return;
    }
    if (!projects.some((p) => p.project.id === selectedProjectId)) {
      setSelectedProjectId(overview.project?.id || projects[0].project.id);
    }
  }, [projects, selectedProjectId, overview.project]);

  const activeProjectView = useMemo(() => {
    if (!projects.length) return null;
    return projects.find((p) => p.project.id === selectedProjectId) || projects[0];
  }, [projects, selectedProjectId]);

  const projectId = activeProjectView?.project.id || '';
  const maps: ShareMapItem[] = useMemo(
    () => (activeProjectView?.maps || []).filter((m) => !deletedIds.has(m.id)),
    [activeProjectView, deletedIds],
  );
  const candidateMapId = mapByProject[projectId];
  const activeMapId = maps.some((m) => m.id === candidateMapId) ? (candidateMapId as string) : (maps[0]?.id || '');

  const confirmDiscardDirty = useCallback((): boolean => {
    const st = useMapStore.getState();
    if (canWrite && tab === 'maps' && st.mapId && st.dirty) {
      return window.confirm('当前导图有尚未保存到服务端的修改，切换后将丢失这些修改。确定继续吗？');
    }
    return true;
  }, [canWrite, tab]);

  const selectProject = useCallback((pid: string) => {
    if (pid !== projectId && !confirmDiscardDirty()) return;
    setSelectedProjectId(pid);
  }, [projectId, confirmDiscardDirty]);

  const selectMap = useCallback((mid: string) => {
    if (mid === activeMapId || !confirmDiscardDirty()) return;
    setMapByProject((prev) => ({ ...prev, [projectId]: mid }));
  }, [activeMapId, projectId, confirmDiscardDirty]);

  const switchTab = useCallback((next: 'maps' | 'artifacts') => {
    if (next !== tab && !confirmDiscardDirty()) return;
    setTab(next);
  }, [tab, confirmDiscardDirty]);

  const handleMapDeleted = useCallback(
    async (deletedMapId: string) => {
      setDeletedIds((prev) => {
        const next = new Set(prev);
        next.add(deletedMapId);
        return next;
      });
      setMapByProject((prev) => {
        if (prev[projectId] !== deletedMapId) return prev;
        const next = { ...prev };
        delete next[projectId];
        return next;
      });
      await onRefreshOverview();
    },
    [projectId, onRefreshOverview],
  );

  async function handleRefreshOverviewClick() {
    setRefreshing(true);
    try {
      const ok = await onRefreshOverview();
      if (ok) toast.success('已刷新项目与导图列表');
    } finally {
      setRefreshing(false);
    }
  }

  async function handleCreateMap(e: FormEvent) {
    e.preventDefault();
    if (creating || !projectId || !canWrite) return;
    setCreating(true);
    try {
      const res = await apiFetch<{ map: MapResponse['map'] }>(
        `${base}/projects/${encodeURIComponent(projectId)}/maps`,
        {
          method: 'POST',
          body: {
            title: newTitle.trim(),
            root_text: newRootText.trim(),
          },
        },
      );
      const createdId = res.map?.id;
      toast.success('导图已创建');
      setCreateOpen(false);
      setNewTitle('');
      setNewRootText('');
      await onRefreshOverview();
      setTab('maps');
      if (createdId) {
        setMapByProject((prev) => ({ ...prev, [projectId]: createdId }));
      }
    } catch (err) {
      if (onLinkInvalid(err)) {
        setCreateOpen(false);
        return;
      }
      toast.error(getErrorMessage(err, '创建导图失败'));
    } finally {
      setCreating(false);
    }
  }

  return (
    <div className="min-h-screen bg-slate-50">
      <ShareHeader
        badgeLabel={mode === 'readonly' ? '只读浏览' : '读写协作'}
        badgeTone={mode === 'readonly' ? 'blue' : 'amber'}
      >
        <button
          type="button"
          data-testid="share-sidebar-toggle"
          onClick={() => setSidebarOpen((open) => !open)}
          title={sidebarOpen ? '收起侧边栏' : '展开侧边栏'}
          className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50"
        >
          {sidebarOpen ? <ChevronLeft className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />} 
          <span className="hidden sm:inline">{sidebarOpen ? '收起侧边栏' : '展开侧边栏'}</span>
        </button>
        {activeProjectView && isCollection && (
          <div
            className="flex min-w-0 items-center gap-2 border-l border-slate-200 pl-3"
            title={activeProjectView.project.description || undefined}
          >
            <FolderOpen className="h-4 w-4 shrink-0 text-indigo-600" />
            <h2 className="truncate text-sm font-semibold text-slate-900" data-testid="share-project-name">
              {activeProjectView.project.name}
            </h2>
          </div>
        )}
        {activeProjectView && (
          <div className="flex items-center gap-1 rounded-lg bg-slate-100 p-1">
            <button
              type="button"
              data-testid="share-tab-maps"
              onClick={() => switchTab('maps')}
              className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${
                tab === 'maps' ? 'bg-white text-indigo-700 shadow-sm' : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              <MapIcon className="h-3.5 w-3.5" />
              导图
              <span className="text-[11px] text-slate-400">{maps.length}</span>
            </button>
            <button
              type="button"
              data-testid="share-tab-artifacts"
              onClick={() => switchTab('artifacts')}
              className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${
                tab === 'artifacts' ? 'bg-white text-indigo-700 shadow-sm' : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              <Package className="h-3.5 w-3.5" />
              产物
              <span className="text-[11px] text-slate-400">{activeProjectView.artifacts?.length || 0}</span>
            </button>
          </div>
        )}
        {canWrite && tab === 'maps' && maps.length > 0 && (
          <span className="hidden text-xs text-slate-500 xl:inline">共 {maps.length} 张导图</span>
        )}
      </ShareHeader>

      <main
        className="mx-auto flex max-w-[1440px] flex-col gap-4 px-4 py-6 sm:px-6 lg:flex-row lg:items-start"
        data-testid="share-page"
      >
        {/* 左侧侧边栏：链接概览与项目集内项目（默认展开，可折叠） */}
        <aside
          data-testid="share-sidebar"
          className={sidebarOpen ? 'w-full shrink-0 lg:w-72' : 'hidden shrink-0 lg:block lg:w-12'}
        >
          {sidebarOpen ? (
            <div className="space-y-4 lg:sticky lg:top-20">
              <div className="rounded-xl border border-slate-200 bg-white p-4 shadow-sm">
                <div className="flex flex-wrap items-center gap-2 text-xs">
                  <span data-testid="share-scope-badge">
                    <Badge tone={isCollection ? 'indigo' : 'gray'}>
                      {isCollection ? '项目集协作链接' : '单项目协作链接'}
                    </Badge>
                  </span>
                  <span data-testid="share-mode-badge">
                    <Badge tone={mode === 'readonly' ? 'blue' : 'amber'}>
                      {mode === 'readonly' ? '只读模式' : '读写模式'}
                    </Badge>
                  </span>
                </div>
                {isCollection ? (
                  <h1
                    className="mt-2 flex items-center gap-2 text-lg font-bold text-slate-900"
                    data-testid="share-collection-name"
                  >
                    <Layers className="h-5 w-5 shrink-0 text-indigo-600" />
                    <span className="min-w-0 break-words">{overview.collection?.name || '项目集'}</span>
                  </h1>
                ) : (
                  <h1 className="mt-2 text-lg font-bold text-slate-900" data-testid="share-project-name">
                    {activeProjectView?.project.name || overview.project?.name || '协作项目'}
                  </h1>
                )}
                {(isCollection ? overview.collection?.description : activeProjectView?.project.description) && (
                  <p className="mt-1 text-sm text-slate-500">
                    {isCollection ? overview.collection?.description : activeProjectView?.project.description}
                  </p>
                )}
                <div className="mt-3 flex flex-wrap items-center gap-2">
                  <span
                    className="inline-flex items-center gap-1.5 rounded-full bg-slate-100 px-3 py-1 text-xs text-slate-600"
                    data-testid="share-expires"
                  >
                    <Clock className="h-3.5 w-3.5 text-slate-400" />
                    有效期至 {formatDateTime(overview.expires_at)}
                  </span>
                  <button
                    type="button"
                    data-testid="share-overview-refresh-button"
                    disabled={refreshing}
                    onClick={() => void handleRefreshOverviewClick()}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50 disabled:opacity-60"
                  >
                    <RefreshCw className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} />
                    刷新列表
                  </button>
                </div>
                <p className="mt-3 text-xs leading-relaxed text-slate-500">
                  {mode === 'readonly'
                    ? '你正在通过只读链接访问。可以浏览导图结构、历史版本与产物，并预览或下载产物文件；所有修改入口均已关闭。'
                    : '你正在通过读写链接访问。可以编辑并保存导图草稿、发布版本、新建或删除导图、修改或删除产物，还可以在下方「MCP 访问」中获取令牌通过 MCP 工具访问。'}
                </p>
              </div>

              {isCollection && (
                <div
                  className="rounded-xl border border-slate-200 bg-white p-4 shadow-sm"
                  data-testid="share-collection-projects"
                >
                  <div className="flex items-center gap-2 text-sm font-semibold text-slate-800">
                    <FolderKanban className="h-4 w-4 text-indigo-600" />
                    项目集内项目（{projects.length}）
                  </div>
                  <p className="mt-1 text-xs leading-relaxed text-slate-500">
                    动态覆盖项目集内当前及未来的项目；项目被移出项目集后将立即无法通过本链接访问。
                  </p>
                  {projects.length === 0 ? (
                    <div className="mt-3">
                      <EmptyState
                        title="项目集内暂时没有项目"
                        description="项目所有者将项目加入该项目集后，点击「刷新列表」即可看到。"
                      />
                    </div>
                  ) : (
                    <div className="mt-3 grid grid-cols-1 gap-2">
                      {projects.map((p) => {
                        const active = p.project.id === projectId;
                        return (
                          <button
                            key={p.project.id}
                            type="button"
                            data-testid="share-project-tab"
                            data-project-id={p.project.id}
                            onClick={() => selectProject(p.project.id)}
                            className={`flex flex-col items-start rounded-xl border p-3 text-left transition-colors ${
                              active
                                ? 'border-indigo-300 bg-indigo-50/70 ring-1 ring-indigo-200'
                                : 'border-slate-200 bg-white hover:border-indigo-200 hover:bg-slate-50'
                            }`}
                          >
                            <span className={`text-sm font-semibold ${active ? 'text-indigo-800' : 'text-slate-800'}`}>
                              {p.project.name}
                            </span>
                            <span className="mt-1 text-xs text-slate-500">
                              {p.maps.length} 个导图 · {p.artifacts?.length || 0} 个产物
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  )}
                </div>
              )}
            </div>
          ) : (
            <div className="flex flex-col items-center gap-2 rounded-xl border border-slate-200 bg-white p-2 shadow-sm lg:sticky lg:top-20">
              <button
                type="button"
                data-testid="share-sidebar-expand"
                onClick={() => setSidebarOpen(true)}
                title="展开侧边栏"
                className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-slate-500 hover:bg-slate-100 hover:text-slate-700"
              >
                <ChevronRight className="h-4 w-4" />
              </button>
              {isCollection ? (
                <Layers className="h-4 w-4 text-indigo-600" />
              ) : (
                <FolderOpen className="h-4 w-4 text-indigo-600" />
              )}
            </div>
          )}
        </aside>

        <div className="min-w-0 flex-1 space-y-4">
        {activeProjectView && (
          <div className="space-y-4">
            {tab === 'maps' ? (
              activeMapId ? (
                <div className="flex flex-col gap-4 lg:flex-row lg:items-start">
                  {maps.length > 1 && (
                    <aside className="w-full shrink-0 rounded-xl border border-slate-200 bg-white p-3 shadow-sm lg:w-60">
                      <p className="px-1 pb-2 text-xs font-semibold text-slate-500">选择导图</p>
                      <div className="space-y-1.5">
                        {maps.map((m) => {
                          const active = m.id === activeMapId;
                          return (
                            <button
                              key={m.id}
                              type="button"
                              data-testid="share-map-item"
                              data-map-id={m.id}
                              onClick={() => selectMap(m.id)}
                              className={`w-full rounded-lg border px-3 py-2 text-left transition-colors ${
                                active
                                  ? 'border-indigo-300 bg-indigo-50 text-indigo-800'
                                  : 'border-transparent hover:bg-slate-50'
                              }`}
                            >
                              <p className="truncate text-xs font-medium">{m.title}</p>
                              <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-slate-500">
                                <span>{m.latest_version || '未发布'}</span>
                                {m.open_questions > 0 && (
                                  <span className="text-amber-700">待澄清 {m.open_questions}</span>
                                )}
                              </div>
                            </button>
                          );
                        })}
                      </div>
                    </aside>
                  )}
                  <div className="min-w-0 flex-1">
                    {maps.length > 1 && (
                      <div className="mb-3 flex items-center gap-2 rounded-xl border border-slate-200 bg-white px-3 py-2">
                        <label htmlFor="share-browse-map" className="text-xs font-medium text-slate-500">
                          切换导图
                        </label>
                        <select
                          id="share-browse-map"
                          data-testid="share-map-select"
                          value={activeMapId}
                          onChange={(e) => selectMap(e.target.value)}
                          className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs text-slate-800 focus:border-indigo-500 focus:outline-none"
                        >
                          {maps.map((m) => (
                            <option key={m.id} value={m.id}>
                              {m.title}（{m.question_count} 个问题）
                            </option>
                          ))}
                        </select>
                      </div>
                    )}
                    <ShareMapWorkspace
                      key={activeMapId}
                      base={base}
                      mapId={activeMapId}
                      canWrite={canWrite}
                      onMapDeleted={(id) => void handleMapDeleted(id)}
                      onOpenCreateMap={canWrite ? () => setCreateOpen(true) : undefined}
                      onLinkInvalid={onLinkInvalid}
                    />
                  </div>
                </div>
              ) : (
                <div className="rounded-xl border border-slate-200 bg-white p-6 shadow-sm" data-testid="share-no-maps">
                  <EmptyState
                    title="这个项目还没有导图"
                    description={
                      canWrite
                        ? '你可以直接新建第一张导图开始协作，导图创建后即可编辑并发布。'
                        : '项目所有者创建导图后，点击「刷新列表」即可查看。'
                    }
                    action={
                      canWrite ? (
                        <button
                          type="button"
                          data-testid="share-new-map-button"
                          onClick={() => setCreateOpen(true)}
                          className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-700"
                        >
                          <Plus className="h-4 w-4" /> 新建导图
                        </button>
                      ) : undefined
                    }
                  />
                </div>
              )
            ) : (
              <ShareArtifactPanel
                key={projectId}
                base={base}
                projectId={projectId}
                canWrite={canWrite}
                initialArtifacts={activeProjectView.artifacts}
                onLinkInvalid={onLinkInvalid}
                onChanged={() => { void onRefreshOverview(); }}
              />
            )}
          </div>
        )}

        {/* MCP 访问（仅读写模式） */}
        {canWrite && (
          <section className="pt-2 space-y-4" aria-label="MCP 访问">
            <div className="flex flex-wrap items-center justify-between gap-2 px-1">
              <h2 className="text-lg font-bold text-slate-900">MCP 访问</h2>
              <span className="text-xs text-slate-500">仅限读写模式 · 令牌权限跟随当前链接范围</span>
            </div>
            <ShareMcpPanel base={base} onLinkInvalid={onLinkInvalid} />
          </section>
        )}
        </div>
      </main>

      {/* 新建导图弹窗 */}
      {canWrite && (
        <Dialog
          open={createOpen}
          onClose={() => {
            if (!creating) setCreateOpen(false);
          }}
          title="新建导图"
          subtitle={`将在「${activeProjectView?.project.name || ''}」下创建导图`}
          size="sm"
          testId="share-create-map-dialog"
        >
          <form onSubmit={(e) => void handleCreateMap(e)} className="space-y-4">
            <div>
              <label htmlFor="share-new-map-title" className="block text-xs font-medium text-slate-700">
                导图标题
              </label>
              <input
                id="share-new-map-title"
                data-testid="share-create-map-title"
                data-autofocus
                type="text"
                value={newTitle}
                onChange={(e) => setNewTitle(e.target.value)}
                placeholder={activeProjectView?.project.name || '输入导图标题'}
                className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none"
              />
              <p className="mt-1 text-[11px] text-slate-400">留空则默认使用项目标题。</p>
            </div>
            <div>
              <label htmlFor="share-new-map-root" className="block text-xs font-medium text-slate-700">
                根节点内容（可选）
              </label>
              <input
                id="share-new-map-root"
                data-testid="share-create-map-root"
                type="text"
                value={newRootText}
                onChange={(e) => setNewRootText(e.target.value)}
                placeholder="默认为导图标题或项目名"
                className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none"
              />
            </div>
            <div className="flex justify-end gap-2 border-t border-slate-100 pt-3">
              <button
                type="button"
                disabled={creating}
                onClick={() => setCreateOpen(false)}
                className="rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                取消
              </button>
              <button
                type="submit"
                data-testid="share-create-map-submit"
                disabled={creating}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
              >
                {creating && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                创建导图
              </button>
            </div>
          </form>
        </Dialog>
      )}
    </div>
  );
}

function describeFatal(status: number | null, message: string): { title: string; hint: string } {
  if (status === 410) {
    if (message.includes('过期')) {
      return {
        title: '分享链接已过期',
        hint: '该协作链接已超过有效期，无法继续访问。如需继续协作，请联系项目所有者重新创建分享链接。',
      };
    }
    return {
      title: message.includes('吊销') ? '分享链接已被吊销' : '分享链接已失效',
      hint: '该协作链接已被项目所有者吊销（或已失效），当前无法继续查看或提交内容。请联系对方获取新的分享链接。',
    };
  }
  if (status === 404) {
    return {
      title: '分享链接不存在',
      hint: '请检查链接地址是否完整、是否复制有误；若链接无误，请联系项目所有者确认链接是否仍然有效。',
    };
  }
  return {
    title: '暂时无法打开协作链接',
    hint: '请稍后点击重试；若持续失败，请联系项目所有者确认分享服务是否正常。',
  };
}

/**
 * 分享协作入口（无需登录）。根据链接 mode / scope 呈现：
 * - qa：问答填写（只访问 /maps/{id} 与 /answers）
 * - readonly：导图、版本、产物只读浏览
 * - readwrite：导图与产物编辑、发布、新建/删除，以及 MCP 令牌自助管理
 * scope=collection 时展示集合名与 projects[] 项目列表。
 */
export function SharePage() {
  const { token = '' } = useParams();
  const base = `/api/share/${encodeURIComponent(token)}`;

  const [overview, setOverview] = useState<ShareOverview | null>(null);
  const [loading, setLoading] = useState(true);
  const [fatal, setFatal] = useState<{ message: string; status: number | null } | null>(null);

  const loadOverview = useCallback(async () => {
    if (!token) return;
    setLoading(true);
    setFatal(null);
    try {
      const res = await apiFetch<ShareOverview>(base);
      setOverview(res);
    } catch (err) {
      setOverview(null);
      setFatal({
        message: getErrorMessage(err, '分享链接无效'),
        status: err instanceof ApiError ? err.status : null,
      });
    } finally {
      setLoading(false);
    }
  }, [base, token]);

  const refreshOverview = useCallback(async (): Promise<boolean> => {
    try {
      const res = await apiFetch<ShareOverview>(base);
      setOverview(res);
      return true;
    } catch (err) {
      if (err instanceof ApiError && err.status === 410) {
        setFatal({ message: getErrorMessage(err, '分享链接已失效'), status: 410 });
        return false;
      }
      toast.error(getErrorMessage(err, '刷新项目与导图列表失败'));
      return false;
    }
  }, [base]);

  const handleFatal = useCallback((message: string, status: number | null) => {
    setOverview(null);
    setFatal({ message, status });
  }, []);

  const onLinkInvalid = useCallback(
    (err: unknown): boolean => {
      if (err instanceof ApiError && err.status === 410) {
        handleFatal(getErrorMessage(err, '分享链接已失效'), 410);
        return true;
      }
      return false;
    },
    [handleFatal],
  );

  useEffect(() => {
    void loadOverview();
  }, [loadOverview]);

  if (loading) {
    return (
      <div className="min-h-screen bg-slate-50">
        <QaShareHeader />
        <LoadingState text="正在打开协作链接…" />
      </div>
    );
  }

  if (fatal || !overview) {
    const status = fatal?.status ?? null;
    const message = fatal?.message || '分享链接无效';
    const desc = describeFatal(status, message);
    return (
      <div className="min-h-screen bg-slate-50">
        <QaShareHeader />
        <div
          className="mx-auto max-w-xl px-4 py-14"
          data-testid="share-error"
          data-status={status ?? ''}
        >
          <div className="rounded-2xl border border-slate-200 bg-white px-6 py-10 text-center shadow-sm">
            <div className="mx-auto flex h-14 w-14 items-center justify-center rounded-full bg-amber-50 text-amber-600 ring-8 ring-amber-50/50">
              <Link2Off className="h-7 w-7" />
            </div>
            <h1 className="mt-5 text-lg font-bold text-slate-900" data-testid="share-error-title">
              {desc.title}
            </h1>
            <p className="mt-2 text-sm font-medium text-slate-700">{message}</p>
            <p className="mx-auto mt-3 max-w-md text-xs leading-relaxed text-slate-500">{desc.hint}</p>
            <div className="mt-7">
              <button
                type="button"
                data-testid="share-error-retry"
                onClick={() => void loadOverview()}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                重新检查链接
              </button>
            </div>
          </div>
        </div>
      </div>
    );
  }

  const mode = overview.mode || 'qa';
  if (mode === 'qa') {
    return <QaContent base={base} overview={overview} onFatal={handleFatal} />;
  }

  return (
    <BrowseContent
      base={base}
      overview={overview}
      onLinkInvalid={onLinkInvalid}
      onRefreshOverview={refreshOverview}
    />
  );
}
