import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router';
import {
  ArrowRight,
  Boxes,
  ChevronRight,
  GitBranch,
  HelpCircle,
  Inbox,
  Layers,
  Loader2,
  Map as MapIcon,
  Package,
  Pencil,
  Plus,
  Share2,
  Trash2,
} from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { artifactKindLabel, formatDateTime } from '../lib/format';
import type { ArtifactSummary, MapListItem, Project, ProjectDetailResponse } from '../types';
import { Badge, EmptyState, ErrorState, LoadingState } from '../components/ui/StateViews';
import { Dialog } from '../components/ui/Dialog';
import { ConfirmDialog } from '../components/ui/ConfirmDialog';
import { VersionView } from '../components/VersionView';
import { ShareDialog } from '../components/ShareDialog';
import { toast } from '../store/toastStore';

type TabKey = 'maps' | 'versions' | 'artifacts';

function parseTab(v: string | null): TabKey {
  if (v === 'versions' || v === 'artifacts' || v === 'maps') return v;
  return 'maps';
}

export function ProjectDetailPage() {
  const { projectId = '' } = useParams();
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();

  const tab = parseTab(searchParams.get('tab'));
  const selectedMapParam = searchParams.get('map');
  const revParam = searchParams.get('rev');
  const initialMinor = revParam && /^\d+$/.test(revParam) ? Number(revParam) : null;

  const [data, setData] = useState<ProjectDetailResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // 新建导图
  const [mapCreateOpen, setMapCreateOpen] = useState(false);
  const [mapTitle, setMapTitle] = useState('');
  const [rootText, setRootText] = useState('');
  const [rootTouched, setRootTouched] = useState(false);
  const [mapFormError, setMapFormError] = useState<string | null>(null);
  const [mapCreating, setMapCreating] = useState(false);

  // 编辑项目
  const [editOpen, setEditOpen] = useState(false);
  const [editName, setEditName] = useState('');
  const [editDesc, setEditDesc] = useState('');
  const [editError, setEditError] = useState<string | null>(null);
  const [editSaving, setEditSaving] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);

  // 分享协作
  const [shareOpen, setShareOpen] = useState(false);

  const load = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setError(null);
    try {
      const res = await apiFetch<ProjectDetailResponse>(`/api/projects/${encodeURIComponent(projectId)}`);
      setData({
        project: res.project,
        maps: res.maps || [],
        artifacts: res.artifacts || [],
      });
    } catch (err) {
      setError(getErrorMessage(err, '加载项目详情失败'));
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    void load();
  }, [load]);

  function switchTab(next: TabKey) {
    const params = new URLSearchParams(searchParams);
    if (next === 'maps') params.delete('tab');
    else params.set('tab', next);
    setSearchParams(params, { replace: true });
  }

  function openMapCreate() {
    setMapTitle('');
    setRootText('');
    setRootTouched(false);
    setMapFormError(null);
    setMapCreateOpen(true);
  }

  async function handleCreateMap(e?: FormEvent) {
    e?.preventDefault();
    if (mapCreating) return;
    const title = mapTitle.trim();
    setMapCreating(true);
    setMapFormError(null);
    try {
      const body: Record<string, string> = { title };
      const rt = rootText.trim();
      if (rt) body.root_text = rt;
      const res = await apiFetch<{ map: { id: string; title: string } }>(
        `/api/projects/${encodeURIComponent(projectId)}/maps`,
        { method: 'POST', body },
      );
      toast.success(`已创建导图「${res.map.title || title}」`);
      setMapCreateOpen(false);
      navigate(`/p/${projectId}/m/${res.map.id}`);
    } catch (err) {
      setMapFormError(getErrorMessage(err));
    } finally {
      setMapCreating(false);
    }
  }

  async function handleEditProject(e?: FormEvent) {
    e?.preventDefault();
    if (editSaving) return;
    if (!editName.trim()) {
      setEditError('项目名称不能为空');
      return;
    }
    setEditSaving(true);
    setEditError(null);
    try {
      await apiFetch(`/api/projects/${encodeURIComponent(projectId)}`, {
        method: 'PATCH',
        body: { name: editName.trim(), description: editDesc.trim() },
      });
      toast.success('项目信息已保存');
      setEditOpen(false);
      void load();
    } catch (err) {
      setEditError(getErrorMessage(err));
    } finally {
      setEditSaving(false);
    }
  }

  async function handleDeleteProject() {
    await apiFetch(`/api/projects/${encodeURIComponent(projectId)}`, { method: 'DELETE' });
    toast.success('项目已删除');
    navigate('/', { replace: true });
  }

  const maps = data?.maps || [];
  const artifacts = data?.artifacts || [];
  const effectiveMapId =
    selectedMapParam && maps.some((m) => m.id === selectedMapParam)
      ? selectedMapParam
      : maps[0]?.id || '';
  const effectiveMap = maps.find((m) => m.id === effectiveMapId);

  return (
    <div className="mx-auto w-full max-w-7xl px-4 py-6 sm:px-6">
      {/* 面包屑与项目头部 */}
      <nav className="flex items-center gap-1 text-xs text-slate-400">
        <button type="button" onClick={() => navigate('/')} className="hover:text-indigo-600">
          项目
        </button>
        <ChevronRight className="h-3 w-3" />
        <span className="text-slate-600">{data?.project.name || projectId}</span>
      </nav>

      {loading && !data ? (
        <LoadingState text="正在加载项目详情…" />
      ) : error && !data ? (
        <div className="mt-6">
          <ErrorState message={error} onRetry={() => void load()} />
        </div>
      ) : data ? (
        <>
          <div className="mt-3 flex flex-wrap items-start justify-between gap-4">
            <div className="min-w-0">
              <h1 className="text-2xl font-bold text-slate-900">{data.project.name}</h1>
              {data.project.description && (
                <p className="mt-1.5 max-w-3xl text-sm text-slate-500">{data.project.description}</p>
              )}
              <p className="mt-2 text-xs text-slate-400">最近更新：{formatDateTime(data.project.updated_at)}</p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                data-testid="share-open-button"
                onClick={() => setShareOpen(true)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
              >
                <Share2 className="h-3.5 w-3.5" />
                分享协作
              </button>
              <button
                type="button"
                onClick={() => {
                  setEditName(data.project.name);
                  setEditDesc(data.project.description || '');
                  setEditError(null);
                  setEditOpen(true);
                }}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
              >
                <Pencil className="h-3.5 w-3.5" />
                编辑项目
              </button>
              <button
                type="button"
                onClick={() => setDeleteOpen(true)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-500 hover:border-red-200 hover:bg-red-50 hover:text-red-600"
              >
                <Trash2 className="h-3.5 w-3.5" />
                删除
              </button>
              <button
                type="button"
                data-testid="map-create-button"
                onClick={openMapCreate}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white shadow-sm hover:bg-indigo-700"
              >
                <Plus className="h-4 w-4" />
                新建导图
              </button>
            </div>
          </div>

          {/* 标签页 */}
          <div className="mt-6 flex items-center gap-1 border-b border-slate-200">
            <button
              type="button"
              data-testid="tab-maps"
              onClick={() => switchTab('maps')}
              className={`-mb-px inline-flex items-center gap-1.5 border-b-2 px-4 py-2.5 text-sm font-medium transition-colors ${
                tab === 'maps'
                  ? 'border-indigo-600 text-indigo-700'
                  : 'border-transparent text-slate-500 hover:text-slate-800'
              }`}
            >
              <MapIcon className="h-4 w-4" />
              导图
              <span className="rounded-full bg-slate-100 px-1.5 text-xs text-slate-600">{maps.length}</span>
            </button>
            <button
              type="button"
              data-testid="tab-versions"
              onClick={() => switchTab('versions')}
              className={`-mb-px inline-flex items-center gap-1.5 border-b-2 px-4 py-2.5 text-sm font-medium transition-colors ${
                tab === 'versions'
                  ? 'border-indigo-600 text-indigo-700'
                  : 'border-transparent text-slate-500 hover:text-slate-800'
              }`}
            >
              <GitBranch className="h-4 w-4" />
              版本
            </button>
            <button
              type="button"
              data-testid="tab-artifacts"
              onClick={() => switchTab('artifacts')}
              className={`-mb-px inline-flex items-center gap-1.5 border-b-2 px-4 py-2.5 text-sm font-medium transition-colors ${
                tab === 'artifacts'
                  ? 'border-indigo-600 text-indigo-700'
                  : 'border-transparent text-slate-500 hover:text-slate-800'
              }`}
            >
              <Package className="h-4 w-4" />
              产物
              <span className="rounded-full bg-slate-100 px-1.5 text-xs text-slate-600">{artifacts.length}</span>
            </button>
          </div>

          <div className="mt-5">
            {tab === 'maps' && (
              <>
                {maps.length === 0 ? (
                  <EmptyState
                    icon={<MapIcon className="h-5 w-5" />}
                    title="该项目还没有导图"
                    description="新建一张需求导图，在画布上梳理主题、问题与决策。"
                    action={
                      <button
                        type="button"
                        onClick={openMapCreate}
                        className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700"
                      >
                        <Plus className="h-4 w-4" />
                        新建导图
                      </button>
                    }
                  />
                ) : (
                  <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
                    {maps.map((m: MapListItem) => {
                      const q = m.open_questions ?? 0;
                      const u = m.unacked_revisions ?? 0;
                      return (
                        <div
                          key={m.id}
                          role="button"
                          tabIndex={0}
                          onClick={() => navigate(`/p/${projectId}/m/${m.id}`)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') navigate(`/p/${projectId}/m/${m.id}`);
                          }}
                          className="group flex cursor-pointer flex-col rounded-xl border border-slate-200 bg-white p-5 transition-all hover:-translate-y-0.5 hover:border-indigo-300 hover:shadow-md"
                        >
                          <div className="flex items-start justify-between gap-2">
                            <div className="min-w-0">
                              <h3 className="text-base font-semibold text-slate-900 group-hover:text-indigo-700">
                                {m.title}
                              </h3>
                              {!m.own_title && (
                                <p className="mt-0.5 text-[11px] text-slate-400">继承项目标题</p>
                              )}
                            </div>
                            <ArrowRight className="h-4 w-4 shrink-0 text-slate-300 group-hover:text-indigo-500" />
                          </div>

                          <div className="mt-2.5 flex flex-wrap items-center gap-2 text-xs">
                            <span className="inline-flex items-center gap-1 text-slate-600">
                              <Layers className="h-3.5 w-3.5 text-slate-400" />
                              当前版本：
                              <span className="font-semibold text-slate-800">
                                {m.latest_version || `未发布（v${m.major}.0）`}
                              </span>
                            </span>
                            {m.draft_dirty && <Badge tone="amber">有未发布修改</Badge>}
                          </div>

                          <div className="mt-3 flex flex-wrap items-center gap-2">
                            {q > 0 ? (
                              <Badge tone="amber">
                                <HelpCircle className="h-3 w-3" />
                                待澄清 {q}
                              </Badge>
                            ) : (
                              <Badge tone="gray">待澄清 0</Badge>
                            )}
                            {u > 0 ? (
                              <Badge tone="indigo">
                                <Inbox className="h-3 w-3" />
                                Agent 未读 {u}
                              </Badge>
                            ) : (
                              <Badge tone="gray">Agent 未读 0</Badge>
                            )}
                          </div>

                          <div className="mt-4 flex items-center justify-between border-t border-slate-100 pt-3 text-xs text-slate-400">
                            <span>
                              {m.latest_published_at
                                ? `发布于 ${formatDateTime(m.latest_published_at)}`
                                : '尚未发布'}
                            </span>
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation();
                                const params = new URLSearchParams(searchParams);
                                params.set('tab', 'versions');
                                params.set('map', m.id);
                                params.delete('rev');
                                setSearchParams(params);
                              }}
                              className="font-medium text-indigo-600 hover:underline"
                            >
                              查看版本
                            </button>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </>
            )}

            {tab === 'versions' && (
              <div>
                {maps.length > 0 && (
                  <div className="mb-4 flex flex-wrap items-center gap-2.5">
                    <span className="text-xs font-medium text-slate-500">导图筛选：</span>
                    <select
                      value={effectiveMapId}
                      onChange={(e) => {
                        const params = new URLSearchParams(searchParams);
                        params.set('tab', 'versions');
                        params.set('map', e.target.value);
                        params.delete('rev');
                        setSearchParams(params, { replace: true });
                      }}
                      className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-sm text-slate-800 focus:border-indigo-500 focus:outline-none"
                    >
                      {maps.map((m) => (
                        <option key={m.id} value={m.id}>
                          {m.title}（{m.latest_version || '未发布'}）
                        </option>
                      ))}
                    </select>
                  </div>
                )}
                <VersionView
                  mapId={effectiveMapId}
                  projectId={projectId}
                  mapTitle={effectiveMap?.title}
                  initialMinor={initialMinor}
                  onRestored={() => void load()}
                />
              </div>
            )}

            {tab === 'artifacts' && (
              <>
                {artifacts.length === 0 ? (
                  <EmptyState
                    icon={<Boxes className="h-5 w-5" />}
                    title="暂无产物"
                    description="Agent 可通过 MCP 将架构图、交互原型等产物发布到此项目。"
                  />
                ) : (
                  <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
                    {artifacts.map((a: ArtifactSummary) => (
                      <div
                        key={a.id}
                        data-testid="artifact-card"
                        role="button"
                        tabIndex={0}
                        onClick={() => navigate(`/p/${projectId}/a/${a.id}`)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') navigate(`/p/${projectId}/a/${a.id}`);
                        }}
                        className="group flex cursor-pointer flex-col rounded-xl border border-slate-200 bg-white p-5 transition-all hover:-translate-y-0.5 hover:border-indigo-300 hover:shadow-md"
                      >
                        <div className="flex items-start justify-between gap-3">
                          <div className="flex items-center gap-2.5 min-w-0">
                            <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-indigo-50 text-indigo-600">
                              <Package className="h-4 w-4" />
                            </span>
                            <div className="min-w-0">
                              <h3 className="truncate font-semibold text-slate-900 group-hover:text-indigo-700">
                                {a.name}
                              </h3>
                              <p className="text-xs text-slate-400">{artifactKindLabel(a.kind)}</p>
                            </div>
                          </div>
                          <Badge tone="indigo">{a.latest_version ? `v${a.latest_version}` : '暂无版本'}</Badge>
                        </div>
                        {a.description && (
                          <p className="mt-3 line-clamp-2 text-xs text-slate-500">{a.description}</p>
                        )}
                        <div className="mt-4 flex items-center justify-between border-t border-slate-100 pt-3 text-xs text-slate-400">
                          <span>{a.version_count ?? 0} 个版本</span>
                          <span>{a.latest_published_at ? formatDateTime(a.latest_published_at) : '—'}</span>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </>
            )}
          </div>
        </>
      ) : null}

      {/* 新建导图弹窗 */}
      <Dialog
        open={mapCreateOpen}
        onClose={() => {
          if (!mapCreating) setMapCreateOpen(false);
        }}
        title="新建导图"
        subtitle="创建后直接进入导图编辑器，可通过 Tab / Enter 快速扩展节点"
        size="sm"
        closeOnBackdrop={!mapCreating}
        footer={
          <>
            <button
              type="button"
              disabled={mapCreating}
              onClick={() => setMapCreateOpen(false)}
              className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
            >
              取消
            </button>
            <button
              type="button"
              data-testid="map-create-submit"
              disabled={mapCreating}
              onClick={() => void handleCreateMap()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
            >
              {mapCreating && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              创建并编辑
            </button>
          </>
        }
      >
        <form onSubmit={handleCreateMap} className="space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-700">
              导图标题
            </label>
            <input
              data-testid="map-title-input"
              data-autofocus
              value={mapTitle}
              onChange={(e) => {
                setMapTitle(e.target.value);
                if (!rootTouched) setRootText(e.target.value);
                if (mapFormError) setMapFormError(null);
              }}
              placeholder={`留空则继承项目标题「${data?.project.name ?? ''}」`}
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-700">根节点文本</label>
            <textarea
              data-testid="map-root-text-input"
              value={rootText}
              onChange={(e) => {
                setRootTouched(true);
                setRootText(e.target.value);
              }}
              rows={2}
              placeholder="默认与导图标题一致；标题留空时用项目名称"
              className="mt-1.5 w-full resize-none rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          {mapFormError && (
            <div role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
              {mapFormError}
            </div>
          )}
        </form>
      </Dialog>

      {/* 编辑项目弹窗 */}
      <Dialog
        open={editOpen}
        onClose={() => {
          if (!editSaving) setEditOpen(false);
        }}
        title="编辑项目"
        size="sm"
        footer={
          <>
            <button
              type="button"
              disabled={editSaving}
              onClick={() => setEditOpen(false)}
              className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            >
              取消
            </button>
            <button
              type="button"
              disabled={editSaving}
              onClick={() => void handleEditProject()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
            >
              {editSaving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              保存
            </button>
          </>
        }
      >
        <form onSubmit={handleEditProject} className="space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-700">项目名称</label>
            <input
              data-autofocus
              value={editName}
              onChange={(e) => setEditName(e.target.value)}
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-700">项目描述</label>
            <textarea
              value={editDesc}
              onChange={(e) => setEditDesc(e.target.value)}
              rows={3}
              className="mt-1.5 w-full resize-none rounded-lg border border-slate-300 px-3 py-2 text-sm"
            />
          </div>
          {editError && <p className="text-xs text-red-600">{editError}</p>}
        </form>
      </Dialog>

      <ConfirmDialog
        open={deleteOpen}
        title="删除项目"
        message={
          <p>
            确定删除项目「{data?.project.name}」吗？项目下的导图、版本与产物关联将被移除，此操作不可撤销。
          </p>
        }
        confirmText="确认删除"
        onConfirm={handleDeleteProject}
        onClose={() => setDeleteOpen(false)}
      />

      <ShareDialog
        open={shareOpen}
        projectId={projectId}
        projectName={data?.project.name}
        onClose={() => setShareOpen(false)}
      />
    </div>
  );
}
