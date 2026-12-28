import type { Summary } from '../../types';

export function SummaryChips({ summary, compact = false }: { summary?: Summary; compact?: boolean }) {
  if (!summary) return null;
  const items: Array<{ label: string; cls: string }> = [];

  if (summary.added) items.push({ label: `新增 ${summary.added}`, cls: 'bg-emerald-50 text-emerald-700' });
  if (summary.removed) items.push({ label: `删除 ${summary.removed}`, cls: 'bg-red-50 text-red-700' });
  if (summary.moved) items.push({ label: `移动 ${summary.moved}`, cls: 'bg-slate-100 text-slate-600' });
  if (summary.text_changed) items.push({ label: `文本 ${summary.text_changed}`, cls: 'bg-amber-50 text-amber-700' });
  if (summary.other_changed) items.push({ label: `属性 ${summary.other_changed}`, cls: 'bg-slate-100 text-slate-600' });
  if (summary.answered) items.push({ label: `已答 ${summary.answered}`, cls: 'bg-emerald-50 text-emerald-700' });
  if (summary.new_questions) items.push({ label: `新问题 ${summary.new_questions}`, cls: 'bg-amber-50 text-amber-700' });

  if (!items.length) {
    return <span className="text-xs text-slate-400">{compact ? '无节点变更' : '本次发布没有节点级变更'}</span>;
  }

  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {items.map((it) => (
        <span key={it.label} className={`rounded px-1.5 py-0.5 text-xs font-medium ${it.cls}`}>
          {it.label}
        </span>
      ))}
      {summary.open_questions > 0 && (
        <span className="rounded bg-amber-100/80 px-1.5 py-0.5 text-xs font-medium text-amber-800">
          剩余待澄清 {summary.open_questions}
        </span>
      )}
    </div>
  );
}
