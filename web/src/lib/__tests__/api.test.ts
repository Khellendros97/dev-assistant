import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { apiFetch, ApiError, onUnauthorized } from '../api';

describe('apiFetch 401 处理', () => {
  let calls: number;
  let unsubscribe: (() => void) | null = null;

  beforeEach(() => {
    calls = 0;
    unsubscribe = onUnauthorized(() => {
      calls += 1;
    });
  });

  afterEach(() => {
    unsubscribe?.();
    vi.restoreAllMocks();
  });

  it('普通业务接口 401 会通知会话过期监听器，并抛出后端 error 信息', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(JSON.stringify({ error: '未登录或会话已过期' }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );
    await expect(apiFetch('/api/projects')).rejects.toThrow('未登录或会话已过期');
    expect(calls).toBe(1);
  });

  it('修改口令接口 401（当前口令错误）不触发全局登出监听', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        new Response(JSON.stringify({ error: '当前口令错误' }), {
          status: 401,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );
    try {
      await apiFetch('/api/auth/password', { method: 'POST', body: { current: 'bad', new: 'newpass123' } });
      throw new Error('expected reject');
    } catch (err) {
      expect(err).toBeInstanceOf(ApiError);
      expect((err as ApiError).status).toBe(401);
      expect((err as Error).message).toBe('当前口令错误');
    }
    expect(calls).toBe(0);
  });

  it('204 No Content 正常返回不抛错', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));
    const res = await apiFetch('/api/auth/password', { method: 'POST', body: {} });
    expect(res).toBeUndefined();
    expect(calls).toBe(0);
  });
});
