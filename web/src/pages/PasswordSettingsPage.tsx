import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router';
import { KeyRound, Loader2, ShieldCheck } from 'lucide-react';
import { apiFetch, getErrorMessage } from '../lib/api';
import { toast } from '../store/toastStore';
import { useAuthStore } from '../store/authStore';

export function PasswordSettingsPage() {
  const navigate = useNavigate();
  const logout = useAuthStore((s) => s.logout);

  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (submitting) return;
    if (!currentPassword) {
      setError('请输入当前口令');
      return;
    }
    if (newPassword.length < 8) {
      setError('新口令长度至少为 8 位');
      return;
    }
    if (newPassword !== confirmPassword) {
      setError('两次输入的新口令不一致');
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      await apiFetch('/api/auth/password', {
        method: 'POST',
        body: { current: currentPassword, new: newPassword },
      });
      toast.success('口令修改成功，请使用新口令重新登录');
      await logout();
      navigate('/login', { replace: true });
    } catch (err) {
      setError(getErrorMessage(err, '修改口令失败'));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="mx-auto w-full max-w-xl px-4 py-10 sm:px-6">
      <form onSubmit={handleSubmit} className="rounded-2xl border border-slate-200 bg-white p-7 shadow-xs" noValidate>
        <div className="flex items-center gap-3">
          <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-indigo-50 text-indigo-600">
            <KeyRound className="h-5 w-5" />
          </span>
          <div>
            <h1 className="text-lg font-bold text-slate-900">修改访问口令</h1>
            <p className="text-xs text-slate-500">修改成功后需使用新口令重新登录</p>
          </div>
        </div>

        <div className="mt-6 space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-700">当前口令</label>
            <input
              type="password"
              data-testid="password-current"
              data-autofocus
              autoComplete="current-password"
              value={currentPassword}
              onChange={(e) => {
                setCurrentPassword(e.target.value);
                if (error) setError(null);
              }}
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-700">新口令（至少 8 位）</label>
            <input
              type="password"
              data-testid="password-new"
              autoComplete="new-password"
              value={newPassword}
              onChange={(e) => {
                setNewPassword(e.target.value);
                if (error) setError(null);
              }}
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-700">确认新口令</label>
            <input
              type="password"
              data-testid="password-confirm"
              autoComplete="new-password"
              value={confirmPassword}
              onChange={(e) => {
                setConfirmPassword(e.target.value);
                if (error) setError(null);
              }}
              className="mt-1.5 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-500 focus:outline-none focus:ring-2 focus:ring-indigo-100"
            />
          </div>

          {error && (
            <div role="alert" className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
              {error}
            </div>
          )}
        </div>

        <div className="mt-6 flex items-center justify-between">
          <span className="inline-flex items-center gap-1 text-[11px] text-slate-400">
            <ShieldCheck className="h-3.5 w-3.5" />
            请妥善保管新口令
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => navigate(-1)}
              className="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            >
              取消
            </button>
            <button
              type="submit"
              data-testid="password-submit"
              disabled={submitting}
              className="inline-flex items-center gap-1.5 rounded-lg bg-indigo-600 px-4 py-2 text-sm font-medium text-white hover:bg-indigo-700 disabled:opacity-60"
            >
              {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              确认修改
            </button>
          </div>
        </div>
      </form>
    </div>
  );
}
