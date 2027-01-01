import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import { KeyRound, Loader2, Plus, Server, ShieldAlert, ShieldCheck, Trash2 } from 'lucide-react';
import { apiFetch, getErrorMessage } from '../../lib/api';
import { formatDateTime } from '../../lib/format';
import { resolveMcpInfoForBrowser } from '../../lib/mcpUrl';
import {
  getTokenStatus,
  type ShareMcpInfo,
  type ShareMcpToken,
  type ShareMcpTokenCreateResponse,
  type ShareMcpTokensResponse,
} from '../../types';
import { Badge, ErrorState, LoadingState, type BadgeTone } from '../ui/StateViews';
import { CopyButton } from '../ui/CopyButton';
import { ConfirmDialog } from '../ui/ConfirmDialog';
import { toast } from '../../store/toastStore';

interface ShareMcpPanelProps {
  base: string;
  onLinkInvalid?: (err: unknown) => boolean;
}

type SnippetKind = 'dsh' | 'generic' | 'curl';

const SNIPPET_LABELS: Record<SnippetKind, string> = {
  dsh: 'DSH / Claude 配置',
  generic: '通用 MCP JSON',
  curl: 'curl 示例',
};

export function ShareMcpPanel({ base, onLinkInvalid }: ShareMcpPanelProps) {
  const [info, setInfo] = useState<ShareMcpInfo | null>(null);
  const [infoLoading, setInfoLoading] = useState(true);
  const [infoError, setInfoError] = useState<string | null>(null);

  const [tokens, setTokens] = useState<ShareMcpToken[]>([]);
  const [tokensLoading, setTokensLoading] = useState(true);
  const [tokensError, setTokensError] = useState<string | null>(null);

  const [tokenName, setTokenName] = useState('');
  const [creating, setCreating] = useState(false);
  const [createdSecret, setCreatedSecret] = useState<{ secret: string; endpoint: string; name: string } | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ShareMcpToken | null>(null);
  const [snippetTab, setSnippetTab] = useState<SnippetKind>('dsh');
  const [fillSecret, setFillSecret] = useState(false);

  const loadInfo = useCallback(async () => {
    setInfoLoading(true);
    setInfoError(null);
    try {
      const res = await apiFetch<ShareMcpInfo>(`${base}/mcp-info`);
      setInfo(res);
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      setInfoError(getErrorMessage(err, '加载 MCP 信息失败'));
    } finally {
      setInfoLoading(false);
    }
  }, [base, onLinkInvalid]);

  const loadTokens = useCallback(async () => {
    setTokensLoading(true);
    setTokensError(null);
    try {
      const res = await apiFetch<ShareMcpTokensResponse>(`${base}/mcp-tokens`);
      setTokens(res.tokens || []);
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      setTokensError(getErrorMessage(err, '加载 MCP 令牌失败'));
    } finally {
      setTokensLoading(false);
    }
  }, [base, onLinkInvalid]);

  useEffect(() => {
    setCreatedSecret(null);
    setTokenName('');
    void loadInfo();
    void loadTokens();
  }, [loadInfo, loadTokens]);

  const resolved = useMemo(() => {
    if (!info) return null;
    return resolveMcpInfoForBrowser(info, window.location.origin);
  }, [info]);

  const currentSnippet = useMemo(() => {
    if (!resolved) return '';
    const raw = resolved.snippets[snippetTab] || '';
    if (fillSecret && createdSecret?.secret) {
      return raw.split('<令牌>').join(createdSecret.secret);
    }
    return raw;
  }, [resolved, snippetTab, fillSecret, createdSecret]);

  async function handleCreateToken(e?: FormEvent) {
    e?.preventDefault();
    if (creating) return;
    const name = tokenName.trim();
    if (!name) {
      toast.error('请填写令牌名称');
      return;
    }
    setCreating(true);
    try {
      const res = await apiFetch<ShareMcpTokenCreateResponse>(`${base}/mcp-tokens`, {
        method: 'POST',
        body: { name },
      });
      setCreatedSecret({ secret: res.secret, endpoint: res.endpoint || resolved?.endpoint || '', name });
      setTokenName('');
      toast.success('MCP 令牌已创建');
      await loadTokens();
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      toast.error(getErrorMessage(err, '创建令牌失败'));
    } finally {
      setCreating(false);
    }
  }

  async function handleRevokeToken() {
    if (!revokeTarget) return;
    try {
      await apiFetch(`${base}/mcp-tokens/${encodeURIComponent(revokeTarget.id)}`, { method: 'DELETE' });
      toast.success('令牌已吊销');
      setRevokeTarget(null);
      await loadTokens();
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      throw err;
    }
  }

  function tokenStatusBadge(t: ShareMcpToken) {
    const st = getTokenStatus(t);
    if (st === 'revoked') return <Badge tone={'red' as BadgeTone}>已吊销</Badge>;
    if (st === 'expired') return <Badge tone={'gray' as BadgeTone}>已失效</Badge>;
    return <Badge tone={'green' as BadgeTone}>有效</Badge>;
  }

  return (
    <div className="space-y-6" data-testid="share-mcp-panel">
      <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
        <div className="flex items-center gap-2">
          <Server className="h-4 w-4 text-indigo-600" />
          <h3 className="text-base font-semibold text-slate-900">MCP 服务信息</h3>
        </div>

        {infoLoading ? (
          <LoadingState text="正在加载 MCP 信息…" />
        ) : infoError ? (
          <ErrorState message={infoError} onRetry={() => void loadInfo()} />
        ) : info && resolved ? (
          <div className="mt-4 space-y-4">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="rounded-lg bg-slate-50 px-3 py-2.5">
                <p className="text-xs text-slate-500">服务器名称</p>
                <p className="mt-1 text-sm font-medium text-slate-800" data-testid="share-mcp-server-name">
                  {info.server_name}
                </p>
              </div>
              <div className="rounded-lg bg-slate-50 px-3 py-2.5">
                <p className="text-xs text-slate-500">Endpoint（MCP 接入地址）</p>
                <div className="mt-1 flex items-center justify-between gap-2">
                  <code className="break-all text-xs font-medium text-slate-800" data-testid="share-mcp-endpoint">
                    {resolved.endpoint}
                  </code>
                  <CopyButton text={resolved.endpoint} small />
                </div>
              </div>
            </div>

            <div>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap gap-1.5">
                  {(['dsh', 'generic', 'curl'] as SnippetKind[]).map((k) => (
                    <button
                      key={k}
                      type="button"
                      onClick={() => setSnippetTab(k)}
                      className={`rounded-lg px-2.5 py-1 text-xs font-medium ${
                        snippetTab === k
                          ? 'bg-indigo-600 text-white'
                          : 'bg-slate-100 text-slate-600 hover:bg-slate-200'
                      }`}
                    >
                      {SNIPPET_LABELS[k]}
                    </button>
                  ))}
                </div>
                <div className="flex items-center gap-3">
                  {createdSecret && (
                    <label className="flex items-center gap-1.5 text-xs text-slate-600">
                      <input
                        type="checkbox"
                        checked={fillSecret}
                        onChange={(e) => setFillSecret(e.target.checked)}
                        className="accent-indigo-600"
                      />
                      填入刚生成的令牌
                    </label>
                  )}
                  <CopyButton text={currentSnippet} label="复制配置" />
                </div>
              </div>
              <pre className="mt-2 overflow-x-auto rounded-xl bg-slate-900 p-4 text-xs leading-relaxed text-slate-100">
                <code>{currentSnippet}</code>
              </pre>
              <p className="mt-1.5 text-[11px] text-slate-500">
                配置中的 &lt;令牌&gt; 占位符请替换为下方创建的令牌明文。
              </p>
            </div>
          </div>
        ) : null}
      </section>

      <section className="rounded-xl border border-slate-200 bg-white p-5 shadow-sm">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <KeyRound className="h-4 w-4 text-indigo-600" />
            <h3 className="text-base font-semibold text-slate-900">我的 MCP 令牌</h3>
          </div>
          <button
            type="button"
            onClick={() => void loadTokens()}
            className="text-xs font-medium text-slate-500 hover:text-indigo-600"
          >
            刷新列表
          </button>
        </div>

        <div className="mt-3 space-y-2 text-xs leading-relaxed text-slate-500">
          <p className="flex items-start gap-1.5">
            <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600" />
            <span>令牌绑定当前协作链接：链接过期或被吊销后，令牌自动失效；链接改为非读写模式后令牌也无法使用。</span>
          </p>
          <p className="flex items-start gap-1.5">
            <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600" />
            <span>通过令牌只能访问该链接覆盖的项目范围，不能访问其他项目，也不能创建新项目或管理分享链接。</span>
          </p>
        </div>

        <form onSubmit={handleCreateToken} className="mt-4 flex flex-wrap items-end gap-2">
          <div className="min-w-[200px] flex-1">
            <label className="block text-xs font-medium text-slate-700">令牌名称</label>
            <input
              data-testid="share-mcp-token-name-input"
              value={tokenName}
              onChange={(e) => setTokenName(e.target.value)}
              maxLength={100}
              placeholder="例如：我的本地 Agent"
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          <button
            type="submit"
            data-testid="share-mcp-token-create-button"
            disabled={creating}
            className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
          >
            {creating ? <Loader2 className="h-4 w-4 animate-spin" /> : <Plus className="h-4 w-4" />}
            新建令牌
          </button>
        </form>

        {createdSecret && (
          <div
            className="mt-4 rounded-xl border border-emerald-200 bg-emerald-50/70 p-4"
            data-testid="share-mcp-secret-box"
          >
            <div className="flex items-start justify-between gap-2">
              <div className="flex items-start gap-2 text-emerald-900">
                <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />
                <div>
                  <p className="text-sm font-semibold">
                    令牌「{createdSecret.name}」已创建，明文只显示这一次！
                  </p>
                  <p className="mt-1 text-xs text-emerald-800">
                    关闭或刷新页面后将无法再次查看，请立即复制并妥善保存。
                  </p>
                </div>
              </div>
              <button
                type="button"
                onClick={() => {
                  setCreatedSecret(null);
                  setFillSecret(false);
                }}
                className="rounded-lg px-2 py-1 text-xs font-medium text-emerald-700 hover:bg-emerald-100"
              >
                我已保存，隐藏
              </button>
            </div>
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <code className="min-w-0 flex-1 break-all rounded-lg bg-slate-900 px-3 py-2 font-mono text-xs text-emerald-300">
                {createdSecret.secret}
              </code>
              <CopyButton text={createdSecret.secret} label="复制令牌" testId="share-mcp-secret-copy" />
            </div>
          </div>
        )}

        <div className="mt-4">
          {tokensLoading ? (
            <LoadingState text="正在加载令牌…" />
          ) : tokensError ? (
            <ErrorState message={tokensError} onRetry={() => void loadTokens()} />
          ) : tokens.length === 0 ? (
            <p className="rounded-lg bg-slate-50 px-3 py-4 text-center text-xs text-slate-500">
              还没有 MCP 令牌，输入名称即可创建一个。
            </p>
          ) : (
            <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200">
              {tokens.map((t) => (
                <li key={t.id} data-testid="share-mcp-token-row" className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-medium text-slate-800">{t.name}</span>
                      <code className="text-xs text-slate-500">{t.prefix}…</code>
                      {tokenStatusBadge(t)}
                    </div>
                    <p className="mt-1 text-[11px] text-slate-400">
                      创建于 {formatDateTime(t.created_at)} · 到期 {formatDateTime(t.expires_at)}
                      {t.last_used_at ? ` · 最近使用 ${formatDateTime(t.last_used_at)}` : ''}
                    </p>
                  </div>
                  {getTokenStatus(t) === 'active' && (
                    <button
                      type="button"
                      data-testid="share-mcp-token-revoke-button"
                      onClick={() => setRevokeTarget(t)}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-600 hover:border-red-200 hover:bg-red-50 hover:text-red-600"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      吊销
                    </button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
      </section>

      <ConfirmDialog
        open={revokeTarget !== null}
        title="吊销 MCP 令牌"
        message={
          <p>
            吊销后，使用令牌「{revokeTarget?.name}」的 MCP 客户端将无法继续访问，此操作不可撤销。
          </p>
        }
        confirmText="确认吊销"
        onConfirm={handleRevokeToken}
        onClose={() => setRevokeTarget(null)}
        confirmTestId="share-mcp-token-revoke-confirm"
      />
    </div>
  );
}
