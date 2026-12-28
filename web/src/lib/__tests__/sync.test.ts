import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '../api';
import { classifySaveError, decideMetaSync, overwriteDraftRequest, saveDraftRequest } from '../sync';
import type { TreeData } from '../../types';

const tree: TreeData = {
  root: { id: 'r', type: 'topic', text: '根', children: [{ id: 'c1', type: 'question', text: '问题', answer: '本地答案', children: [] }] },
};

describe('decideMetaSync（轮询同步判定）', () => {
  it('服务端 draft_rev 更大且本地无修改 -> 自动重载', () => {
    expect(
      decideMetaSync({
        localBaseRev: 5,
        serverDraftRev: 7,
        dirty: false,
        saveState: 'saved',
        localLatestMinor: 1,
        serverLatestMinor: 1,
      }),
    ).toEqual({ action: 'reload', newPublishedVersion: false });
  });

  it('服务端 draft_rev 更大且本地有未保存修改 -> 冲突', () => {
    expect(
      decideMetaSync({
        localBaseRev: 5,
        serverDraftRev: 7,
        dirty: true,
        saveState: 'saved',
        localLatestMinor: 1,
        serverLatestMinor: 1,
      }).action,
    ).toBe('conflict');
  });

  it('正在保存中时不触发重载或冲突', () => {
    expect(
      decideMetaSync({
        localBaseRev: 5,
        serverDraftRev: 7,
        dirty: false,
        saveState: 'saving',
        localLatestMinor: 1,
        serverLatestMinor: 1,
      }).action,
    ).toBe('none');
  });

  it('draft_rev 未超前但发现新的 latest_minor -> 提示新版本且无需重载草稿', () => {
    expect(
      decideMetaSync({
        localBaseRev: 7,
        serverDraftRev: 7,
        dirty: false,
        saveState: 'saved',
        localLatestMinor: 2,
        serverLatestMinor: 3,
      }),
    ).toEqual({ action: 'none', newPublishedVersion: true });
  });
});

describe('classifySaveError', () => {
  it('409 解析为 conflict 并提取 draft_rev', () => {
    const err = new ApiError('导图已被其他方修改', 409, { error: '导图已被其他方修改', draft_rev: 12 });
    expect(classifySaveError(err)).toEqual({ kind: 'conflict', message: '导图已被其他方修改', draftRev: 12 });
  });

  it('非 409 解析为 error 并保留后端中文 error 信息', () => {
    const err = new ApiError('节点文本不能为空', 400);
    expect(classifySaveError(err)).toEqual({ kind: 'error', message: '节点文本不能为空' });
  });
});

describe('saveDraftRequest / overwriteDraftRequest', () => {
  it('保存成功返回新的 draft_rev 与未发布标记', async () => {
    const putFn = vi.fn().mockResolvedValue({ draft_rev: 8, has_unpublished_changes: true, open_questions: 1 });
    const result = await saveDraftRequest({ mapId: 'map_1', tree, baseRev: 7, putFn });
    expect(result).toEqual({ ok: true, draftRev: 8, hasUnpublishedChanges: true, openQuestions: 1 });
    expect(putFn).toHaveBeenCalledWith('/api/maps/map_1/draft', {
      method: 'PUT',
      body: { base_rev: 7, tree },
    });
  });

  it('保存遇到 409 时返回 conflict 结果，不修改传入的 tree', async () => {
    const before = JSON.stringify(tree);
    const putFn = vi.fn().mockRejectedValue(new ApiError('导图已被其他方修改', 409, { draft_rev: 15 }));
    const result = await saveDraftRequest({ mapId: 'map_1', tree, baseRev: 7, putFn });
    expect(result).toEqual({ ok: false, kind: 'conflict', message: '导图已被其他方修改', draftRev: 15 });
    expect(JSON.stringify(tree)).toBe(before);
  });

  it('覆盖保存使用服务端最新 draft_rev 作为 base_rev 重发本地 tree', async () => {
    const getMetaFn = vi.fn().mockResolvedValue({ draft_rev: 15 });
    const putFn = vi.fn().mockResolvedValue({ draft_rev: 16, has_unpublished_changes: true, open_questions: 0 });

    const result = await overwriteDraftRequest({ mapId: 'map_1', tree, getMetaFn, putFn });
    expect(getMetaFn).toHaveBeenCalledWith('map_1');
    expect(putFn).toHaveBeenCalledWith('/api/maps/map_1/draft', {
      method: 'PUT',
      body: { base_rev: 15, tree },
    });
    expect(result.ok).toBe(true);
    if (result.ok) expect(result.draftRev).toBe(16);
  });

  it('覆盖保存若再次 409 会重新拉取 draft_rev 并重试一次', async () => {
    const getMetaFn = vi
      .fn()
      .mockResolvedValueOnce({ draft_rev: 15 })
      .mockResolvedValueOnce({ draft_rev: 16 });
    const putFn = vi
      .fn()
      .mockRejectedValueOnce(new ApiError('导图已被其他方修改', 409, { draft_rev: 16 }))
      .mockResolvedValueOnce({ draft_rev: 17, has_unpublished_changes: true, open_questions: 0 });

    const result = await overwriteDraftRequest({ mapId: 'map_1', tree, getMetaFn, putFn });
    expect(putFn).toHaveBeenCalledTimes(2);
    expect(putFn.mock.calls[1][1]).toMatchObject({ body: { base_rev: 16 } });
    expect(result.ok).toBe(true);
  });
});
