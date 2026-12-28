import { describe, expect, it } from 'vitest';
import { resolveMcpInfoForBrowser } from '../mcpUrl';
import type { McpInfo } from '../../types';

function makeInfo(endpoint: string): McpInfo {
  return {
    endpoint,
    server_name: 'dev-assistant',
    version: '0.1.0',
    tools: [],
    snippets: {
      generic: JSON.stringify({ url: endpoint }),
      dsh: `url: ${endpoint}`,
      curl: `curl -X POST ${endpoint} \\\n  -H 'Content-Type: application/json'`,
    },
  } as unknown as McpInfo;
}

describe('resolveMcpInfoForBrowser', () => {
  it('本机回环访问且端点为回环时保持原样', () => {
    const res = resolveMcpInfoForBrowser(makeInfo('http://127.0.0.1:3100/mcp'), 'http://127.0.0.1:3100');
    expect(res.rewritten).toBe(false);
    expect(res.endpoint).toBe('http://127.0.0.1:3100/mcp');
    expect(res.snippets.curl).toContain('http://127.0.0.1:3100/mcp');
  });

  it('公网 IP 访问但后端返回 127.0.0.1 时替换端点与三个示例', () => {
    const res = resolveMcpInfoForBrowser(makeInfo('http://127.0.0.1:3100/mcp'), 'http://121.196.155.101');
    expect(res.rewritten).toBe(true);
    expect(res.endpoint).toBe('http://121.196.155.101/mcp');
    for (const s of [res.snippets.generic, res.snippets.dsh, res.snippets.curl]) {
      expect(s).toContain('http://121.196.155.101/mcp');
      expect(s).not.toContain('127.0.0.1');
    }
  });

  it('公网域名带端口 + localhost 端点时保留浏览器端口替换', () => {
    const res = resolveMcpInfoForBrowser(makeInfo('http://localhost:3100/mcp'), 'http://da.example.com:8080');
    expect(res.rewritten).toBe(true);
    expect(res.endpoint).toBe('http://da.example.com:8080/mcp');
    expect(res.snippets.generic).toBe('{"url":"http://da.example.com:8080/mcp"}');
  });

  it('后端已返回非回环地址时不做覆盖', () => {
    const res = resolveMcpInfoForBrowser(makeInfo('http://121.196.155.101:3100/mcp'), 'http://121.196.155.101');
    expect(res.rewritten).toBe(false);
    expect(res.endpoint).toBe('http://121.196.155.101:3100/mcp');
  });
});
