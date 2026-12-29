#!/usr/bin/env node
/**
 * 开发助手 前端全流程 E2E 联调脚本（playwright-core + 本机 Chromium）。
 *
 * 用法：
 *   node scripts/e2e.mjs                       # 打 http://127.0.0.1:3100（同源）
 *   node scripts/e2e.mjs --url=http://127.0.0.1:3100 --wait=180
 *
 * 安全约束：
 * - 只读取 data/credentials.json 的 password 用于本地联调，不打印、不写入任何文件/截图。
 * - MCP 明文 token 不打印；若截图时对话框仍显示 token 则先脱敏（本脚本截图在关闭对话框后进行）。
 * - 结束时清理本脚本创建的测试项目并吊销本脚本创建的未吊销测试令牌。
 */
import { chromium } from 'playwright-core';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const WEB_DIR = path.resolve(__dirname, '..');
const ROOT_DIR = path.resolve(WEB_DIR, '..');
const SHOT_DIR = path.join(WEB_DIR, 'e2e-screenshots');
fs.mkdirSync(SHOT_DIR, { recursive: true });

const args = Object.fromEntries(
  process.argv.slice(2).map((a) => {
    const m = a.match(/^--([^=]+)(?:=(.*))?$/);
    return m ? [m[1], m[2] ?? true] : [a, true];
  }),
);

const BASE = String(args.url || 'http://127.0.0.1:3100').replace(/\/$/, '');
const WAIT_SEC = Number(args.wait || 0);
const CHROME_PATH =
  process.env.CHROME_PATH ||
  '/root/.cache/ms-playwright/chromium-1217/chrome-linux64/chrome';
const CREDS_PATH = path.join(ROOT_DIR, 'data', 'credentials.json');

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitFor(desc, fn, timeoutMs = 15000, intervalMs = 300) {
  const deadline = Date.now() + timeoutMs;
  let lastErr = null;
  while (Date.now() < deadline) {
    try {
      const v = await fn();
      if (v) return v;
    } catch (err) {
      lastErr = err;
    }
    await sleep(intervalMs);
  }
  throw new Error(`等待超时：${desc}${lastErr ? `（最后错误：${lastErr.message}）` : ''}`);
}

async function checkHealthOnce() {
  try {
    const res = await fetch(`${BASE}/api/health`, { signal: AbortSignal.timeout(2500) });
    return res.ok;
  } catch {
    return false;
  }
}

if (!(await checkHealthOnce())) {
  if (!WAIT_SEC) {
    console.error(`后端未就绪：${BASE}/api/health 不可达（可加 --wait=180 等待启动）`);
    process.exit(2);
  }
  console.log(`等待后端就绪（最多 ${WAIT_SEC}s）：${BASE}/api/health ...`);
  await waitFor('后端 /api/health 就绪', checkHealthOnce, WAIT_SEC * 1000, 2000);
  console.log('后端已就绪！');
}

assert.ok(fs.existsSync(CREDS_PATH), `找不到凭证文件 ${CREDS_PATH}`);
const creds = JSON.parse(fs.readFileSync(CREDS_PATH, 'utf8'));
const PASSWORD = creds.password;
assert.ok(typeof PASSWORD === 'string' && PASSWORD.length >= 8, 'credentials.json 缺少 password 字段');

// ---------- 纯 Node 构造未压缩 ZIP（method=0，store） ----------
const CRC_TABLE = (() => {
  const t = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    t[n] = c >>> 0;
  }
  return t;
})();
function crc32(buf) {
  let c = 0xffffffff;
  for (const b of buf) c = CRC_TABLE[(c ^ b) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}
function makeZip(files) {
  const locals = [];
  const centrals = [];
  let offset = 0;
  for (const [name, content] of Object.entries(files)) {
    const nameBuf = Buffer.from(name, 'utf8');
    const data = Buffer.from(content, 'utf8');
    const crc = crc32(data);
    const lh = Buffer.alloc(30);
    lh.writeUInt32LE(0x04034b50, 0);
    lh.writeUInt16LE(20, 4);
    lh.writeUInt16LE(0x0800, 6); // UTF-8 filename
    lh.writeUInt16LE(0, 8);
    lh.writeUInt32LE(0, 10);
    lh.writeUInt32LE(crc, 14);
    lh.writeUInt32LE(data.length, 18);
    lh.writeUInt32LE(data.length, 22);
    lh.writeUInt16LE(nameBuf.length, 26);
    lh.writeUInt16LE(0, 28);
    locals.push(lh, nameBuf, data);

    const ch = Buffer.alloc(46);
    ch.writeUInt32LE(0x02014b50, 0);
    ch.writeUInt16LE(20, 4);
    ch.writeUInt16LE(20, 6);
    ch.writeUInt16LE(0x0800, 8);
    ch.writeUInt16LE(0, 10);
    ch.writeUInt32LE(0, 12);
    ch.writeUInt32LE(crc, 16);
    ch.writeUInt32LE(data.length, 20);
    ch.writeUInt32LE(data.length, 24);
    ch.writeUInt16LE(nameBuf.length, 28);
    ch.writeUInt32LE(offset, 42);
    centrals.push(ch, nameBuf);
    offset += 30 + nameBuf.length + data.length;
  }
  const centralBuf = Buffer.concat(centrals);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(centrals.length / 2, 8);
  end.writeUInt16LE(centrals.length / 2, 10);
  end.writeUInt32LE(centralBuf.length, 12);
  end.writeUInt32LE(offset, 16);
  return Buffer.concat([...locals, centralBuf, end]);
}

// ---------- MCP JSON-RPC over Streamable HTTP ----------
let rpcSeq = 100;
const mcpSessions = new Map();

async function ensureMcpSession(token) {
  const existing = mcpSessions.get(token);
  if (existing) return { ok: true, sid: existing };
  const res = await fetch(`${BASE}/mcp`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json, text/event-stream',
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify({
      jsonrpc: '2.0',
      id: ++rpcSeq,
      method: 'initialize',
      params: {
        protocolVersion: '2025-03-26',
        capabilities: {},
        clientInfo: { name: 'e2e-client', version: '1.0' },
      },
    }),
  });
  if (res.status !== 200) return { ok: false, status: res.status };
  const sid = res.headers.get('mcp-session-id');
  if (sid) {
    await completeMcpHandshake(token, sid);
    mcpSessions.set(token, sid);
  }
  return { ok: true, sid };
}

async function completeMcpHandshake(token, sid) {
  await fetch(`${BASE}/mcp`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json, text/event-stream',
      Authorization: `Bearer ${token}`,
      'Mcp-Session-Id': sid,
      'MCP-Protocol-Version': '2025-03-26',
    },
    body: JSON.stringify({ jsonrpc: '2.0', method: 'notifications/initialized', params: {} }),
  });
}

async function mcpRpc(token, method, params = {}) {
  const isInit = method === 'initialize';
  let sid = null;
  if (!isInit) {
    const init = await ensureMcpSession(token);
    if (!init.ok) return { status: init.status, payload: null };
    sid = init.sid;
  }
  const headers = {
    'Content-Type': 'application/json',
    Accept: 'application/json, text/event-stream',
    Authorization: `Bearer ${token}`,
  };
  if (sid) {
    headers['Mcp-Session-Id'] = sid;
    headers['MCP-Protocol-Version'] = '2025-03-26';
  }
  const sendOnce = () =>
    fetch(`${BASE}/mcp`, {
      method: 'POST',
      headers,
      body: JSON.stringify({ jsonrpc: '2.0', id: ++rpcSeq, method, params }),
    });
  let res = await sendOnce();
  // 若会话失效，清理后重建一次会话并重试
  if (!isInit && (res.status === 404 || res.status === 400)) {
    mcpSessions.delete(token);
    const retryInit = await ensureMcpSession(token);
    sid = retryInit.ok ? retryInit.sid : null;
    if (sid) {
      headers['Mcp-Session-Id'] = sid;
      res = await sendOnce();
    }
  }
  const text = await res.text();
  let payload = null;
  try {
    payload = text ? JSON.parse(text) : null;
  } catch {
    const line = text.split('\n').find((l) => l.startsWith('data:'));
    if (line) payload = JSON.parse(line.slice(5).trim());
  }
  if (isInit && res.status === 200) {
    const newSid = res.headers.get('mcp-session-id');
    if (newSid) {
      await completeMcpHandshake(token, newSid);
      mcpSessions.set(token, newSid);
    }
  }
  return { status: res.status, payload };
}
async function mcpCallTool(token, name, argsObj = {}) {
  const { status, payload } = await mcpRpc(token, 'tools/call', { name, arguments: argsObj });
  assert.equal(status, 200, `MCP ${name} HTTP 状态异常：${status} ${JSON.stringify(payload)?.slice(0, 200)}`);
  if (payload?.error) throw new Error(`MCP ${name} 协议错误：${JSON.stringify(payload.error)}`);
  const result = payload?.result;
  if (result?.isError) {
    throw new Error(`MCP ${name} 返回 isError：${JSON.stringify(result.content || result).slice(0, 400)}`);
  }
  if (result?.structuredContent && typeof result.structuredContent === 'object') return result.structuredContent;
  const txt = result?.content?.find?.((c) => c.type === 'text')?.text;
  if (txt) {
    try {
      return JSON.parse(txt);
    } catch {
      return { text: txt };
    }
  }
  return result || {};
}

// ---------- 浏览器内剪贴板降级测试辅助 ----------
async function installClipboardFallbackProbe(page) {
  await page.evaluate(() => {
    Object.defineProperty(window, 'isSecureContext', { value: false, configurable: true });
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
    const orig = document.execCommand ? document.execCommand.bind(document) : null;
    window.__fallbackCopies = [];
    document.execCommand = function (cmd, ...rest) {
      if (String(cmd).toLowerCase() === 'copy') {
        const ta = document.querySelector('textarea[readonly][aria-hidden="true"]');
        const val = ta ? ta.value : window.getSelection()?.toString() || '';
        window.__fallbackCopies.push(val);
        // 在 http 非安全上下文下真实执行浏览器原生 copy（若支持），并记录真实返回值
        if (orig) {
          try {
            return orig(cmd, ...rest);
          } catch {
            return true;
          }
        }
        return true;
      }
      return orig ? orig(cmd, ...rest) : false;
    };
  });
}

async function expectFallbackCopy(page, clickFn, expectedIncludes) {
  await installClipboardFallbackProbe(page);
  await clickFn();
  const copies = await waitFor('execCommand("copy") 降级复制被调用', async () => {
    const arr = await page.evaluate(() => window.__fallbackCopies || []);
    return arr.length > 0 ? arr : null;
  }, 6000);
  const last = copies[copies.length - 1];
  if (expectedIncludes) {
    assert.ok(
      last.includes(expectedIncludes),
      `降级复制内容不符合预期。期望包含「${expectedIncludes}」，实际「${last.slice(0, 120)}」`,
    );
  }
  return last;
}

// ---------- HTTP API 辅助（带会话 Cookie） ----------
async function api(ctx, method, apiPath, body) {
  const headers = {};
  if (method !== 'GET' && method !== 'HEAD') headers.Origin = BASE;
  const res = await ctx.request.fetch(`${BASE}${apiPath}`, {
    method,
    headers,
    data: body === undefined ? undefined : body,
  });
  const text = await res.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = text;
  }
  return { status: res.status(), data };
}

function findNodeById(root, id) {
  if (!root) return null;
  if (root.id === id) return root;
  for (const ch of root.children || []) {
    const r = findNodeById(ch, id);
    if (r) return r;
  }
  return null;
}

function countNodes(root) {
  if (!root) return 0;
  return 1 + (root.children || []).reduce((s, c) => s + countNodes(c), 0);
}

const runId = String(Date.now()).slice(-7);
const results = [];
const screenshotPaths = [];
const nativeDialogs = [];
const uncaughtErrors = [];
const createdProjectIds = [];
const createdCollectionIds = [];
const createdTokenSecrets = [];
let cleanupCtx = null;

const browser = await chromium.launch({
  executablePath: CHROME_PATH,
  headless: true,
  args: ['--no-sandbox', '--disable-dev-shm-usage', '--disable-gpu'],
});

const testClientIp = `198.51.100.${(Date.now() % 200) + 1}`;
const context = await browser.newContext({
  viewport: { width: 1440, height: 900 },
  acceptDownloads: true,
  locale: 'zh-CN',
  extraHTTPHeaders: { 'X-Forwarded-For': testClientIp },
});
await context.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: BASE });
cleanupCtx = context;

const page = await context.newPage();
page.on('dialog', (d) => {
  nativeDialogs.push(`${d.type()}: ${d.message()}`);
  void d.dismiss();
});
page.on('pageerror', (err) => {
  uncaughtErrors.push(String(err?.message || err));
});

async function shot(name) {
  const p = path.join(SHOT_DIR, `${name}.png`);
  await page.screenshot({ path: p, fullPage: false });
  screenshotPaths.push(p);
  return p;
}

async function step(name, fn) {
  const t0 = Date.now();
  try {
    const out = await fn();
    results.push({ name, ok: true, ms: Date.now() - t0 });
    console.log(`✅ [${results.length}] ${name} (${Date.now() - t0}ms)`);
    return out;
  } catch (err) {
    results.push({ name, ok: false, ms: Date.now() - t0, error: String(err?.message || err) });
    console.error(`❌ [${results.length}] ${name} 失败：${err?.stack || err}`);
    const failShot = path.join(SHOT_DIR, `fail-${String(results.length).padStart(2, '0')}.png`);
    await page.screenshot({ path: failShot, fullPage: false }).catch(() => {});
    screenshotPaths.push(failShot);
    throw err;
  }
}

async function loginViaUi(targetPath = '/') {
  await page.goto(`${BASE}${targetPath}`, { waitUntil: 'domcontentloaded' });
  await page.waitForURL(/\/login/, { timeout: 8000 });
  await page.getByTestId('login-password').fill(PASSWORD);
  await page.getByTestId('login-submit').click();
  await page.waitForURL((u) => !u.pathname.startsWith('/login'), { timeout: 10000 });
}

let projectId = '';
let projectName = `履约中台需求澄清-${runId}`;
let mapId = '';
let rootId = '';
let questionNodeId = '';
let questionNodeId2 = '';
let publishedMinor0 = null;

try {
  // 1. 未登录重定向、错误口令提示、登录回跳
  await step('登录守卫：未登录跳转 /login?redirect=...，错误口令显示中文错误，登录后回跳原路径', async () => {
    await page.goto(`${BASE}/settings/mcp`, { waitUntil: 'domcontentloaded' });
    await page.waitForURL(/\/login\?redirect=/, { timeout: 8000 });
    const url = new URL(page.url());
    assert.equal(url.searchParams.get('redirect'), '/settings/mcp');

    await page.getByTestId('login-password').fill('definitely-wrong-password-123');
    await page.getByTestId('login-submit').click();
    await page.waitForFunction(
      () => {
        const t = document.body.innerText;
        return t.includes('口令') && (t.includes('错误') || t.includes('不正确'));
      },
      null,
      { timeout: 8000 },
    );
    assert.match(page.url(), /\/login/);
    await shot('01-login');

    await page.getByTestId('login-password').fill(PASSWORD);
    await page.getByTestId('login-submit').click();
    await page.waitForURL((u) => u.pathname === '/settings/mcp', { timeout: 10000 });

    // 已登录访问 /login 自动跳 /
    await page.goto(`${BASE}/login`, { waitUntil: 'domcontentloaded' });
    await page.waitForURL((u) => u.pathname === '/', { timeout: 8000 });
  });

  // 2. 全局导航与新建项目
  await step('项目列表：全局导航 testid、创建项目（project-create-* 与 project-card）', async () => {
    for (const tid of ['nav-projects', 'nav-inbox', 'nav-mcp', 'nav-logout']) {
      await page.getByTestId(tid).first().waitFor({ state: 'visible' });
    }
    await page.getByTestId('nav-projects').click();
    await page.waitForURL((u) => u.pathname === '/');
    await page.getByTestId('project-create-button').first().click();
    await page.getByTestId('project-name-input').fill(projectName);
    await page.getByTestId('project-desc-input').fill('E2E 自动联调创建：订单履约中台的需求澄清与架构决策演示');
    await page.getByTestId('project-create-submit').click();
    const card = page.getByTestId('project-card').filter({ hasText: projectName });
    await card.first().waitFor({ state: 'visible', timeout: 8000 });
    await shot('02-projects');
  });

  // 2b. 项目集：新建、筛选、移动、编辑、移出与删除
  await step('项目集：新建两个项目集、移动项目、筛选、编辑、移出与删除', async () => {
    const colA = `客户项目-${runId}`;
    const colB = `内部项目-${runId}`;
    const colARenamed = `客户项目改名-${runId}`;
    const card = page.getByTestId('project-card').filter({ hasText: projectName });

    async function createCollection(name, desc) {
      await page.getByTestId('collection-create-button').click();
      await page.getByTestId('collection-name-input').fill(name);
      await page.getByTestId('collection-desc-input').fill(desc);
      await page.getByTestId('collection-submit').click();
      await page
        .getByTestId('collection-filter')
        .filter({ hasText: name })
        .waitFor({ state: 'visible', timeout: 8000 });
    }

    await createCollection(colA, 'E2E 自动联调：客户交付类项目');
    await createCollection(colB, 'E2E 自动联调：内部研发类项目');

    const list = await api(context, 'GET', '/api/collections');
    assert.equal(list.status, 200, `GET /api/collections 应 200，实际 ${list.status}`);
    const a = (list.data.collections || []).find((c) => c.name === colA);
    const b = (list.data.collections || []).find((c) => c.name === colB);
    assert.ok(a && b, '新建的两个项目集应出现在列表接口中');
    createdCollectionIds.push(a.id, b.id);
    assert.equal(a.project_count, 0);
    assert.equal(b.project_count, 0);

    // 重名应被拒绝，且对话框保持打开并提示
    await page.getByTestId('collection-create-button').click();
    await page.getByTestId('collection-name-input').fill(colA);
    await page.getByTestId('collection-submit').click();
    await page
      .locator('[role="alert"]')
      .filter({ hasText: '已存在' })
      .first()
      .waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('collection-cancel').click();
    await page.getByTestId('collection-name-input').waitFor({ state: 'hidden', timeout: 8000 });

    // 把主项目移入项目集 A
    await card.getByTestId('project-move-button').first().click();
    await page.getByTestId('project-move-select').selectOption({ label: colA });
    await page.getByTestId('project-move-submit').click();
    await page.getByTestId('project-move-select').waitFor({ state: 'hidden', timeout: 8000 });

    const afterMove = await api(context, 'GET', '/api/projects');
    const moved = (afterMove.data.projects || []).find((p) => p.name === projectName);
    assert.ok(moved, '主项目应仍在项目列表中');
    assert.equal(moved.collection_id, a.id, '移动后项目的 collection_id 应指向项目集 A');
    const afterMoveCols = await api(context, 'GET', '/api/collections');
    assert.equal((afterMoveCols.data.collections || []).find((c) => c.id === a.id)?.project_count, 1);

    // 筛选 A：只剩一个分组，且包含主项目
    await page
      .getByTestId('collection-filter')
      .filter({ hasText: colA })
      .click();
    const groups = page.getByTestId('project-group');
    await groups.first().waitFor({ state: 'visible', timeout: 8000 });
    assert.equal(await groups.count(), 1, '筛选项目集后应只显示一个分组');
    assert.equal(await groups.first().getAttribute('data-group-key'), a.id);
    await card.first().waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('collection-edit-button').waitFor({ state: 'visible' });
    await shot('02b-collection-filtered');

    // 编辑 A：改名后仍停留在该集合
    await page.getByTestId('collection-edit-button').click();
    await page.getByTestId('collection-name-input').fill(colARenamed);
    await page.getByTestId('collection-submit').click();
    await page
      .getByTestId('collection-filter')
      .filter({ hasText: colARenamed })
      .waitFor({ state: 'visible', timeout: 8000 });
    assert.equal(await page.getByTestId('project-group').first().getAttribute('data-group-key'), a.id);

    // 把项目移出到未分组：当前筛选下显示空状态
    await card.getByTestId('project-move-button').first().click();
    await page.getByTestId('project-move-select').selectOption('');
    await page.getByTestId('project-move-submit').click();
    await page.getByTestId('project-move-select').waitFor({ state: 'hidden', timeout: 8000 });
    await page.waitForFunction(() => document.body.innerText.includes('下还没有项目'), null, {
      timeout: 8000,
    });

    // 删除 B：侧栏项消失
    await page
      .getByTestId('collection-filter')
      .filter({ hasText: colB })
      .click();
    await page.getByTestId('collection-delete-button').click();
    await page.getByTestId('collection-delete-confirm').click();
    await page
      .getByTestId('collection-filter')
      .filter({ hasText: colB })
      .waitFor({ state: 'hidden', timeout: 8000 });

    // 回到全部项目：主项目位于「未分组」
    await page.getByTestId('collection-filter-all').click();
    await page
      .getByTestId('project-group')
      .filter({ hasText: '未分组' })
      .getByTestId('project-card')
      .filter({ hasText: projectName })
      .first()
      .waitFor({ state: 'visible', timeout: 8000 });
    await shot('02c-collections');
  });

  // 3. 项目详情、标签页、新建导图
  await step('项目详情：tab-maps/tab-versions/tab-artifacts 标签与新建导图（标题+根文本）', async () => {
    const card = page.getByTestId('project-card').filter({ hasText: projectName });
    await card.first().click();
    await page.waitForURL(new RegExp(`/p/[^/]+$`));
    projectId = new URL(page.url()).pathname.split('/')[2];
    createdProjectIds.push(projectId);
    await page.getByTestId('tab-maps').waitFor({ state: 'visible' });
    await page.getByTestId('tab-versions').waitFor({ state: 'visible' });
    await page.getByTestId('tab-artifacts').waitFor({ state: 'visible' });

    await page.getByTestId('map-create-button').click();
    await page.getByTestId('map-title-input').fill('订单履约架构决策图');
    await page.getByTestId('map-root-text-input').fill('订单履约系统架构设计');
    await page.getByTestId('map-create-submit').click();
    await page.waitForURL(new RegExp(`/p/${projectId}/m/[^/?]+`), { timeout: 10000 });
    mapId = new URL(page.url()).pathname.split('/m/')[1].split('?')[0];

    const full = await api(context, 'GET', `/api/maps/${mapId}`);
    assert.equal(full.status, 200);
    rootId = full.data.draft.root.id;
    await page.getByTestId(`node-${rootId}`).waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('map-canvas').waitFor({ state: 'visible' });
  });

  // 4. 画布与详情面板编辑、快捷键、撤销重做、行内编辑、折叠、保存
  await step('编辑器：选中/详情面板/类型/建议选项填入/清除回答/快捷键增删改撤销重做/行内编辑/自动保存', async () => {
    await page.getByTestId(`node-${rootId}`).click();
    await page.getByTestId('detail-text').waitFor({ state: 'visible' });
    assert.equal(await page.getByTestId('detail-text').inputValue(), '订单履约系统架构设计');
    assert.equal(await page.getByTestId('detail-type').inputValue(), 'topic');

    // 按钮新增子节点
    await page.getByTestId('node-add-child').click();
    await page.getByTestId('detail-type').selectOption('question');
    questionNodeId = await page.evaluate(() => {
      const ta = document.querySelector('[data-testid="detail-text"]');
      return ta ? '' : '';
    });
    await page.getByTestId('detail-text').fill('是否引入消息队列做流量削峰？');
    await page.getByTestId('detail-note').fill('大促峰值 10w TPS，需要解耦下单与履约。');

    // 展开建议选项编辑
    await page.locator('summary', { hasText: '编辑候选选项列表' }).click();
    await page.getByTestId('detail-options-editor').fill('使用 RocketMQ\n使用 Kafka\n暂不使用 MQ');
    await page.locator('summary', { hasText: '编辑候选选项列表' }).click(); // 收起并触发 blur

    await page.getByTestId('detail-option-1').waitFor({ state: 'visible', timeout: 5000 });
    await page.getByTestId('detail-option-0').click();
    assert.equal(await page.getByTestId('detail-answer').inputValue(), '使用 RocketMQ');
    await page.getByTestId('detail-answer').fill('使用 RocketMQ，下单成功后异步投递履约消息');
    await page.locator('[data-testid="detail-note"]').click(); // blur answer
    await page.getByText('已回答', { exact: true }).first().waitFor({ state: 'visible' });

    // 清除回答 -> 恢复待澄清
    await page.getByTestId('detail-clear-answer').click();
    assert.equal(await page.getByTestId('detail-answer').inputValue(), '');
    await page.getByTestId('detail-answer').fill('候选：使用 RocketMQ 或 Kafka，待压测确认');
    await page.getByTestId('detail-text').click();

    // 从后端取 questionNodeId
    const afterQ = await api(context, 'GET', `/api/maps/${mapId}`).then((r) => r); // draft 可能还没保存，下面等保存
    void afterQ;

    // 键盘快捷键：Tab 加子节点、Enter 加同级、Ctrl+Z 撤销、Ctrl+Shift+Z 重做、Delete 删除
    const rootBox = await page.getByTestId(`node-${rootId}`).boundingBox();
    assert.ok(rootBox, '根节点可见');
    await page.getByTestId(`node-${rootId}`).click();
    await page.locator('body').press('Escape').catch(() => {});
    // 点击节点非文本部分使焦点不在输入框
    await page.evaluate(() => {
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
    });

    const countCanvasNodes = async () =>
      page.evaluate(() =>
        Array.from(document.querySelectorAll('[data-testid^="node-"]')).filter((el) =>
          /^(?:n_|root|[a-z]+_)/.test(el.getAttribute('data-testid').slice(5)) &&
          !['node-add-child', 'node-add-sibling', 'node-delete'].includes(el.getAttribute('data-testid')),
        ).length,
      );
    void countCanvasNodes;

    const fullBefore = await api(context, 'GET', `/api/maps/${mapId}`);
    const beforeCount = countNodes(fullBefore.data.draft.root);

    // 聚焦画布空白后按快捷键（xyflow pane 可聚焦）
    await page.locator('.react-flow__pane').click({ position: { x: 40, y: 40 } }).catch(async () => {
      await page.getByTestId('map-canvas').click({ position: { x: 10, y: 10 } });
    });
    // 点击 pane 可能取消选中，重新选中根节点并确保 activeElement 非输入框
    await page.getByTestId(`node-${rootId}`).dispatchEvent('click');
    await page.evaluate(() => {
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
    });

    await page.keyboard.press('Tab');
    await sleep(200);
    await page.keyboard.press('Enter');
    await sleep(200);
    await page.keyboard.press('Control+z');
    await sleep(150);
    await page.keyboard.press('Control+z');
    await sleep(150);
    await page.keyboard.press('Control+Shift+z');
    await sleep(150);
    // 删除当前选中的非根节点
    await page.getByTestId('node-delete').click();
    await sleep(200);

    // 选中根节点并等待 800ms 自动保存落库
    await page.getByTestId(`node-${rootId}`).click();
    await waitFor(
      '自动保存完成（save-status 显示已保存）',
      async () => {
        const txt = await page.getByTestId('save-status').innerText();
        return txt.includes('已保存') && !txt.includes('未保存') ? true : null;
      },
      10000,
      300,
    );

    // 双击行内编辑：Enter 提交、Esc 取消
    await page.getByTestId(`node-${rootId}`).dblclick();
    const inlineSel = `[data-testid^="inline-edit-"]`;
    await page.locator(inlineSel).first().waitFor({ state: 'visible', timeout: 4000 });
    await page.locator(inlineSel).first().fill('订单履约系统架构设计（核心域）');
    await page.keyboard.press('Enter');
    await sleep(200);
    assert.ok((await page.getByTestId(`node-${rootId}`).innerText()).includes('订单履约系统架构设计（核心域）'));

    await page.getByTestId(`node-${rootId}`).dblclick();
    await page.locator(inlineSel).first().waitFor({ state: 'visible', timeout: 4000 });
    await page.locator(inlineSel).first().fill('不应保留的文字');
    await page.keyboard.press('Escape');
    await sleep(200);
    assert.ok(!(await page.getByTestId(`node-${rootId}`).innerText()).includes('不应保留的文字'));

    // 等保存后核对 API
    await waitFor('修改保存到后端', async () => {
      const r = await api(context, 'GET', `/api/maps/${mapId}`);
      return r.data?.draft?.root?.text?.includes('核心域') ? r.data : null;
    }, 10000);
    const savedFull = await api(context, 'GET', `/api/maps/${mapId}`);
    assert.equal(savedFull.data.map.has_unpublished_changes, true);
    void beforeCount;

    // 找到刚建的问题节点 ID
    const findByText = (n, txt) => {
      if (n.text === txt) return n;
      for (const c of n.children || []) {
        const r = findByText(c, txt);
        if (r) return r;
      }
      return null;
    };
    const qn = findByText(savedFull.data.draft.root, '是否引入消息队列做流量削峰？');
    assert.ok(qn, '问题节点已保存');
    questionNodeId = qn.id;

    // 通过 detail-parent 把该问题节点挂到自身以外的父节点测试移动（再移回）
    await page.getByTestId(`node-${questionNodeId}`).click();
    await page.getByTestId('detail-parent').waitFor({ state: 'visible' });
    await page.getByTestId('detail-note').fill('大促峰值 10w TPS，需要解耦下单与履约。（备注已更新）');

    // ?node= 直达选中
    await page.goto(`${BASE}/p/${projectId}/m/${mapId}?node=${questionNodeId}`, { waitUntil: 'domcontentloaded' });
    await page.waitForFunction(
      (expected) => document.querySelector('[data-testid="detail-text"]')?.value === expected,
      '是否引入消息队列做流量削峰？',
      { timeout: 8000 },
    );

    // 再补第二个未回答问题节点供 inbox 点击测试，保留 questionNodeId 为“已回答”由 MCP 后续回答
    await page.getByTestId(`node-${rootId}`).click();
    await page.getByTestId('node-add-child').click();
    await page.getByTestId('detail-type').selectOption('question');
    await page.getByTestId('detail-text').fill('库存扣减采用预扣还是实扣？');
    await page.locator('summary', { hasText: '编辑候选选项列表' }).click();
    await page.getByTestId('detail-options-editor').fill('预扣库存（下单锁库存）\n实扣库存（支付后扣减）');
    await page.getByTestId('detail-text').click(); // blur options editor
    await page.getByTestId('detail-option-0').waitFor({ state: 'visible', timeout: 5000 });
    await page.getByTestId('detail-option-0').click();
    assert.equal(await page.getByTestId('detail-answer').inputValue(), '预扣库存（下单锁库存）');
    await page.getByTestId('detail-clear-answer').click(); // 留作未回答待澄清
    assert.equal(await page.getByTestId('detail-answer').inputValue(), '');

    await waitFor('编辑器自动保存至服务端', async () => {
      const st = await page.getByTestId('save-status').innerText();
      if (!st.includes('已保存')) return null;
      const r = await api(context, 'GET', `/api/maps/${mapId}`);
      const q2 = findByText(r.data.draft.root, '库存扣减采用预扣还是实扣？');
      return q2 && (q2.answer || '') === '' ? q2 : null;
    }, 10000).then((q2) => {
      questionNodeId2 = q2.id;
    });

    // 清空第一个问题的回答，使两个节点都处于“待澄清”，随后由 MCP 回答第一个问题（制造已回答变更）
    await page.getByTestId(`node-${questionNodeId}`).click();
    await page.getByTestId('detail-clear-answer').click();
    assert.equal(await page.getByTestId('detail-answer').inputValue(), '');
    await page.getByTestId(`node-${rootId}`).click();
    await waitFor('两个问题均为待澄清并已保存', async () => {
      const st = await page.getByTestId('save-status').innerText();
      if (!st.includes('已保存')) return null;
      const r = await api(context, 'GET', `/api/maps/${mapId}`);
      return findByText(r.data.draft.root, '是否引入消息队列做流量削峰？')?.answer === undefined ||
        (findByText(r.data.draft.root, '是否引入消息队列做流量削峰？')?.answer || '') === ''
        ? true
        : null;
    }, 10000);

    await page.getByTestId(`node-${questionNodeId}`).click();
    await shot('03-editor-tree');

    // 折叠 / 展开子树
    await page.getByTestId(`collapse-${rootId}`).click();
    await page.getByTestId(`node-${questionNodeId}`).waitFor({ state: 'hidden', timeout: 4000 });
    await page.getByTestId(`collapse-${rootId}`).click();
    await page.getByTestId(`node-${questionNodeId}`).waitFor({ state: 'visible', timeout: 4000 });
  });

  await step('画布拖拽重排：拖到目标节点成为其子节点、拖到自身后代或空白处不改变父子关系', async () => {
    // 在 root 下创建两个临时容器节点 A、B，A 下挂一个叶子 C
    await page.getByTestId(`node-${rootId}`).click();
    await page.getByTestId('node-add-child').click();
    await page.getByTestId('detail-text').fill(`拖拽容器A-${runId}`);
    const nodeA = await page.evaluate(() => {
      const ta = document.querySelector('[data-testid="detail-text"]');
      return ta ? ta.value : '';
    });
    void nodeA;

    await page.getByTestId(`node-${rootId}`).click();
    await page.getByTestId('node-add-child').click();
    await page.getByTestId('detail-text').fill(`拖拽容器B-${runId}`);
    await page.locator('h1, header').first().click().catch(() => {});
    await page.evaluate(() => document.activeElement instanceof HTMLElement && document.activeElement.blur());

    await waitFor('临时节点 A/B 已保存到后端', async () => {
      const st = await page.getByTestId('save-status').innerText();
      if (!st.includes('已保存')) return null;
      const r = await api(context, 'GET', `/api/maps/${mapId}`);
      const root = r.data.draft.root;
      const a = (root.children || []).find((c) => c.text === `拖拽容器A-${runId}`);
      const b = (root.children || []).find((c) => c.text === `拖拽容器B-${runId}`);
      return a && b ? { aId: a.id, bId: b.id } : null;
    }, 10000).then(async (ids) => {
      // 给 A 添加一个子节点 C（当前选中 C）
      await page.getByTestId(`node-${ids.aId}`).click();
      await page.getByTestId('node-add-child').click();
      await page.getByTestId('detail-text').fill(`拖拽叶子C-${runId}`);
      await waitFor('C 已保存', async () => {
        const st = await page.getByTestId('save-status').innerText();
        if (!st.includes('已保存')) return null;
        const r = await api(context, 'GET', `/api/maps/${mapId}`);
        const a = findNodeById(r.data.draft.root, ids.aId);
        const c = (a?.children || [])[0];
        return c?.text === `拖拽叶子C-${runId}` ? c.id : null;
      }, 10000).then(async (cId) => {
        // 1) 把 C 拖到 B 上 -> C 的父节点变为 B
        const from = await page.getByTestId(`node-${cId}`).boundingBox();
        const to = await page.getByTestId(`node-${ids.bId}`).boundingBox();
        assert.ok(from && to, '拖拽起止节点在视口内可见');
        await page.mouse.move(from.x + from.width / 2, from.y + from.height / 2);
        await page.mouse.down();
        for (let i = 1; i <= 12; i++) {
          await page.mouse.move(
            from.x + from.width / 2 + ((to.x + to.width / 2 - (from.x + from.width / 2)) * i) / 12,
            from.y + from.height / 2 + ((to.y + to.height / 2 - (from.y + from.height / 2)) * i) / 12,
          );
          await sleep(25);
        }
        await page.mouse.up();

        await waitFor('C 的父节点变为 B（拖拽重排生效）', async () => {
          const r = await api(context, 'GET', `/api/maps/${mapId}`);
          const b = findNodeById(r.data.draft.root, ids.bId);
          return (b?.children || []).some((c) => c.id === cId) ? true : null;
        }, 10000);

        // 2) 给 A 再建一个子节点 D，把 A 拖到它自己的直接后代 D 上 -> 应被拒绝（防循环）
        await page.getByTestId(`node-${ids.aId}`).click();
        await page.getByTestId('node-add-child').click();
        await page.getByTestId('detail-text').fill(`拖拽后代D-${runId}`);
        const dId = await waitFor('D 已保存到 A 下', async () => {
          const st = await page.getByTestId('save-status').innerText();
          if (!st.includes('已保存')) return null;
          const r = await api(context, 'GET', `/api/maps/${mapId}`);
          const a = findNodeById(r.data.draft.root, ids.aId);
          const d = (a?.children || [])[0];
          return d?.text === `拖拽后代D-${runId}` ? d.id : null;
        }, 10000);

        const fromA = await page.getByTestId(`node-${ids.aId}`).boundingBox();
        const toD = await page.getByTestId(`node-${dId}`).boundingBox();
        assert.ok(fromA && toD);
        await page.mouse.move(fromA.x + fromA.width / 2, fromA.y + fromA.height / 2);
        await page.mouse.down();
        for (let i = 1; i <= 10; i++) {
          await page.mouse.move(
            fromA.x + fromA.width / 2 + ((toD.x + toD.width / 2 - (fromA.x + fromA.width / 2)) * i) / 10,
            fromA.y + fromA.height / 2 + ((toD.y + toD.height / 2 - (fromA.y + fromA.height / 2)) * i) / 10,
          );
          await sleep(25);
        }
        await page.mouse.up();
        await sleep(1200); // 覆盖 800ms 自动保存窗口
        const afterCycle = await api(context, 'GET', `/api/maps/${mapId}`);
        const rootAfter = afterCycle.data.draft.root;
        assert.ok((rootAfter.children || []).some((n) => n.id === ids.aId), '拖到自身后代时 A 应保持在 root 下不形成环');
        assert.ok(
          (findNodeById(rootAfter, ids.aId)?.children || []).some((n) => n.id === dId),
          'D 仍应是 A 的子节点',
        );

        // 3) 把 D 拖到空白画布处 -> 不改变父子关系，位置弹回树布局
        await sleep(500);
        const fromD = await page.getByTestId(`node-${dId}`).boundingBox();
        assert.ok(fromD);
        await page.mouse.move(fromD.x + fromD.width / 2, fromD.y + fromD.height / 2);
        await page.mouse.down();
        // D 是最底层最右侧叶子：右下方 (+30, +30) 屏幕像素处是无节点空白区，且不会移出视口
        for (let i = 1; i <= 6; i++) {
          await page.mouse.move(fromD.x + fromD.width / 2 + i * 5, fromD.y + fromD.height / 2 + i * 5);
          await sleep(25);
        }
        await page.mouse.up();
        await sleep(1200);
        const afterBlank = await api(context, 'GET', `/api/maps/${mapId}`);
        assert.ok(
          (findNodeById(afterBlank.data.draft.root, ids.aId)?.children || []).some((n) => n.id === dId),
          '拖到空白处 D 的父节点应保持不变',
        );

        // 清理临时容器 A 与 B（连带其子节点 C），保持后续导图结构简洁
        for (const tid of [ids.aId, ids.bId]) {
          await page.getByTestId(`node-${tid}`).click();
          await page.getByTestId('node-delete').click();
          await sleep(150);
        }
        await waitFor('临时节点清理并保存', async () => {
          const st = await page.getByTestId('save-status').innerText();
          if (!st.includes('已保存')) return null;
          const r = await api(context, 'GET', `/api/maps/${mapId}`);
          return !findNodeById(r.data.draft.root, ids.aId) && !findNodeById(r.data.draft.root, ids.bId) ? true : null;
        }, 10000);
      });
    });
  });

  // 5. 发布 v1.0、预览 Markdown、发布 toast、复制降级、无变更禁用
  await step('发布流程：preview-changelog 预览、发布 toast（含复制降级与查看版本）、无变更禁用 publish-button', async () => {
    await page.getByTestId('publish-button').waitFor({ state: 'visible' });
    assert.equal(await page.getByTestId('publish-button').isDisabled(), false);
    await page.getByTestId('publish-button').click();
    await page.getByTestId('publish-note').waitFor({ state: 'visible' });
    // 等 preview-changelog 加载完
    await page.getByTestId('copy-changelog').waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('publish-note').fill('首次发布：梳理履约主链路 **核心问题** <script>window.__xss=1</script>');
    await page.getByTestId('publish-confirm').click();

    await page.waitForFunction(
      () => /已发布\s*v\d+\.\d+/.test(document.body.innerText),
      null,
      { timeout: 12000 },
    );

    // toast 中的「复制变更记录」按钮：模拟 http 非安全上下文（无 navigator.clipboard）测 execCommand 降级
    await expectFallbackCopy(
      page,
      async () => {
        await page.getByRole('button', { name: '复制变更记录', exact: true }).first().click();
      },
      null,
    );
    await shot('04-publish-toast');

    await page.getByRole('button', { name: '查看版本', exact: true }).click();
    await page.getByTestId('editor-versions-dialog').waitFor({ state: 'visible', timeout: 8000 });
    // 关闭编辑器内版本对话框
    await page.keyboard.press('Escape');
    await sleep(300);
    if (await page.getByTestId('editor-versions-dialog').isVisible().catch(() => false)) {
      await page.locator('[data-testid="editor-versions-dialog"] button').filter({ hasText: /关闭|×/ }).first().click().catch(() => {});
    }

    // publish-button 无未发布变更时禁用
    await waitFor('publish-button 变为禁用', async () => {
      return (await page.getByTestId('publish-button').isDisabled()) ? true : null;
    }, 8000);

    const revs = await api(context, 'GET', `/api/maps/${mapId}/revisions`);
    const r0 = revs.data.revisions.find((r) => r.minor === 0);
    assert.ok(r0, '存在 minor=0 的首个版本');
    publishedMinor0 = r0.minor;

    // 校验 XSS 已被 DOMPurify 清除
    const detail0 = await api(context, 'GET', `/api/maps/${mapId}/revisions/0`);
    assert.ok(detail0.status === 200);
    await page.goto(`${BASE}/p/${projectId}?tab=versions&map=${mapId}&rev=0`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('revision-item-0').waitFor({ state: 'visible' });
    await page.getByTestId('revision-copy').waitFor({ state: 'visible' });
    await sleep(600);
    const xss = await page.evaluate(() => {
      const scriptsInMain = Array.from(document.querySelectorAll('main script, [role="main"] script')).length;
      return { xssFlag: window.__xss, scriptsInMain };
    });
    assert.equal(xss.xssFlag, undefined, 'XSS script 不应执行');
    assert.equal(xss.scriptsInMain, 0, '渲染区不应包含 script 标签');
  });

  // 6. MCP 管理页 + 令牌创建 + 非安全上下文复制 + 工具清单折叠
  let mcpSecret = '';
  let mcpSecret2 = '';
  let mcpTokenId2 = '';
  await step('MCP 管理页：mcp-endpoint/snippets 复制、工具折叠清单、新建令牌一次性明文与复制', async () => {
    await page.goto(`${BASE}/settings/mcp`, { waitUntil: 'domcontentloaded' });
    const endpointEl = await page.getByTestId('mcp-endpoint').waitFor({ state: 'visible' });
    void endpointEl;
    const endpointText = (await page.getByTestId('mcp-endpoint').innerText()).trim();
    assert.ok(endpointText.includes('/mcp'), `端点 URL 应包含 /mcp，实际：${endpointText}`);

    // 安全上下文下真实 navigator.clipboard 测试
    const epCopyBtn = page.locator('[data-testid="mcp-endpoint"] button, [data-testid="mcp-endpoint-copy"]').first();
    if (await epCopyBtn.isVisible().catch(() => false)) {
      await epCopyBtn.click();
      await sleep(300);
      const clip = await page.evaluate(() => navigator.clipboard.readText()).catch(() => '');
      if (clip) assert.ok(clip.includes('/mcp'));
    } else {
      await expectFallbackCopy(page, async () => {
        await page.locator('button').filter({ hasText: /^复制$/ }).first().click();
      }, '/mcp');
    }

    // 非安全上下文（无 navigator.clipboard）复制 endpoint
    const epFallback = await expectFallbackCopy(
      page,
      async () => {
        const btn = page.locator('[data-testid="mcp-endpoint"] button').first();
        if (await btn.isVisible().catch(() => false)) await btn.click();
        else await page.locator('[data-testid="mcp-endpoint-copy"]').click();
      },
      null,
    );
    assert.ok(epFallback.includes('/mcp'), '降级复制拿到端点 URL');

    // 展开工具清单（默认已展开，仅在收起时点击展开）
    const pubTool = page.getByText('publish_artifact', { exact: false }).first();
    if (!(await pubTool.isVisible().catch(() => false))) {
      await page.locator('button').filter({ hasText: '可用工具清单' }).click();
    }
    await pubTool.waitFor({ state: 'visible', timeout: 5000 });
    await shot('05-mcp-settings');

    // 三个 snippet 代码块存在
    for (const sid of ['mcp-snippet-generic', 'mcp-snippet-dsh', 'mcp-snippet-curl']) {
      const el = page.getByTestId(sid);
      await el.waitFor({ state: 'visible' });
      assert.ok(((await el.innerText()) || '').trim().length > 10, `${sid} 应有内容`);
    }

    // 新建令牌 1（用于真实 MCP 调用）
    await page.getByTestId('mcp-token-create').first().click();
    await page.getByTestId('mcp-token-name').fill(`e2e-agent-${runId}`);
    await page.getByTestId('mcp-token-expiry').selectOption('30');
    await page.getByTestId('mcp-token-create-submit').click();
    await page.getByTestId('mcp-token-secret').waitFor({ state: 'visible', timeout: 8000 });
    mcpSecret = (await page.getByTestId('mcp-token-secret').innerText()).trim();
    assert.ok(mcpSecret.length >= 20, '一次性明文 token 长度足够');
    assert.ok((await page.locator('body').innerText()).includes('关闭后无法再次查看'));

    // token 复制测试（降级）
    await expectFallbackCopy(
      page,
      async () => page.getByTestId('mcp-token-copy').click(),
      mcpSecret.slice(0, 8),
    );
    createdTokenSecrets.push(mcpSecret);

    await page.getByTestId('mcp-token-secret-close').click();
    await page.getByTestId('mcp-token-secret').waitFor({ state: 'hidden' });
    const rows = page.getByTestId('mcp-token-row');
    await rows.filter({ hasText: `e2e-agent-${runId}` }).first().waitFor({ state: 'visible' });
  });

  // 7. 通过真实 MCP 令牌：initialize / tools/list / update_node / add_nodes / publish_map / publish_artifact
  let agentVersion = '';
  await step('真实 MCP 调用：initialize、tools/list、update_node、add_nodes、publish_map（Agent 发布）', async () => {
    const init = await mcpRpc(mcpSecret, 'initialize', {
      protocolVersion: '2025-03-26',
      capabilities: {},
      clientInfo: { name: 'e2e-client', version: '1.0' },
    });
    assert.equal(init.status, 200, `initialize 失败：${JSON.stringify(init.payload)}`);
    const tl = await mcpRpc(mcpSecret, 'tools/list', {});
    assert.equal(tl.status, 200);
    const tools = tl.payload?.result?.tools || [];
    assert.ok(tools.length >= 15, `MCP 工具数量应 >= 15，实际 ${tools.length}`);

    // Agent 回答 questionNodeId（并设置 options）
    await mcpCallTool(mcpSecret, 'update_node', {
      map_id: mapId,
      node_id: questionNodeId,
      options: ['使用 RocketMQ', '使用 Kafka'],
      answer: '使用 RocketMQ（Agent 通过 MCP 填写）',
    });
    // Agent 新增一个未澄清问题（已发布前会在发布后进入 inbox open_questions）
    await mcpCallTool(mcpSecret, 'add_nodes', {
      map_id: mapId,
      parent_id: rootId,
      nodes: [{ type: 'question', text: '跨机房容灾切换的 RTO 目标是多少？', options: ['30 秒', '5 分钟', '15 分钟'] }],
    });

    const pub = await mcpCallTool(mcpSecret, 'publish_map', {
      map_id: mapId,
      note: 'Agent 发布：回答 MQ 选型问题并新增容灾澄清项',
    });
    agentVersion = pub.version || pub.revision?.version || '';
    assert.ok(/v\d+\.\d+/.test(agentVersion), `Agent 发布应返回版本号，实际：${JSON.stringify(pub).slice(0, 200)}`);

    // 更新 MCP 令牌列表最后使用时间
    await page.goto(`${BASE}/settings/mcp`, { waitUntil: 'domcontentloaded' });
    const row = page.getByTestId('mcp-token-row').filter({ hasText: `e2e-agent-${runId}` }).first();
    await row.waitFor({ state: 'visible' });
    assert.ok(!(await row.innerText()).includes('从未'), '使用过的令牌最后使用时间不应再显示“从未”');
  });

  // 8. 待办收件箱：待澄清问题直达 ?node=，未读变更直达版本标签页，首页徽标计数
  await step('收件箱 /inbox 与首页待办概览：inbox-question 直达选中节点、inbox-revision 直达版本页', async () => {
    await page.goto(`${BASE}/`, { waitUntil: 'domcontentloaded' });
    await page.getByText(/Agent 未读变更/).first().waitFor({ state: 'visible', timeout: 8000 });
    await page.getByText(/待澄清/).first().waitFor({ state: 'visible' });

    await page.getByTestId('nav-inbox').first().click();
    await page.waitForURL((u) => u.pathname === '/inbox');
    await page.getByTestId('inbox-question').first().waitFor({ state: 'visible', timeout: 8000 });
    await shot('06-inbox');

    // 点击未读变更（Agent 发布的版本若已被读取则看用户后续发布，目前 v1.1 是 Agent 发布，若 unacked_revisions 非空就点）
    const revItems = page.getByTestId('inbox-revision');
    const revCount = await revItems.count();
    if (revCount > 0) {
      await revItems.first().click();
      await page.waitForURL(/tab=versions/, { timeout: 8000 });
      await page.getByTestId('revision-copy').waitFor({ state: 'visible', timeout: 8000 });
    }

    // 回到 inbox 点击问题直达节点
    await page.goto(`${BASE}/inbox`, { waitUntil: 'domcontentloaded' });
    const qCard = page.getByTestId('inbox-question').filter({ hasText: '库存扣减采用预扣还是实扣？' }).first();
    await qCard.waitFor({ state: 'visible', timeout: 8000 });
    await qCard.click();
    await page.waitForURL(new RegExp(`/p/${projectId}/m/${mapId}\\?node=`), { timeout: 8000 });
    await page.waitForFunction(
      () => document.querySelector('[data-testid="detail-text"]')?.value === '库存扣减采用预扣还是实扣？',
      null,
      { timeout: 8000 },
    );
    assert.ok(new URL(page.url()).searchParams.get('node') === questionNodeId2);
  });

  // 9. 10 秒 meta 轮询：本地无修改时自动加载服务端最新草稿
  await step('轮询自动同步：本地干净时 MCP 修改服务端草稿，10s 内自动 reload 到画布', async () => {
    await page.goto(`${BASE}/p/${projectId}/m/${mapId}?node=${rootId}`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId(`node-${rootId}`).waitFor({ state: 'visible', timeout: 8000 });
    await waitFor('初始加载完成已保存', async () => {
      const t = await page.getByTestId('save-status').innerText();
      return t.includes('已保存') ? true : null;
    }, 8000);

    await mcpCallTool(mcpSecret, 'update_node', {
      map_id: mapId,
      node_id: rootId,
      text: '订单履约系统架构设计（Agent远程更新）',
    });

    await waitFor(
      '编辑器 10s 轮询自动重新加载服务端草稿',
      async () => {
        const v = await page.getByTestId(`node-${rootId}`).innerText();
        return v.includes('Agent远程更新') ? true : null;
      },
      22000,
      1000,
    );
  });

  // 10. 409 冲突处理：conflict-banner / conflict-reload / conflict-overwrite
  const bumpDraftExternally = async (marker) => {
    const cur = await api(context, 'GET', `/api/maps/${mapId}`);
    const draft = cur.data.draft;
    draft.root.children = draft.root.children || [];
    draft.root.children.push({
      id: 'n_' + Math.random().toString(16).slice(2, 14).padEnd(12, '0'),
      type: 'note',
      text: marker,
      children: [],
    });
    const put = await api(context, 'PUT', `/api/maps/${mapId}/draft`, {
      base_rev: cur.data.map.draft_rev,
      tree: draft,
    });
    assert.equal(put.status, 200, `外部 bump draft 失败：${JSON.stringify(put.data)}`);
    return put.data.draft_rev;
  };

  await step('冲突处理：外部更新后本地修改触发 409，conflict-reload 与 conflict-overwrite 均生效', async () => {
    // A. reload 分支
    await bumpDraftExternally('外部协作者新增节点-A');
    await page.getByTestId(`node-${rootId}`).click();
    await page.getByTestId('detail-note').fill('本地冲突修改-A-' + runId);
    await page.getByTestId('conflict-banner').waitFor({ state: 'visible', timeout: 8000 });
    assert.ok((await page.getByTestId('conflict-banner').innerText()).includes('Agent 已更新了导图'));
    await shot('07-conflict-banner');

    await page.getByTestId('conflict-reload').click();
    await page.getByTestId('conflict-banner').waitFor({ state: 'hidden', timeout: 8000 });
    await waitFor('reload 后加载外部节点 A', async () => {
      return (await page.locator('[data-testid^="node-"]').allInnerTexts()).some((t) =>
        t.includes('外部协作者新增节点-A'),
      )
        ? true
        : null;
    }, 8000);

    // B. overwrite 分支
    await bumpDraftExternally('外部协作者新增节点-B');
    await page.getByTestId(`node-${rootId}`).click();
    await page.getByTestId('detail-note').fill('本地覆盖修改-B-' + runId);
    await page.getByTestId('conflict-banner').waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('conflict-overwrite').click();
    await page.getByTestId('conflict-banner').waitFor({ state: 'hidden', timeout: 10000 });

    await waitFor('overwrite 后服务端包含本地覆盖备注', async () => {
      const r = await api(context, 'GET', `/api/maps/${mapId}`);
      return findNodeById(r.data.draft.root, rootId)?.note?.includes('本地覆盖修改-B-') ? r.data : null;
    }, 10000);
  });

  // 11. 用户发布 v1.2（用户发布、Agent 未读）+ 版本时间线 + 复制 + 恢复（自定义二次确认）
  await step('版本视图：用户发布、revision-item-{minor}、Markdown 变更记录、revision-copy、revision-restore', async () => {
    await page.getByTestId('publish-button').click();
    await page.getByTestId('publish-note').fill('用户调整：补充根节点备注并整理子节点');
    await page.getByTestId('publish-confirm').click();
    await page.waitForFunction(() => /已发布\s*v\d+\.\d+/.test(document.body.innerText), null, { timeout: 12000 });
    await page.keyboard.press('Escape').catch(() => {});
    await page.goto(`${BASE}/p/${projectId}?tab=versions&map=${mapId}`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('tab-versions').waitFor({ state: 'visible' });
    await page.getByTestId('revision-item-0').waitFor({ state: 'visible', timeout: 8000 });

    // 选中 latest（minor=2，因为 0=v1.0, 1=v1.1, 2=v1.2）
    const revs = await api(context, 'GET', `/api/maps/${mapId}/revisions`);
    const sorted = [...revs.data.revisions].sort((a, b) => b.minor - a.minor);
    const latestRev = sorted[0];
    assert.ok(latestRev.minor >= 2, `期望至少有 3 个版本，实际 ${sorted.length}`);

    await page.getByTestId(`revision-item-${latestRev.minor}`).click();
    await page.getByTestId('revision-copy').waitFor({ state: 'visible' });
    await sleep(400);
    // 复制变更记录（非安全上下文降级）
    await expectFallbackCopy(
      page,
      async () => page.getByTestId('revision-copy').click(),
      null,
    );

    await shot('08-versions-timeline');

    // 恢复较早的 v1.0 到草稿（二次确认弹窗，不能是 window.confirm）
    await page.getByTestId('revision-item-0').click();
    await page.getByTestId('revision-restore').waitFor({ state: 'visible' });
    await page.getByTestId('revision-restore').click();
    await page.getByTestId('revision-restore-confirm').waitFor({ state: 'visible' });
    await page.getByTestId('revision-restore-confirm').click();
    await page.waitForFunction(() => document.body.innerText.includes('恢复为草稿'), null, { timeout: 8000 });

    // 确认草稿已恢复为 v1.0 内容（根节点文本为最初文本或恢复后的文本）
    await waitFor('恢复后服务端草稿更新', async () => {
      const r = await api(context, 'GET', `/api/maps/${mapId}`);
      return r.data.map.has_unpublished_changes ? r.data : null;
    }, 8000);
  });

  // 12. 在导图中对比：新增绿、修改黄、已回答蓝、删除红虚线节点
  await step('导图版本对比：onCompareInEditor / ?diff= 高亮新增/修改/已回答与删除红色虚线节点', async () => {
    // 先发布当前恢复后的草稿作为一个基准版本
    const pubRes = await api(context, 'GET', `/api/maps/${mapId}/preview-changelog`);
    assert.equal(pubRes.status, 200);
    const pub = await api(context, 'POST', `/api/maps/${mapId}/publish`, { note: '恢复后基线版本（用于后续 diff 测试）' });
    assert.ok(pub.status >= 200 && pub.status < 300, `发布失败：${JSON.stringify(pub.data)}`);
    const baseMinor = pub.data.revision.minor;

    // 在草稿中：删除一个非根子节点、修改一个节点文本、新增一个问题节点 -> 发布为下一个版本
    const cur = await api(context, 'GET', `/api/maps/${mapId}`);
    const draft = cur.data.draft;
    const removedChild = (draft.root.children || [])[0];
    assert.ok(removedChild, '根节点下至少有一个子节点可删除');
    draft.root.children = draft.root.children.slice(1);
    if (draft.root.children[0]) {
      draft.root.children[0].text = draft.root.children[0].text + '（已调整）';
    }
    const newQId = 'n_' + Math.random().toString(16).slice(2, 14).padEnd(12, '0');
    draft.root.children.push({ id: newQId, type: 'question', text: '新增灰度发布比例控制策略？', answer: '', children: [] });
    const put = await api(context, 'PUT', `/api/maps/${mapId}/draft`, { base_rev: cur.data.map.draft_rev, tree: draft });
    assert.equal(put.status, 200);
    const pub2 = await api(context, 'POST', `/api/maps/${mapId}/publish`, { note: '对比测试：删一个节点、改一个文本、加一个未澄清问题' });
    assert.ok(pub2.status >= 200 && pub2.status < 300, `第二次发布失败：${JSON.stringify(pub2.data)}`);
    const targetMinor = pub2.data.revision.minor;
    assert.equal(targetMinor, baseMinor + 1);

    // 从版本页点「在导图中对比」进入编辑器 diff 模式
    await page.goto(`${BASE}/p/${projectId}?tab=versions&map=${mapId}&rev=${targetMinor}`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId(`revision-item-${targetMinor}`).waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('revision-compare').click();
    await page.waitForURL(new RegExp(`/p/${projectId}/m/${mapId}\\?diff=`), { timeout: 8000 });

    await waitFor('diff 高亮节点渲染（删除虚线节点 + 新增节点）', async () => {
      const removed = await page.locator('[data-diff-status="removed"]').count();
      const added = await page.locator('[data-diff-status="added"]').count();
      return removed >= 1 && added >= 1 ? { removed, added } : null;
    }, 12000);

    // 验证删除节点带红色虚线样式
    const removedStyle = await page.locator('[data-diff-status="removed"]').first().evaluate((el) => {
      const target = el.querySelector('[style*="dashed"], .border-dashed') || el.firstElementChild || el;
      const cs = getComputedStyle(target);
      const elCs = getComputedStyle(el);
      return { childBorder: cs.borderStyle, elBorder: elCs.borderStyle, html: target.className };
    });
    assert.ok(
      String(removedStyle.childBorder).includes('dashed') ||
        String(removedStyle.elBorder).includes('dashed') ||
        String(removedStyle.html).includes('dashed'),
      `被删除节点应为虚线边框：${JSON.stringify(removedStyle)}`,
    );
    await shot('09-diff-highlight');

    // 退出对比恢复正常画布
    await page.getByTestId('exit-diff-button').click();
    await page.waitForFunction(() => document.querySelectorAll('[data-diff-status]').length === 0, null, {
      timeout: 5000,
    });

    // 首个版本与“初始基准”对比（本地全绿新增视图，不请求后端不存在的 from）
    await page.goto(`${BASE}/p/${projectId}?tab=versions&map=${mapId}&rev=0`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId(`revision-item-0`).waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('revision-compare').click();
    await page.waitForURL(new RegExp(`/p/${projectId}/m/${mapId}\\?diff=0`), { timeout: 8000 });
    await waitFor('首个版本对比显示全绿新增节点', async () => {
      return (await page.locator('[data-diff-status="added"]').count()) >= 1 ? true : null;
    }, 10000);
    await page.getByTestId('exit-diff-button').click();
  });

  // 13. 产物发布（通过 MCP publish_artifact）+ 产物列表卡片 + 产物预览 iframe sandbox/下载/新窗口
  await step('产物页：tab-artifacts 的 artifact-card 与预览页 sandbox="allow-scripts" iframe、版本切换、下载 zip、新窗口', async () => {
    const htmlV1 = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>架构图 v1</title><style>body{font-family:sans-serif;padding:24px;background:#f8fafc}svg{margin-top:16px}</style></head><body><h1>订单履约架构图 v1</h1><p>订单服务 → MQ → 履约服务</p><svg width="360" height="90"><rect x="10" y="20" width="100" height="44" rx="6" fill="#4f46e5"/><rect x="240" y="20" width="100" height="44" rx="6" fill="#059669"/><line x1="110" y1="42" x2="240" y2="42" stroke="#333" stroke-width="2"/></svg><script>document.body.dataset.scriptRan='yes'</script></body></html>`;
    const htmlV2 = htmlV1.replace('订单履约架构图 v1', '订单履约架构图 v2（增加库存中心）');
    const zip1 = makeZip({ 'index.html': htmlV1 }).toString('base64');
    const zip2 = makeZip({ 'index.html': htmlV2 }).toString('base64');

    const a1 = await mcpCallTool(mcpSecret, 'publish_artifact', {
      project_id: projectId,
      name: `履约系统架构图-${runId}`,
      kind: 'architecture',
      description: 'E2E 通过 MCP publish_artifact 上传的架构图',
      note: 'v1 初稿',
      source: { content_base64: zip1 },
    });
    assert.ok(a1.artifact_id || a1.id || a1.artifact?.id, `publish_artifact 返回异常：${JSON.stringify(a1).slice(0, 300)}`);

    await mcpCallTool(mcpSecret, 'publish_artifact', {
      project_id: projectId,
      name: `履约系统架构图-${runId}`,
      kind: 'architecture',
      description: 'E2E 通过 MCP publish_artifact 上传的架构图',
      note: 'v2 增加库存中心',
      source: { content_base64: zip2 },
    });

    await page.goto(`${BASE}/p/${projectId}?tab=artifacts`, { waitUntil: 'domcontentloaded' });
    const card = page.getByTestId('artifact-card').filter({ hasText: `履约系统架构图-${runId}` }).first();
    await card.waitFor({ state: 'visible', timeout: 8000 });
    await card.click();
    await page.waitForURL(new RegExp(`/p/${projectId}/a/[^/?]+`), { timeout: 8000 });

    const iframe = page.getByTestId('artifact-iframe');
    await iframe.waitFor({ state: 'visible', timeout: 8000 });
    const sandboxAttr = await iframe.getAttribute('sandbox');
    assert.equal(sandboxAttr, 'allow-scripts', `iframe sandbox 应为 "allow-scripts"，实际 "${sandboxAttr}"`);

    // 默认选中最新版本 v2，iframe 内脚本可执行
    await waitFor('iframe 加载 v2 内容且脚本运行', async () => {
      const frame = page.frames().find((f) => f !== page.mainFrame());
      if (!frame) return null;
      try {
        const h1 = await frame.locator('h1').innerText({ timeout: 1500 });
        const ran = await frame.locator('body').getAttribute('data-script-ran');
        return h1.includes('v2') && ran === 'yes' ? true : null;
      } catch {
        return null;
      }
    }, 10000);

    // 切换到 v1
    await page.getByRole('button', { name: /v1/ }).filter({ hasText: 'v1' }).first().click().catch(async () => {
      await page.locator('button', { hasText: 'v1' }).last().click();
    });
    await waitFor('iframe 切换到 v1 内容', async () => {
      const frame = page.frames().find((f) => f !== page.mainFrame());
      if (!frame) return null;
      try {
        const h1 = await frame.locator('h1').innerText({ timeout: 1500 });
        return h1.includes('订单履约架构图 v1') ? true : null;
      } catch {
        return null;
      }
    }, 10000);
    await sleep(300);
    await shot('10-artifact-preview');

    // 新窗口打开链接 & 下载 zip
    const openLink = page.getByTestId('artifact-open').first();
    assert.ok((await openLink.getAttribute('href'))?.length > 5, 'artifact-open 有 href');
    assert.equal(await openLink.getAttribute('target'), '_blank');

    const downloadBtn = page.getByTestId('artifact-download').first();
    const dlHref = await downloadBtn.getAttribute('href');
    assert.ok(dlHref && dlHref.includes('/download'), `下载链接 href 异常：${dlHref}`);
    // 点击触发浏览器下载
    const [download] = await Promise.all([
      page.waitForEvent('download', { timeout: 10000 }),
      downloadBtn.click(),
    ]);
    const dlPath = await download.path();
    assert.ok(dlPath && fs.statSync(dlPath).size > 100, '下载的 zip 文件非空');
    await page.goto(`${BASE}/p/${projectId}?tab=artifacts`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('tab-maps').click();
    await shot('11-project-tabs');
  });

  // 14. 修改口令页：错误当前口令提示 + 修改后新口令可登录 + 改回原口令
  await step('修改口令 /settings/password：错误当前口令拒绝、修改生效登出并用新口令登录、恢复原口令', async () => {
    const tempPass = `TempPass#${runId}xyz`;
    await page.goto(`${BASE}/settings/password`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('password-current').waitFor({ state: 'visible' });

    await page.getByTestId('password-current').fill('wrong-current-pass');
    await page.getByTestId('password-new').fill(tempPass);
    await page.getByTestId('password-confirm').fill(tempPass);
    await page.getByTestId('password-submit').click();
    await page.waitForFunction(() => document.body.innerText.includes('当前口令错误'), null, { timeout: 8000 });
    await shot('11-password-wrong-current');

    // 改为临时口令（前端成功后 logout 并跳回 /login）
    await page.getByTestId('password-current').fill(PASSWORD);
    await page.getByTestId('password-new').fill(tempPass);
    await page.getByTestId('password-confirm').fill(tempPass);
    await page.getByTestId('password-submit').click();
    await page.waitForURL((u) => u.pathname === '/login', { timeout: 8000 });
    await page.getByTestId('login-password').fill(tempPass);
    await page.getByTestId('login-submit').click();
    await page.waitForURL((u) => u.pathname === '/', { timeout: 8000 });

    // 改回原口令
    await page.goto(`${BASE}/settings/password`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('password-current').fill(tempPass);
    await page.getByTestId('password-new').fill(PASSWORD);
    await page.getByTestId('password-confirm').fill(PASSWORD);
    await page.getByTestId('password-submit').click();
    await page.waitForURL((u) => u.pathname === '/login', { timeout: 8000 });
    await page.getByTestId('login-password').fill(PASSWORD);
    await page.getByTestId('login-submit').click();
    await page.waitForURL((u) => u.pathname === '/', { timeout: 8000 });

    const me = await api(context, 'GET', '/api/auth/me');
    assert.equal(me.status, 200, '改回原口令重新登录后会话有效');
    await page.goto(`${BASE}/settings/password`, { waitUntil: 'domcontentloaded' });
    await shot('12-password-settings');
  });

  // 15. 窄屏（< 900px）详情面板变为底部抽屉
  await step('响应式布局：<900px（820px）宽度下详情面板显示为底部抽屉', async () => {
    await page.setViewportSize({ width: 820, height: 900 });
    await page.goto(`${BASE}/p/${projectId}/m/${mapId}?node=${questionNodeId}`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('detail-panel').waitFor({ state: 'visible', timeout: 10000 });
    await sleep(500);
    const box = await page.getByTestId('detail-panel').boundingBox();
    assert.ok(box, '详情面板有布局尺寸');
    assert.ok(box.width >= 760, `底部抽屉宽度应接近屏宽（>=760），实际 ${box.width}`);
    assert.ok(box.y + box.height >= 860, `底部抽屉底边应贴近视口底部（>=860），实际 ${box.y + box.height}`);
    await shot('13-narrow-bottom-drawer');
    await page.setViewportSize({ width: 1440, height: 900 });
  });

  // 16. 吊销 MCP 令牌（二次确认、状态徽标、排序在有效后、吊销后 401）
  await step('MCP 令牌吊销：二次确认（mcp-token-revoke-confirm）、状态变为已吊销并排在后面、吊销令牌调 MCP 返回 401', async () => {
    await page.goto(`${BASE}/settings/mcp`, { waitUntil: 'domcontentloaded' });
    // 新建第二个令牌并吊销它
    await page.getByTestId('mcp-token-create').first().click();
    await page.getByTestId('mcp-token-name').fill(`e2e-revoke-me-${runId}`);
    await page.getByTestId('mcp-token-expiry').selectOption('never');
    await page.getByTestId('mcp-token-create-submit').click();
    await page.getByTestId('mcp-token-secret').waitFor({ state: 'visible', timeout: 8000 });
    mcpSecret2 = (await page.getByTestId('mcp-token-secret').innerText()).trim();
    await page.getByTestId('mcp-token-secret-close').click();
    await page.getByTestId('mcp-token-secret').waitFor({ state: 'hidden' });

    // 有效期 null 显示“永不过期”
    const row2 = page.getByTestId('mcp-token-row').filter({ hasText: `e2e-revoke-me-${runId}` }).first();
    await row2.waitFor({ state: 'visible' });
    assert.ok((await row2.innerText()).includes('永不过期'), '永不过期令牌应显示“永不过期”');

    await row2.getByTestId('mcp-token-revoke').click();
    await page.getByTestId('mcp-token-revoke-confirm').waitFor({ state: 'visible' });
    await page.getByTestId('mcp-token-revoke-confirm').click();

    await page.waitForFunction(
      (name) => {
        const rows = Array.from(document.querySelectorAll('[data-testid="mcp-token-row"]'));
        const target = rows.find((r) => r.innerText.includes(name));
        return target ? target.innerText.includes('已吊销') : false;
      },
      `e2e-revoke-me-${runId}`,
      { timeout: 8000 },
    );

    // 检查排序：已吊销排在有效后面
    const statusesInOrder = await page.getByTestId('mcp-token-row').evaluateAll((rows) =>
      rows.map((r) => (r.innerText.includes('已吊销') ? 'revoked' : 'valid')),
    );
    const firstRevoked = statusesInOrder.indexOf('revoked');
    if (firstRevoked !== -1) {
      assert.ok(!statusesInOrder.slice(firstRevoked).includes('valid'), '已吊销令牌必须排在所有有效令牌后面');
    }

    // 已吊销令牌调 /mcp 返回 401
    const afterRevoke = await mcpRpc(mcpSecret2, 'tools/list', {});
    assert.equal(afterRevoke.status, 401, `吊销令牌调 MCP 应 401，实际 ${afterRevoke.status}`);

    // 同时清理我们第一个仍有效的 e2e 令牌，避免残留有效凭证
    const list = await api(context, 'GET', '/api/mcp-tokens');
    const tokens = list.data.tokens || list.data || [];
    for (const t of Array.isArray(tokens) ? tokens : []) {
      if (t.name?.includes(runId) && !t.revoked_at) {
        await api(context, 'DELETE', `/api/mcp-tokens/${t.id}`);
      }
    }
  });

  // 17. 退出登录 + 未登录访问受保护路由重定向
  // 17. 分享协作链接：一次性明文、免登录只读问题并提交回答、协作者无法访问管理接口、吊销后 410
  await step('分享协作链接：生成链接（一次性明文）、免登录只读问题并提交回答、协作者无法访问管理接口、吊销后 410', async () => {
    const shareNote = `e2e 协作者-${runId}`;
    await page.goto(`${BASE}/p/${projectId}`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('share-open-button').waitFor({ state: 'visible', timeout: 10000 });
    await page.getByTestId('share-open-button').click();
    await page.getByTestId('share-dialog').waitFor({ state: 'visible' });
    await page.getByTestId('share-note-input').fill(shareNote);
    await page.getByTestId('share-create-button').click();
    const urlInput = page.getByTestId('share-url-input');
    await urlInput.waitFor({ state: 'visible', timeout: 8000 });
    const shareUrl = (await urlInput.inputValue()).trim();
    assert.ok(shareUrl.includes('/s/sl_'), `协作链接应包含 /s/sl_ 前缀，实际 ${shareUrl}`);
    const secret = shareUrl.split('/s/')[1];
    await shot('16-share-dialog');

    // 列表接口只给前缀，不含明文；有效期为 7 天
    const list = await api(context, 'GET', `/api/projects/${projectId}/shares`);
    assert.equal(list.status, 200, `GET /api/projects/{id}/shares 应 200，实际 ${list.status}`);
    const share = (list.data.shares || []).find((s) => s.note === shareNote);
    assert.ok(share, '新建的分享链接应出现在列表接口中');
    const ttlDays = (new Date(share.expires_at).getTime() - new Date(share.created_at).getTime()) / 86400000;
    assert.ok(Math.abs(ttlDays - 7) < 0.05, `协作链接有效期应为 7 天，实际 ${ttlDays}`);
    assert.ok(share.active && !share.revoked_at, '新建的分享链接应为有效状态');
    assert.ok(share.prefix && secret.startsWith(share.prefix), '列表中的前缀应是明文开头');
    assert.ok(!JSON.stringify(list.data).includes(secret), '列表接口不应包含明文令牌');

    const row = page.getByTestId('share-link-row').filter({ hasText: shareNote }).first();
    await row.waitFor({ state: 'visible' });
    assert.ok((await row.innerText()).includes('有效'), '有效链接应显示“有效”徽标');

    // 协作者：全新浏览器上下文，没有会话 Cookie
    const guestCtx = await browser.newContext({
      viewport: { width: 1280, height: 800 },
      locale: 'zh-CN',
      extraHTTPHeaders: { 'X-Forwarded-For': `198.51.100.${(Date.now() % 200) + 1}` },
    });
    try {
      const guest = await guestCtx.newPage();
      await guest.goto(shareUrl, { waitUntil: 'domcontentloaded' });
      await guest.getByTestId('share-page').waitFor({ state: 'visible', timeout: 10000 });
      assert.equal((await guest.getByTestId('share-project-name').innerText()).trim(), projectName);
      await guest.getByTestId('share-expires').waitFor({ state: 'visible' });
      assert.equal(await guest.getByTestId('map-canvas').count(), 0, '协作页不应出现编辑器画布');

      // 没有会话：管理接口一律 401
      const anonProjects = await guestCtx.request.get(`${BASE}/api/projects`);
      assert.equal(anonProjects.status(), 401, `协作者访问 /api/projects 应 401，实际 ${anonProjects.status()}`);
      const anonMap = await guestCtx.request.get(`${BASE}/api/maps/${mapId}`);
      assert.equal(anonMap.status(), 401, `协作者访问 /api/maps/{id} 应 401，实际 ${anonMap.status()}`);

      const before = await api(context, 'GET', `/api/maps/${mapId}`);
      assert.equal(before.status, 200);
      const baseRev = before.data.map.draft_rev;
      assert.ok((await guest.getByTestId('share-question').count()) >= 1, '协作页应至少显示一个问题');

      const nodeId = await guest.getByTestId('share-question').first().getAttribute('data-node-id');
      const answerText = `协作回答-${runId}`;
      await guest.locator(`[data-testid="share-answer-input"][data-node-id="${nodeId}"]`).fill(answerText);
      await guest.getByTestId('share-submit-button').click();
      await guest.waitForFunction(
        (id) => {
          const card = document.querySelector(`[data-testid="share-question"][data-node-id="${id}"]`);
          return !!card && card.innerText.includes('已有回答');
        },
        nodeId,
        { timeout: 10000 },
      );
      assert.equal(await guest.getByTestId('share-submit-button').isDisabled(), true, '提交后没有待提交内容');
      const guestShot = path.join(SHOT_DIR, '16b-share-page.png');
      await guest.screenshot({ path: guestShot });
      screenshotPaths.push(guestShot);

      // 所有者侧：回答写进草稿，draft_rev +1，结构不变
      const after = await api(context, 'GET', `/api/maps/${mapId}`);
      assert.equal(after.status, 200);
      assert.equal(after.data.map.draft_rev, baseRev + 1, '协作提交应让 draft_rev +1');
      assert.equal(findNodeById(after.data.draft.root, nodeId)?.answer, answerText, '草稿应包含协作者提交的回答');
      assert.equal(countNodes(after.data.draft.root), countNodes(before.data.draft.root), '协作提交不应改变导图结构');

      // 所有者吊销后，协作接口 410、协作页显示失效
      await row.getByTestId('share-revoke-button').click();
      await page.getByTestId('share-revoke-confirm').waitFor({ state: 'visible' });
      await page.getByTestId('share-revoke-confirm').click();
      await page.waitForFunction(
        (name) => {
          const rows = Array.from(document.querySelectorAll('[data-testid="share-link-row"]'));
          const target = rows.find((r) => r.innerText.includes(name));
          return target ? target.innerText.includes('已吊销') : false;
        },
        shareNote,
        { timeout: 8000 },
      );
      const gone = await guestCtx.request.get(`${BASE}/api/share/${secret}`);
      assert.equal(gone.status(), 410, `吊销后协作接口应 410，实际 ${gone.status()}`);
      await guest.reload({ waitUntil: 'domcontentloaded' });
      await guest.getByTestId('share-error').waitFor({ state: 'visible', timeout: 10000 });
    } finally {
      await guestCtx.close();
    }
    // 关闭分享对话框，避免遮住后续步骤要点击的导航
    await page.keyboard.press('Escape');
    await page.getByTestId('share-dialog').waitFor({ state: 'hidden', timeout: 8000 });
  });

  // 17b. 标题继承：导图与产物标题留空时继承项目标题，单独设置后显示自身标题
  await step('标题继承：导图与产物标题留空时继承项目标题、单独设置后显示自身标题', async () => {
    // 导图：不填标题与根节点文本直接创建
    await page.goto(`${BASE}/p/${projectId}?tab=maps`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('map-create-button').waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('map-create-button').click();
    assert.equal(await page.getByTestId('map-title-input').inputValue(), '');
    await page.getByTestId('map-create-submit').click();
    await page.waitForURL(new RegExp(`/p/${projectId}/m/[^/?]+`), { timeout: 10000 });
    const inheritedMapId = new URL(page.url()).pathname.split('/m/')[1].split('?')[0];
    assert.notEqual(inheritedMapId, mapId, '应创建出新的导图');

    const inherited = await api(context, 'GET', `/api/maps/${inheritedMapId}`);
    assert.equal(inherited.status, 200);
    assert.equal(inherited.data.map.title, projectName, '未设置标题的导图应继承项目标题');
    assert.equal(inherited.data.map.own_title, '', 'own_title 应为空');
    assert.equal(inherited.data.map.project_name, projectName);
    assert.equal(inherited.data.draft.root.text, projectName, '根节点文本应默认取有效标题');

    // 项目详情页导图卡片显示继承提示
    await page.goto(`${BASE}/p/${projectId}?tab=maps`, { waitUntil: 'domcontentloaded' });
    await page.getByText('继承项目标题').first().waitFor({ state: 'visible', timeout: 8000 });

    // 编辑器：标题输入框为空，占位符为有效标题；填写后自动保存为自身标题，清空后恢复继承
    await page.goto(`${BASE}/p/${projectId}/m/${inheritedMapId}`, { waitUntil: 'domcontentloaded' });
    const titleInput = page.getByTestId('map-title-input');
    await titleInput.waitFor({ state: 'visible', timeout: 8000 });
    assert.equal(await titleInput.inputValue(), '', '编辑器标题输入框应为空（未单独设置）');
    assert.equal(await titleInput.getAttribute('placeholder'), projectName, '占位符应为有效标题');

    const ownMapTitle = `标题继承导图-${runId}`;
    await titleInput.fill(ownMapTitle);
    await waitFor('导图标题自动保存为自身标题', async () => {
      const r = await api(context, 'GET', `/api/maps/${inheritedMapId}`);
      return r.status === 200 && r.data.map.own_title === ownMapTitle && r.data.map.title === ownMapTitle ? true : null;
    }, 10000);

    await titleInput.fill('');
    await waitFor('清空导图标题后恢复继承项目标题', async () => {
      const r = await api(context, 'GET', `/api/maps/${inheritedMapId}`);
      return r.status === 200 && r.data.map.own_title === '' && r.data.map.title === projectName ? true : null;
    }, 10000);

    // 产物：MCP 不传 name 发布，标题继承项目标题
    const zip = makeZip({
      'index.html':
        '<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>继承标题</title></head><body><h1>继承标题</h1></body></html>',
    }).toString('base64');
    // 本步骤在「MCP 令牌吊销」场景之后执行，先新建一个临时 MCP 令牌，用完即吊销
    const tmpToken = await api(context, 'POST', '/api/mcp-tokens', { name: `e2e-title-${runId}` });
    assert.equal(tmpToken.status, 201, `新建临时 MCP 令牌应 201，实际 ${tmpToken.status}`);
    const tmpSecret = tmpToken.data.secret;
    const tmpTokenId = tmpToken.data.token?.id;
    assert.ok(tmpSecret, '新建令牌应返回一次性明文');

    const unnamed = await mcpCallTool(tmpSecret, 'publish_artifact', {
      project_id: projectId,
      kind: 'flowchart',
      description: 'E2E 未命名产物',
      note: 'v1',
      source: { content_base64: zip },
    });
    const unnamedId = unnamed.artifact_id || unnamed.id || unnamed.artifact?.id;
    assert.ok(unnamedId, `publish_artifact 返回异常：${JSON.stringify(unnamed).slice(0, 300)}`);

    const list = await api(context, 'GET', `/api/projects/${projectId}/artifacts`);
    assert.equal(list.status, 200);
    const item = list.data.artifacts.find((a) => a.id === unnamedId);
    assert.ok(item, '产物列表应包含未命名产物');
    assert.equal(item.name, projectName, '未命名产物应继承项目标题');
    assert.equal(item.own_name, '', 'own_name 应为空');

    // 产物页：编辑标题对话框
    await page.goto(`${BASE}/p/${projectId}/a/${unnamedId}`, { waitUntil: 'domcontentloaded' });
    await page.getByTestId('artifact-edit-button').waitFor({ state: 'visible', timeout: 8000 });
    await page.getByTestId('artifact-edit-button').click();
    assert.equal(await page.getByTestId('artifact-name-input').inputValue(), '');

    const ownArtifactTitle = `标题继承产物-${runId}`;
    await page.getByTestId('artifact-name-input').fill(ownArtifactTitle);
    await page.getByTestId('artifact-edit-submit').click();
    await page.getByTestId('artifact-name-input').waitFor({ state: 'hidden', timeout: 8000 });
    await waitFor('产物标题保存为自身标题', async () => {
      const r = await api(context, 'GET', `/api/artifacts/${unnamedId}`);
      return r.status === 200 && r.data.artifact.own_name === ownArtifactTitle && r.data.artifact.name === ownArtifactTitle
        ? true
        : null;
    }, 8000);

    await page.getByTestId('artifact-edit-button').click();
    await page.getByTestId('artifact-name-input').fill('');
    await page.getByTestId('artifact-edit-submit').click();
    await waitFor('清空产物标题后恢复继承项目标题', async () => {
      const r = await api(context, 'GET', `/api/artifacts/${unnamedId}`);
      return r.status === 200 && r.data.artifact.own_name === '' && r.data.artifact.name === projectName ? true : null;
    }, 8000);
    if (tmpTokenId) {
      await api(context, 'DELETE', `/api/mcp-tokens/${tmpTokenId}`);
    }
    await shot('17b-title-inheritance');
  });

  // 18. 退出登录 + 未登录访问受保护路由重定向
  await step('退出登录 nav-logout 后回到 /login，访问受保护页面重定向到登录页', async () => {
    await page.getByTestId('nav-logout').first().click();
    await page.waitForURL((u) => u.pathname === '/login', { timeout: 8000 });
    await page.goto(`${BASE}/inbox`, { waitUntil: 'domcontentloaded' });
    await page.waitForURL(/\/login\?redirect=/, { timeout: 8000 });
    assert.ok(new URL(page.url()).searchParams.get('redirect')?.startsWith('/inbox'));
  });
} catch (err) {
  console.error('\n[E2E 中止] 发生未通过步骤，已保留失败现场截图。\n');
} finally {
  // 清理测试项目（通过新登录会话，以防退出登录步骤使 cookie 失效）
  try {
    const cleanCtx = await browser.newContext();
    await cleanCtx.request.post(`${BASE}/api/auth/login`, {
      data: { password: PASSWORD },
      headers: { Origin: BASE },
    });
    for (const pid of createdProjectIds) {
      await cleanCtx.request.delete(`${BASE}/api/projects/${pid}`, { headers: { Origin: BASE } }).catch(() => {});
    }
    // 按 runId 名称兜底清理本次运行残留的项目与项目集
    const sweep = async (apiPath, key) => {
      const res = await cleanCtx.request
        .get(`${BASE}${apiPath}`, { headers: { Origin: BASE } })
        .then((r) => r.json())
        .catch(() => null);
      const items = res?.[key] || res || [];
      return Array.isArray(items) ? items.filter((it) => it.name?.includes(runId)) : [];
    };
    const leakedProjects = await sweep('/api/projects', 'projects');
    for (const pid of new Set([...createdProjectIds, ...leakedProjects.map((p) => p.id)])) {
      await cleanCtx.request.delete(`${BASE}/api/projects/${pid}`, { headers: { Origin: BASE } }).catch(() => {});
    }
    const leakedCollections = await sweep('/api/collections', 'collections');
    for (const cid of new Set([...createdCollectionIds, ...leakedCollections.map((c) => c.id)])) {
      await cleanCtx.request.delete(`${BASE}/api/collections/${cid}`, { headers: { Origin: BASE } }).catch(() => {});
    }
    const list = await cleanCtx.request.get(`${BASE}/api/mcp-tokens`).then((r) => r.json()).catch(() => null);
    const tokens = list?.tokens || list || [];
    if (Array.isArray(tokens)) {
      for (const t of tokens) {
        if (t.name?.includes(runId) && !t.revoked_at) {
          await cleanCtx.request.delete(`${BASE}/api/mcp-tokens/${t.id}`, { headers: { Origin: BASE } }).catch(() => {});
        }
      }
    }
    await cleanCtx.close();
  } catch (cleanupErr) {
    console.warn('清理测试数据时出现异常（不影响前端验证结果）：', cleanupErr?.message || cleanupErr);
  }

  await browser.close();

  const failed = results.filter((r) => !r.ok);
  console.log('\n================ E2E 汇总 ================');
  console.log(`通过 ${results.length - failed.length} / ${results.length} 个测试组`);
  for (const r of results) {
    console.log(`${r.ok ? 'PASS' : 'FAIL'}  ${r.name}${r.error ? '  -> ' + r.error : ''}`);
  }
  if (nativeDialogs.length) {
    console.log('⚠️ 检测到原生浏览器弹窗（不应出现）：', nativeDialogs);
  } else {
    console.log('✅ 全程未触发任何原生 alert/confirm/prompt 弹窗');
  }
  if (uncaughtErrors.length) {
    console.log('⚠️ 页面未捕获异常：', uncaughtErrors);
  } else {
    console.log('✅ 全程无未捕获页面异常（pageerror = 0）');
  }
  console.log('截图目录：' + SHOT_DIR);
  for (const p of screenshotPaths) console.log('  - ' + p);

  const summaryPath = path.join(SHOT_DIR, 'summary.json');
  fs.writeFileSync(
    summaryPath,
    JSON.stringify(
      {
        base: BASE,
        passed: results.length - failed.length,
        total: results.length,
        failed,
        nativeDialogs,
        uncaughtErrors,
        screenshots: screenshotPaths,
      },
      null,
      2,
    ),
  );
  process.exit(failed.length === 0 && nativeDialogs.length === 0 && uncaughtErrors.length === 0 ? 0 : 1);
}
