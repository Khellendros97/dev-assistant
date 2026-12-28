import { useMemo } from 'react';
import { renderMarkdown } from '../../lib/markdown';

export function MarkdownView({ markdown, className = '' }: { markdown?: string | null; className?: string }) {
  const html = useMemo(() => renderMarkdown(markdown), [markdown]);
  if (!markdown || !markdown.trim()) {
    return <p className="text-xs text-slate-400">暂无变更记录内容</p>;
  }
  return (
    <div
      className={`markdown-body ${className}`}
      // 已经过 marked 渲染与 DOMPurify 净化
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}
