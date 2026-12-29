import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { Link2, Loader2, ShieldCheck, Trash2 } from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { formatDateTime } from '../lib/format';
import type { ShareCreateResponse, ShareLink } from '../types';
import { Dialog } from './ui/Dialog';
import { ConfirmDialog } from './ui/ConfirmDialog';
import { CopyButton } from './ui/CopyButton';
import { Badge, ErrorState, LoadingState, type BadgeTone } from './ui/StateViews';
import { toast } from '../store/toastStore';

interface ShareDialogProps {
  open: boolean;
  projectId: string;
  projectName?: string;
  onClose: () => void;
}

function statusOf(link: ShareLink): { tone: BadgeTone; label: string } {
  if (link.revoked_at) return { tone: 'red', label: '已吊销' };
  if (!link.active) return { tone: 'gray', label: '已过期' };
  return { tone: 'green', label: '有效' };
}

/**
 * Owner side of collaboration links: create a link (shown once), list the
 * links of the project and revoke the ones that are no longer needed.
 */
export function ShareDialog({ open, projectId, projectName, onClose }: ShareDialogProps) {
  const [links, setLinks] = useState<ShareLink[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [note, setNote] = useState('');
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<string | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ShareLink | null>(null);

  const load = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setError(null);
    try {
      const res = await apiFetch<{ shares: ShareLink[] }>(
        `/api/projects/${encodeURIComponent(projectId)}/shares`,
      );
      setLinks(res.shares || []);
    } catch (err) {
      setError(getErrorMessage(err, '加载分享链接失败'));
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    if (!open) return;
    setCreated(null);
    setNote('');
    setRevokeTarget(null);
    void load();
  }, [open, load]);

  async function handleCreate(e?: FormEvent) {
    e?.preventDefault();
    if (creating) return;
    setCreating(true);
    try {
      const res = await apiFetch<ShareCreateResponse>(`/api/projects/${encodeURIComponent(projectId)}/shares`, {
        method: 'POST',
        body: { note: note.trim() },
      });
      setCreated(res.url || `${window.location.origin}${res.path}`);
      setNote('');
      toast.success('协作链接已生成');
      await load();
    } catch (err) {
      toast.error(getErrorMessage(err, '生成协作链接失败'));
    } finally {
      setCreating(false);
    }
  }

  async function handleRevoke() {
    if (!revokeTarget) return;
    await apiFetch(`/api/shares/${encodeURIComponent(revokeTarget.id)}`, { method: 'DELETE' });
    toast.success('协作链接已吊销');
    setRevokeTarget(null);
    await load();
  }

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title="分享协作"
      subtitle={projectName ? `项目「${projectName}」` : undefined}
      size="lg"
      testId="share-dialog"
    >
      <div className="space-y-5">
        <div className="flex items-start gap-2 rounded-lg border border-indigo-100 bg-indigo-50/60 px-3 py-2.5 text-xs leading-relaxed text-slate-600">
          <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-indigo-600" />
          <span>
            拿到链接的人无需登录，只能看到这个项目的导图问题并填写回答；不能修改导图结构、发布版本或查看产物。链接
            7 天后自动失效，可随时吊销。
          </span>
        </div>

        <form onSubmit={handleCreate} className="flex flex-wrap items-end gap-2">
          <div className="min-w-[220px] flex-1">
            <label htmlFor="share-note" className="block text-xs font-medium text-slate-700">
              备注（可选）
            </label>
            <input
              id="share-note"
              data-testid="share-note-input"
              data-autofocus
              value={note}
              onChange={(e) => setNote(e.target.value)}
              maxLength={200}
              placeholder="例如：发给客户确认登录方案"
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          <button
            type="submit"
            data-testid="share-create-button"
            disabled={creating}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
          >
            {creating ? <Loader2 className="h-4 w-4 animate-spin" /> : <Link2 className="h-4 w-4" />}
            生成协作链接
          </button>
        </form>

        {created && (
          <div className="rounded-lg border border-emerald-200 bg-emerald-50/70 p-3">
            <p className="text-xs font-medium text-emerald-800">链接已生成，只显示这一次，请立即复制保存。</p>
            <div className="mt-2 flex items-center gap-2">
              <input
                data-testid="share-url-input"
                readOnly
                value={created}
                onFocus={(e) => e.currentTarget.select()}
                className="min-w-0 flex-1 rounded-lg border border-emerald-200 bg-white px-3 py-1.5 text-xs text-slate-700"
              />
              <CopyButton text={created} label="复制链接" testId="share-copy-button" />
            </div>
          </div>
        )}

        <div>
          <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-400">已生成的链接</h3>
          {loading ? (
            <LoadingState text="正在加载链接…" />
          ) : error ? (
            <ErrorState message={error} onRetry={() => void load()} />
          ) : links.length === 0 ? (
            <p className="mt-2 text-xs text-slate-500" data-testid="share-empty">
              还没有生成过协作链接。
            </p>
          ) : (
            <ul className="mt-2 divide-y divide-slate-100 rounded-lg border border-slate-200">
              {links.map((link) => {
                const status = statusOf(link);
                return (
                  <li
                    key={link.id}
                    data-testid="share-link-row"
                    data-share-id={link.id}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5"
                  >
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <code className="text-xs text-slate-700">{link.prefix}…</code>
                        <Badge tone={status.tone}>{status.label}</Badge>
                        {link.note && <span className="truncate text-xs text-slate-600">{link.note}</span>}
                      </div>
                      <p className="mt-1 text-[11px] text-slate-400">
                        创建于 {formatDateTime(link.created_at)} · 到期 {formatDateTime(link.expires_at)}
                      </p>
                    </div>
                    {link.active && !link.revoked_at && (
                      <button
                        type="button"
                        data-testid="share-revoke-button"
                        onClick={() => setRevokeTarget(link)}
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-600 hover:border-red-200 hover:bg-red-50 hover:text-red-600"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                        吊销
                      </button>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </div>

      <ConfirmDialog
        open={!!revokeTarget}
        title="吊销协作链接"
        message={
          <p>
            吊销后，持有这个链接的人将无法再访问项目{projectName ? `「${projectName}」` : ''}，此操作不可撤销。
          </p>
        }
        confirmText="确认吊销"
        onConfirm={handleRevoke}
        onClose={() => setRevokeTarget(null)}
        confirmTestId="share-revoke-confirm"
        cancelTestId="share-revoke-cancel"
      />
    </Dialog>
  );
}
