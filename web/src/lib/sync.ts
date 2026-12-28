import { ApiError, apiFetch, getErrorMessage } from './api';
import type { DraftSaveResponse, MapMeta, SaveState, TreeData } from '../types';

export interface MetaSyncDecision {
  action: 'none' | 'reload' | 'conflict';
  newPublishedVersion: boolean;
}

/**
 * 根据服务端 meta 与本地状态决定下一步动作：
 * - draft_rev > base_rev 且本地无未保存修改（dirty=false）且不在保存中 -> 自动重新加载
 * - draft_rev > base_rev 且本地有未保存修改（或已处于冲突） -> 显示冲突横幅
 */
export function decideMetaSync(input: {
  localBaseRev: number;
  serverDraftRev: number;
  dirty: boolean;
  saveState: SaveState;
  localLatestMinor: number | null;
  serverLatestMinor: number | null;
}): MetaSyncDecision {
  const newPublishedVersion = (input.serverLatestMinor ?? -1) > (input.localLatestMinor ?? -1);
  if (input.serverDraftRev > input.localBaseRev) {
    if (input.saveState === 'saving') {
      return { action: 'none', newPublishedVersion };
    }
    if (input.saveState === 'conflict') {
      return { action: 'conflict', newPublishedVersion };
    }
    return { action: input.dirty ? 'conflict' : 'reload', newPublishedVersion };
  }
  return { action: 'none', newPublishedVersion };
}

export type SaveErrorInfo =
  | { kind: 'conflict'; message: string; draftRev: number | null }
  | { kind: 'error'; message: string };

export function classifySaveError(err: unknown): SaveErrorInfo {
  if (err instanceof ApiError && err.status === 409) {
    const rawDraftRev = err.data?.draft_rev;
    const draftRev = typeof rawDraftRev === 'number' ? rawDraftRev : null;
    return {
      kind: 'conflict',
      message: err.message || '导图已被其他方修改',
      draftRev,
    };
  }
  return { kind: 'error', message: getErrorMessage(err, '保存失败') };
}

type PutFn = (path: string, init?: { method?: string; body?: unknown }) => Promise<unknown>;

const defaultPut: PutFn = (path, init) => apiFetch(path, init);

export type SaveDraftResult =
  | { ok: true; draftRev: number; hasUnpublishedChanges: boolean; openQuestions: number }
  | { ok: false; kind: 'conflict' | 'error'; message: string; draftRev: number | null };

export async function saveDraftRequest(args: {
  mapId: string;
  tree: TreeData;
  baseRev: number;
  title?: string;
  putFn?: PutFn;
}): Promise<SaveDraftResult> {
  const put = args.putFn ?? defaultPut;
  const body: Record<string, unknown> = {
    base_rev: args.baseRev,
    tree: args.tree,
  };
  if (args.title !== undefined) body.title = args.title;

  try {
    const res = await put(`/api/maps/${args.mapId}/draft`, { method: 'PUT', body });
    const data = (res || {}) as Partial<DraftSaveResponse>;
    if (typeof data.draft_rev !== 'number') {
      return { ok: false, kind: 'error', message: '保存响应格式异常', draftRev: null };
    }
    return {
      ok: true,
      draftRev: data.draft_rev,
      hasUnpublishedChanges: Boolean(data.has_unpublished_changes),
      openQuestions: typeof data.open_questions === 'number' ? data.open_questions : 0,
    };
  } catch (err) {
    const info = classifySaveError(err);
    return info.kind === 'conflict'
      ? { ok: false, kind: 'conflict', message: info.message, draftRev: info.draftRev }
      : { ok: false, kind: 'error', message: info.message, draftRev: null };
  }
}

type GetMetaFn = (mapId: string) => Promise<MapMeta>;

const defaultGetMeta: GetMetaFn = (mapId) => apiFetch<MapMeta>(`/api/maps/${mapId}/meta`);

/**
 * 冲突后“保留我的并覆盖”：先获取服务端最新 draft_rev 作为 base_rev 重发本地 tree。
 * 若重发期间再次发生 409，最多重试 maxAttempts 次。
 */
export async function overwriteDraftRequest(args: {
  mapId: string;
  tree: TreeData;
  title?: string;
  maxAttempts?: number;
  getMetaFn?: GetMetaFn;
  putFn?: PutFn;
}): Promise<SaveDraftResult> {
  const getMeta = args.getMetaFn ?? defaultGetMeta;
  const maxAttempts = args.maxAttempts ?? 2;
  let lastFailure: SaveDraftResult = {
    ok: false,
    kind: 'error',
    message: '覆盖保存失败',
    draftRev: null,
  };

  for (let attempt = 0; attempt < maxAttempts; attempt += 1) {
    let meta: MapMeta;
    try {
      meta = await getMeta(args.mapId);
    } catch (err) {
      return { ok: false, kind: 'error', message: getErrorMessage(err, '获取最新版本号失败'), draftRev: null };
    }

    const result = await saveDraftRequest({
      mapId: args.mapId,
      tree: args.tree,
      baseRev: meta.draft_rev,
      title: args.title,
      putFn: args.putFn,
    });
    if (result.ok) return result;
    lastFailure = result;
    if (result.kind !== 'conflict') return result;
  }

  return lastFailure;
}
