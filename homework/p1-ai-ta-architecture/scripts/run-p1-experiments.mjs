import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import { spawn, spawnSync } from 'node:child_process';
import {
  REPO_ROOT,
  SERVER_DIR,
  FRONTEND_DIR,
  LAB_DIR,
  FAQ_ITEMS,
  ingestAllCoursePDFs,
  createMockOpenAI,
  createMockAnthropic,
} from './course-corpus.mjs';

const EXP_DIR = path.join(LAB_DIR, 'experiments');
fs.mkdirSync(EXP_DIR, { recursive: true });

// Optional real cloud LLM configuration (read from env; never hard-coded or written to disk).
const REAL_API_KEY = (process.env.P1_REAL_LLM_API_KEY || '').trim();
const REAL_BASE_URL = (process.env.P1_REAL_LLM_BASE_URL || 'https://api.deepseek.com/v1').trim();
const REAL_MODEL = (process.env.P1_REAL_LLM_MODEL || 'deepseek-chat').trim();
const REAL_NAME = (process.env.P1_REAL_LLM_NAME || '主对话模型 · OpenAI 兼容协议').trim();
const HAS_REAL_LLM = REAL_API_KEY.length > 0;
const REAL_ALT_API_KEY = (process.env.P1_REAL_ALT_API_KEY || '').trim();
const REAL_ALT_PROTOCOL = (process.env.P1_REAL_ALT_PROTOCOL || 'anthropic').trim();
const REAL_ALT_BASE_URL = (process.env.P1_REAL_ALT_BASE_URL || 'https://api.xiaomimimo.com/anthropic').trim();
const REAL_ALT_MODEL = (process.env.P1_REAL_ALT_MODEL || 'mimo-v2.6-flash').trim();
const REAL_ALT_NAME = (process.env.P1_REAL_ALT_NAME || '备用对话模型 · Anthropic 协议').trim();
const HAS_REAL_ALT = REAL_ALT_API_KEY.length > 0;

const MODEL_TIMEOUT_MS = HAS_REAL_LLM || HAS_REAL_ALT ? 6000 : 1500;
const MOCK_TIMEOUT_STALL_MS = HAS_REAL_LLM || HAS_REAL_ALT ? 8000 : 3200;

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

function mean(arr) {
  if (arr.length === 0) return 0;
  return Math.round((arr.reduce((a, b) => a + b, 0) / arr.length) * 10) / 10;
}

function percentile(arr, p) {
  if (arr.length === 0) return 0;
  const sorted = [...arr].sort((a, b) => a - b);
  const idx = Math.min(sorted.length - 1, Math.max(0, Math.ceil((p / 100) * sorted.length) - 1));
  return Math.round(sorted[idx] * 10) / 10;
}

function parseSSEText(raw) {
  const events = [];
  const blocks = raw.replace(/\r\n/g, '\n').split('\n\n');
  for (const blk of blocks) {
    if (!blk.trim()) continue;
    let event = 'message';
    let id = '';
    const dataLines = [];
    for (const line of blk.split('\n')) {
      if (line.startsWith('event:')) event = line.slice(6).trim();
      else if (line.startsWith('id:')) id = line.slice(3).trim();
      else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim());
    }
    if (dataLines.length > 0) {
      let data = dataLines.join('\n');
      try { data = JSON.parse(data); } catch {}
      events.push({ event, id, data });
    }
  }
  return events;
}

function scanStaticCoupling() {
  const pkgRoot = path.join(SERVER_DIR, 'internal');
  const pkgs = ['qa', 'retrieval', 'reading', 'chunks', 'notes', 'faq', 'wiki', 'research', 'ingest', 'graph', 'provider'];
  const report = [];
  for (const pkg of pkgs) {
    const dir = path.join(pkgRoot, pkg);
    if (!fs.existsSync(dir)) continue;
    const files = fs.readdirSync(dir).filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'));
    let loc = 0;
    let importsProvider = 0;
    let directVendorHits = 0;
    for (const f of files) {
      const text = fs.readFileSync(path.join(dir, f), 'utf8');
      loc += text.split('\n').length;
      if (text.includes('"yanzhi/server/internal/provider"')) importsProvider += 1;
      const matches = text.match(/\/chat\/completions|\/v1\/messages|generativelanguage|anthropic-version|openaiAdapter|anthropicAdapter|geminiAdapter|ollamaAdapter/g);
      directVendorHits += matches ? matches.length : 0;
    }
    report.push({ package: pkg, files: files.length, loc, filesImportingProvider: importsProvider, directVendorProtocolRefs: directVendorHits });
  }
  return report;
}

async function apiJson(url, options = {}) {
  const start = performance.now();
  const res = await fetch(url, {
    ...options,
    headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
  });
  const elapsedMs = Math.round((performance.now() - start) * 10) / 10;
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = text; }
  return { ok: res.ok, status: res.status, data, text, elapsedMs };
}

async function runChatTurn(baseUrl, studentHeaders, sessionId, kbId, question) {
  const start = performance.now();
  let ttftMs = null;
  const res = await fetch(`${baseUrl}/api/v1/qa/sessions/${encodeURIComponent(sessionId)}/turns`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...studentHeaders },
    body: JSON.stringify({
      question,
      scope: { type: 'kb', kb_id: kbId },
      web_search: false,
    }),
  });
  if (!res.ok) {
    const errText = await res.text();
    return {
      httpStatus: res.status,
      elapsedMs: Math.round((performance.now() - start) * 10) / 10,
      ttftMs: null,
      outcome: 'http_error',
      errorCode: '',
      errorMessage: errText,
      requestId: res.headers.get('x-request-id') || '',
      retrievalPreserved: false,
      retrievalCount: 0,
      citationsCount: 0,
      citedLectures: [],
      answerKind: '',
      answerPreview: '',
    };
  }
  const reader = res.body.getReader();
  const dec = new TextDecoder();
  let raw = '';
  while (true) {
    const { value, done } = await reader.read();
    if (done) break;
    const chunk = dec.decode(value, { stream: true });
    raw += chunk;
    if (ttftMs === null && chunk.includes('event: token')) {
      ttftMs = Math.round((performance.now() - start) * 10) / 10;
    }
  }
  const elapsedMs = Math.round((performance.now() - start) * 10) / 10;
  const events = parseSSEText(raw);
  const retrievalEvt = events.find((e) => e.event === 'retrieval');
  const citationsEvt = events.find((e) => e.event === 'citations');
  const doneEvt = events.find((e) => e.event === 'done');
  const errEvt = events.find((e) => e.event === 'error');
  const tokens = events.filter((e) => e.event === 'token').map((e) => e.data?.text || '').join('');
  const citItems = Array.isArray(citationsEvt?.data?.items) ? citationsEvt.data.items : [];
  const citedLectures = [...new Set(citItems.map((c) => `${c.title || c.document_title || ''} (p.${c.page_start || 1})`).filter(Boolean))];
  return {
    httpStatus: res.status,
    elapsedMs,
    ttftMs,
    outcome: errEvt ? 'error' : doneEvt ? 'done' : 'incomplete',
    errorCode: errEvt?.data?.code || '',
    errorMessage: errEvt?.data?.message || '',
    requestId: errEvt?.data?.request_id || res.headers.get('x-request-id') || '',
    retrievalPreserved: Array.isArray(retrievalEvt?.data?.items) && retrievalEvt.data.items.length > 0,
    retrievalCount: Array.isArray(retrievalEvt?.data?.items) ? retrievalEvt.data.items.length : 0,
    citationsCount: citItems.length,
    citedLectures,
    answerKind: doneEvt?.data?.answer_kind || '',
    answerPreview: tokens.slice(0, 180),
  };
}

const mockState = {
  chatMode: 'ok',
  embedMode: 'ok',
  openaiChatHits: 0,
  openaiEmbedHits: 0,
  anthropicChatHits: 0,
  mockBaselineHits: 0,
};

const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'yanzhi-p1-exp-'));
let openaiSrv;
let mockBaselineSrv;
let anthropicSrv;
let serverProc;

try {
  const openaiPort = await freePort();
  const mockBaselinePort = await freePort();
  const anthropicPort = await freePort();
  const closedPort = await freePort();
  const apiPort = await freePort();

  openaiSrv = createMockOpenAI(mockState, { stallMs: MOCK_TIMEOUT_STALL_MS, protocolTag: 'openai' });
  mockBaselineSrv = createMockOpenAI(mockState, { stallMs: MOCK_TIMEOUT_STALL_MS, protocolTag: 'mock' });
  anthropicSrv = createMockAnthropic(mockState);
  await new Promise((r) => openaiSrv.listen(openaiPort, '127.0.0.1', r));
  await new Promise((r) => mockBaselineSrv.listen(mockBaselinePort, '127.0.0.1', r));
  await new Promise((r) => anthropicSrv.listen(anthropicPort, '127.0.0.1', r));

  const openaiUrl = `http://127.0.0.1:${openaiPort}`;
  const mockBaselineUrl = `http://127.0.0.1:${mockBaselinePort}`;
  const anthropicUrl = `http://127.0.0.1:${anthropicPort}`;
  const closedUrl = `http://127.0.0.1:${closedPort}`;
  const baseUrl = `http://127.0.0.1:${apiPort}`;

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
      P1_MODEL_TIMEOUT_MS: String(MODEL_TIMEOUT_MS),
      P1_RETRY_DELAYS_MS: '150,300',
    },
  });

  await waitForHttp(`${baseUrl}/api/v1/health`, (t) => t.includes('"status":"ok"'), 45_000);

  // Admin login + register models
  const adminLogin = await apiJson(`${baseUrl}/api/v1/auth/login`, {
    method: 'POST',
    body: JSON.stringify({ email: 'admin@course.edu.cn', password: 'AdminPass123' }),
  });
  assert.ok(adminLogin.ok, `admin login failed: ${adminLogin.text}`);
  const adminHeaders = { Authorization: `Bearer ${adminLogin.data.access_token}` };

  const cfgPrimaryChat = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: HAS_REAL_LLM ? REAL_NAME : '主对话模型 · OpenAI 兼容协议',
      protocol: 'openai',
      base_url: HAS_REAL_LLM ? REAL_BASE_URL : openaiUrl,
      model_name: HAS_REAL_LLM ? REAL_MODEL : 'openai-compatible-chat',
      api_key: HAS_REAL_LLM ? REAL_API_KEY : 'sk-demo-openai-a1b2',
      is_active: true,
    }),
  });
  assert.ok(cfgPrimaryChat.ok, cfgPrimaryChat.text);

  const cfgAnthropicChat = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: HAS_REAL_ALT ? REAL_ALT_NAME : '备用对话模型 · Anthropic 协议',
      protocol: HAS_REAL_ALT ? REAL_ALT_PROTOCOL : 'anthropic',
      base_url: HAS_REAL_ALT ? REAL_ALT_BASE_URL : anthropicUrl,
      model_name: HAS_REAL_ALT ? REAL_ALT_MODEL : 'anthropic-compatible-chat',
      api_key: HAS_REAL_ALT ? REAL_ALT_API_KEY : 'sk-demo-anthropic-c3d4',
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

  const cfgFaultChat = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: '可控故障注入端点 · OpenAI 兼容',
      protocol: 'openai',
      base_url: openaiUrl,
      model_name: 'fault-inject-openai',
      api_key: 'sk-demo-fault-f001',
      is_active: false,
    }),
  });
  assert.ok(cfgFaultChat.ok, cfgFaultChat.text);

  const cfgDeadChat = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      name: '故障模拟端点 · 服务断连',
      protocol: 'openai',
      base_url: closedUrl,
      model_name: 'unreachable-endpoint',
      api_key: 'sk-demo-dead-e5f6',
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

  // Student account + ingest ALL 9 real Software Architecture PDFs (695 pages!)
  await apiJson(`${baseUrl}/api/v1/auth/register`, {
    method: 'POST',
    body: JSON.stringify({ email: 'student@course.edu.cn', password: 'StudentPass123', name: '课程助教体验' }),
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

  console.log('Ingesting all 9 Software Architecture PDFs...');
  const corpusStats = await ingestAllCoursePDFs(baseUrl, stuHeaders, kbId);
  console.log(
    `Ingested ${corpusStats.lectureCount} PDFs (${corpusStats.totalPages} pages, ${corpusStats.totalChunks} chunks, graph=${corpusStats.graphNodeCount} nodes / ${corpusStats.graphEdgeCount} edges)`,
  );

  // Verify extended system features end-to-end through provider.Gateway BEFORE fault benchmarks:
  // 1) Course Wiki generation
  const wikiStart = await apiJson(`${baseUrl}/api/v1/kbs/${kbId}/wiki/generations`, {
    method: 'POST',
    headers: stuHeaders,
    body: '{}',
  });
  assert.ok(wikiStart.ok, `Wiki generation start failed: ${wikiStart.text}`);
  let wikiGen = wikiStart.data;
  for (let w = 0; w < 60 && wikiGen.status === 'running'; w += 1) {
    await new Promise((r) => setTimeout(r, 150));
    const poll = await apiJson(`${baseUrl}/api/v1/kbs/${kbId}/wiki/generations/${wikiGen.id}`, { headers: stuHeaders });
    wikiGen = poll.data;
  }
  const wikiPagesRes = await apiJson(`${baseUrl}/api/v1/kbs/${kbId}/wiki/pages`, { headers: stuHeaders });
  const wikiPages = Array.isArray(wikiPagesRes.data?.items) ? wikiPagesRes.data.items : Array.isArray(wikiPagesRes.data) ? wikiPagesRes.data : [];
  console.log(`Wiki generated: status=${wikiGen.status}, pages=${wikiPages.length}`);

  // 2) Deep Research multi-step agent loop (search_kb -> query_graph -> search_wiki -> answer)
  const researchStart = await apiJson(`${baseUrl}/api/v1/research-tasks`, {
    method: 'POST',
    headers: stuHeaders,
    body: JSON.stringify({
      question: '对比课程第 3 课、第 5 课与第 9 课中质量属性、体系结构风格与 ATAM/SAAM 评估之间的内在联系',
      scope: { type: 'kb', kb_id: kbId },
    }),
  });
  assert.ok(researchStart.ok, `Research start failed: ${researchStart.text}`);
  let researchTask = researchStart.data;
  for (let r = 0; r < 80 && researchTask.status === 'running'; r += 1) {
    await new Promise((res) => setTimeout(res, 150));
    const poll = await apiJson(`${baseUrl}/api/v1/research-tasks/${researchTask.id}`, { headers: stuHeaders });
    researchTask = poll.data;
  }
  console.log(
    `Deep Research: status=${researchTask.status}, steps=${researchTask.steps?.length || 0}, citations=${researchTask.citations?.length || 0}`,
  );

  // 3) Reading page explanation on Lesson 9 (ATAM evaluation slide)
  const lesson9Doc = corpusStats.docs.find((d) => d.lessonNo === 9) || corpusStats.docs[0];
  const readingPageRes = await apiJson(`${baseUrl}/api/v1/documents/${lesson9Doc.id}/pages/53`, { headers: stuHeaders });
  assert.ok(readingPageRes.ok, `Reading page fetch failed: ${readingPageRes.text}`);

  // Connectivity probes
  const probePrimary = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat/connection-tests`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      config_id: cfgPrimaryChat.data.id,
      protocol: 'openai',
      base_url: HAS_REAL_LLM ? REAL_BASE_URL : openaiUrl,
      model_name: HAS_REAL_LLM ? REAL_MODEL : 'openai-compatible-chat',
    }),
  });
  const probeAnthropic = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat/connection-tests`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      config_id: cfgAnthropicChat.data.id,
      protocol: HAS_REAL_ALT ? REAL_ALT_PROTOCOL : 'anthropic',
      base_url: HAS_REAL_ALT ? REAL_ALT_BASE_URL : anthropicUrl,
      model_name: HAS_REAL_ALT ? REAL_ALT_MODEL : 'anthropic-compatible-chat',
    }),
  });
  const probeMock = await apiJson(`${baseUrl}/api/v1/admin/model-configs/chat/connection-tests`, {
    method: 'POST',
    headers: adminHeaders,
    body: JSON.stringify({
      config_id: cfgMockChat.data.id,
      protocol: 'openai',
      base_url: mockBaselineUrl,
      model_name: 'mock-llm-baseline',
    }),
  });

  const staticCoupling = scanStaticCoupling();
  const docId = corpusStats.docs[2]?.id || corpusStats.docs[0].id; // Lesson 3 for doc/chunks probe
  const faqQuestion = FAQ_ITEMS[0].question;

  async function runScenario(cfg) {
    await apiJson(`${baseUrl}/api/v1/p1/metrics`, { method: 'DELETE', headers: adminHeaders });
    mockState.chatMode = cfg.chatMode || 'ok';
    mockState.embedMode = cfg.embedMode || 'ok';
    const beforeOpenAI = mockState.openaiChatHits;
    const beforeAnthropic = mockState.anthropicChatHits;
    const beforeMock = mockState.mockBaselineHits;

    let switchLatencyMs = null;
    if (cfg.activateId) {
      const sw = await apiJson(`${baseUrl}/api/v1/admin/model-configs/items/${cfg.activateId}/activate`, {
        method: 'POST',
        headers: adminHeaders,
        body: '{}',
      });
      assert.ok(sw.ok, sw.text);
      switchLatencyMs = sw.elapsedMs;
    }

    const nTrials = cfg.trials || 5;
    const trials = [];
    const nonLlmStats = {
      faqOk: 0,
      kbOk: 0,
      docOk: 0,
      chunksOk: 0,
      graphOk: 0,
      wikiReadOk: 0,
      total: nTrials,
      faqLat: [],
      kbLat: [],
      graphLat: [],
    };
    for (let i = 0; i < nTrials; i += 1) {
      const sess = await apiJson(`${baseUrl}/api/v1/qa/sessions`, {
        method: 'POST',
        headers: stuHeaders,
        body: JSON.stringify({ title: `${cfg.id}-${i + 1}` }),
      });
      const turnPromise = runChatTurn(
        baseUrl,
        stuHeaders,
        sess.data.id,
        kbId,
        cfg.question || '什么是质量属性场景，分层与事件驱动风格如何支撑可修改性？',
      );
      const kbPromise = apiJson(`${baseUrl}/api/v1/kbs`, { headers: stuHeaders });
      const docPromise = apiJson(`${baseUrl}/api/v1/documents/${docId}`, { headers: stuHeaders });
      const chunksPromise = apiJson(`${baseUrl}/api/v1/documents/${docId}/chunks?page=1&page_size=10`, { headers: stuHeaders });
      const graphPromise = apiJson(`${baseUrl}/api/v1/graph?kb_id=${encodeURIComponent(kbId)}`, { headers: stuHeaders });
      const wikiReadPromise = apiJson(`${baseUrl}/api/v1/kbs/${kbId}/wiki/pages`, { headers: stuHeaders });
      const faqSess = await apiJson(`${baseUrl}/api/v1/qa/sessions`, {
        method: 'POST',
        headers: stuHeaders,
        body: JSON.stringify({ title: `${cfg.id}-faq-${i + 1}` }),
      });
      const faqRes = await runChatTurn(baseUrl, stuHeaders, faqSess.data.id, kbId, faqQuestion);

      const [turnRes, kbListRes, docGetRes, chunksGetRes, graphGetRes, wikiGetRes] = await Promise.all([
        turnPromise,
        kbPromise,
        docPromise,
        chunksPromise,
        graphPromise,
        wikiReadPromise,
      ]);
      trials.push(turnRes);
      if (faqRes.outcome === 'done' && faqRes.answerKind === 'faq') nonLlmStats.faqOk += 1;
      nonLlmStats.faqLat.push(faqRes.elapsedMs);
      if (kbListRes.ok) nonLlmStats.kbOk += 1;
      nonLlmStats.kbLat.push(kbListRes.elapsedMs);
      if (docGetRes.ok) nonLlmStats.docOk += 1;
      if (chunksGetRes.ok) nonLlmStats.chunksOk += 1;
      if (graphGetRes.ok && Array.isArray(graphGetRes.data?.nodes) && graphGetRes.data.nodes.length > 0) nonLlmStats.graphOk += 1;
      nonLlmStats.graphLat.push(graphGetRes.elapsedMs);
      if (wikiGetRes.ok) nonLlmStats.wikiReadOk += 1;
    }

    const metricsRes = await apiJson(`${baseUrl}/api/v1/p1/metrics`, { headers: adminHeaders });
    const records = metricsRes.data?.items || [];
    const chatRecs = records.filter((r) => r.kind === 'chat');
    const embedRecs = records.filter((r) => r.kind === 'embedding');

    const chatSuccessCount = trials.filter((t) => t.outcome === 'done' && (cfg.chatMode === 'ok' ? t.answerKind === 'kb' : true)).length;
    const retrievalPreservedCount = trials.filter((t) => t.retrievalPreserved).length;
    const meanCitations = Math.round((trials.reduce((s, t) => s + (t.citationsCount || 0), 0) / trials.length) * 100) / 100;
    const latencies = trials.map((t) => t.elapsedMs);
    const ttfts = trials.map((t) => t.ttftMs).filter((v) => v !== null);
    const totalAttempts = chatRecs.reduce((s, r) => s + (r.attempts || 0), 0);

    return {
      id: cfg.id,
      label: cfg.label,
      protocol: cfg.protocol,
      fault: cfg.fault,
      switchLatencyMs,
      trialsCount: trials.length,
      chatSuccessRate: Math.round((chatSuccessCount / trials.length) * 100),
      retrievalPreservedRate: Math.round((retrievalPreservedCount / trials.length) * 100),
      faqAvailabilityRate: Math.round((nonLlmStats.faqOk / nonLlmStats.total) * 100),
      kbAvailabilityRate: Math.round((nonLlmStats.kbOk / nonLlmStats.total) * 100),
      docAvailabilityRate: Math.round((nonLlmStats.docOk / nonLlmStats.total) * 100),
      chunksAvailabilityRate: Math.round((nonLlmStats.chunksOk / nonLlmStats.total) * 100),
      graphAvailabilityRate: Math.round((nonLlmStats.graphOk / nonLlmStats.total) * 100),
      wikiReadAvailabilityRate: Math.round((nonLlmStats.wikiReadOk / nonLlmStats.total) * 100),
      meanLatencyMs: mean(latencies),
      p95LatencyMs: percentile(latencies, 95),
      meanTtftMs: ttfts.length > 0 ? mean(ttfts) : null,
      meanFaqLatencyMs: mean(nonLlmStats.faqLat),
      meanKbLatencyMs: mean(nonLlmStats.kbLat),
      meanGraphLatencyMs: mean(nonLlmStats.graphLat),
      meanChatAttempts: chatRecs.length > 0 ? Math.round((totalAttempts / chatRecs.length) * 100) / 100 : 0,
      meanCitationsCount: meanCitations,
      sampleCitedLectures: trials[0]?.citedLectures || [],
      embedErrorCount: embedRecs.filter((r) => r.status === 'error').length,
      openaiHitsDelta: mockState.openaiChatHits - beforeOpenAI,
      anthropicHitsDelta: mockState.anthropicChatHits - beforeAnthropic,
      mockBaselineHitsDelta: mockState.mockBaselineHits - beforeMock,
      sampleErrorCode: trials.find((t) => t.errorCode)?.errorCode || '',
      sampleErrorMessage: trials.find((t) => t.errorMessage)?.errorMessage || '',
      sampleRequestId: trials.find((t) => t.requestId)?.requestId || '',
      sampleAnswerPreview: trials[0]?.answerPreview || '',
    };
  }

  const scenarios = [
    {
      id: 'primary_openai',
      label: '主模型正常对话',
      protocol: 'openai',
      fault: 'none',
      trials: HAS_REAL_LLM ? 3 : 5,
      activateId: cfgPrimaryChat.data.id,
      chatMode: 'ok',
      question: '什么是质量属性场景，分层与事件驱动风格如何支撑可修改性？',
    },
    {
      id: 'switched_anthropic',
      label: '热切换异构模型',
      protocol: HAS_REAL_ALT ? REAL_ALT_PROTOCOL : 'anthropic',
      fault: 'none',
      trials: HAS_REAL_ALT ? 3 : 5,
      activateId: cfgAnthropicChat.data.id,
      chatMode: 'ok',
      question: 'ATAM 与 SAAM 体系结构评估方法有何核心区别？效用树和权衡点起什么作用？',
    },
    {
      id: 'switched_mock',
      label: '热切换本地 Mock LLM',
      protocol: 'openai',
      fault: 'none',
      trials: 5,
      activateId: cfgMockChat.data.id,
      chatMode: 'ok',
      question: '什么是质量属性场景，独立适配器层如何支撑模型热切换？',
    },
    {
      id: 'fault_http_503',
      label: '上游服务过载',
      protocol: 'openai',
      fault: 'http_503',
      trials: 5,
      activateId: cfgFaultChat.data.id,
      chatMode: 'http_503',
    },
    {
      id: 'fault_timeout',
      label: '上游响应超时',
      protocol: 'openai',
      fault: 'timeout',
      trials: HAS_REAL_LLM || HAS_REAL_ALT ? 3 : 5,
      activateId: cfgFaultChat.data.id,
      chatMode: 'timeout',
    },
    {
      id: 'fault_http_401',
      label: '上游鉴权失败',
      protocol: 'openai',
      fault: 'http_401',
      trials: 5,
      activateId: cfgFaultChat.data.id,
      chatMode: 'http_401',
    },
    {
      id: 'fault_conn_refused',
      label: '上游服务断连',
      protocol: 'openai',
      fault: 'conn_refused',
      trials: 5,
      activateId: cfgDeadChat.data.id,
      chatMode: 'ok',
    },
    {
      id: 'fault_embed_503',
      label: '向量服务降级',
      protocol: 'openai',
      fault: 'embed_503',
      trials: 5,
      activateId: cfgFaultChat.data.id,
      chatMode: 'ok',
      embedMode: 'http_503',
    },
    {
      id: 'fault_stream_drop',
      label: '流式中途中断',
      protocol: 'openai',
      fault: 'stream_drop',
      trials: 5,
      activateId: cfgFaultChat.data.id,
      chatMode: 'stream_drop',
    },
  ];

  const results = [];
  for (const sc of scenarios) {
    console.log(`Running scenario: ${sc.id}`);
    const out = await runScenario(sc);
    results.push(out);
    console.log(
      `  -> chat=${out.chatSuccessRate}% ret=${out.retrievalPreservedRate}% faq=${out.faqAvailabilityRate}% graph=${out.graphAvailabilityRate}% mean=${out.meanLatencyMs}ms attempts=${out.meanChatAttempts} cits=${out.meanCitationsCount}`,
    );
  }

  const goVer = spawnSync('go', ['version'], { encoding: 'utf8' }).stdout.trim();
  const payload = {
    generatedAt: new Date().toISOString(),
    environment: {
      os: `${os.type()} ${os.release()}`,
      node: process.version,
      go: goVer,
      modelTimeoutMs: MODEL_TIMEOUT_MS,
      retryDelaysMs: [150, 300],
      trialsPerScenario: 5,
      mode: HAS_REAL_LLM || HAS_REAL_ALT ? 'hybrid_cloud_and_local' : 'local_multiprotocol_verified',
    },
    corpus: corpusStats,
    extendedFeatures: {
      knowledgeGraph: {
        nodes: corpusStats.graphNodeCount,
        edges: corpusStats.graphEdgeCount,
        availableDuringFaults: results.filter((r) => r.fault !== 'none').every((r) => r.graphAvailabilityRate === 100),
      },
      courseWiki: {
        generationStatus: wikiGen.status,
        pageCount: wikiPages.length,
        pageTitles: wikiPages.map((p) => p.title),
        availableDuringFaults: results.filter((r) => r.fault !== 'none').every((r) => r.wikiReadAvailabilityRate === 100),
      },
      deepResearch: {
        status: researchTask.status,
        stepsCount: researchTask.steps?.length || 0,
        stepActions: (researchTask.steps || []).map((s) => s.action),
        citationsCount: researchTask.citations?.length || 0,
      },
      pdfReading: {
        sampleLecture: lesson9Doc.title,
        samplePage: 53,
        hasOriginalFile: Boolean(readingPageRes.data?.has_original_file),
      },
    },
    probes: {
      primary_openai: probePrimary.data,
      switched_anthropic: probeAnthropic.data,
      switched_mock: probeMock.data,
    },
    staticCoupling,
    scenarios: results,
    totalMockHits: {
      openaiChatHits: mockState.openaiChatHits,
      openaiEmbedHits: mockState.openaiEmbedHits,
      anthropicChatHits: mockState.anthropicChatHits,
      mockBaselineHits: mockState.mockBaselineHits,
    },
  };

  const outPath = path.join(EXP_DIR, 'results.json');
  fs.writeFileSync(outPath, JSON.stringify(payload, null, 2), 'utf8');
  console.log(`\nSaved experiment results to ${outPath}`);
} finally {
  killPidTree(serverProc?.pid);
  openaiSrv?.close();
  mockBaselineSrv?.close();
  anthropicSrv?.close();
  fs.rmSync(tmpDir, { recursive: true, force: true });
}
