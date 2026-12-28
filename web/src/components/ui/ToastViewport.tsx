import { useState } from 'react';
import { AlertTriangle, CheckCircle2, Info, Loader2, X, XCircle } from 'lucide-react';
import { useToastStore, type ToastItem, type ToastType } from '../../store/toastStore';

const TOAST_STYLES: Record<ToastType, { bar: string; icon: string }> = {
  success: { bar: 'border-l-emerald-500', icon: 'text-emerald-500' },
  error: { bar: 'border-l-red-500', icon: 'text-red-500' },
  warning: { bar: 'border-l-amber-500', icon: 'text-amber-500' },
  info: { bar: 'border-l-indigo-500', icon: 'text-indigo-500' },
};

function ToastIcon({ type }: { type: ToastType }) {
  const cls = `h-4.5 w-4.5 shrink-0 ${TOAST_STYLES[type].icon}`;
  switch (type) {
    case 'success':
      return <CheckCircle2 className={cls} />;
    case 'error':
      return <XCircle className={cls} />;
    case 'warning':
      return <AlertTriangle className={cls} />;
    default:
      return <Info className={cls} />;
  }
}

function ToastCard({ item }: { item: ToastItem }) {
  const dismiss = useToastStore((s) => s.dismiss);
  const [busyIdx, setBusyIdx] = useState<number | null>(null);

  return (
    <div
      role="status"
      className={`da-toast pointer-events-auto flex w-full max-w-md items-start gap-3 rounded-xl border border-slate-200 border-l-4 ${TOAST_STYLES[item.type].bar} bg-white px-4 py-3 shadow-lg`}
    >
      <div className="mt-0.5">
        <ToastIcon type={item.type} />
      </div>
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium leading-snug text-slate-800">{item.message}</p>
        {item.actions && item.actions.length > 0 && (
          <div className="mt-2.5 flex flex-wrap items-center gap-2">
            {item.actions.map((action, idx) => (
              <button
                key={`${action.label}-${idx}`}
                type="button"
                data-testid={action.testId}
                disabled={busyIdx !== null}
                onClick={async () => {
                  if (busyIdx !== null) return;
                  setBusyIdx(idx);
                  try {
                    await action.onClick();
                  } finally {
                    setBusyIdx(null);
                  }
                }}
                className={
                  action.primary
                    ? 'inline-flex items-center gap-1 rounded-md bg-indigo-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-indigo-700 disabled:opacity-60'
                    : 'inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60'
                }
              >
                {busyIdx === idx && <Loader2 className="h-3 w-3 animate-spin" />}
                {action.label}
              </button>
            ))}
          </div>
        )}
      </div>
      <button
        type="button"
        aria-label="关闭提示"
        onClick={() => dismiss(item.id)}
        className="rounded p-0.5 text-slate-400 hover:bg-slate-100 hover:text-slate-600"
      >
        <X className="h-3.5 w-3.5" />
      </button>
    </div>
  );
}

export function ToastViewport() {
  const toasts = useToastStore((s) => s.toasts);
  return (
    <div className="pointer-events-none fixed bottom-5 right-5 z-[200] flex w-full max-w-md flex-col items-end gap-2.5">
      {toasts.map((item) => (
        <ToastCard key={item.id} item={item} />
      ))}
    </div>
  );
}
