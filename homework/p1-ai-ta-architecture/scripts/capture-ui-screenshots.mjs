import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import { spawn, spawnSync } from 'node:child_process';
import { createRequire } from 'node:module';
import {
  SERVER_DIR,
  FRONTEND_DIR,
  LAB_DIR,
  FAQ_ITEMS,
  ingestAllCoursePDFs,
  createMockOpenAI,
  createMockAnthropic,
} from './course-corpus.mjs';

const FIG_DIR = path.join(LAB_DIR, 'figures');
const require = createRequire(`${FRONTEND_DIR}/package.json`);
const { chromium } = require('playwright');

fs.mkdirSync(FIG_DIR, { recursive: true });

function freePort() {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.unref();
    srv.on('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      srv.close(() => resolve(typeof addr === 'object' && addr ? addr.port : 0));
    });
  });
}

function killPidTree(pid) {
  if (!pid) return;
  try {
    spawnSync('taskkill', ['/PID', String(pid), '/T', '/F'], { stdio: 'ignore' });
  } catch {
    // ignore
  }
}

async function waitForHttp(url, checkFn, timeoutMs = 45_000) {
  const deadline = Date.now() + timeoutMs;
  let lastErr = '';
  while (Date.now() < deadline) {
    try {
      const res = await fetch(url);
      const text = await res.text();
      if (res.ok && (!checkFn || checkFn(text, res))) return text;
      lastErr = `HTTP ${res.status}: ${text.slice(0, 200)}`;
    } catch (err) {
      lastErr = err instanceof Error ? err.message : String(err);
    }
    await new Promise((r) => setTimeout(r, 250));
  }
  throw new Error(`Timed out waiting for ${url}: ${lastErr}`);
}

async function apiJson(url, options = {}) {
  const res = await fetch(url, {
    ...options,
    headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
  });
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  return { ok: res.ok, status: res.status, data, text };
}

const mockState = { chatMode: 'ok', embedMode: 'ok', openaiChatHits: 0, openaiEmbedHits: 0, anthropicChatHits: 0, mockBaselineHits: 0 };
const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'yanzhi-p1-shots-'));
let openaiSrv;
let mockBaselineSrv;
let anthropicSrv;
let serverProc;
let viteProc;
let browser;

try {
  const openaiPort = await freePort();
  const mockBaselinePort = await freePort();
  const anthropicPort = await freePort();
  const closedPort = await freePort();
  const apiPort = await freePort();
  const webPort = await freePort();

  openaiSrv = createMockOpenAI(mockState, { protocolTag: 'openai' });
  mockBaselineSrv = createMockOpenAI(mockState, { protocolTag: 'mock' });
  anthropicSrv = createMockAnthropic(mockState);
  await new Promise((r) => openaiSrv.listen(openaiPort, '127.0.0.1', r));
  await new Promise((r) => mockBaselineSrv.listen(mockBaselinePort, '127.0.0.1', r));
  await new Promise((r) => anthropicSrv.listen(anthropicPort, '127.0.0.1', r));

  const openaiUrl = `http://127.0.0.1:${openaiPort}`;
  const mockBaselineUrl = `http://127.0.0.1:${mockBaselinePort}`;
  const anthropicUrl = `http://127.0.0.1:${anthropicPort}`;
  const closedUrl = `http://127.0.0.1:${closedPort}`;
  const apiUrl = `http://127.0.0.1:${apiPort}`;
  const baseUrl = `http://127.0.0.1:${webPort}`;

  const binPath = path.join(tmpDir, 'p1lab.exe');
  const build = spawnSync('go', ['build', '-o', binPath, './cmd/p1lab'], { cwd: SERVER_DIR, encoding: 'utf8' });
  if (build.status !== 0) throw new Error(`go build p1lab failed:\n${build.stderr || build.stdout}`);

  serverProc = spawn(binPath, [], {
    cwd: SERVER_DIR,
    stdio: 'ignore',
    env: {
      ...process.env,
      HTTP_ADDR: `127.0.0.1:${apiPort}`,
      JWT_SECRET: crypto.randomBytes(32).toString('hex'),
      BCRYPT_COST: '4',
      FILES_ROOT: path.join(tmpDir, 'files'),
      P1_MODEL_TIMEOUT_MS: '1500',
      P1_RETRY_DELAYS_MS: '150,300',
    },
  });

  const viteBin = path.join(FRONTEND_DIR, 'node_modules', 'vite', 'bin', 'vite.js');
  viteProc = spawn(process.execPath, [viteBin, '--host', '127.0.0.1', '--port', String(webPort), '--strictPort'], {
    cwd: FRONTEND_DIR,
    stdio: 'ignore',
    env: { ...process.env, API_TARGET: apiUrl },
  });

  await waitForHttp(`${baseUrl}/api/v1/health`, (t) => t.includes('"status":"ok"'), 45_000);
  await waitForHttp(`${baseUrl}/login`, (t) => t.includes('<div id="app">'), 30_000);

  const adminLogin = await apiJson(`${baseUrl}/api/v1/auth/login`, {
    method: 'POST',
    body: JSON.stringify({ email: 'admin@course.edu.cn', password: 'AdminPass123' }),
  });
  assert.ok(adminLogin.ok, adminLogin.text);
  const adminHeaders = { Authorization: `Bearer ${adminLogin.data.access_token}` };

  // Generalized demo profiles ONLY — zero real API keys or private endpoints
  const cfgOpenAIChat = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: '主对话模型 · OpenAI 兼容协议',
      protocol: 'openai',
      base_url: openaiUrl,
      model_name: 'openai-compatible-chat',
      api_key: 'sk-demo-openai-a1b2',
      is_active: true,
    }),
  });
  assert.ok(cfgOpenAIChat.ok, cfgOpenAIChat.text);

  const cfgAnthropicChat = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: '备用对话模型 · Anthropic 协议',
      protocol: 'anthropic',
      base_url: anthropicUrl,
      model_name: 'anthropic-compatible-chat',
      api_key: 'sk-demo-anthropic-c3d4',
      is_active: false,
    }),
  });
  assert.ok(cfgAnthropicChat.ok, cfgAnthropicChat.text);

  const cfgMockChat = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: 'Mock LLM 对照端点 · 本地基线',
      protocol: 'openai',
      base_url: mockBaselineUrl,
      model_name: 'mock-llm-baseline',
      api_key: 'sk-demo-mock-m001',
      is_active: false,
    }),
  });
  assert.ok(cfgMockChat.ok, cfgMockChat.text);

  const cfgDeadChat = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: '故障模拟端点 · 服务断连',
      protocol: 'openai',
      base_url: closedUrl,
      model_name: 'fault-simulation-endpoint',
      api_key: 'sk-demo-fault-e5f6',
      is_active: false,
    }),
  });
  assert.ok(cfgDeadChat.ok, cfgDeadChat.text);

  const cfgEmbed = await apiJson(`${baseUrl}/api/v1/admin/model-configs/embedding`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: '向量检索模型 · 12D 课程索引',
      protocol: 'openai',
      base_url: openaiUrl,
      model_name: 'course-embedding-12d',
      api_key: 'sk-demo-embed-0001',
      dimension: 12,
      is_active: true,
    }),
  });
  assert.ok(cfgEmbed.ok, cfgEmbed.text);

  // Student account + ingest ALL 9 real Software Architecture PDFs
  await apiJson(`${baseUrl}/api/v1/auth/register`, {
    method: 'POST',
    body: JSON.stringify({ email: 'student@course.edu.cn', password: 'StudentPass123', name: '课程助教演示' }),
  });
  const stuLogin = await apiJson(`${baseUrl}/api/v1/auth/login`, {
    method: 'POST',
    body: JSON.stringify({ email: 'student@course.edu.cn', password: 'StudentPass123' }),
  });
  assert.ok(stuLogin.ok, stuLogin.text);
  const stuHeaders = { Authorization: `Bearer ${stuLogin.data.access_token}` };

  const kbRes = await apiJson(`${baseUrl}/api/v1/kbs`, {
    method: 'POST',
    headers: stuHeaders,
    body: JSON.stringify({ name: '《软件体系结构》课程资料库（全 9 讲）' }),
  });
  const kbId = kbRes.data.id;

  console.log('Uploading & indexing all 9 real Software Architecture PDFs...');
  const corpusStats = await ingestAllCoursePDFs(baseUrl, stuHeaders, kbId);
  console.log(`Ready: ${corpusStats.lectureCount} lectures, ${corpusStats.totalPages} pages, ${corpusStats.totalChunks} chunks, ${corpusStats.graphNodeCount} graph nodes / ${corpusStats.graphEdgeCount} edges`);

  // Pre-generate Course Wiki so WikiView & Deep Research have real wiki pages ready
  const wikiStart = await apiJson(`${baseUrl}/api/v1/kbs/${kbId}/wiki/generations`, {
    method: 'POST',
    headers: stuHeaders,
    body: '{}',
  });
  assert.ok(wikiStart.ok, wikiStart.text);
  let wikiGen = wikiStart.data;
  for (let w = 0; w < 60 && wikiGen.status === 'running'; w += 1) {
    await new Promise((r) => setTimeout(r, 150));
    const poll = await apiJson(`${baseUrl}/api/v1/kbs/${kbId}/wiki/generations/${wikiGen.id}`, { headers: stuHeaders });
    wikiGen = poll.data;
  }

  // Run one completed Deep Research task via API so ResearchView renders the full trace + answer
  const researchStart = await apiJson(`${baseUrl}/api/v1/research-tasks`, {
    method: 'POST',
    headers: stuHeaders,
    body: JSON.stringify({
      question: '对比课程第 3 课、第 5 课与第 9 课中质量属性、体系结构风格与 ATAM/SAAM 评估的内在联系',
      scope: { type: 'kb', kb_id: kbId },
    }),
  });
  assert.ok(researchStart.ok, researchStart.text);
  let researchTask = researchStart.data;
  for (let r = 0; r < 80 && researchTask.status === 'running'; r += 1) {
    await new Promise((res) => setTimeout(res, 150));
    const poll = await apiJson(`${baseUrl}/api/v1/research-tasks/${researchTask.id}`, { headers: stuHeaders });
    researchTask = poll.data;
  }

  browser = await chromium.launch({ headless: true });

  // Student context first (so model call logs accumulate for AdminLogsView!)
  const stuCtx = await browser.newContext({ viewport: { width: 1366, height: 768 }, deviceScaleFactor: 2 });
  const page = await stuCtx.newPage();
  await page.goto(`${baseUrl}/login`, { waitUntil: 'networkidle' });
  await page.locator('#email, input[type="email"]').fill('student@course.edu.cn');
  await page.locator('#password, input[type="password"]').fill('StudentPass123');
  await page.locator('form button[type="submit"]').click();
  await page.waitForFunction(() => !window.location.pathname.startsWith('/login'), null, { timeout: 15_000 });

  // 1) fig05: Course KB detail (ALL 9 real Software Architecture PDFs!)
  await page.goto(`${baseUrl}/kbs/${kbId}`, { waitUntil: 'networkidle' });
  await page.getByText('第09课：软件体系结构的评估（ATAM/SAAM）').waitFor({ state: 'visible', timeout: 15_000 });
  await page.waitForTimeout(300);
  await page.screenshot({ path: path.join(FIG_DIR, 'fig05-ui-course-kb.png'), fullPage: true });
  console.log('Captured fig05-ui-course-kb.png');

  // 2) fig07: QAView with OpenAI-compatible protocol active
  await page.goto(`${baseUrl}/qa?kbId=${kbId}`, { waitUntil: 'networkidle' });
  await page.getByTestId('qa-model-switcher').waitFor({ state: 'visible', timeout: 15_000 });
  // Verify merged avatar menu opens with all expected items, then close via Escape (keeping light theme)
  await page.getByTestId('user-avatar-menu-trigger').click();
  const avatarPopover = page.getByTestId('user-avatar-menu-popover');
  await avatarPopover.waitFor({ state: 'visible', timeout: 5_000 });
  for (const label of ['账号设置', '切换为深色模式', '知识库管理', '知识图谱', '退出登录']) {
    await avatarPopover.getByRole('menuitem', { name: label }).waitFor({ state: 'visible', timeout: 5_000 });
  }
  await page.keyboard.press('Escape');
  await avatarPopover.waitFor({ state: 'hidden', timeout: 5_000 });

  await page.locator('#qa-question').fill('分层体系结构、管道-过滤器与事件驱动风格有哪些特点？如何结合质量属性场景支撑可修改性？');
  await page.getByRole('button', { name: '发送提问' }).click();
  await page.getByRole('button', { name: '点赞' }).first().waitFor({ state: 'visible', timeout: 25_000 });
  await page.waitForTimeout(350);
  await page.screenshot({ path: path.join(FIG_DIR, 'fig07-ui-qa-openai.png') });
  console.log('Captured fig07-ui-qa-openai.png');

  // Hot-swap to Anthropic protocol directly via the inline composer model switcher!
  await page.goto(`${baseUrl}/qa?kbId=${kbId}`, { waitUntil: 'networkidle' });
  await page.getByTestId('qa-model-switcher').waitFor({ state: 'visible', timeout: 15_000 });
  await page.getByTestId('qa-model-switcher').click();
  const modelMenu = page.getByTestId('qa-model-menu');
  await modelMenu.waitFor({ state: 'visible', timeout: 5_000 });
  await modelMenu.getByRole('option', { name: /备用对话模型/ }).click();
  await modelMenu.waitFor({ state: 'hidden', timeout: 5_000 });
  await page.getByTestId('qa-model-switcher').getByText('Anthropic', { exact: true }).waitFor({ state: 'visible', timeout: 5_000 });

  // 3) fig08: QAView after hot-swap to Anthropic protocol via UI switcher
  await page.locator('#qa-question').fill('ATAM 与 SAAM 体系结构评估方法有何核心区别？效用树和权衡点起什么作用？');
  await page.getByRole('button', { name: '发送提问' }).click();
  await page.getByRole('button', { name: '点赞' }).first().waitFor({ state: 'visible', timeout: 25_000 });
  await page.waitForTimeout(350);
  await page.screenshot({ path: path.join(FIG_DIR, 'fig08-ui-qa-anthropic.png') });
  console.log('Captured fig08-ui-qa-anthropic.png');

  // 4) fig13: Interactive Course Knowledge Graph across all 9 lectures!
  await page.goto(`${baseUrl}/kbs/${kbId}/graph`, { waitUntil: 'networkidle' });
  await page.locator('svg circle').first().waitFor({ state: 'visible', timeout: 15_000 });
  await page.waitForTimeout(500);
  // Click the node group for "ATAM 权衡分析" so the right-hand entity & source-page inspector opens!
  const atamGroup = page.locator('svg g.graph-node, svg g[data-node-id], svg g').filter({ hasText: 'ATAM 权衡分析' }).last();
  if (await atamGroup.isVisible().catch(() => false)) {
    await atamGroup.click({ force: true });
    await page.waitForTimeout(600);
  }
  await page.screenshot({ path: path.join(FIG_DIR, 'fig13-ui-knowledge-graph.png') });
  console.log('Captured fig13-ui-knowledge-graph.png');

  // Switch back to OpenAI-compatible protocol for ReadingView side-by-side demo
  await apiJson(`${baseUrl}/api/v1/admin/model-configs/items/${cfgOpenAIChat.data.id}/activate`, {
    method: 'POST',
    headers: adminHeaders,
    body: '{}',
  });

  // 5) fig14: ReadingView (Extracted Lecture Slide Text + Streaming AI Explanation side-by-side!)
  const lesson9Doc = corpusStats.docs.find((d) => d.lessonNo === 9) || corpusStats.docs[0];
  const l9ChunksRes = await apiJson(`${baseUrl}/api/v1/documents/${lesson9Doc.id}/chunks?page=1&page_size=30`, { headers: stuHeaders });
  const l9Chunks = Array.isArray(l9ChunksRes.data?.items) ? l9ChunksRes.data.items : [];
  const atamChunk = l9Chunks.find((c) => /ATAM|效用树|敏感点/.test(c.text || '')) || l9Chunks[0];
  const targetReadingPage = atamChunk?.page_start || 1;
  await page.goto(`${baseUrl}/documents/${lesson9Doc.id}/reading?page=${targetReadingPage}`, { waitUntil: 'networkidle' });
  // Switch left pane to "抽取文本" so headless Chromium shows crisp extracted lecture text alongside live AI explanation
  const extractBtn = page.getByRole('button', { name: '抽取文本' });
  if (await extractBtn.isVisible().catch(() => false)) {
    await extractBtn.click();
  }
  await page.getByText('本页精读与导学').first().waitFor({ state: 'visible', timeout: 15_000 }).catch(() => {});
  await page.waitForTimeout(600);
  await page.screenshot({ path: path.join(FIG_DIR, 'fig14-ui-reading-pdf.png') });
  console.log('Captured fig14-ui-reading-pdf.png (page=' + targetReadingPage + ')');

  // 6) fig15: Course Wiki View (select Lesson 9 ATAM page to show rich evaluation wiki + cross-links)
  await page.goto(`${baseUrl}/kbs/${kbId}/wiki`, { waitUntil: 'networkidle' });
  await page.waitForTimeout(500);
  const wikiL9Btn = page.locator('main button', { hasText: '第09课' }).first();
  if (await wikiL9Btn.isVisible().catch(() => false)) {
    await wikiL9Btn.click();
    await page.waitForTimeout(500);
  }
  await page.screenshot({ path: path.join(FIG_DIR, 'fig15-ui-course-wiki.png') });
  console.log('Captured fig15-ui-course-wiki.png');

  // 7) fig16: Deep Research View (stay in light mode! select task inside main and capture full trace + synthesis)
  await page.goto(`${baseUrl}/research`, { waitUntil: 'networkidle' });
  await page.waitForTimeout(500);
  const historyBtn = page.locator('main button', { hasText: '对比课程第 3 课' }).first();
  if (await historyBtn.isVisible().catch(() => false)) {
    await historyBtn.click();
    await page.waitForTimeout(600);
  }
  await page.screenshot({ path: path.join(FIG_DIR, 'fig16-ui-deep-research.png'), fullPage: true });
  console.log('Captured fig16-ui-deep-research.png');

  // Inject HTTP 503 fault for fig09 & fig10
  mockState.chatMode = 'http_503';

  // 8) fig09: Fault degradation view showing preserved retrieval evidence + friendly Chinese notice
  await page.goto(`${baseUrl}/qa?kbId=${kbId}`, { waitUntil: 'networkidle' });
  await page.getByTestId('qa-model-switcher').waitFor({ state: 'visible', timeout: 15_000 });
  await page.locator('#qa-question').fill('什么是质量属性场景，上游模型不可用时系统如何降级？');
  await page.getByRole('button', { name: '发送提问' }).click();
  await page.getByText('模型服务暂时不可用，请稍后重试').first().waitFor({ state: 'visible', timeout: 15_000 });
  await page.waitForTimeout(300);
  await page.screenshot({ path: path.join(FIG_DIR, 'fig09-ui-qa-fault-degradation.png') });
  console.log('Captured fig09-ui-qa-fault-degradation.png');

  // 9) fig10: FAQ fast-path bypass while upstream chat model is still returning HTTP 503
  await page.goto(`${baseUrl}/qa?kbId=${kbId}`, { waitUntil: 'networkidle' });
  await page.getByTestId('qa-model-switcher').waitFor({ state: 'visible', timeout: 15_000 });
  await page.locator('#qa-question').fill(FAQ_ITEMS[0].question);
  await page.getByRole('button', { name: '发送提问' }).click();
  await page.getByText('来自 FAQ').first().waitFor({ state: 'visible', timeout: 15_000 });
  await page.waitForTimeout(300);
  await page.screenshot({ path: path.join(FIG_DIR, 'fig10-ui-qa-faq-bypass.png') });
  console.log('Captured fig10-ui-qa-faq-bypass.png');

  await stuCtx.close();

  // Admin context: fig06 (AdminModelsView) & fig17 (AdminLogsView - Model Calls!)
  const adminCtx = await browser.newContext({ viewport: { width: 1366, height: 768 }, deviceScaleFactor: 2 });
  const adminPage = await adminCtx.newPage();
  await adminPage.goto(`${baseUrl}/login`, { waitUntil: 'networkidle' });
  await adminPage.locator('#email, input[type="email"]').fill('admin@course.edu.cn');
  await adminPage.locator('#password, input[type="password"]').fill('AdminPass123');
  await adminPage.locator('form button[type="submit"]').click();
  await adminPage.waitForFunction(() => !window.location.pathname.startsWith('/login'), null, { timeout: 15_000 });

  // 10) fig06: AdminModelsView
  await adminPage.goto(`${baseUrl}/admin/models`, { waitUntil: 'networkidle' });
  await adminPage.getByText('主对话模型 · OpenAI 兼容协议').first().waitFor({ state: 'visible' });
  await adminPage.waitForTimeout(300);
  await adminPage.screenshot({ path: path.join(FIG_DIR, 'fig06-ui-admin-models.png'), fullPage: true });
  console.log('Captured fig06-ui-admin-models.png');

  // 11) fig17: AdminLogsView (switch filter to "模型调用" to showcase sanitized multi-protocol audit logs!)
  await adminPage.goto(`${baseUrl}/admin/logs`, { waitUntil: 'networkidle' });
  await adminPage.locator('#log-type').selectOption('model');
  await adminPage.locator('form button[type="submit"]').click();
  await adminPage.waitForTimeout(600);
  await adminPage.screenshot({ path: path.join(FIG_DIR, 'fig17-ui-admin-logs.png') });
  console.log('Captured fig17-ui-admin-logs.png');

  await adminCtx.close();
  console.log('Captured all 11 authentic UI screenshots to', FIG_DIR);
} finally {
  if (browser) await browser.close().catch(() => {});
  killPidTree(viteProc?.pid);
  killPidTree(serverProc?.pid);
  openaiSrv?.close();
  mockBaselineSrv?.close();
  anthropicSrv?.close();
  fs.rmSync(tmpDir, { recursive: true, force: true });
}
