import type { McpInfo } from '../types';

const LOOPBACK_HOSTS = new Set(['localhost', '0.0.0.0', '::1', '[::1]']);

export function isLoopbackHost(hostname: string): boolean {
  const h = hostname.toLowerCase();
  return h === '::1' || h === '[::1]' || LOOPBACK_HOSTS.has(h) || h.startsWith('127.');
}

export interface ResolvedMcpInfo {
  endpoint: string;
  snippets: {
    generic: string;
    dsh: string;
    curl: string;
  };
  /** 是否将后端返回的回环地址替换为了当前浏览器访问源 */
  rewritten: boolean;
}

/**
 * 后端 /api/mcp-info 在未感知公网 Host 时可能返回 http://127.0.0.1:3100/mcp。
 * 当用户通过非回环地址（如公网 IP / 域名）访问页面时，把端点与示例中的回环 origin 替换为当前浏览器 origin，
 * 避免外部 Agent 复制后尝试连接它自己机器上的 127.0.0.1。
 */
export function resolveMcpInfoForBrowser(
  info: Pick<McpInfo, 'endpoint' | 'snippets'>,
  browserOrigin: string,
): ResolvedMcpInfo {
  const rawEndpoint = info.endpoint || '';
  const rawSnippets = info.snippets || { generic: '', dsh: '', curl: '' };
  try {
    const epUrl = new URL(rawEndpoint);
    const originUrl = new URL(browserOrigin);
    if (!isLoopbackHost(epUrl.hostname) || isLoopbackHost(originUrl.hostname)) {
      return { endpoint: rawEndpoint, snippets: { ...rawSnippets }, rewritten: false };
    }
    const targetOrigin = originUrl.origin;
    const rawOrigin = epUrl.origin;
    const rewrite = (text: string) =>
      (rawOrigin ? text.split(rawOrigin).join(targetOrigin) : text)
        .split(`http://${epUrl.host}`).join(targetOrigin)
        .split(`http://127.0.0.1:${epUrl.port}`).join(targetOrigin)
        .split(`http://localhost:${epUrl.port}`).join(targetOrigin);

    return {
      endpoint: `${targetOrigin}${epUrl.pathname || '/mcp'}`,
      snippets: {
        generic: rewrite(rawSnippets.generic),
        dsh: rewrite(rawSnippets.dsh),
        curl: rewrite(rawSnippets.curl),
      },
      rewritten: true,
    };
  } catch {
    return { endpoint: rawEndpoint, snippets: { ...rawSnippets }, rewritten: false };
  }
}
