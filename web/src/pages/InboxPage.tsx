import { useCallback, useEffect, useState } from 'react';
import { useNavigate } from 'react-router';
import { ArrowRight, CheckCircle2, GitBranch, HelpCircle, Inbox as InboxIcon, RefreshCw } from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { formatDateTime, publisherLabel } from '../lib/format';
import type { InboxResponse } from '../types';
import { refreshInboxSummary } from '../store/inboxStore';
import { Badge, EmptyState, ErrorState, LoadingState } from '../components/ui/StateViews';

function extractMinor(rev: { minor?: number; version: string }): number | null {
  if (typeof rev.minor === 'number') return rev.minor;
  const m = /(\d+)$/.exec(rev.version || '');
  return m ? Number(m[1]) : null;
}

export function InboxPage() {
  const navigate = useNavigate();
  const [data, setData] = useState<InboxResponse>({ open_questions: [], unacked_revisions: [] });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await apiFetch<InboxResponse>('/api/inbox');
      setData({
        open_questions: res.open_questions || [],
        unacked_revisions: res.unacked_revisions || [],
      });
      void refreshInboxSummary();
    } catch (err) {
      setError(getErrorMessage(err, '加载待办失败'));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const qCount = data.open_questions.length;
  const rCount = data.unacked_revisions.length;

  return (
    <div className="mx-auto w-full max-w-6xl px-4 py-7 sm:px-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="flex items-center gap-2.5 text-xl font-bold text-slate-900">
            <InboxIcon className="h-5 w-5 text-indigo-600" />
            待办中心
          </h1>
          <p className="mt-1 text-sm text-slate-500">汇总所有项目的待澄清问题与 Agent 发布的未读变更</p>
        </div>
        <div className="flex items-center gap-2.5">
          <Badge tone={qCount > 0 ? 'amber' : 'gray'}>待澄清 {qCount} 题</Badge>
          <Badge tone={rCount > 0 ? 'indigo' : 'gray'}>Agent 未读 {rCount} 条</Badge>
          <button
            type="button"
            onClick={() => void load()}
            disabled={loading}
            className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50 disabled:opacity-60"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            刷新
          </button>
        </div>
      </div>

      {loading ? (
        <LoadingState text="正在加载全项目待办…" />
      ) : error ? (
        <div className="mt-6">
          <ErrorState message={error} onRetry={() => void load()} />
        </div>
      ) : qCount === 0 && rCount === 0 ? (
        <div className="mt-6">
          <EmptyState
            icon={<CheckCircle2 className="h-5 w-5 text-emerald-500" />}
            title="没有待办事项"
            description="所有问题都已澄清，Agent 的变更也都已查阅。"
          />
        </div>
      ) : (
        <div className="mt-6 space-y-8">
          {/* 待澄清问题 */}
          <section>
            <h2 className="flex items-center gap-2 text-sm font-semibold text-slate-800">
              <HelpCircle className="h-4 w-4 text-amber-500" />
              待澄清问题
              <span className="rounded-full bg-amber-100 px-2 py-0.5 text-xs font-semibold text-amber-800">
                {qCount}
              </span>
            </h2>
            {qCount === 0 ? (
              <p className="mt-3 rounded-xl border border-dashed border-slate-200 bg-white px-4 py-5 text-center text-xs text-slate-400">
                当前没有待澄清的问题
              </p>
            ) : (
              <div className="mt-3 space-y-2.5">
                {data.open_questions.map((q, idx) => (
                  <div
                    key={`${q.map_id}-${q.node_id}-${idx}`}
                    data-testid="inbox-question"
                    role="button"
                    tabIndex={0}
                    onClick={() =>
                      navigate(`/p/${q.project_id}/m/${q.map_id}?node=${encodeURIComponent(q.node_id)}`)
                    }
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        navigate(`/p/${q.project_id}/m/${q.map_id}?node=${encodeURIComponent(q.node_id)}`);
                      }
                    }}
                    className="group flex cursor-pointer items-start justify-between gap-4 rounded-xl border border-slate-200 bg-white p-4 transition-all hover:border-amber-300 hover:shadow-sm"
                  >
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2 text-xs text-slate-500">
                        <span className="font-semibold text-slate-700">{q.project_name}</span>
                        <span className="text-slate-300">/</span>
                        <span>{q.map_title}</span>
                        {q.map_version && <Badge tone="gray">{q.map_version}</Badge>}
                      </div>
                      <p className="mt-1.5 text-sm font-medium text-slate-900 group-hover:text-indigo-700">
                        {q.text}
                      </p>
                      {q.path && q.path.length > 0 && (
                        <p className="mt-1 truncate text-xs text-slate-400">路径：{q.path.join(' / ')}</p>
                      )}
                      {q.options && q.options.length > 0 && (
                        <div className="mt-2 flex flex-wrap items-center gap-1.5">
                          <span className="text-[11px] text-slate-400">建议：</span>
                          {q.options.slice(0, 4).map((opt, i) => (
                            <span
                              key={i}
                              className="rounded bg-slate-100 px-2 py-0.5 text-[11px] text-slate-600"
                            >
                              {opt}
                            </span>
                          ))}
                          {q.options.length > 4 && (
                            <span className="text-[11px] text-slate-400">等 {q.options.length} 项</span>
                          )}
                        </div>
                      )}
                    </div>
                    <span className="mt-1 inline-flex shrink-0 items-center gap-1 text-xs font-medium text-amber-700 group-hover:underline">
                      去澄清 <ArrowRight className="h-3.5 w-3.5" />
                    </span>
                  </div>
                ))}
              </div>
            )}
          </section>

          {/* Agent 未读变更 */}
          <section>
            <h2 className="flex items-center gap-2 text-sm font-semibold text-slate-800">
              <GitBranch className="h-4 w-4 text-indigo-600" />
              Agent 未读变更
              <span className="rounded-full bg-indigo-100 px-2 py-0.5 text-xs font-semibold text-indigo-800">
                {rCount}
              </span>
            </h2>
            {rCount === 0 ? (
              <p className="mt-3 rounded-xl border border-dashed border-slate-200 bg-white px-4 py-5 text-center text-xs text-slate-400">
                没有未查看的变更
              </p>
            ) : (
              <div className="mt-3 space-y-2.5">
                {data.unacked_revisions.map((rev, idx) => {
                  const minor = extractMinor(rev);
                  return (
                    <div
                      key={`${rev.map_id}-${rev.version}-${idx}`}
                      data-testid="inbox-revision"
                      role="button"
                      tabIndex={0}
                      onClick={() =>
                        navigate(
                          `/p/${rev.project_id}?tab=versions&map=${encodeURIComponent(rev.map_id)}${
                            minor !== null ? `&rev=${minor}` : ''
                          }`,
                        )
                      }
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          navigate(
                            `/p/${rev.project_id}?tab=versions&map=${encodeURIComponent(rev.map_id)}${
                              minor !== null ? `&rev=${minor}` : ''
                            }`,
                          );
                        }
                      }}
                      className="group flex cursor-pointer items-start justify-between gap-4 rounded-xl border border-slate-200 bg-white p-4 transition-all hover:border-indigo-300 hover:shadow-sm"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge tone={rev.published_by === 'agent' ? 'indigo' : 'green'}>
                            {publisherLabel(rev.published_by)}发布
                          </Badge>
                          <span className="text-sm font-bold text-slate-900">{rev.version}</span>
                          <span className="text-xs text-slate-500">
                            {rev.project_name} · {rev.map_title}
                          </span>
                          <span className="text-xs text-slate-400">{formatDateTime(rev.published_at)}</span>
                        </div>
                        {rev.note && <p className="mt-2 line-clamp-2 text-xs text-slate-600">{rev.note}</p>}
                      </div>
                      <span className="mt-1 inline-flex shrink-0 items-center gap-1 text-xs font-medium text-indigo-700 group-hover:underline">
                        查看版本 <ArrowRight className="h-3.5 w-3.5" />
                      </span>
                    </div>
                  );
                })}
              </div>
            )}
          </section>
        </div>
      )}
    </div>
  );
}
