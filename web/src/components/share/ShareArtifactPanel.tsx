import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { Download, ExternalLink, FileArchive, Loader2, Package, Pencil, RefreshCw, Trash2 } from 'lucide-react';
import { apiFetch, getErrorMessage } from '../../lib/api';
import { artifactKindLabel, formatBytes, formatDateTime } from '../../lib/format';
import type { ArtifactDetailResponse, ArtifactSummary } from '../../types';
import { Badge, EmptyState, ErrorState, LoadingState } from '../ui/StateViews';
import { ConfirmDialog } from '../ui/ConfirmDialog';
import { Dialog } from '../ui/Dialog';
import { toast } from '../../store/toastStore';

interface ShareArtifactPanelProps {
  base: string;
  projectId: string;
  canWrite: boolean;
  initialArtifacts?: ArtifactSummary[];
  onLinkInvalid?: (err: unknown) => boolean;
  onChanged?: () => void;
}

interface RenderUrlResponse {
  url: string;
  expires_at: string;
}

export function ShareArtifactPanel({ base, projectId, canWrite, initialArtifacts, onLinkInvalid, onChanged }: ShareArtifactPanelProps) {
  const [artifacts, setArtifacts] = useState<ArtifactSummary[]>(initialArtifacts || []);
  const [listLoading, setListLoading] = useState(true);
  const [listError, setListError] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);

  const [detail, setDetail] = useState<ArtifactDetailResponse | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [selectedVersion, setSelectedVersion] = useState<number | null>(null);

  const [renderUrl, setRenderUrl] = useState<string | null>(null);
  const [renderLoading, setRenderLoading] = useState(false);
  const [renderError, setRenderError] = useState<string | null>(null);
  const renderTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const renderReqRef = useRef(0);

  const [editOpen, setEditOpen] = useState(false);
  const [editName, setEditName] = useState('');
  const [editDesc, setEditDesc] = useState('');
  const [editSaving, setEditSaving] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);

  const loadList = useCallback(async (preserveSelection = true) => {
    setListLoading(true);
    setListError(null);
    try {
      const res = await apiFetch<{ artifacts: ArtifactSummary[] }>(
        `${base}/projects/${encodeURIComponent(projectId)}/artifacts`,
      );
      const list = res.artifacts || [];
      setArtifacts(list);
      setSelectedId((prev) => {
        if (preserveSelection && prev && list.some((a) => a.id === prev)) return prev;
        return list[0]?.id || null;
      });
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      setListError(getErrorMessage(err, '加载产物列表失败'));
    } finally {
      setListLoading(false);
    }
  }, [base, projectId, onLinkInvalid]);

  useEffect(() => {
    setSelectedId(null);
    setDetail(null);
    void loadList(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [base, projectId, loadList]);

  const loadDetail = useCallback(
    async (artifactId: string) => {
      setDetailLoading(true);
      setDetailError(null);
      try {
        const res = await apiFetch<ArtifactDetailResponse>(`${base}/artifacts/${encodeURIComponent(artifactId)}`);
        setDetail(res);
        setSelectedVersion((prev) => {
          if (prev && (res.versions || []).some((v) => v.version === prev)) return prev;
          return res.artifact.latest_version ?? res.versions?.[0]?.version ?? null;
        });
      } catch (err) {
        if (onLinkInvalid?.(err)) return;
        setDetailError(getErrorMessage(err, '加载产物详情失败'));
        setDetail(null);
      } finally {
        setDetailLoading(false);
      }
    },
    [base, onLinkInvalid],
  );

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      setSelectedVersion(null);
      return;
    }
    setSelectedVersion(null);
    void loadDetail(selectedId);
  }, [selectedId, loadDetail]);

  const loadRenderUrl = useCallback(async () => {
    const reqId = ++renderReqRef.current;
    if (renderTimerRef.current) {
      clearTimeout(renderTimerRef.current);
      renderTimerRef.current = null;
    }
    if (!selectedId || selectedVersion === null) {
      setRenderUrl(null);
      setRenderError(null);
      setRenderLoading(false);
      return;
    }
    setRenderLoading(true);
    setRenderError(null);
    try {
      const res = await apiFetch<RenderUrlResponse>(
        `${base}/artifacts/${encodeURIComponent(selectedId)}/versions/${selectedVersion}/render-url`,
      );
      if (renderReqRef.current !== reqId) return;
      setRenderUrl(res.url);
      const expireMs = new Date(res.expires_at).getTime();
      if (Number.isFinite(expireMs)) {
        const delay = Math.max(10_000, Math.min(8 * 60_000, expireMs - Date.now() - 30_000));
        renderTimerRef.current = setTimeout(() => {
          void loadRenderUrl();
        }, delay);
      }
    } catch (err) {
      if (renderReqRef.current !== reqId) return;
      if (onLinkInvalid?.(err)) return;
      setRenderError(getErrorMessage(err, '加载预览失败'));
      setRenderUrl(null);
    } finally {
      if (renderReqRef.current === reqId) setRenderLoading(false);
    }
  }, [base, selectedId, selectedVersion, onLinkInvalid]);

  useEffect(() => {
    void loadRenderUrl();
    return () => {
      if (renderTimerRef.current) {
        clearTimeout(renderTimerRef.current);
        renderTimerRef.current = null;
      }
    };
  }, [loadRenderUrl]);

  const versions = useMemo(() => {
    return [...(detail?.versions || [])].sort((a, b) => b.version - a.version);
  }, [detail]);

  function openEdit() {
    if (!detail) return;
    setEditName(detail.artifact.own_name || '');
    setEditDesc(detail.artifact.description || '');
    setEditOpen(true);
  }

  async function handleEditSubmit(e?: FormEvent) {
    e?.preventDefault();
    if (!selectedId || editSaving) return;
    setEditSaving(true);
    try {
      await apiFetch(`${base}/artifacts/${encodeURIComponent(selectedId)}`, {
        method: 'PATCH',
        body: { name: editName.trim(), description: editDesc.trim() },
      });
      toast.success('产物信息已更新');
      setEditOpen(false);
      await loadDetail(selectedId);
      await loadList(true);
      onChanged?.();
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      toast.error(getErrorMessage(err, '更新产物失败'));
    } finally {
      setEditSaving(false);
    }
  }

  async function handleDelete() {
    if (!selectedId) return;
    const deletedId = selectedId;
    try {
      await apiFetch(`${base}/artifacts/${encodeURIComponent(deletedId)}`, { method: 'DELETE' });
      toast.success('产物已删除');
      setDeleteOpen(false);
      setSelectedId(null);
      setDetail(null);
      await loadList(false);
      onChanged?.();
    } catch (err) {
      if (onLinkInvalid?.(err)) return;
      throw err;
    }
  }

  const downloadHref =
    selectedId && selectedVersion !== null
      ? `${base}/artifacts/${encodeURIComponent(selectedId)}/versions/${selectedVersion}/download`
      : null;

  return (
    <div data-testid="share-artifacts-panel" className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-sm text-slate-600">
          <Package className="h-4 w-4 text-indigo-600" />
          <span>共 {artifacts.length} 个产物</span>
          {canWrite && <span className="text-xs text-slate-400">（支持修改标题说明与删除产物）</span>}
        </div>
        <button
          type="button"
          onClick={() => void loadList(true)}
          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50"
        >
          <RefreshCw className="h-3.5 w-3.5" />
          刷新列表
        </button>
      </div>

      {listError && <ErrorState message={listError} onRetry={() => void loadList(true)} />}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[280px_1fr]">
        <div className="rounded-xl border border-slate-200 bg-white p-3 shadow-sm lg:self-start">
          {listLoading && artifacts.length === 0 ? (
            <LoadingState text="加载产物中…" />
          ) : artifacts.length === 0 ? (
            <EmptyState title="暂无产物" description="该项目还没有发布过产物。" className="py-8" />
          ) : (
            <ul className="space-y-1.5" data-testid="share-artifact-list">
              {artifacts.map((a) => {
                const active = a.id === selectedId;
                return (
                  <li key={a.id}>
                    <button
                      type="button"
                      data-testid="share-artifact-item"
                      data-artifact-id={a.id}
                      onClick={() => setSelectedId(a.id)}
                      className={`w-full rounded-lg border px-3 py-2.5 text-left transition ${
                        active
                          ? 'border-indigo-200 bg-indigo-50/80 ring-1 ring-indigo-100'
                          : 'border-transparent hover:border-slate-200 hover:bg-slate-50'
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate text-sm font-medium text-slate-800">{a.name || '未命名产物'}</span>
                        {a.latest_version ? (
                          <span className="shrink-0 text-xs font-medium text-indigo-600">v{a.latest_version}</span>
                        ) : null}
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-slate-500">
                        <Badge tone="gray">{artifactKindLabel(a.kind)}</Badge>
                        <span>{a.version_count || 0} 个版本</span>
                      </div>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>

        <div className="rounded-xl border border-slate-200 bg-white shadow-sm" data-testid="share-artifact-detail">
          {!selectedId ? (
            <EmptyState title="请选择左侧产物查看" className="py-16" />
          ) : detailLoading && !detail ? (
            <LoadingState text="正在加载产物详情…" />
          ) : detailError ? (
            <ErrorState message={detailError} onRetry={() => void loadDetail(selectedId)} />
          ) : detail ? (
            <div>
              <div className="flex flex-wrap items-start justify-between gap-3 border-b border-slate-100 p-4">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <h3 className="text-base font-semibold text-slate-900">{detail.artifact.name}</h3>
                    <Badge tone="indigo">{artifactKindLabel(detail.artifact.kind)}</Badge>
                    {detail.artifact.latest_version && <Badge tone="green">最新 v{detail.artifact.latest_version}</Badge>}
                  </div>
                  {detail.artifact.description ? (
                    <p className="mt-1 whitespace-pre-wrap text-xs text-slate-500">{detail.artifact.description}</p>
                  ) : null}
                  <p className="mt-1 text-[11px] text-slate-400">更新于 {formatDateTime(detail.artifact.updated_at)}</p>
                </div>
                {canWrite && (
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      data-testid="share-artifact-edit-button"
                      onClick={openEdit}
                      className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                    >
                      <Pencil className="h-3.5 w-3.5" />
                      修改信息
                    </button>
                    <button
                      type="button"
                      data-testid="share-artifact-delete-button"
                      onClick={() => setDeleteOpen(true)}
                      className="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-white px-2.5 py-1.5 text-xs font-medium text-red-600 hover:bg-red-50"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                      删除产物
                    </button>
                  </div>
                )}
              </div>

              {versions.length > 0 ? (
                <>
                  <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 bg-slate-50/60 px-4 py-2.5">
                    <div className="flex flex-wrap items-center gap-1.5">
                      {versions.map((v) => (
                        <button
                          key={v.version}
                          type="button"
                          data-testid="share-artifact-version-button"
                          data-version={v.version}
                          onClick={() => setSelectedVersion(v.version)}
                          className={`rounded-lg px-2.5 py-1 text-xs font-medium transition ${
                            selectedVersion === v.version
                              ? 'bg-indigo-600 text-white shadow-sm'
                              : 'bg-white text-slate-600 ring-1 ring-slate-200 hover:bg-slate-100'
                          }`}
                        >
                          v{v.version}
                        </button>
                      ))}
                    </div>
                    {downloadHref && (
                      <a
                        data-testid="share-artifact-download"
                        href={downloadHref}
                        download
                        className="inline-flex items-center gap-1.5 rounded-lg bg-white px-3 py-1.5 text-xs font-medium text-slate-700 ring-1 ring-slate-200 hover:bg-slate-50"
                      >
                        <Download className="h-3.5 w-3.5" />
                        下载 zip
                      </a>
                    )}
                  </div>

                  {(() => {
                    const curVer = versions.find((v) => v.version === selectedVersion);
                    return curVer ? (
                      <div className="border-b border-slate-100 px-4 py-2 text-xs text-slate-500">
                        <span>发布于 {formatDateTime(curVer.published_at)}</span>
                        <span className="mx-2 text-slate-300">·</span>
                        <span>{formatBytes(curVer.zip_size)}</span>
                        <span className="mx-2 text-slate-300">·</span>
                        <span>{curVer.file_count} 个文件</span>
                        {curVer.note ? <p className="mt-1 text-slate-600">{curVer.note}</p> : null}
                      </div>
                    ) : null;
                  })()}

                  <div className="p-4">
                    {renderError ? (
                      <ErrorState message={renderError} onRetry={() => void loadRenderUrl()} />
                    ) : renderLoading && !renderUrl ? (
                      <LoadingState text="正在准备预览…" />
                    ) : renderUrl ? (
                      <div className="space-y-2">
                        <div className="flex items-center justify-between text-xs text-slate-500">
                          <span>在线预览</span>
                          <a
                            href={renderUrl}
                            target="_blank"
                            rel="noreferrer"
                            className="inline-flex items-center gap-1 font-medium text-indigo-600 hover:text-indigo-700"
                          >
                            <ExternalLink className="h-3.5 w-3.5" />
                            新窗口打开
                          </a>
                        </div>
                        <iframe
                          data-testid="share-artifact-iframe"
                          src={renderUrl}
                          title="产物预览"
                          sandbox="allow-scripts"
                          referrerPolicy="no-referrer"
                          className="h-[540px] w-full rounded-lg border border-slate-200 bg-white"
                        />
                      </div>
                    ) : (
                      <div className="flex items-center justify-center gap-2 rounded-lg bg-slate-50 py-12 text-xs text-slate-500">
                        <FileArchive className="h-4 w-4" />
                        该版本暂无可预览内容，可点击上方下载按钮获取压缩包
                      </div>
                    )}
                  </div>
                </>
              ) : (
                <EmptyState title="该产物还没有版本" className="py-12" />
              )}
            </div>
          ) : null}
        </div>
      </div>

      <Dialog
        open={editOpen}
        onClose={() => setEditOpen(false)}
        title="修改产物信息"
        subtitle={detail ? `名称留空将继承项目标题（当前${detail.artifact.own_name ? '为自定义名称' : '继承自项目标题'}）` : undefined}
        size="md"
        testId="share-artifact-edit-dialog"
        footer={
          <>
            <button
              type="button"
              onClick={() => setEditOpen(false)}
              className="rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-sm font-medium text-slate-600 hover:bg-slate-50"
            >
              取消
            </button>
            <button
              type="button"
              data-testid="share-artifact-edit-save"
              disabled={editSaving}
              onClick={() => void handleEditSubmit()}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
            >
              {editSaving && <Loader2 className="h-4 w-4 animate-spin" />}
              保存
            </button>
          </>
        }
      >
        <form onSubmit={(e) => void handleEditSubmit(e)} className="space-y-4">
          <div>
            <label className="block text-sm font-medium text-slate-700">产物名称</label>
            <input
              data-testid="share-artifact-edit-name"
              value={editName}
              onChange={(e) => setEditName(e.target.value)}
              placeholder="留空则与项目标题保持一致"
              maxLength={200}
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          <div>
            <label className="block text-sm font-medium text-slate-700">产物描述</label>
            <textarea
              data-testid="share-artifact-edit-desc"
              value={editDesc}
              onChange={(e) => setEditDesc(e.target.value)}
              rows={4}
              placeholder="补充该产物的用途、说明等（可选）"
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
        </form>
      </Dialog>

      <ConfirmDialog
        open={deleteOpen}
        title="删除产物"
        message={
          <p>
            确定要删除产物「{detail?.artifact.name || ''}」吗？该产物的全部历史版本也会一并删除，此操作不可恢复。
          </p>
        }
        confirmText="确认删除"
        onConfirm={handleDelete}
        onClose={() => setDeleteOpen(false)}
        confirmTestId="share-artifact-delete-confirm"
      />
    </div>
  );
}
