import { useCallback, useEffect, useState } from 'react';
import { useParams } from 'react-router';
import { AlertCircle, CheckCircle2, Clock, HelpCircle, Loader2, RefreshCw, Send } from 'lucide-react';
import { ApiError, apiFetch, getErrorMessage } from '../lib/api';
import { formatDateTime } from '../lib/format';
import type { ShareMapView, ShareOverview, ShareQuestion, ShareSubmitResponse } from '../types';
import { Badge, EmptyState, ErrorState, LoadingState } from '../components/ui/StateViews';
import { toast } from '../store/toastStore';

function ShareHeader() {
  return (
    <header className="border-b border-slate-200 bg-white">
      <div className="mx-auto flex max-w-5xl items-center gap-2.5 px-4 py-3 sm:px-6">
        <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600 text-sm font-bold text-white">
          开
        </span>
        <span className="text-sm font-semibold text-slate-900">开发助手</span>
        <Badge tone="indigo">协作填写</Badge>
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

      {question.options.length > 0 && (
        <div className="mt-3 flex flex-wrap gap-2">
          {question.options.map((option) => (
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

/**
 * Collaborator view of a project opened through a share link. It needs no
 * session: the token in the URL is the only credential, and it can only read
 * the project's questions and submit answers to them.
 */
export function SharePage() {
  const { token = '' } = useParams();
  const base = `/api/share/${encodeURIComponent(token)}`;

  const [overview, setOverview] = useState<ShareOverview | null>(null);
  const [loading, setLoading] = useState(true);
  const [fatal, setFatal] = useState<string | null>(null);

  const [mapId, setMapId] = useState('');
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

  const loadOverview = useCallback(async () => {
    if (!token) return;
    setLoading(true);
    setFatal(null);
    try {
      const res = await apiFetch<ShareOverview>(base);
      setOverview(res);
      setMapId((current) => (res.maps.some((m) => m.id === current) ? current : res.maps[0]?.id || ''));
    } catch (err) {
      setOverview(null);
      setDetail(null);
      setFatal(getErrorMessage(err, '分享链接无效'));
    } finally {
      setLoading(false);
    }
  }, [base, token]);

  // Returns false when the link itself turned out to be unusable.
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
          setOverview(null);
          setDetail(null);
          setFatal(getErrorMessage(err, '分享链接无效'));
        } else {
          setMapError(getErrorMessage(err, '加载导图失败'));
        }
        return false;
      } finally {
        setMapLoading(false);
      }
    },
    [base, applyDetail],
  );

  useEffect(() => {
    void loadOverview();
  }, [loadOverview]);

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
        // Someone else saved in the meantime: reload for the new revision but
        // keep what was typed so it can be submitted again.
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

  if (loading) {
    return (
      <div className="min-h-screen bg-slate-50">
        <ShareHeader />
        <LoadingState text="正在打开协作链接…" />
      </div>
    );
  }

  if (fatal || !overview) {
    return (
      <div className="min-h-screen bg-slate-50">
        <ShareHeader />
        <div className="mx-auto max-w-2xl px-4 py-12" data-testid="share-error">
          <ErrorState message={fatal || '分享链接无效'} onRetry={() => void loadOverview()} />
          <p className="mt-3 text-center text-xs text-slate-500">
            链接可能已过期或被项目所有者吊销，请联系对方重新获取。
          </p>
        </div>
      </div>
    );
  }

  const stale = detail !== null && detail.map.id !== mapId;

  return (
    <div className="min-h-screen bg-slate-50">
      <ShareHeader />
      <main className="mx-auto max-w-3xl px-4 py-8 sm:px-6" data-testid="share-page">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <h1 className="text-xl font-bold text-slate-900" data-testid="share-project-name">
              {overview.project.name}
            </h1>
            {overview.project.description && (
              <p className="mt-1 text-sm text-slate-500">{overview.project.description}</p>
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

        {overview.maps.length > 1 && (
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
              {overview.maps.map((m) => (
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
          {overview.maps.length === 0 ? (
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

        {overview.maps.length > 0 && (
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
