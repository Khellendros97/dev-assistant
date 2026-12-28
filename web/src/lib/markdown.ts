import { marked } from 'marked';
import DOMPurify from 'dompurify';

marked.setOptions({
  gfm: true,
  breaks: true,
});

export function renderMarkdown(markdown: string | undefined | null): string {
  const raw = typeof markdown === 'string' ? markdown : '';
  if (!raw.trim()) return '';
  const html = marked.parse(raw, { async: false }) as string;
  return DOMPurify.sanitize(html, {
    FORBID_TAGS: ['style', 'form', 'input', 'button', 'textarea', 'select'],
    FORBID_ATTR: ['style', 'onerror', 'onclick', 'onload'],
  });
}
