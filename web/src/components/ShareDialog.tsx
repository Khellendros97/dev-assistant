import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { FolderTree, Link2, Loader2, ShieldCheck, Trash2 } from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { formatDateTime } from '../lib/format';
import { SHARE_MODE_LIST, normalizeShareMode, shareModeLabel, shareModeMeta, shareScopeLabel } from '../lib/shareModes';
import type { ShareCreateResponse, ShareLink, ShareMode, ShareScope } from '../types';
import { Dialog } from './ui/Dialog';
import { ConfirmDialog } from './ui/ConfirmDialog';
import { CopyButton } from './ui/CopyButton';
import { Badge, ErrorState, LoadingState, type BadgeTone } from './ui/StateViews';
import { toast } from '../store/toastStore';

interface ShareManagerProps {
  open: boolean;
  scope: ShareScope;
  targetId: string;
  targetName?: string;
  onClose: () => void;
}

interface ShareDialogProps {
  open: boolean;
  projectId: string;
  projectName?: string;
  onClose: () => void;
}

interface CollectionShareDialogProps {
  open: boolean;
  collectionId: string;
  collectionName?: string;
  onClose: () => void;
}

function statusOf(link: ShareLink): { tone: BadgeTone; label: string } {
  if (link.revoked_at) return { tone: 'red', label: '已吊销' };
  if (!link.active) return { tone: 'gray', label: '已过期' };
  return { tone: 'green', label: '有效' };
}

function modeTestPrefix(scope: ShareScope): string {
  return scope === 'collection' ? 'collection-share-mode' : 'share-mode';
}

function ShareManager({ open, scope, targetId, targetName, onClose }: ShareManagerProps) {
  const isCollection = scope === 'collection';
  const testPrefix = isCollection ? 'collection-share' : 'share';
  const scopeEndpoint = isCollection
    ? `/api/collections/${encodeURIComponent(targetId)}/shares`
    : `/api/projects/${encodeURIComponent(targetId)}/shares`;

  const availableModes: ShareMode[] = isCollection ? ['readonly', 'readwrite'] : ['qa', 'readonly', 'readwrite'];
  const defaultMode: ShareMode = isCollection ? 'readonly' : 'qa';

  const [links, setLinks] = useState<ShareLink[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [note, setNote] = useState('');
  const [mode, setMode] = useState<ShareMode>(defaultMode);
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState<string | null>(null);
  const [createdMode, setCreatedMode] = useState<ShareMode>(defaultMode);
  const [revokeTarget, setRevokeTarget] = useState<ShareLink | null>(null);

  const load = useCallback(async () => {
    if (!targetId) return;
    setLoading(true);
    setError(null);
    try {
      const res = await apiFetch<{ shares: ShareLink[] }>(scopeEndpoint);
      setLinks(res.shares || []);
    } catch (err) {
      setError(getErrorMessage(err, '加载分享链接失败'));
    } finally {
      setLoading(false);
    }
  }, [scopeEndpoint, targetId]);

  useEffect(() => {
    if (!open) return;
    setCreated(null);
    setNote('');
    setMode(defaultMode);
    setRevokeTarget(null);
    void load();
  }, [open, defaultMode, load]);

  async function handleCreate(e?: FormEvent) {
    e?.preventDefault();
    if (creating || !targetId) return;
    if (isCollection && mode === 'qa') {
      toast.error('项目集协作链接不支持问答模式，请选择只读或读写模式');
      return;
    }
    setCreating(true);
    try {
      const res = await apiFetch<ShareCreateResponse>(scopeEndpoint, {
        method: 'POST',
        body: { note: note.trim(), mode },
      });
      const rawUrl = res.url || res.path;
      const fullUrl = /^https?:\/\//i.test(rawUrl)
        ? rawUrl
        : `${window.location.origin}${rawUrl.startsWith('/') ? '' : '/'}${rawUrl}`;
      setCreated(fullUrl);
      setCreatedMode(normalizeShareMode(res.share?.mode || mode));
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

  const infoText = isCollection
    ? '拿到链接的人无需登录，即可访问这个项目集内当前及未来的项目（移出项目集后即失去访问）。项目集协作链接支持只读与读写两种模式，不提供问答模式。链接 7 天后自动失效，可随时吊销。'
    : '拿到链接的人无需登录，可选择问答、只读或读写三种协作模式。问答模式只能回答问题；只读模式可浏览导图与产物；读写模式可修改导图与产物并自行获取 MCP 令牌。链接 7 天后自动失效，可随时吊销。';

  const selectedMeta = shareModeMeta(mode);

  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={isCollection ? '分享项目集协作' : '分享协作'}
      subtitle={
        isCollection
          ? `项目集「${targetName || ''}」· 动态覆盖集合内当前及未来的项目`
          : targetName
            ? `项目「${targetName}」`
            : undefined
      }
      size="lg"
      testId={`${testPrefix}-dialog`}
    >
      <div className="space-y-5">
        <div className="flex items-start gap-2 rounded-lg border border-indigo-100 bg-indigo-50/60 px-3 py-2.5 text-xs leading-relaxed text-slate-600">
          <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-indigo-600" />
          <span>{infoText}</span>
        </div>

        <form onSubmit={handleCreate} className="space-y-3">
          <div>
            <span className="block text-xs font-medium text-slate-700">协作模式</span>
            <div
              className={`mt-1.5 grid grid-cols-1 gap-2 ${isCollection ? 'sm:grid-cols-2' : 'sm:grid-cols-3'}`}
              role="radiogroup"
              aria-label="协作模式"
            >
              {availableModes.map((m) => {
                const meta = shareModeMeta(m);
                const checked = mode === m;
                return (
                  <label
                    key={m}
                    className={`flex cursor-pointer flex-col rounded-lg border p-3 text-xs transition-colors ${
                      checked
                        ? 'border-indigo-400 bg-indigo-50/70 ring-1 ring-indigo-200'
                        : 'border-slate-200 bg-white hover:border-slate-300'
                    }`}
                  >
                    <span className="flex items-center gap-2">
                      <input
                        type="radio"
                        name={`${testPrefix}-mode`}
                        value={m}
                        checked={checked}
                        data-testid={`${modeTestPrefix(scope)}-${m}`}
                        onChange={() => setMode(m)}
                        className="h-3.5 w-3.5 accent-indigo-600"
                      />
                      <span className="text-sm font-semibold text-slate-800">{meta.label}</span>
                    </span>
                    <span className="mt-1.5 leading-relaxed text-slate-500">{meta.description}</span>
                    {m === 'readwrite' && (
                      <span className="mt-1 font-medium text-emerald-700">{meta.extraHint}</span>
                    )}
                  </label>
                );
              })}
            </div>
          </div>

          {selectedMeta.extraHint && (
            <div className="flex items-start gap-2 rounded-lg border border-emerald-200 bg-emerald-50/70 px-3 py-2 text-xs text-emerald-800">
              <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              <span>
                {selectedMeta.extraHint}令牌只能访问该链接覆盖的范围，且不能创建项目；链接过期或吊销后令牌随之失效。
              </span>
            </div>
          )}

          <div className="flex flex-wrap items-end gap-2">
            <div className="min-w-[220px] flex-1">
              <label htmlFor={`${testPrefix}-note`} className="block text-xs font-medium text-slate-700">
                备注（可选）
              </label>
              <input
                id={`${testPrefix}-note`}
                data-testid={`${testPrefix}-note-input`}
                data-autofocus
                value={note}
                onChange={(e) => setNote(e.target.value)}
                maxLength={200}
                placeholder={isCollection ? '例如：发给项目组核心成员共同协作' : '例如：发给客户确认登录方案'}
                className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
              />
            </div>
            <button
              type="submit"
              data-testid={`${testPrefix}-create-button`}
              disabled={creating}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
            >
              {creating ? <Loader2 className="h-4 w-4 animate-spin" /> : <Link2 className="h-4 w-4" />}
              生成协作链接
            </button>
          </div>
        </form>

        {created && (
          <div className="rounded-lg border border-emerald-200 bg-emerald-50/70 p-3">
            <p className="text-xs font-medium text-emerald-800">
              {shareModeLabel(createdMode)}链接已生成，只显示这一次，请立即复制保存。
            </p>
            <div className="mt-2 flex items-center gap-2">
              <input
                data-testid={`${testPrefix}-url-input`}
                readOnly
                value={created}
                onFocus={(e) => e.currentTarget.select()}
                className="min-w-0 flex-1 rounded-lg border border-emerald-200 bg-white px-3 py-1.5 text-xs text-slate-700"
              />
              <CopyButton text={created} label="复制链接" testId={`${testPrefix}-copy-button`} />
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
            <p className="mt-2 text-xs text-slate-500" data-testid={`${testPrefix}-empty`}>
              还没有生成过协作链接。
            </p>
          ) : (
            <ul className="mt-2 divide-y divide-slate-100 rounded-lg border border-slate-200">
              {links.map((link) => {
                const status = statusOf(link);
                const linkMode = normalizeShareMode(link.mode);
                const meta = shareModeMeta(linkMode);
                const linkScope = link.scope || scope;
                return (
                  <li
                    key={link.id}
                    data-testid={`${testPrefix}-link-row`}
                    data-share-id={link.id}
                    data-mode={linkMode}
                    data-scope={linkScope}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5"
                  >
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <code className="text-xs text-slate-700">{link.prefix}…</code>
                        <Badge tone={meta.badgeTone}>
                          {shareModeLabel(linkMode)}
                        </Badge>
                        <Badge tone={linkScope === 'collection' ? 'blue' : 'gray'}>
                          {linkScope === 'collection' && <FolderTree className="h-3 w-3" />}
                          {shareScopeLabel(linkScope)}链接
                        </Badge>
                        <Badge tone={status.tone}>{status.label}</Badge>
                        {link.note && <span className="truncate text-xs text-slate-600">{link.note}</span>}
                      </div>
                      <p className="mt-1 text-[11px] text-slate-400">
                        创建于 {formatDateTime(link.created_at)} · 到期 {formatDateTime(link.expires_at)}
                        {linkMode === 'readwrite' && link.active ? ' · 协作者可自行获取 MCP 令牌' : ''}
                      </p>
                    </div>
                    {link.active && !link.revoked_at && (
                      <button
                        type="button"
                        data-testid={`${testPrefix}-revoke-button`}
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
            吊销后，持有这个链接的人将无法再访问{isCollection ? '项目集' : '项目'}
            {targetName ? `「${targetName}」` : ''}
            {revokeTarget && normalizeShareMode(revokeTarget.mode) === 'readwrite'
              ? '，该链接下已签发的 MCP 令牌也会一并失效'
              : ''}
            ，此操作不可撤销。
          </p>
        }
        confirmText="确认吊销"
        onConfirm={handleRevoke}
        onClose={() => setRevokeTarget(null)}
        confirmTestId={`${testPrefix}-revoke-confirm`}
        cancelTestId={`${testPrefix}-revoke-cancel`}
      />
    </Dialog>
  );
}

/**
 * Owner side of project collaboration links: create a link with qa/readonly/readwrite mode
 * (shown once), list the links of the project and revoke the ones that are no longer needed.
 */
export function ShareDialog({ open, projectId, projectName, onClose }: ShareDialogProps) {
  return (
    <ShareManager
      open={open}
      scope="project"
      targetId={projectId}
      targetName={projectName}
      onClose={onClose}
    />
  );
}

/**
 * Owner side of collection collaboration links: only readonly / readwrite (never qa).
 */
export function CollectionShareDialog({
  open,
  collectionId,
  collectionName,
  onClose,
}: CollectionShareDialogProps) {
  return (
    <ShareManager
      open={open}
      scope="collection"
      targetId={collectionId}
      targetName={collectionName}
      onClose={onClose}
    />
  );
}
