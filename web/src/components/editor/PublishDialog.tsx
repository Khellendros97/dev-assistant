import { useCallback, useEffect, useState } from 'react';
import { AlertTriangle, Loader2, Send } from 'lucide-react';
import { ApiError, apiFetch, getErrorMessage } from '../../lib/api';
import type { PreviewChangelogResponse, Revision } from '../../types';
import { Dialog } from '../ui/Dialog';
import { CopyButton } from '../ui/CopyButton';
import { MarkdownView } from '../ui/MarkdownView';
import { SummaryChips } from '../ui/SummaryChips';
import { EmptyState, ErrorState, LoadingState } from '../ui/StateViews';
import { copyText } from '../../lib/clipboard';
import { toast } from '../../store/toastStore';

interface PublishResponse {
  revision: Revision;
  open_questions: number;
}

interface PublishDialogProps {
  open: boolean;
  mapId: string;
  fallbackNextVersion: string;
  onClose: () => void;
  onPublished: (revision: Revision) => void;
  onViewRevision: (minor: number) => void;
  /** 自定义导图接口前缀（分享协作页使用 /api/share/{token}/maps/{mapId}） */
  mapBasePath?: string;
}

export function PublishDialog({
  open,
  mapId,
  fallbackNextVersion,
  onClose,
  onPublished,
  onViewRevision,
  mapBasePath,
}: PublishDialogProps) {
  const [preview, setPreview] = useState<PreviewChangelogResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [noChangeMessage, setNoChangeMessage] = useState<string | null>(null);
  const [note, setNote] = useState('');
  const [publishing, setPublishing] = useState(false);

  const loadPreview = useCallback(async () => {
    if (!mapId) return;
    setLoading(true);
    setError(null);
    setNoChangeMessage(null);
    try {
      const res = await apiFetch<PreviewChangelogResponse>(
        `${mapBasePath || `/api/maps/${encodeURIComponent(mapId)}`}/preview-changelog`,
      );
      setPreview(res);
      if (!res.has_changes) {
        setNoChangeMessage('当前草稿与最近一次发布没有差异，无需发布。');
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 400 && /没有差异|无变更|没有变更/.test(err.message)) {
        setNoChangeMessage(err.message);
        setPreview(null);
      } else {
        setError(getErrorMessage(err, '加载变更记录预览失败'));
      }
    } finally {
      setLoading(false);
    }
  }, [mapId, mapBasePath]);

  useEffect(() => {
    if (open) {
      setNote('');
      setPreview(null);
      setError(null);
      setNoChangeMessage(null);
      void loadPreview();
    }
  }, [open, loadPreview]);

  const hasChanges = preview ? preview.has_changes : false;
  const nextVersionLabel = preview?.next_version || fallbackNextVersion;

  async function handlePublish() {
    if (publishing) return;
    if (!hasChanges && !noChangeMessage) {
      toast.info('当前没有可发布的变更');
      return;
    }
    if (!hasChanges && noChangeMessage) {
      toast.info(noChangeMessage || '当前草稿与最近一次发布没有差异');
      return;
    }

    setPublishing(true);
    try {
      const res = await apiFetch<PublishResponse>(`${mapBasePath || `/api/maps/${encodeURIComponent(mapId)}`}/publish`, {
        method: 'POST',
        body: { note: note.trim() },
      });
      const rev = res.revision;
      onPublished(rev);
      onClose();

      const changelogMd = rev?.changelog_md || preview?.changelog_md || '';
      toast.success(`已发布 ${rev?.version || nextVersionLabel}`, {
        duration: 15000,
        actions: [
          ...(changelogMd
            ? [
                {
                  label: '复制变更记录',
                  onClick: async () => {
                    const ok = await copyText(changelogMd);
                    if (ok) toast.success('已复制变更记录');
                    else toast.error('复制失败，请手动选中复制');
                  },
                },
              ]
            : []),
          {
            label: '查看版本',
            primary: true,
            onClick: () => {
              if (rev?.minor !== undefined) onViewRevision(rev.minor);
            },
          },
        ],
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 400) {
        toast.info(err.message || '当前草稿没有可发布的变更');
      } else {
        toast.error(getErrorMessage(err, '发布失败'));
      }
    } finally {
      setPublishing(false);
    }
  }

  return (
    <Dialog
      open={open}
      onClose={() => {
        if (!publishing) onClose();
      }}
      title={`发布新版本 ${nextVersionLabel}`}
      subtitle="确认本次变更内容并填写备注，发布后 Agent 可读取到最新版本与变更记录"
      size="lg"
      testId="publish-dialog"
      closeOnBackdrop={!publishing}
      closeOnEsc={!publishing}
      headerExtra={
        preview?.changelog_md ? (
          <CopyButton text={preview.changelog_md} label="复制变更记录" testId="copy-changelog" small />
        ) : undefined
      }
      footer={
        <>
          <button
            type="button"
            onClick={onClose}
            disabled={publishing}
            data-testid="publish-cancel"
            className="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
          >
            取消
          </button>
          <button
            type="button"
            data-testid="publish-confirm"
            onClick={() => void handlePublish()}
            disabled={publishing || loading || Boolean(error)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-semibold text-white shadow-xs hover:bg-indigo-700 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {publishing ? <Loader2 className="h-4 w-4 animate-spin" /> : <Send className="h-4 w-4" />}
            {publishing ? '发布中…' : hasChanges ? `确认发布 ${nextVersionLabel}` : '确认发布'}
          </button>
        </>
      }
    >
      <div className="space-y-5">
        {loading && <LoadingState text="正在生成变更记录预览…" />}

        {!loading && error && (
          <ErrorState message={error} onRetry={() => void loadPreview()} />
        )}

        {!loading && noChangeMessage && (
          <div className="rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-900">
            <div className="flex items-start gap-2.5">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600" />
              <div>
                <p className="font-medium">没有可发布的变更</p>
                <p className="mt-0.5 text-xs text-amber-800/90">{noChangeMessage}</p>
              </div>
            </div>
          </div>
        )}

        {!loading && preview && preview.has_changes && (
          <div className="space-y-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 className="text-sm font-semibold text-slate-800">变更记录预览</h3>
              <SummaryChips summary={preview.summary} compact />
            </div>
            <div className="max-h-64 overflow-y-auto rounded-xl border border-slate-200 bg-slate-50/50 p-4">
              <MarkdownView markdown={preview.changelog_md} />
            </div>
          </div>
        )}

        <div>
          <label className="block text-sm font-medium text-slate-700">
            发布备注 <span className="font-normal text-slate-400">（可选）</span>
          </label>
          <textarea
            data-testid="publish-note"
            rows={3}
            maxLength={2000}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            disabled={publishing}
            placeholder="例如：补充了权限与异常处理流程，回答了登录态问题…"
            className="mt-1.5 w-full resize-y rounded-lg border border-slate-300 px-3 py-2 text-sm leading-relaxed text-slate-900 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-50 disabled:bg-slate-50"
          />
          <p className="mt-1 text-[11px] text-slate-400">发布后仍可在版本历史中查看该备注与完整变更记录。</p>
        </div>
      </div>
    </Dialog>
  );
}
