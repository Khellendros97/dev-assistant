/**
 * 复制文本到剪贴板，兼容 http（非安全上下文）环境：
 * 1. 优先尝试 navigator.clipboard.writeText（若存在）
 * 2. 失败或不可用时降级为隐藏 textarea + document.execCommand('copy')
 * 返回是否复制成功，不抛出异常。
 */
export async function copyText(text: string): Promise<boolean> {
  const value = String(text ?? '');

  // 优先使用现代 Clipboard API（仅在安全上下文可用）
  if (typeof navigator !== 'undefined' && navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
    try {
      await navigator.clipboard.writeText(value);
      return true;
    } catch {
      // 落入 execCommand 降级方案
    }
  }

  if (typeof document === 'undefined' || !document.body) {
    return false;
  }

  const doc = document;
  const activeElement = doc.activeElement as HTMLElement | null;
  let textarea: HTMLTextAreaElement | null = null;

  try {
    textarea = doc.createElement('textarea');
    textarea.value = value;
    textarea.setAttribute('readonly', '');
    textarea.setAttribute('aria-hidden', 'true');
    textarea.style.position = 'fixed';
    textarea.style.top = '0';
    textarea.style.left = '-9999px';
    textarea.style.width = '1px';
    textarea.style.height = '1px';
    textarea.style.opacity = '0';
    textarea.style.pointerEvents = 'none';
    textarea.style.zIndex = '-1';
    doc.body.appendChild(textarea);

    textarea.focus({ preventScroll: true });
    textarea.select();
    textarea.setSelectionRange(0, textarea.value.length);

    const execCommand = (doc as Document & { execCommand?: (cmd: string) => boolean }).execCommand;
    if (typeof execCommand !== 'function') {
      return false;
    }
    const ok = execCommand.call(doc, 'copy');
    return Boolean(ok);
  } catch {
    return false;
  } finally {
    if (textarea && textarea.parentNode) {
      textarea.parentNode.removeChild(textarea);
    }
    if (activeElement && typeof activeElement.focus === 'function') {
      try {
        activeElement.focus({ preventScroll: true });
      } catch {
        // ignore focus restore errors
      }
    }
  }
}
