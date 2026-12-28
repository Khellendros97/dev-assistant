import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { copyText } from '../clipboard';

describe('copyText（http 非安全上下文剪贴板降级）', () => {
  const originalClipboardDescriptor = Object.getOwnPropertyDescriptor(navigator, 'clipboard');

  function setClipboard(value: unknown) {
    Object.defineProperty(navigator, 'clipboard', {
      value,
      configurable: true,
      writable: true,
    });
  }

  beforeEach(() => {
    vi.restoreAllMocks();
  });

  afterEach(() => {
    if (originalClipboardDescriptor) {
      Object.defineProperty(navigator, 'clipboard', originalClipboardDescriptor);
    } else {
      // @ts-expect-error 测试清理
      delete navigator.clipboard;
    }
    vi.restoreAllMocks();
    document.body.innerHTML = '';
  });

  it('navigator.clipboard.writeText 可用且成功时不使用降级方案', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    setClipboard({ writeText });
    const execMock = vi.fn().mockReturnValue(true);
    (document as unknown as { execCommand: unknown }).execCommand = execMock;

    const ok = await copyText('你好，剪贴板');
    expect(ok).toBe(true);
    expect(writeText).toHaveBeenCalledWith('你好，剪贴板');
    expect(execMock).not.toHaveBeenCalled();
  });

  it('navigator.clipboard 不存在（http 环境）时使用隐藏 textarea + execCommand("copy") 并在结束后清理 DOM', async () => {
    setClipboard(undefined);
    let capturedValue = '';
    let textareaInDomDuringCopy = false;
    let inlineStyleDuringCopy = '';
    const execMock = vi.fn((cmd: string) => {
      const ta = document.querySelector('textarea');
      if (ta) {
        textareaInDomDuringCopy = true;
        capturedValue = (ta as HTMLTextAreaElement).value;
        inlineStyleDuringCopy = ta.getAttribute('style') || '';
      }
      return cmd === 'copy';
    });
    (document as unknown as { execCommand: unknown }).execCommand = execMock;

    const ok = await copyText('http 下复制成功');
    expect(ok).toBe(true);
    expect(execMock).toHaveBeenCalledWith('copy');
    expect(textareaInDomDuringCopy).toBe(true);
    expect(capturedValue).toBe('http 下复制成功');
    expect(inlineStyleDuringCopy).toContain('fixed');
    // 复制完成后临时 textarea 已被移除
    expect(document.querySelector('textarea')).toBeNull();
  });

  it('navigator.clipboard.writeText 拒绝（权限不足）时自动降级到 execCommand', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('NotAllowedError'));
    setClipboard({ writeText });
    const execMock = vi.fn().mockReturnValue(true);
    (document as unknown as { execCommand: unknown }).execCommand = execMock;

    const ok = await copyText('降级成功');
    expect(ok).toBe(true);
    expect(writeText).toHaveBeenCalled();
    expect(execMock).toHaveBeenCalledWith('copy');
    expect(document.querySelector('textarea')).toBeNull();
  });

  it('execCommand 返回 false 或抛错时返回 false 且仍清理临时节点', async () => {
    setClipboard(undefined);
    (document as unknown as { execCommand: unknown }).execCommand = vi.fn().mockReturnValue(false);
    expect(await copyText('x')).toBe(false);
    expect(document.querySelector('textarea')).toBeNull();

    (document as unknown as { execCommand: unknown }).execCommand = vi.fn(() => {
      throw new Error('blocked');
    });
    expect(await copyText('y')).toBe(false);
    expect(document.querySelector('textarea')).toBeNull();
  });

  it('execCommand 不存在时返回 false 不抛异常', async () => {
    setClipboard(undefined);
    const docAny = document as unknown as { execCommand?: unknown };
    delete docAny.execCommand;
    expect(await copyText('z')).toBe(false);
  });
});
