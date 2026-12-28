import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import {
  Check,
  ChevronDown,
  ChevronRight,
  KeyRound,
  Loader2,
  Plug,
  Plus,
  ShieldAlert,
  Terminal,
  Wrench,
} from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { copyText } from '../lib/clipboard';
import { formatDateTime } from '../lib/format';
import { resolveMcpInfoForBrowser } from '../lib/mcpUrl';
import { getTokenStatus, type McpInfo, type McpToken, type McpTokenCreateResponse, type McpTokensResponse } from '../types';
import { Badge, EmptyState, ErrorState, LoadingState } from '../components/ui/StateViews';
import { CopyButton } from '../components/ui/CopyButton';
import { Dialog } from '../components/ui/Dialog';
import { ConfirmDialog } from '../components/ui/ConfirmDialog';
import { toast } from '../store/toastStore';

function SnippetCard({
  title,
  description,
  code,
  testId,
}: {
  title: string;
  description: string;
  code: string;
  testId: string;
}) {
  return (
    <div className="overflow-hidden rounded-xl border border-slate-200 bg-white">
      <div className="flex items-center justify-between gap-3 border-b border-slate-100 px-4 py-3">
        <div>
          <h3 className="text-sm font-semibold text-slate-800">{title}</h3>
          <p className="text-xs text-slate-500">{description}</p>
        </div>
        <CopyButton text={code} small />
      </div>
      <pre
        data-testid={testId}
        className="max-h-64 overflow-auto bg-slate-900 px-4 py-3.5 font-mono text-xs leading-relaxed text-slate-100"
      >
        <code>{code}</code>
      </pre>
    </div>
  );
}

export function McpSettingsPage() {
  const [info, setInfo] = useState<McpInfo | null>(null);
  const [infoLoading, setInfoLoading] = useState(true);
  const [infoError, setInfoError] = useState<string | null>(null);
  const [endpointCopied, setEndpointCopied] = useState(false);
  const [toolsOpen, setToolsOpen] = useState(true);

  const [tokens, setTokens] = useState<McpToken[]>([]);
  const [tokensLoading, setTokensLoading] = useState(true);
  const [tokensError, setTokensError] = useState<string | null>(null);

  // 新建令牌
  const [createOpen, setCreateOpen] = useState(false);
  const [tokenName, setTokenName] = useState('');
  const [expiry, setExpiry] = useState<string>('90');
  const [createError, setCreateError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [secretResult, setSecretResult] = useState<McpTokenCreateResponse | null>(null);

  // 吊销
  const [revokeTarget, setRevokeTarget] = useState<McpToken | null>(null);

  const loadInfo = useCallback(async () => {
    setInfoLoading(true);
    setInfoError(null);
    try {
      const res = await apiFetch<McpInfo>('/api/mcp-info');
      setInfo(res);
    } catch (err) {
      setInfoError(getErrorMessage(err, '加载 MCP 接入信息失败'));
    } finally {
      setInfoLoading(false);
    }
  }, []);

  const loadTokens = useCallback(async () => {
    setTokensLoading(true);
    setTokensError(null);
    try {
      const res = await apiFetch<McpTokensResponse>('/api/mcp-tokens');
      const list = [...(res.tokens || [])].sort((a, b) => {
        const aRevoked = a.revoked_at ? 1 : 0;
        const bRevoked = b.revoked_at ? 1 : 0;
        if (aRevoked !== bRevoked) return aRevoked - bRevoked; // 已吊销排后面
        return new Date(b.created_at).getTime() - new Date(a.created_at).getTime();
      });
      setTokens(list);
    } catch (err) {
      setTokensError(getErrorMessage(err, '加载令牌列表失败'));
    } finally {
      setTokensLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadInfo();
    void loadTokens();
  }, [loadInfo, loadTokens]);

  const resolvedInfo = useMemo(() => {
    if (!info) return null;
    const origin = typeof window !== 'undefined' ? window.location.origin : '';
    return origin ? resolveMcpInfoForBrowser(info, origin) : null;
  }, [info]);

  async function copyEndpoint() {
    if (!info) return;
    const ok = await copyText(resolvedInfo?.endpoint || info.endpoint);
    if (ok) {
      setEndpointCopied(true);
      toast.success('端点 URL 已复制');
      setTimeout(() => setEndpointCopied(false), 1800);
    } else {
      toast.error('复制失败，请手动选择复制');
    }
  }

  async function handleCreateToken(e?: FormEvent) {
    e?.preventDefault();
    if (creating) return;
    if (!tokenName.trim()) {
      setCreateError('请填写令牌名称');
      return;
    }
    setCreating(true);
    setCreateError(null);
    try {
      const expiresInDays = expiry === 'never' ? null : Number(expiry);
      const res = await apiFetch<McpTokenCreateResponse>('/api/mcp-tokens', {
        method: 'POST',
        body: { name: tokenName.trim(), expires_in_days: expiresInDays },
      });
      setSecretResult(res);
      void loadTokens();
    } catch (err) {
      setCreateError(getErrorMessage(err));
    } finally {
      setCreating(false);
    }
  }

  async function handleRevokeToken() {
    if (!revokeTarget) return;
    await apiFetch(`/api/mcp-tokens/${encodeURIComponent(revokeTarget.id)}`, { method: 'DELETE' });
    toast.success(`令牌「${revokeTarget.name}」已吊销`);
    await loadTokens();
  }

  function closeCreateDialog() {
    setCreateOpen(false);
    setSecretResult(null);
    setTokenName('');
    setExpiry('90');
    setCreateError(null);
    void loadTokens();
  }

  return (
    <div className="mx-auto w-full max-w-6xl px-4 py-7 sm:px-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="flex items-center gap-2.5 text-xl font-bold text-slate-900">
            <Plug className="h-5 w-5 text-indigo-600" />
            MCP 管理
          </h1>
          <p className="mt-1 text-sm text-slate-500">
            配置外部 AI Agent 通过 MCP（Model Context Protocol）连接开发助手，读写导图与发布产物
          </p>
        </div>
        <button
          type="button"
          data-testid="mcp-token-create"
          onClick={() => {
            setSecretResult(null);
            setTokenName('');
            setExpiry('90');
            setCreateError(null);
            setCreateOpen(true);
          }}
          className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white shadow-sm hover:bg-indigo-700"
        >
          <Plus className="h-4 w-4" />
          新建令牌
        </button>
      </div>

      {/* 接入信息 */}
      <section className="mt-6 rounded-xl border border-slate-200 bg-white p-5">
        <h2 className="flex items-center gap-2 text-sm font-semibold text-slate-800">
          <Terminal className="h-4 w-4 text-indigo-600" />
          接入信息
        </h2>

        {infoLoading ? (
          <LoadingState text="加载接入信息…" className="py-8" />
        ) : infoError ? (
          <div className="mt-3">
            <ErrorState message={infoError} onRetry={() => void loadInfo()} />
          </div>
        ) : info ? (
          <>
            <div className="mt-3 grid grid-cols-1 gap-4 md:grid-cols-[minmax(0,1fr)_260px]">
              <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-3.5">
                <div className="text-xs font-medium text-slate-500">MCP 端点 URL（Streamable HTTP）</div>
                <div className="mt-2 flex flex-wrap items-center gap-2">
                  <code
                    data-testid="mcp-endpoint"
                    className="min-w-0 flex-1 break-all rounded-md bg-white px-2.5 py-1.5 font-mono text-xs text-indigo-700 ring-1 ring-slate-200"
                  >
                    {resolvedInfo?.endpoint || info.endpoint}
                  </code>
                  <button
                    type="button"
                    data-testid="mcp-endpoint-copy"
                    onClick={() => void copyEndpoint()}
                    className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                  >
                    {endpointCopied ? (
                      <Check className="h-3.5 w-3.5 text-emerald-600" />
                    ) : null}
                    {endpointCopied ? '已复制' : '复制'}
                  </button>
                </div>
              </div>
              <div className="flex flex-col justify-center rounded-lg border border-slate-200 bg-slate-50/70 p-3.5">
                <div className="text-xs font-medium text-slate-500">服务标识</div>
                <div className="mt-1.5 font-mono text-sm font-semibold text-slate-800">
                  {info.server_name}{' '}
                  <span className="font-sans text-xs font-normal text-slate-500">v{info.version}</span>
                </div>
              </div>
            </div>
            {resolvedInfo?.rewritten && (
              <p className="mt-2 text-xs text-amber-700">
                服务端返回的回环地址已按当前浏览器访问地址替换；若 Agent 需从其他机器连接，请确保该地址对 Agent 可达。
              </p>
            )}

            {/* 工具清单 */}
            <div className="mt-4 rounded-lg border border-slate-200">
              <button
                type="button"
                onClick={() => setToolsOpen((o) => !o)}
                className="flex w-full items-center justify-between px-4 py-2.5 text-left text-xs font-semibold text-slate-700 hover:bg-slate-50"
              >
                <span className="flex items-center gap-1.5">
                  <Wrench className="h-3.5 w-3.5 text-slate-500" />
                  可用工具清单（{info.tools?.length || 0} 个）
                </span>
                {toolsOpen ? (
                  <ChevronDown className="h-3.5 w-3.5 text-slate-400" />
                ) : (
                  <ChevronRight className="h-3.5 w-3.5 text-slate-400" />
                )}
              </button>
              {toolsOpen && (
                <div className="grid grid-cols-1 gap-2 border-t border-slate-100 p-3 sm:grid-cols-2">
                  {(info.tools || []).map((tool) => (
                    <div key={tool.name} className="rounded-lg bg-slate-50 px-3 py-2.5">
                      <div className="font-mono text-xs font-semibold text-indigo-700">{tool.name}</div>
                      <p className="mt-1 text-xs leading-relaxed text-slate-600">{tool.description}</p>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </>
        ) : null}
      </section>

      {/* 接入示例 */}
      {info && info.snippets && (
        <section className="mt-6">
          <h2 className="mb-3 text-sm font-semibold text-slate-800">接入示例（替换其中的令牌为你的密钥）</h2>
          <div className="space-y-3.5">
            <SnippetCard
              title="通用 MCP 客户端配置"
              description="适用于支持 Streamable HTTP / MCP 远程服务器的客户端"
              code={resolvedInfo?.snippets.generic ?? info.snippets.generic}
              testId="mcp-snippet-generic"
            />
            <SnippetCard
              title="DSH（DeepSeek Harness）接入示例"
              description="在 DSH 配置中添加远程 MCP 服务"
              code={resolvedInfo?.snippets.dsh ?? info.snippets.dsh}
              testId="mcp-snippet-dsh"
            />
            <SnippetCard
              title="curl 调试示例"
              description="直接通过 HTTP 调用 MCP 接口（可在无界面环境下验证连通性）"
              code={resolvedInfo?.snippets.curl ?? info.snippets.curl}
              testId="mcp-snippet-curl"
            />
          </div>
        </section>
      )}

      {/* 令牌列表 */}
      <section className="mt-8">
        <div className="mb-3 flex items-center justify-between">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-slate-800">
            <KeyRound className="h-4 w-4 text-indigo-600" />
            访问令牌
          </h2>
          <span className="text-xs text-slate-400">吊销后 Agent 将无法使用该令牌继续访问</span>
        </div>

        {tokensLoading ? (
          <LoadingState text="正在加载令牌…" className="rounded-xl border border-slate-200 bg-white py-10" />
        ) : tokensError ? (
          <ErrorState message={tokensError} onRetry={() => void loadTokens()} />
        ) : tokens.length === 0 ? (
          <EmptyState
            icon={<KeyRound className="h-5 w-5" />}
            title="还没有访问令牌"
            description="新建一个令牌并填入你的 Agent MCP 配置中即可开始连接。"
            action={
              <button
                type="button"
                onClick={() => {
                  setSecretResult(null);
                  setTokenName('');
                  setCreateError(null);
                  setCreateOpen(true);
                }}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-xs font-medium text-white hover:bg-indigo-700"
              >
                <Plus className="h-3.5 w-3.5" />
                新建令牌
              </button>
            }
          />
        ) : (
          <div className="overflow-x-auto rounded-xl border border-slate-200 bg-white">
            <table className="w-full min-w-[820px] text-left text-xs">
              <thead>
                <tr className="border-b border-slate-200 bg-slate-50 text-slate-500">
                  <th className="px-4 py-3 font-semibold">名称</th>
                  <th className="px-4 py-3 font-semibold">前缀</th>
                  <th className="px-4 py-3 font-semibold">创建时间</th>
                  <th className="px-4 py-3 font-semibold">最后使用</th>
                  <th className="px-4 py-3 font-semibold">过期时间</th>
                  <th className="px-4 py-3 font-semibold">状态</th>
                  <th className="px-4 py-3 text-right font-semibold">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {tokens.map((t) => {
                  const status = getTokenStatus(t);
                  return (
                    <tr
                      key={t.id}
                      data-testid="mcp-token-row"
                      data-status={status}
                      className={status === 'revoked' ? 'bg-slate-50/60 text-slate-400' : 'text-slate-700'}
                    >
                      <td className="px-4 py-3 font-medium">{t.name}</td>
                      <td className="px-4 py-3 font-mono text-slate-500">{t.prefix}…</td>
                      <td className="px-4 py-3">{formatDateTime(t.created_at)}</td>
                      <td className="px-4 py-3">
                        {t.last_used_at ? formatDateTime(t.last_used_at) : '从未'}
                      </td>
                      <td className="px-4 py-3">
                        {t.expires_at ? formatDateTime(t.expires_at) : '永不过期'}
                      </td>
                      <td className="px-4 py-3">
                        {status === 'active' ? (
                          <Badge tone="green">有效</Badge>
                        ) : status === 'expired' ? (
                          <Badge tone="amber">已过期</Badge>
                        ) : (
                          <Badge tone="gray">已吊销</Badge>
                        )}
                      </td>
                      <td className="px-4 py-3 text-right">
                        {status === 'active' ? (
                          <button
                            type="button"
                            data-testid="mcp-token-revoke"
                            onClick={() => setRevokeTarget(t)}
                            className="rounded-lg border border-red-200 bg-white px-2.5 py-1 text-xs font-medium text-red-600 hover:bg-red-50"
                          >
                            吊销
                          </button>
                        ) : (
                          <span className="text-[11px] text-slate-400">—</span>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* 新建令牌 / 一次性明文展示对话框 */}
      <Dialog
        open={createOpen}
        onClose={() => {
          if (!creating) closeCreateDialog();
        }}
        title={secretResult ? '令牌创建成功' : '新建 MCP 访问令牌'}
        subtitle={secretResult ? undefined : '令牌仅可绑定到受信任的 Agent 客户端，请妥善保管'}
        size="sm"
        closeOnBackdrop={!creating}
        footer={
          secretResult ? (
            <button
              type="button"
              data-testid="mcp-token-secret-close"
              onClick={closeCreateDialog}
              className="rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white hover:bg-indigo-700"
            >
              我已保存，关闭
            </button>
          ) : (
            <>
              <button
                type="button"
                disabled={creating}
                onClick={closeCreateDialog}
                className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
              >
                取消
              </button>
              <button
                type="button"
                data-testid="mcp-token-create-submit"
                disabled={creating}
                onClick={() => void handleCreateToken()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
              >
                {creating && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                创建令牌
              </button>
            </>
          )
        }
      >
        {secretResult ? (
          <div className="space-y-4">
            <div className="flex items-start gap-2.5 rounded-xl border border-amber-300 bg-amber-50 p-3.5 text-xs text-amber-900">
              <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0 text-amber-600" />
              <div>
                <p className="font-semibold">关闭后无法再次查看</p>
                <p className="mt-1 leading-relaxed">
                  请立即复制并妥善保存下方完整令牌。系统只存储令牌哈希，关闭本窗口后将无法找回。
                </p>
              </div>
            </div>

            <div>
              <label className="block text-xs font-medium text-slate-600">
                令牌名称：{secretResult.token?.name}
              </label>
              <div className="mt-2 flex items-center gap-2">
                <code
                  data-testid="mcp-token-secret"
                  className="min-w-0 flex-1 break-all select-all rounded-lg border border-indigo-200 bg-slate-900 px-3 py-3 font-mono text-xs leading-relaxed text-emerald-300"
                >
                  {secretResult.secret}
                </code>
              </div>
              <div className="mt-3 flex justify-end">
                <CopyButton text={secretResult.secret} label="复制令牌" testId="mcp-token-copy" />
              </div>
            </div>
          </div>
        ) : (
          <form onSubmit={handleCreateToken} className="space-y-4">
            <div>
              <label className="block text-xs font-medium text-slate-700">
                令牌名称 <span className="text-red-500">*</span>
              </label>
              <input
                data-testid="mcp-token-name"
                data-autofocus
                value={tokenName}
                onChange={(e) => {
                  setTokenName(e.target.value);
                  if (createError) setCreateError(null);
                }}
                placeholder="例如：本地 DSH 开发助手"
                maxLength={100}
                className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
              />
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-700">有效期</label>
              <select
                data-testid="mcp-token-expiry"
                value={expiry}
                onChange={(e) => setExpiry(e.target.value)}
                className="mt-1.5 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none"
              >
                <option value="30">30 天</option>
                <option value="90">90 天</option>
                <option value="365">365 天</option>
                <option value="never">永不过期</option>
              </select>
            </div>
            {createError && (
              <div role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
                {createError}
              </div>
            )}
          </form>
        )}
      </Dialog>

      <ConfirmDialog
        open={revokeTarget !== null}
        title="吊销访问令牌"
        message={
          <p>
            确定吊销令牌「<span className="font-semibold text-slate-800">{revokeTarget?.name}</span>」（
            {revokeTarget?.prefix}…）吗？使用它的 Agent 将立即失去访问权限。
          </p>
        }
        confirmText="确认吊销"
        confirmTestId="mcp-token-revoke-confirm"
        onConfirm={handleRevokeToken}
        onClose={() => setRevokeTarget(null)}
      />
    </div>
  );
}
