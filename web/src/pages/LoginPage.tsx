import { useEffect, useState, type FormEvent } from 'react';
import { Navigate, useNavigate, useSearchParams } from 'react-router';
import { Loader2, Lock, ShieldCheck } from 'lucide-react';
import { useAuthStore } from '../store/authStore';
import { getErrorMessage } from '../lib/api';

function safeRedirect(raw: string | null): string {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//')) return '/';
  if (raw.startsWith('/login')) return '/';
  return raw;
}

export function LoginPage() {
  const status = useAuthStore((s) => s.status);
  const checkAuth = useAuthStore((s) => s.checkAuth);
  const login = useAuthStore((s) => s.login);
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const redirectTo = safeRedirect(searchParams.get('redirect'));

  const [password, setPassword] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (useAuthStore.getState().status === 'loading') {
      void checkAuth();
    }
  }, [checkAuth]);

  if (status === 'authenticated') {
    return <Navigate to={redirectTo} replace />;
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (submitting) return;
    if (!password) {
      setError('请输入访问口令');
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await login(password);
      navigate(redirectTo, { replace: true });
    } catch (err) {
      setError(getErrorMessage(err, '登录失败，请稍后重试'));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-slate-50 px-4">
      <div className="w-full max-w-md">
        <div className="mb-8 flex flex-col items-center text-center">
          <div className="flex h-14 w-14 items-center justify-center rounded-2xl bg-indigo-600 text-2xl font-bold text-white shadow-md shadow-indigo-200">
            开
          </div>
          <h1 className="mt-4 text-2xl font-bold tracking-tight text-slate-900">开发助手</h1>
          <p className="mt-1.5 text-sm text-slate-500">需求梳理 · 导图协作 · 产物交付</p>
        </div>

        <form
          onSubmit={handleSubmit}
          className="rounded-2xl border border-slate-200 bg-white p-7 shadow-sm"
          noValidate
        >
          <div className="flex items-center gap-2 text-sm font-semibold text-slate-800">
            <Lock className="h-4 w-4 text-indigo-600" />
            访问口令登录
          </div>
          <p className="mt-1 text-xs text-slate-500">请输入初始口令或修改后的口令进入工作台</p>

          <label htmlFor="login-password" className="mt-5 block text-xs font-medium text-slate-700">
            口令
          </label>
          <input
            id="login-password"
            data-testid="login-password"
            type="password"
            value={password}
            autoComplete="current-password"
            data-autofocus
            autoFocus
            onChange={(e) => {
              setPassword(e.target.value);
              if (error) setError(null);
            }}
            placeholder="请输入口令"
            className="mt-1.5 w-full rounded-lg border border-slate-300 bg-white px-3.5 py-2.5 text-sm text-slate-900 placeholder:text-slate-400 focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
          />

          {error && (
            <div role="alert" className="mt-3 rounded-lg border border-red-200 bg-red-50 px-3 py-2.5 text-xs text-red-700">
              {error}
            </div>
          )}

          <button
            type="submit"
            data-testid="login-submit"
            disabled={submitting || !password}
            className="mt-5 flex w-full items-center justify-center gap-2 rounded-lg bg-indigo-600 px-4 py-2.5 text-sm font-semibold text-white shadow-sm hover:bg-indigo-700 disabled:cursor-not-allowed disabled:opacity-60"
          >
            {submitting && <Loader2 className="h-4 w-4 animate-spin" />}
            {submitting ? '正在验证…' : '登录'}
          </button>

          <div className="mt-5 flex items-center justify-center gap-1.5 text-[11px] text-slate-400">
            <ShieldCheck className="h-3.5 w-3.5" />
            会话通过安全 Cookie 维持，连续输错会触发限速保护
          </div>
        </form>
      </div>
    </div>
  );
}
