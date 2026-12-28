import { useEffect, useRef, useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { copyText } from '../../lib/clipboard';
import { toast } from '../../store/toastStore';

interface CopyButtonProps {
  text: string;
  label?: string;
  testId?: string;
  small?: boolean;
  className?: string;
}

export function CopyButton({ text, label = '复制', testId, small = false, className = '' }: CopyButtonProps) {
  const [copied, setCopied] = useState(false);
  const [pending, setPending] = useState(false);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, []);

  async function handleCopy() {
    if (pending) return;
    setPending(true);
    try {
      const ok = await copyText(text);
      if (ok) {
        setCopied(true);
        toast.success('已复制到剪贴板');
        if (timerRef.current) clearTimeout(timerRef.current);
        timerRef.current = setTimeout(() => setCopied(false), 1800);
      } else {
        toast.error('复制失败，请手动选中内容复制');
      }
    } finally {
      setPending(false);
    }
  }

  return (
    <button
      type="button"
      data-testid={testId}
      onClick={handleCopy}
      disabled={pending}
      className={`inline-flex shrink-0 items-center gap-1.5 rounded-lg border font-medium transition-colors disabled:opacity-60 ${
        small ? 'px-2.5 py-1 text-xs' : 'px-3 py-1.5 text-xs'
      } ${
        copied
          ? 'border-emerald-200 bg-emerald-50 text-emerald-700'
          : 'border-slate-200 bg-white text-slate-700 hover:bg-slate-50'
      } ${className}`}
    >
      {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
      {copied ? '已复制' : label}
    </button>
  );
}
