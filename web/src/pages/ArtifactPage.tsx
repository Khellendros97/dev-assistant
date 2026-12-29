import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import { Link, useParams } from 'react-router';
import {
  ChevronRight,
  Download,
  ExternalLink,
  FileCode2,
  Loader2,
  Package,
  Pencil,
  RefreshCw,
} from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { artifactKindLabel, formatBytes, formatDateTime, publisherLabel } from '../lib/format';
import type { ArtifactDetailResponse, RenderUrlResponse } from '../types';
import { Badge, EmptyState, ErrorState, LoadingState } from '../components/ui/StateViews';
import { Dialog } from '../components/ui/Dialog';
import { toast } from '../store/toastStore';

export function ArtifactPage() {
  const { projectId = '', artifactId = '' } = useParams();
  const [data, setData] = useState<ArtifactDetailResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [selectedVersion, setSelectedVersion] = useState<number | null>(null);
  const [renderUrl, setRenderUrl] = useState<string | null>(null);
  const [renderExpiresAt, setRenderExpiresAt] = useState<string | null>(null);
  const [urlLoading, setUrlLoading] = useState(false);
  const [urlError, setUrlError] = useState<string | null>(null);
  const [urlNonce, setUrlNonce] = useState(0);

  const [editOpen, setEditOpen] = useState(false);
  const [editName, setEditName] = useState('');
  const [editDesc, setEditDesc] = useState('');
  const [editError, setEditError] = useState<string | null>(null);
  const [editSaving, setEditSaving] = useState(false);

  const versions = useMemo(() => {
    const list = data?.versions ? [...data.versions] : [];
    return list.sort((a, b) => b.version - a.version);
  }, [data]);

  const selected = useMemo(
    () => versions.find((v) => v.version === selectedVersion) || versions[0] || null,
    [versions, selectedVersion],
  );

  const loadArtifact = useCallback(async () => {
    if (!artifactId) return;
    setLoading(true);
    setError(null);
    try {
      const res = await apiFetch<ArtifactDetailResponse>(`/api/artifacts/${encodeURIComponent(artifactId)}`);
      setData(res);
      const sorted = [...(res.versions || [])].sort((a, b) => b.version - a.version);
      setSelectedVersion((cur) =>
        cur !== null && sorted.some((v) => v.version === cur) ? cur : (sorted[0]?.version ?? null),
      );
    } catch (err) {
      setError(getErrorMessage(err, '加载产物失败'));
    } finally {
      setLoading(false);
    }
  }, [artifactId]);

  useEffect(() => {
    void loadArtifact();
  }, [loadArtifact]);

  const activeVersionNumber = selected?.version ?? null;

  useEffect(() => {
    if (!artifactId || activeVersionNumber === null) {
      setRenderUrl(null);
      return undefined;
    }
    let cancelled = false;
    setUrlLoading(true);
    setUrlError(null);
    setRenderUrl(null);
    apiFetch<RenderUrlResponse>(
      `/api/artifacts/${encodeURIComponent(artifactId)}/versions/${activeVersionNumber}/render-url`,
    )
      .then((res) => {
        if (cancelled) return;
        setRenderUrl(res.url);
        setRenderExpiresAt(res.expires_at || null);
        setUrlLoading(false);
      })
      .catch((err) => {
        if (cancelled) return;
        setUrlError(getErrorMessage(err, '获取预览地址失败'));
        setUrlLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [artifactId, activeVersionNumber, urlNonce]);

  // 签名链接即将过期时提前刷新（在过期前 30 秒刷新，或最长每 8 分钟）
  useEffect(() => {
    if (!renderExpiresAt) return undefined;
    const expireMs = new Date(renderExpiresAt).getTime();
    if (Number.isNaN(expireMs)) return undefined;
    const delay = Math.min(8 * 60_000, Math.max(10_000, expireMs - Date.now() - 30_000));
    const timer = setTimeout(() => setUrlNonce((n) => n + 1), delay);
    return () => clearTimeout(timer);
  }, [renderExpiresAt]);

  const artifact = data?.artifact;
  const downloadHref = selected
    ? `/api/artifacts/${encodeURIComponent(artifactId)}/versions/${selected.version}/download`
    : '#';

  function openEdit() {
    setEditName(artifact?.own_name ?? '');
    setEditDesc(artifact?.description ?? '');
    setEditError(null);
    setEditOpen(true);
  }

  async function handleEdit(e?: FormEvent) {
    e?.preventDefault();
    if (editSaving) return;
    setEditSaving(true);
    setEditError(null);
    try {
      await apiFetch(`/api/artifacts/${encodeURIComponent(artifactId)}`, {
        method: 'PATCH',
        body: { name: editName.trim(), description: editDesc.trim() },
      });
      toast.success('已保存产物标题');
      setEditOpen(false);
      await loadArtifact();
    } catch (err) {
      setEditError(getErrorMessage(err, '保存产物标题失败'));
    } finally {
      setEditSaving(false);
    }
  }

  return (
    <div className="flex h-[calc(100dvh-3.5rem)] min-h-[560px] flex-col">
      {/* 顶部信息栏 */}
      <div className="shrink-0 border-b border-slate-200 bg-white px-4 py-3 sm:px-6">
        <nav className="flex items-center gap-1 text-xs text-slate-400">
          <Link to="/" className="hover:text-indigo-600">
            项目
          </Link>
          <ChevronRight className="h-3 w-3" />
          <Link to={`/p/${projectId}?tab=artifacts`} className="hover:text-indigo-600">
            项目详情
          </Link>
          <ChevronRight className="h-3 w-3" />
          <Link to={`/p/${projectId}?tab=artifacts`} className="hover:text-indigo-600">
            产物
          </Link>
          <ChevronRight className="h-3 w-3" />
          <span className="text-slate-600">{artifact?.name || artifactId}</span>
        </nav>

        {artifact && (
          <div className="mt-2 flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-2.5">
              <span className="flex h-9 w-9 items-center justify-center rounded-lg bg-indigo-50 text-indigo-600">
                <Package className="h-4 w-4" />
              </span>
              <div>
                <div className="flex items-center gap-2">
                  <h1 className="text-base font-bold text-slate-900">{artifact.name}</h1>
                  {!artifact.own_name && <span className="text-[11px] text-slate-400">继承项目标题</span>}
                </div>
                <div className="flex flex-wrap items-center gap-2 text-xs text-slate-500">
                  <Badge tone="gray">{artifactKindLabel(artifact.kind)}</Badge>
                  {selected && <span>当前预览 v{selected.version}</span>}
                  {selected?.published_by && <span>· {publisherLabel(selected.published_by)}发布</span>}
                  {selected?.published_at && <span>· {formatDateTime(selected.published_at)}</span>}
                </div>
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                data-testid="artifact-edit-button"
                onClick={openEdit}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50"
              >
                <Pencil className="h-3.5 w-3.5" />
                编辑标题
              </button>
              <button
                type="button"
                onClick={() => setUrlNonce((n) => n + 1)}
                disabled={urlLoading || activeVersionNumber === null}
                className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50 disabled:opacity-50"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${urlLoading ? 'animate-spin' : ''}`} />
                刷新预览
              </button>
              {renderUrl && selected ? (
                <a
                  href={renderUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  data-testid="artifact-open"
                  onClick={() => toast.info('已在新窗口打开产物页面')}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-indigo-200 bg-indigo-50 px-3 py-1.5 text-xs font-medium text-indigo-700 hover:bg-indigo-100"
                >
                  <ExternalLink className="h-3.5 w-3.5" />
                  新窗口打开
                </a>
              ) : (
                <button
                  type="button"
                  disabled
                  data-testid="artifact-open"
                  className="inline-flex cursor-not-allowed items-center gap-1.5 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-400"
                >
                  <ExternalLink className="h-3.5 w-3.5" />
                  新窗口打开
                </button>
              )}
              <a
                href={downloadHref}
                download
                aria-disabled={!selected}
                onClick={(e) => {
                  if (!selected) e.preventDefault();
                }}
                data-testid="artifact-download"
                className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium text-white ${
                  selected ? 'bg-indigo-600 hover:bg-indigo-700' : 'pointer-events-none bg-slate-300'
                }`}
              >
                <Download className="h-3.5 w-3.5" />
                下载 zip
              </a>
            </div>
          </div>
        )}
      </div>

      {/* 主体：左版本列表 + 右预览 */}
      {loading ? (
        <LoadingState text="正在加载产物详情…" />
      ) : error ? (
        <div className="p-6">
          <ErrorState message={error} onRetry={() => void loadArtifact()} />
        </div>
      ) : versions.length === 0 ? (
        <div className="p-6">
          <EmptyState title="该产物暂无已发布版本" description="Agent 通过 MCP 发布产物版本后即可在此预览。" />
        </div>
      ) : (
        <div className="flex min-h-0 flex-1 flex-col md:flex-row">
          {/* 版本栏 */}
          <aside className="w-full shrink-0 overflow-y-auto border-b border-slate-200 bg-white p-3 md:w-72 md:border-b-0 md:border-r md:p-4">
            {artifact?.description && (
              <p className="mb-3 rounded-lg bg-slate-50 px-3 py-2 text-xs leading-relaxed text-slate-600">
                {artifact.description}
              </p>
            )}
            <div className="mb-2 flex items-center justify-between px-1">
              <span className="text-xs font-semibold text-slate-700">版本列表</span>
              <span className="text-[11px] text-slate-400">共 {versions.length} 个</span>
            </div>
            <div className="flex gap-2 overflow-x-auto md:max-h-[calc(100dvh-15rem)] md:flex-col md:overflow-y-auto md:overflow-x-visible">
              {versions.map((v) => {
                const active = selected?.version === v.version;
                return (
                  <button
                    key={v.version}
                    type="button"
                    onClick={() => setSelectedVersion(v.version)}
                    className={`min-w-[200px] shrink-0 rounded-xl border p-3 text-left transition-colors md:min-w-0 md:w-full ${
                      active
                        ? 'border-indigo-300 bg-indigo-50/70'
                        : 'border-slate-200 bg-white hover:bg-slate-50'
                    }`}
                  >
                    <div className="flex items-center justify-between">
                      <span className="text-sm font-bold text-slate-900">v{v.version}</span>
                      {v.version === artifact?.latest_version && <Badge tone="indigo">最新</Badge>}
                    </div>
                    {v.note && <p className="mt-1 line-clamp-2 text-xs text-slate-600">{v.note}</p>}
                    <div className="mt-1.5 text-[11px] text-slate-400">{formatDateTime(v.published_at)}</div>
                    <div className="mt-1 text-[11px] text-slate-400">
                      {v.file_count !== undefined ? `${v.file_count} 个文件 · ` : ''}
                      {formatBytes(v.zip_size)}
                    </div>
                  </button>
                );
              })}
            </div>

            {selected?.files && selected.files.length > 0 && (
              <div className="mt-4 hidden md:block">
                <div className="mb-2 flex items-center gap-1 px-1 text-xs font-semibold text-slate-700">
                  <FileCode2 className="h-3.5 w-3.5 text-slate-400" />
                  文件清单（{selected.files.length}）
                </div>
                <div className="max-h-44 space-y-1 overflow-y-auto rounded-lg border border-slate-100 bg-slate-50 p-2">
                  {selected.files.slice(0, 50).map((f) => (
                    <div key={f.path} className="flex items-center justify-between gap-2 text-[11px]">
                      <span className="truncate font-mono text-slate-600" title={f.path}>
                        {f.path}
                      </span>
                      <span className="shrink-0 text-slate-400">{formatBytes(f.size)}</span>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </aside>

          {/* iframe 预览区 */}
          <div className="relative flex min-h-[380px] min-w-0 flex-1 flex-col bg-slate-100">
            {urlLoading || (!renderUrl && !urlError) ? (
              <div className="flex flex-1 flex-col items-center justify-center text-slate-500">
                <Loader2 className="h-6 w-6 animate-spin text-indigo-600" />
                <p className="mt-3 text-xs">正在准备安全预览地址…</p>
              </div>
            ) : urlError ? (
              <div className="p-6">
                <ErrorState message={urlError} onRetry={() => setUrlNonce((n) => n + 1)} />
              </div>
            ) : renderUrl ? (
              <iframe
                key={`${renderUrl}-${activeVersionNumber}`}
                data-testid="artifact-iframe"
                title={`产物预览 v${activeVersionNumber}`}
                sandbox="allow-scripts"
                src={renderUrl}
                className="h-full w-full flex-1 border-0 bg-white"
                referrerPolicy="no-referrer"
              />
            ) : null}
          </div>
        </div>
      )}

      <Dialog
        open={editOpen}
        onClose={() => {
          if (!editSaving) setEditOpen(false);
        }}
        title="编辑产物标题"
        subtitle="标题留空时继承项目标题"
        size="sm"
        closeOnBackdrop={!editSaving}
        footer={
          <>
            <button
              type="button"
              data-testid="artifact-edit-cancel"
              disabled={editSaving}
              onClick={() => setEditOpen(false)}
              className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
            >
              取消
            </button>
            <button
              type="button"
              data-testid="artifact-edit-submit"
              disabled={editSaving}
              onClick={() => void handleEdit()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-3.5 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
            >
              {editSaving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              保存
            </button>
          </>
        }
      >
        <form onSubmit={handleEdit} className="space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-700">产物标题</label>
            <input
              data-testid="artifact-name-input"
              data-autofocus
              value={editName}
              onChange={(e) => {
                setEditName(e.target.value);
                if (editError) setEditError(null);
              }}
              placeholder="留空则继承项目标题"
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
            <p className="mt-1 text-[11px] text-slate-400">当前显示：{artifact?.name}</p>
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-700">描述</label>
            <textarea
              data-testid="artifact-desc-input"
              rows={3}
              value={editDesc}
              onChange={(e) => setEditDesc(e.target.value)}
              className="mt-1.5 w-full resize-none rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          {editError && (
            <div role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
              {editError}
            </div>
          )}
        </form>
      </Dialog>
    </div>
  );
}
