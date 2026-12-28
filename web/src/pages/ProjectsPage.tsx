import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router';
import {
  ArrowRight,
  Boxes,
  FolderKanban,
  HelpCircle,
  Inbox,
  Loader2,
  Map as MapIcon,
  Plus,
  RefreshCw,
  Sparkles,
} from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { formatDateTime } from '../lib/format';
import type { Project } from '../types';
import { refreshInboxSummary, useInboxStore } from '../store/inboxStore';
import { toast } from '../store/toastStore';
import { Dialog } from '../components/ui/Dialog';
import { Badge, EmptyState, ErrorState, LoadingState } from '../components/ui/StateViews';

export function ProjectsPage() {
  const navigate = useNavigate();
  const openQuestions = useInboxStore((s) => s.openQuestions);
  const unackedRevisions = useInboxStore((s) => s.unackedRevisions);

  const [projects, setProjects] = useState<Project[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [description, setDescription] = useState('');
  const [formError, setFormError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);

  const loadProjects = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    setError(null);
    try {
      const data = await apiFetch<{ projects: Project[] }>('/api/projects');
      setProjects(data.projects || []);
    } catch (err) {
      setError(getErrorMessage(err, '加载项目失败'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadProjects();
    void refreshInboxSummary();
  }, [loadProjects]);

  function openCreateDialog() {
    setName('');
    setDescription('');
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
        body: { name: trimmedName, description: description.trim() },
      });
      toast.success(`已创建项目「${data.project.name}」`, {
        actions: [
          {
            label: '进入项目',
            primary: true,
            onClick: () => navigate(`/p/${data.project.id}`),
          },
        ],
      });
      setCreateOpen(false);
      void loadProjects(true);
      void refreshInboxSummary();
    } catch (err) {
      setFormError(getErrorMessage(err));
    } finally {
      setCreating(false);
    }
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
              void loadProjects();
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

      {/* 项目列表 */}
      <div className="mt-8 flex items-center justify-between">
        <h2 className="flex items-center gap-2 text-base font-semibold text-slate-800">
          <FolderKanban className="h-4 w-4 text-indigo-600" />
          全部项目
          <span className="rounded-full bg-slate-200/80 px-2 py-0.5 text-xs font-medium text-slate-600">
            {projects.length}
          </span>
        </h2>
      </div>

      <div className="mt-4">
        {loading ? (
          <LoadingState text="正在加载项目…" />
        ) : error ? (
          <ErrorState message={error} onRetry={() => void loadProjects()} />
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
        ) : (
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
            {projects.map((p) => {
              const qCount = p.open_questions ?? 0;
              const uCount = p.unacked_revisions ?? 0;
              return (
                <div
                  key={p.id}
                  data-testid="project-card"
                  role="button"
                  tabIndex={0}
                  onClick={() => navigate(`/p/${p.id}`)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') navigate(`/p/${p.id}`);
                  }}
                  className="group flex cursor-pointer flex-col rounded-xl border border-slate-200 bg-white p-5 shadow-xs transition-all hover:-translate-y-0.5 hover:border-indigo-300 hover:shadow-md"
                >
                  <div className="flex items-start justify-between gap-3">
                    <h3 className="text-base font-semibold text-slate-900 group-hover:text-indigo-700">
                      {p.name}
                    </h3>
                    <ArrowRight className="h-4 w-4 shrink-0 text-slate-300 transition-transform group-hover:translate-x-0.5 group-hover:text-indigo-500" />
                  </div>
                  <p className="mt-1.5 line-clamp-2 min-h-[2.5rem] text-xs leading-5 text-slate-500">
                    {p.description || '暂无项目描述'}
                  </p>

                  <div className="mt-4 flex flex-wrap items-center gap-2">
                    {qCount > 0 ? (
                      <Badge tone="amber">
                        <HelpCircle className="h-3 w-3" />
                        待澄清 {qCount}
                      </Badge>
                    ) : (
                      <Badge tone="gray">待澄清 0</Badge>
                    )}
                    {uCount > 0 ? (
                      <Badge tone="indigo">
                        <Inbox className="h-3 w-3" />
                        Agent 未读 {uCount}
                      </Badge>
                    ) : (
                      <Badge tone="gray">未读变更 0</Badge>
                    )}
                  </div>

                  <div className="mt-4 flex items-center justify-between border-t border-slate-100 pt-3 text-xs text-slate-400">
                    <span className="flex items-center gap-3">
                      <span className="inline-flex items-center gap-1">
                        <MapIcon className="h-3.5 w-3.5" />
                        {p.map_count ?? 0} 导图
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <Boxes className="h-3.5 w-3.5" />
                        {p.artifact_count ?? 0} 产物
                      </span>
                    </span>
                    <span>{formatDateTime(p.updated_at)}</span>
                  </div>
                </div>
              );
            })}
          </div>
        )}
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
          {formError && (
            <div role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
              {formError}
            </div>
          )}
        </form>
      </Dialog>
    </div>
  );
}
