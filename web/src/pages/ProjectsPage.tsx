import { useCallback, useEffect, useMemo, useState, type FormEvent, type ReactNode } from 'react';
import { useNavigate } from 'react-router';
import {
  ArrowRight,
  FolderKanban,
  FolderOpen,
  FolderPlus,
  FolderTree,
  HelpCircle,
  Inbox,
  Link2,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
} from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import type { Collection, Project } from '../types';
import { refreshInboxSummary, useInboxStore } from '../store/inboxStore';
import { toast } from '../store/toastStore';
import { Dialog } from '../components/ui/Dialog';
import { ConfirmDialog } from '../components/ui/ConfirmDialog';
import { EmptyState, ErrorState, LoadingState } from '../components/ui/StateViews';
import { ProjectCard } from '../components/ProjectCard';
import { CollectionDialog, type CollectionInput } from '../components/CollectionDialog';
import { CollectionShareDialog } from '../components/ShareDialog';
import { MoveProjectDialog } from '../components/MoveProjectDialog';

/** 侧栏筛选项：全部项目 / 未分组。 */
const ALL = 'all';
const UNGROUPED = 'ungrouped';

interface ProjectGroup {
  key: string;
  title: string;
  description: string;
  collection: Collection | null;
  items: Project[];
}

export function ProjectsPage() {
  const navigate = useNavigate();
  const openQuestions = useInboxStore((s) => s.openQuestions);
  const unackedRevisions = useInboxStore((s) => s.unackedRevisions);

  const [projects, setProjects] = useState<Project[]>([]);
  const [collections, setCollections] = useState<Collection[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [filter, setFilter] = useState<string>(ALL);

  // 新建项目对话框
  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [newCollectionId, setNewCollectionId] = useState('');
  const [formError, setFormError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);

  // 项目集对话框（新建 / 编辑）、删除确认、移动项目
  const [collectionDialog, setCollectionDialog] = useState<{
    open: boolean;
    mode: 'create' | 'edit';
    collection: Collection | null;
  }>({ open: false, mode: 'create', collection: null });
  const [deleteTarget, setDeleteTarget] = useState<Collection | null>(null);
  const [moveProject, setMoveProject] = useState<Project | null>(null);
  const [shareCollection, setShareCollection] = useState<Collection | null>(null);

  const loadData = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError(null);
    try {
      const [projectData, collectionData] = await Promise.all([
        apiFetch<{ projects: Project[] }>('/api/projects'),
        apiFetch<{ collections: Collection[] }>('/api/collections'),
      ]);
      setProjects(projectData.projects || []);
      setCollections(collectionData.collections || []);
    } catch (err) {
      setError(getErrorMessage(err, '加载项目失败'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadData();
    void refreshInboxSummary();
  }, [loadData]);

  // 选中的项目集被删除后回落到「全部项目」
  useEffect(() => {
    if (filter !== ALL && filter !== UNGROUPED && !collections.some((c) => c.id === filter)) {
      setFilter(ALL);
    }
  }, [collections, filter]);

  const knownIds = useMemo(() => new Set(collections.map((c) => c.id)), [collections]);

  /** 项目所属分组键：集合已不存在时视为未分组。 */
  const groupOf = useCallback(
    (p: Project) => (p.collection_id && knownIds.has(p.collection_id) ? p.collection_id : ''),
    [knownIds],
  );

  const counts = useMemo(() => {
    const map = new Map<string, number>();
    for (const p of projects) {
      const key = groupOf(p) || UNGROUPED;
      map.set(key, (map.get(key) ?? 0) + 1);
    }
    return map;
  }, [projects, groupOf]);

  const groups = useMemo<ProjectGroup[]>(() => {
    const byCollection: ProjectGroup[] = collections.map((c) => ({
      key: c.id,
      title: c.name,
      description: c.description || '',
      collection: c,
      items: projects.filter((p) => groupOf(p) === c.id),
    }));
    const ungrouped: ProjectGroup = {
      key: UNGROUPED,
      title: '未分组',
      description: '还没有归入任何项目集的项目',
      collection: null,
      items: projects.filter((p) => groupOf(p) === ''),
    };
    if (filter === ALL) return [...byCollection, ungrouped];
    if (filter === UNGROUPED) return [ungrouped];
    return byCollection.filter((g) => g.key === filter);
  }, [collections, projects, filter, groupOf]);

  const visibleGroups = groups.filter((g) => g.items.length > 0);
  const visibleCount = visibleGroups.reduce((n, g) => n + g.items.length, 0);
  const activeGroup = filter === ALL ? null : (groups[0] ?? null);
  const activeCollection = activeGroup?.collection ?? null;

  function openCreateDialog() {
    setName('');
    setDescription('');
    setNewCollectionId(activeCollection ? activeCollection.id : '');
    setFormError(null);
    setCreateOpen(true);
  }

  async function handleCreate(e?: FormEvent) {
    e?.preventDefault();
    if (creating) return;
    const trimmedName = name.trim();
    if (!trimmedName) {
      setFormError('请填写项目名称');
      return;
    }
    setCreating(true);
    setFormError(null);
    try {
      const data = await apiFetch<{ project: Project }>('/api/projects', {
        method: 'POST',
        body: {
          name: trimmedName,
          description: description.trim(),
          collection_id: newCollectionId,
        },
      });
      const target = collections.find((c) => c.id === newCollectionId);
      toast.success(
        target
          ? `已创建项目「${data.project.name}」并放入「${target.name}」`
          : `已创建项目「${data.project.name}」`,
        {
          actions: [
            {
              label: '进入项目',
              primary: true,
              onClick: () => navigate(`/p/${data.project.id}`),
            },
          ],
        },
      );
      setCreateOpen(false);
      void loadData(true);
      void refreshInboxSummary();
    } catch (err) {
      setFormError(getErrorMessage(err));
    } finally {
      setCreating(false);
    }
  }

  function openCreateCollection() {
    setCollectionDialog({ open: true, mode: 'create', collection: null });
  }

  function openEditCollection(c: Collection) {
    setCollectionDialog({ open: true, mode: 'edit', collection: c });
  }

  async function handleCollectionSubmit(input: CollectionInput) {
    if (collectionDialog.mode === 'edit' && collectionDialog.collection) {
      await apiFetch(`/api/collections/${collectionDialog.collection.id}`, {
        method: 'PATCH',
        body: input,
      });
      toast.success(`已更新项目集「${input.name}」`);
    } else {
      const data = await apiFetch<{ collection: Collection }>('/api/collections', {
        method: 'POST',
        body: input,
      });
      toast.success(`已创建项目集「${data.collection.name}」`);
    }
    setCollectionDialog((s) => ({ ...s, open: false }));
    await loadData(true);
  }

  async function handleDeleteCollection() {
    if (!deleteTarget) return;
    const target = deleteTarget;
    await apiFetch(`/api/collections/${target.id}`, { method: 'DELETE' });
    toast.success(`已删除项目集「${target.name}」，其中的项目已变为未分组`);
    setDeleteTarget(null);
    if (filter === target.id) setFilter(ALL);
    await loadData(true);
  }

  async function handleMove(project: Project, collectionId: string) {
    await apiFetch(`/api/projects/${project.id}`, {
      method: 'PATCH',
      body: {
        name: project.name,
        description: project.description ?? '',
        collection_id: collectionId,
      },
    });
    const target = collections.find((c) => c.id === collectionId);
    toast.success(target ? `已把「${project.name}」移动到「${target.name}」` : `已把「${project.name}」移出项目集`);
    setMoveProject(null);
    await loadData(true);
  }

  return (
    <div className="mx-auto w-full max-w-7xl px-4 py-7 sm:px-6">
      {/* 顶部：标题 + 新建 */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-bold text-slate-900">项目工作台</h1>
          <p className="mt-1 text-sm text-slate-500">管理项目需求导图、发布版本与交付产物</p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => {
              void loadData();
              void refreshInboxSummary();
            }}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm font-medium text-slate-600 hover:bg-slate-50"
          >
            <RefreshCw className="h-3.5 w-3.5" />
            刷新
          </button>
          <button
            type="button"
            data-testid="project-create-button"
            onClick={openCreateDialog}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white shadow-sm hover:bg-indigo-700"
          >
            <Plus className="h-4 w-4" />
            新建项目
          </button>
        </div>
      </div>

      {/* 待办概览 */}
      <div className="mt-6 grid grid-cols-1 gap-4 sm:grid-cols-2">
        <button
          type="button"
          onClick={() => navigate('/inbox')}
          className={`group flex items-center justify-between rounded-xl border p-5 text-left transition-all hover:shadow-md ${
            openQuestions > 0
              ? 'border-amber-200 bg-amber-50/70 hover:border-amber-300'
              : 'border-slate-200 bg-white hover:border-amber-200'
          }`}
        >
          <div className="flex items-center gap-4">
            <div
              className={`flex h-11 w-11 items-center justify-center rounded-xl ${
                openQuestions > 0 ? 'bg-amber-500 text-white' : 'bg-amber-100 text-amber-700'
              }`}
            >
              <HelpCircle className="h-5 w-5" />
            </div>
            <div>
              <div className="text-sm font-medium text-slate-600">待澄清问题</div>
              <div className="mt-0.5 text-2xl font-bold text-slate-900">
                待澄清 {openQuestions} 题
              </div>
            </div>
          </div>
          <span className="flex items-center gap-1 text-xs font-medium text-amber-700 group-hover:underline">
            前往处理 <ArrowRight className="h-3.5 w-3.5" />
          </span>
        </button>

        <button
          type="button"
          onClick={() => navigate('/inbox')}
          className={`group flex items-center justify-between rounded-xl border p-5 text-left transition-all hover:shadow-md ${
            unackedRevisions > 0
              ? 'border-indigo-200 bg-indigo-50/70 hover:border-indigo-300'
              : 'border-slate-200 bg-white hover:border-indigo-200'
          }`}
        >
          <div className="flex items-center gap-4">
            <div
              className={`flex h-11 w-11 items-center justify-center rounded-xl ${
                unackedRevisions > 0 ? 'bg-indigo-600 text-white' : 'bg-indigo-100 text-indigo-700'
              }`}
            >
              <Sparkles className="h-5 w-5" />
            </div>
            <div>
              <div className="text-sm font-medium text-slate-600">Agent 变更确认</div>
              <div className="mt-0.5 text-2xl font-bold text-slate-900">
                Agent 未读变更 {unackedRevisions} 条
              </div>
            </div>
          </div>
          <span className="flex items-center gap-1 text-xs font-medium text-indigo-700 group-hover:underline">
            前往查看 <ArrowRight className="h-3.5 w-3.5" />
          </span>
        </button>
      </div>

      {/* 项目集侧栏 + 项目列表 */}
      <div className="mt-8 flex flex-col gap-6 lg:flex-row lg:items-start">
        <aside className="w-full shrink-0 lg:w-64" data-testid="collection-sidebar">
          <div className="rounded-xl border border-slate-200 bg-white p-3">
            <div className="flex items-center justify-between gap-2 px-1">
              <h2 className="flex items-center gap-1.5 text-sm font-semibold text-slate-800">
                <FolderTree className="h-4 w-4 text-indigo-600" />
                项目集
                <span className="rounded-full bg-slate-200/80 px-2 py-0.5 text-xs font-medium text-slate-600">
                  {collections.length}
                </span>
              </h2>
              <button
                type="button"
                data-testid="collection-create-button"
                aria-label="新建项目集"
                onClick={openCreateCollection}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50"
              >
                <FolderPlus className="h-3.5 w-3.5" />
                新建
              </button>
            </div>

            <nav className="mt-2 space-y-1">
              <SidebarItem
                testId="collection-filter-all"
                icon={<FolderKanban className="h-4 w-4 shrink-0" />}
                label="全部项目"
                count={projects.length}
                active={filter === ALL}
                onSelect={() => setFilter(ALL)}
              />
              {collections.map((c) => (
                <SidebarItem
                  key={c.id}
                  testId="collection-filter"
                  collectionId={c.id}
                  icon={<FolderOpen className="h-4 w-4 shrink-0" />}
                  label={c.name}
                  count={counts.get(c.id) ?? 0}
                  active={filter === c.id}
                  onSelect={() => setFilter(c.id)}
                />
              ))}
              <SidebarItem
                testId="collection-filter-ungrouped"
                icon={<Inbox className="h-4 w-4 shrink-0" />}
                label="未分组"
                count={counts.get(UNGROUPED) ?? 0}
                active={filter === UNGROUPED}
                onSelect={() => setFilter(UNGROUPED)}
              />
            </nav>

            {collections.length === 0 && (
              <p className="mt-2 px-2 text-xs leading-5 text-slate-400">
                还没有项目集。创建项目集后，可以把项目分类存放进去。
              </p>
            )}
          </div>
        </aside>

        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 className="flex items-center gap-2 text-base font-semibold text-slate-800">
                <FolderKanban className="h-4 w-4 text-indigo-600" />
                {activeGroup ? activeGroup.title : '全部项目'}
                <span className="rounded-full bg-slate-200/80 px-2 py-0.5 text-xs font-medium text-slate-600">
                  {activeGroup ? activeGroup.items.length : projects.length}
                </span>
              </h2>
              {activeGroup && (
                <p className="mt-1 text-xs leading-5 text-slate-500">
                  {activeGroup.description || '这个项目集还没有填写描述'}
                </p>
              )}
            </div>
            {activeCollection && (
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  data-testid="collection-share-open-button"
                  onClick={() => setShareCollection(activeCollection)}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-indigo-200 bg-white px-3 py-1.5 text-xs font-medium text-indigo-700 hover:bg-indigo-50"
                >
                  <Link2 className="h-3.5 w-3.5" />
                  分享协作
                </button>
                <button
                  type="button"
                  data-testid="collection-edit-button"
                  onClick={() => openEditCollection(activeCollection)}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50"
                >
                  <Pencil className="h-3.5 w-3.5" />
                  编辑
                </button>
                <button
                  type="button"
                  data-testid="collection-delete-button"
                  onClick={() => setDeleteTarget(activeCollection)}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-red-200 bg-white px-3 py-1.5 text-xs font-medium text-red-600 hover:bg-red-50"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                  删除
                </button>
              </div>
            )}
          </div>

          <div className="mt-4">
            {loading ? (
              <LoadingState text="正在加载项目…" />
            ) : error ? (
              <ErrorState message={error} onRetry={() => void loadData()} />
            ) : projects.length === 0 ? (
              <EmptyState
                icon={<FolderKanban className="h-5 w-5" />}
                title="还没有项目"
                description="创建第一个项目来组织需求导图，或让 Agent 通过 MCP 工具为你自动创建。"
                action={
                  <button
                    type="button"
                    onClick={openCreateDialog}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700"
                  >
                    <Plus className="h-4 w-4" />
                    新建项目
                  </button>
                }
              />
            ) : visibleCount === 0 ? (
              <EmptyState
                icon={<FolderTree className="h-5 w-5" />}
                title={activeGroup ? `「${activeGroup.title}」下还没有项目` : '没有可显示的项目'}
                description="可以新建项目并选择这个项目集，或把已有项目移动到这里。"
                action={
                  <button
                    type="button"
                    onClick={openCreateDialog}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700"
                  >
                    <Plus className="h-4 w-4" />
                    新建项目
                  </button>
                }
              />
            ) : (
              <div className="space-y-6">
                {visibleGroups.map((g) => (
                  <section key={g.key} data-testid="project-group" data-group-key={g.key}>
                    {filter === ALL && (
                      <div className="mb-3 flex items-center gap-2">
                        {g.collection ? (
                          <FolderOpen className="h-4 w-4 text-indigo-500" />
                        ) : (
                          <Inbox className="h-4 w-4 text-slate-400" />
                        )}
                        <h3 className="text-sm font-semibold text-slate-700">{g.title}</h3>
                        <span className="rounded-full bg-slate-200/80 px-2 py-0.5 text-xs font-medium text-slate-600">
                          {g.items.length}
                        </span>
                        {g.collection && (
                          <button
                            type="button"
                            data-testid="collection-group-share-button"
                            data-collection-id={g.collection.id}
                            onClick={() => setShareCollection(g.collection)}
                            title={`分享项目集「${g.collection.name}」`}
                            className="ml-auto inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:border-indigo-200 hover:text-indigo-600"
                          >
                            <Link2 className="h-3 w-3" />
                            分享
                          </button>
                        )}
                      </div>
                    )}
                    <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
                      {g.items.map((p) => (
                        <ProjectCard
                          key={p.id}
                          project={p}
                          onOpen={(id) => navigate(`/p/${id}`)}
                          onMove={(project) => setMoveProject(project)}
                        />
                      ))}
                    </div>
                  </section>
                ))}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* 新建项目对话框 */}
      <Dialog
        open={createOpen}
        onClose={() => {
          if (!creating) setCreateOpen(false);
        }}
        title="新建项目"
        subtitle="项目是导图、版本与交付产物的容器"
        size="sm"
        closeOnBackdrop={!creating}
        footer={
          <>
            <button
              type="button"
              disabled={creating}
              onClick={() => setCreateOpen(false)}
              className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
            >
              取消
            </button>
            <button
              type="button"
              data-testid="project-create-submit"
              disabled={creating}
              onClick={() => void handleCreate()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
            >
              {creating && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              创建项目
            </button>
          </>
        }
      >
        <form onSubmit={handleCreate} className="space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-700">
              项目名称 <span className="text-red-500">*</span>
            </label>
            <input
              data-testid="project-name-input"
              data-autofocus
              value={name}
              onChange={(e) => {
                setName(e.target.value);
                if (formError) setFormError(null);
              }}
              placeholder="例如：智能客服系统重构"
              maxLength={200}
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-700">项目描述</label>
            <textarea
              data-testid="project-desc-input"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              rows={3}
              placeholder="简要描述项目背景与目标（可选）"
              className="mt-1.5 w-full resize-none rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          <div>
            <label htmlFor="project-collection-select" className="block text-xs font-medium text-slate-700">
              所属项目集
            </label>
            <select
              id="project-collection-select"
              data-testid="project-collection-select"
              value={newCollectionId}
              onChange={(e) => setNewCollectionId(e.target.value)}
              disabled={creating}
              className="mt-1.5 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            >
              <option value="">未分组</option>
              {collections.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </div>
          {formError && (
            <div role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
              {formError}
            </div>
          )}
        </form>
      </Dialog>

      {/* 项目集新建 / 编辑对话框 */}
      <CollectionDialog
        open={collectionDialog.open}
        mode={collectionDialog.mode}
        initialName={collectionDialog.collection?.name ?? ''}
        initialDescription={collectionDialog.collection?.description ?? ''}
        onClose={() => setCollectionDialog((s) => ({ ...s, open: false }))}
        onSubmit={handleCollectionSubmit}
        onOpenShare={
          collectionDialog.mode === 'edit' && collectionDialog.collection
            ? () => {
                const target = collectionDialog.collection;
                setCollectionDialog((s) => ({ ...s, open: false }));
                setShareCollection(target);
              }
            : undefined
        }
      />

      {/* 项目集协作分享链接 */}
      <CollectionShareDialog
        open={shareCollection !== null}
        collectionId={shareCollection?.id || ''}
        collectionName={shareCollection?.name}
        onClose={() => setShareCollection(null)}
      />

      {/* 删除项目集确认 */}
      <ConfirmDialog
        open={deleteTarget !== null}
        title="删除项目集"
        message={
          deleteTarget
            ? `确定删除项目集「${deleteTarget.name}」吗？其中的 ${counts.get(deleteTarget.id) ?? 0} 个项目不会被删除，只会变为未分组。`
            : ''
        }
        confirmText="删除项目集"
        danger
        confirmTestId="collection-delete-confirm"
        cancelTestId="collection-delete-cancel"
        onConfirm={handleDeleteCollection}
        onClose={() => setDeleteTarget(null)}
      />

      {/* 移动项目到项目集 */}
      <MoveProjectDialog
        open={moveProject !== null}
        project={moveProject}
        collections={collections}
        onClose={() => setMoveProject(null)}
        onSubmit={handleMove}
      />
    </div>
  );
}

interface SidebarItemProps {
  testId: string;
  collectionId?: string;
  icon: ReactNode;
  label: string;
  count: number;
  active: boolean;
  onSelect: () => void;
}

function SidebarItem({ testId, collectionId, icon, label, count, active, onSelect }: SidebarItemProps) {
  return (
    <button
      type="button"
      data-testid={testId}
      data-collection-id={collectionId}
      aria-pressed={active}
      onClick={onSelect}
      className={`flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-sm transition-colors ${
        active ? 'bg-indigo-50 font-medium text-indigo-700' : 'text-slate-600 hover:bg-slate-50'
      }`}
    >
      <span className="flex min-w-0 items-center gap-2">
        {icon}
        <span className="truncate">{label}</span>
      </span>
      <span
        className={`shrink-0 rounded-full px-2 py-0.5 text-xs font-medium ${
          active ? 'bg-indigo-100 text-indigo-700' : 'bg-slate-200/80 text-slate-600'
        }`}
      >
        {count}
      </span>
    </button>
  );
}
