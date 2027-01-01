import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router';
import { Bot, ChevronDown, ChevronRight, Clock, GitCompare, History, RotateCcw } from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { formatDateTime, publisherLabel } from '../lib/format';
import { changeKindLabel } from '../lib/diff';
import { findPreviousMinor } from '../lib/mapDiff';
import type { ChangeItem, RestoreResponse, Revision, RevisionDetailResponse } from '../types';
import { Badge, EmptyState, ErrorState, LoadingState } from './ui/StateViews';
import { CopyButton } from './ui/CopyButton';
import { MarkdownView } from './ui/MarkdownView';
import { SummaryChips } from './ui/SummaryChips';
import { ConfirmDialog } from './ui/ConfirmDialog';
import { toast } from '../store/toastStore';

function formatChangeValue(v: unknown): string {
  if (v === null || v === undefined || v === '') return '（空）';
  if (Array.isArray(v)) return v.map((x) => String(x)).join(' / ') || '（空）';
  return typeof v === 'string' ? v : JSON.stringify(v);
}

export function ChangeItemsList({ changes }: { changes: ChangeItem[] }) {
  if (!changes || changes.length === 0) {
    return <p className="text-xs text-slate-400">没有节点级变更明细</p>;
  }
  return (
    <ul className="space-y-1.5">
      {changes.map((c, idx) => (
        <li key={`${c.node_id}-${idx}`} className="flex flex-wrap items-start gap-2 rounded-lg bg-slate-50 px-3 py-2 text-xs">
          <Badge tone={c.kind === 'node_added' ? 'green' : c.kind === 'node_removed' ? 'red' : 'gray'}>
            {changeKindLabel(c.kind)}
          </Badge>
          <div className="min-w-0 flex-1">
            <div className="font-medium text-slate-800">{c.text || (c.path ? c.path[c.path.length - 1] : '') || c.node_id}</div>
            {c.path && c.path.length > 0 && (
              <div className="mt-0.5 text-[11px] text-slate-400">路径：{c.path.join(' / ')}</div>
            )}
            {(c.kind === 'text_changed' ||
              c.kind === 'note_changed' ||
              c.kind === 'answer_changed' ||
              c.kind === 'type_changed' ||
              c.kind === 'options_changed') &&
              (c.old !== undefined || c.new !== undefined) && (
                <div className="mt-1 text-[11px] text-slate-500">
                  <span className="text-red-500 line-through">{formatChangeValue(c.old)}</span>
                  <span className="mx-1.5 text-slate-400">→</span>
                  <span className="text-emerald-600">{formatChangeValue(c.new)}</span>
                </div>
              )}
            {c.kind === 'answer_set' && c.new !== undefined && (
              <div className="mt-1 text-[11px] text-emerald-700">回答：{formatChangeValue(c.new)}</div>
            )}
            {c.kind === 'node_moved' && (c.old_path || c.new_path) && (
              <div className="mt-1 text-[11px] text-slate-500">
                {(c.old_path || []).join(' / ')} → {(c.new_path || []).join(' / ')}
              </div>
            )}
          </div>
        </li>
      ))}
    </ul>
  );
}

interface VersionViewProps {
  mapId: string;
  projectId: string;
  mapTitle?: string;
  initialMinor?: number | null;
  onCompareInEditor?: (minor: number) => Promise<void> | void;
  onRestored?: () => void;
  activeDiffMinor?: number | null;
  embedded?: boolean;
  /** 自定义导图接口前缀（分享协作页使用 /api/share/{token}/maps/{mapId}） */
  basePath?: string;
  /** 只读模式隐藏恢复版本等写操作入口 */
  readOnly?: boolean;
}

export function VersionView({
  mapId,
  projectId,
  mapTitle,
  initialMinor,
  onCompareInEditor,
  onRestored,
  activeDiffMinor,
  basePath,
  readOnly = false,
}: VersionViewProps) {
  const navigate = useNavigate();
  const apiBase = basePath || `/api/maps/${encodeURIComponent(mapId)}`;
  const [revisions, setRevisions] = useState<Revision[]>([]);
  const [listLoading, setListLoading] = useState(true);
  const [listError, setListError] = useState<string | null>(null);
  const [selectedMinor, setSelectedMinor] = useState<number | null>(null);

  const [details, setDetails] = useState<Record<number, Revision>>({});
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [detailReloadNonce, setDetailReloadNonce] = useState(0);
  const detailsRef = useRef<Record<number, Revision>>({});
  detailsRef.current = details;

  const [changesOpen, setChangesOpen] = useState(false);
  const [restoreTarget, setRestoreTarget] = useState<Revision | null>(null);
  const [comparing, setComparing] = useState(false);

  const loadList = useCallback(async () => {
    if (!mapId) return;
    setListLoading(true);
    setListError(null);
    try {
      const res = await apiFetch<{ revisions: Revision[] }>(`${apiBase}/revisions`);
      const sorted = [...(res.revisions || [])].sort((a, b) => b.minor - a.minor);
      setRevisions(sorted);
      setSelectedMinor((cur) => {
        if (initialMinor !== null && initialMinor !== undefined && sorted.some((r) => r.minor === initialMinor)) {
          return initialMinor;
        }
        if (cur !== null && sorted.some((r) => r.minor === cur)) return cur;
        return sorted[0]?.minor ?? null;
      });
    } catch (err) {
      setListError(getErrorMessage(err, '加载版本列表失败'));
      setRevisions([]);
      setSelectedMinor(null);
    } finally {
      setListLoading(false);
    }
  }, [mapId, initialMinor, apiBase]);

  useEffect(() => {
    setDetails({});
    setDetailError(null);
    void loadList();
  }, [loadList]);

  // 支持外部（如收件箱直达 ?rev=）切换选中版本
  const prevInitialRef = useRef<number | null | undefined>(initialMinor);
  useEffect(() => {
    if (initialMinor !== prevInitialRef.current) {
      prevInitialRef.current = initialMinor;
      if (initialMinor !== null && initialMinor !== undefined && revisions.some((r) => r.minor === initialMinor)) {
        setSelectedMinor(initialMinor);
      }
    }
  }, [initialMinor, revisions]);

  const selectedRevision = useMemo(
    () => revisions.find((r) => r.minor === selectedMinor) || null,
    [revisions, selectedMinor],
  );

  useEffect(() => {
    if (!mapId || selectedMinor === null) return undefined;
    if (detailsRef.current[selectedMinor]) {
      setDetailLoading(false);
      setDetailError(null);
      return undefined;
    }
    let cancelled = false;
    setDetailLoading(true);
    setDetailError(null);
    apiFetch<RevisionDetailResponse>(
      `${apiBase}/revisions/${selectedMinor}`,
    )
      .then((res) => {
        if (cancelled) return;
        setDetails((prev) => ({ ...prev, [selectedMinor]: res.revision }));
        setDetailLoading(false);
      })
      .catch((err) => {
        if (cancelled) return;
        setDetailError(getErrorMessage(err, '加载版本详情失败'));
        setDetailLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [mapId, selectedMinor, detailReloadNonce, apiBase]);

  async function handleCompare(minor: number) {
    if (comparing) return;
    if (onCompareInEditor) {
      setComparing(true);
      try {
        await onCompareInEditor(minor);
      } catch (err) {
        toast.error(getErrorMessage(err, '加载对比失败'));
      } finally {
        setComparing(false);
      }
      return;
    }
    navigate(`/p/${projectId}/m/${mapId}?diff=${minor}`);
  }

  async function handleRestoreConfirm() {
    if (!restoreTarget) return;
    const minor = restoreTarget.minor;
    await apiFetch<RestoreResponse>(`${apiBase}/restore`, {
      method: 'POST',
      body: { minor },
    });
    toast.success(`已将 ${restoreTarget.version} 恢复为草稿（需发布后生效）`);
    void loadList();
    onRestored?.();
  }

  if (!mapId) {
    return <EmptyState title="请选择一张导图查看版本" description="该项目还没有导图，或先切换上方导图筛选。" />;
  }

  if (listLoading) return <LoadingState text="正在加载版本时间线…" />;
  if (listError) return <ErrorState message={listError} onRetry={() => void loadList()} />;
  if (revisions.length === 0) {
    return (
      <EmptyState
        icon={<History className="h-5 w-5" />}
        title={mapTitle ? `「${mapTitle}」还没有发布版本` : '还没有发布版本'}
        description={readOnly ? "该导图还没有发布版本，发布后即可在这里查看。" : "在导图编辑器中点击右上角「发布」按钮，即可生成第一个版本并查看时间线。"}
      />
    );
  }

  const detail = selectedMinor !== null ? details[selectedMinor] : undefined;
  const sortedMinors = revisions.map((r) => r.minor);
  const prevMinor = selectedMinor !== null ? findPreviousMinor(sortedMinors, selectedMinor) : null;
  const prevRevision = prevMinor !== null ? revisions.find((r) => r.minor === prevMinor) : undefined;

  return (
    <div className="grid grid-cols-1 gap-5 lg:grid-cols-[320px_minmax(0,1fr)]">
      {/* 左：版本时间线 */}
      <div className="rounded-xl border border-slate-200 bg-white">
        <div className="flex items-center justify-between border-b border-slate-100 px-4 py-3">
          <span className="text-xs font-semibold text-slate-700">版本时间线</span>
          <span className="text-xs text-slate-400">共 {revisions.length} 个版本</span>
        </div>
        <div className="relative max-h-[620px] overflow-y-auto p-3">
          <div className="absolute bottom-5 left-[25px] top-5 w-px bg-slate-200" />
          <div className="space-y-2">
            {revisions.map((rev) => {
              const selected = rev.minor === selectedMinor;
              const inDiff = activeDiffMinor === rev.minor;
              return (
                <div
                  key={rev.minor}
                  data-testid={`revision-item-${rev.minor}`}
                  role="button"
                  tabIndex={0}
                  onClick={() => setSelectedMinor(rev.minor)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') setSelectedMinor(rev.minor);
                  }}
                  className={`relative z-10 cursor-pointer rounded-xl border p-3 pl-9 transition-all ${
                    selected
                      ? 'border-indigo-400 bg-indigo-50/60 shadow-xs ring-1 ring-indigo-100'
                      : inDiff
                        ? 'border-indigo-200 bg-indigo-50/30'
                        : 'border-transparent bg-white hover:border-slate-200 hover:bg-slate-50'
                  }`}
                >
                  <span
                    className={`absolute left-[7px] top-4 flex h-3.5 w-3.5 items-center justify-center rounded-full ring-4 ring-white ${
                      selected ? 'bg-indigo-600' : 'bg-slate-300'
                    }`}
                  />
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-bold text-slate-900">{rev.version}</span>
                    <Badge tone={rev.published_by === 'agent' ? 'indigo' : 'gray'}>
                      {rev.published_by === 'agent' && <Bot className="h-3 w-3" />}
                      {publisherLabel(rev.published_by)}
                    </Badge>
                  </div>
                  <div className="mt-1 flex items-center justify-between text-[11px] text-slate-400">
                    <span>{formatDateTime(rev.published_at)}</span>
                    {rev.acked_at ? (
                      <span className="text-emerald-600">Agent 已读</span>
                    ) : (
                      <span className="font-medium text-indigo-600">Agent 未读</span>
                    )}
                  </div>
                  {rev.note && <p className="mt-1.5 line-clamp-2 text-xs text-slate-600">{rev.note}</p>}
                  {rev.summary && (
                    <div className="mt-2">
                      <SummaryChips summary={rev.summary} compact />
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      </div>

      {/* 右：版本详情 */}
      <div className="min-w-0 rounded-xl border border-slate-200 bg-white">
        {selectedRevision && (
          <div className="flex flex-wrap items-start justify-between gap-3 border-b border-slate-100 px-5 py-4">
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="text-lg font-bold text-slate-900">{selectedRevision.version}</h3>
                <Badge tone={selectedRevision.published_by === 'agent' ? 'indigo' : 'gray'}>
                  {publisherLabel(selectedRevision.published_by)}发布
                </Badge>
                {selectedRevision.acked_at ? (
                  <Badge tone="green">Agent 已读</Badge>
                ) : (
                  <Badge tone="indigo">Agent 未读</Badge>
                )}
              </div>
              <div className="mt-1.5 flex flex-wrap items-center gap-3 text-xs text-slate-500">
                <span className="inline-flex items-center gap-1">
                  <Clock className="h-3.5 w-3.5" />
                  {formatDateTime(selectedRevision.published_at)}
                </span>
                {selectedRevision.acked_at && <span>Agent 阅读于 {formatDateTime(selectedRevision.acked_at)}</span>}
              </div>
              {selectedRevision.note && (
                <p className="mt-2 rounded-lg bg-slate-50 px-3 py-2 text-xs text-slate-600">
                  发布备注：{selectedRevision.note}
                </p>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <CopyButton
                text={detail?.changelog_md || selectedRevision.note || ''}
                label="复制变更记录"
                testId="revision-copy"
              />
              <button
                type="button"
                data-testid="revision-compare"
                disabled={comparing}
                onClick={() => void handleCompare(selectedRevision.minor)}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
              >
                <GitCompare className="h-3.5 w-3.5 text-indigo-600" />
                {comparing
                  ? '正在加载对比…'
                  : prevRevision
                    ? `在导图中对比（${prevRevision.version} → ${selectedRevision.version}）`
                    : '在导图中对比（首个版本 · 全部新增）'}
              </button>
              {!readOnly && (
                <button
                  type="button"
                  data-testid="revision-restore"
                  onClick={() => setRestoreTarget(selectedRevision)}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-amber-200 bg-amber-50 px-3 py-1.5 text-xs font-medium text-amber-700 hover:bg-amber-100"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  恢复此版本
                </button>
              )}
            </div>
          </div>
        )}

        <div className="p-5">
          {detailLoading && !detail ? (
            <LoadingState text="正在加载变更记录…" className="py-10" />
          ) : detailError && !detail ? (
            <ErrorState
              message={detailError}
              onRetry={() => setDetailReloadNonce((n) => n + 1)}
              className="py-8"
            />
          ) : (
            <>
              {detail?.summary && (
                <div className="mb-4 rounded-lg border border-slate-100 bg-slate-50/60 px-3.5 py-3">
                  <SummaryChips summary={detail.summary} />
                </div>
              )}
              <h4 className="mb-3 text-xs font-semibold uppercase tracking-wide text-slate-500">变更记录</h4>
              <MarkdownView markdown={detail?.changelog_md || ''} />

              {detail?.changes && detail.changes.length > 0 && (
                <div className="mt-6 border-t border-slate-100 pt-4">
                  <button
                    type="button"
                    onClick={() => setChangesOpen((o) => !o)}
                    className="flex items-center gap-1 text-xs font-medium text-slate-600 hover:text-indigo-700"
                  >
                    {changesOpen ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
                    变更明细（{detail.changes.length} 项）
                  </button>
                  {changesOpen && (
                    <div className="mt-3">
                      <ChangeItemsList changes={detail.changes} />
                    </div>
                  )}
                </div>
              )}
            </>
          )}
        </div>
      </div>

      <ConfirmDialog
        open={!readOnly && restoreTarget !== null}
        title={`恢复 ${restoreTarget?.version || ''} 到草稿？`}
        message={
          <div className="space-y-2">
            <p>将把该版本的导图快照写回当前草稿，覆盖草稿中尚未发布的内容。</p>
            <p className="text-xs text-slate-500">恢复后不会自动发布，你可以在编辑器中继续调整，确认后再发布新版本。</p>
          </div>
        }
        confirmText="确认恢复"
        danger={false}
        confirmTestId="revision-restore-confirm"
        onConfirm={handleRestoreConfirm}
        onClose={() => setRestoreTarget(null)}
      />
    </div>
  );
}
