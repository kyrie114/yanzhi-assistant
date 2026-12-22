import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import assert from 'node:assert/strict';

export const REPO_ROOT = 'D:/develop/py_code/yanzhi-assistant';
export const SERVER_DIR = path.join(REPO_ROOT, 'server');
export const FRONTEND_DIR = path.join(REPO_ROOT, 'frontend');
export const LAB_DIR = path.join(REPO_ROOT, 'homework', 'p1-ai-ta-architecture');
export const LECTURES_JSON = path.join(LAB_DIR, 'course-materials', 'lectures.json');

export const FAQ_ITEMS = [
  {
    question: '软件体系结构大作业的评分标准是什么',
    answer:
      '课程大作业满分 100 分：系统需求与质量属性 15 分，体系结构设计与模型 20 分，架构决策与权衡分析 20 分，可运行模型与源代码 15 分，系统评估与实验 15 分，设计报告与论文联系 10 分，现场答辩与团队贡献 5 分。',
  },
  {
    question: '质量属性场景包含哪六个组成部分',
    answer:
      '依据《软件体系结构》课程第 9 课与 Bass 教材定义，质量属性场景（QAS）由六个标准要素构成：刺激源（Source of Stimulus）、刺激（Stimulus）、环境（Environment）、制品（Artifact）、响应（Response）以及响应度量（Response Measure）。',
  },
];

export function loadCourseCorpus() {
  if (!fs.existsSync(LECTURES_JSON)) {
    throw new Error(`Missing extracted lectures.json: ${LECTURES_JSON}`);
  }
  return JSON.parse(fs.readFileSync(LECTURES_JSON, 'utf8'));
}

export function deterministicEmbedding(text) {
  const s = String(text || '');
  const dims = [
    /(课程概述|软件危机|构件|连接件|复用|shaw|garlan)/i,
    /(mda|cim|pim|psm|模型驱动|omg)/i,
    /(软件质量|iso|质量模型|可靠性|易用性|效率)/i,
    /(建模|4\+1|kruchten|uml|视图|逻辑视图|进程视图|开发视图|物理视图)/i,
    /(体系结构风格|分层|管道|过滤器|事件|隐式调用|黑板|c\/s|b\/s|c2)/i,
    /(adl|描述语言|形式化|acme|unicon|语法|语义)/i,
    /(动态软件体系结构|dynamic wright|重配置|configuror|接触点)/i,
    /(absd|基于体系结构的软件开发|mvc|设计模式|演化|原型)/i,
    /(评估|atam|saam|效用树|敏感点|权衡点|风险点|刺激源|响应度量)/i,
    /(质量属性|可用性|可修改性|性能|安全性|可测试性|可演化性)/i,
    /(适配器|端口|网关|解耦|热切换|协议|openai|anthropic|llm)/i,
    /(降级|熔断|重试|超时|故障隔离|faq|评分|大作业)/i,
  ];
  const vec = dims.map((re) => (re.test(s) ? 1.0 : 0.08));
  const norm = Math.sqrt(vec.reduce((sum, v) => sum + v * v, 0)) || 1;
  return vec.map((v) => Math.round((v / norm) * 10000) / 10000);
}

export async function ingestAllCoursePDFs(baseUrl, authHeaders, kbId) {
  const corpus = loadCourseCorpus();
  const docs = [];
  let totalChunks = 0;
  let totalGraphNodes = 0;
  let totalGraphEdges = 0;

  for (const lec of corpus.lectures) {
    const pdfBuf = fs.readFileSync(lec.pdf_path);
    const form = new FormData();
    form.append('file', new Blob([pdfBuf], { type: 'application/pdf' }), lec.filename);
    form.append('title', lec.title);
    form.append('authors', JSON.stringify(lec.authors));
    form.append('year', String(lec.year));
    form.append('venue', '《软件体系结构》课程讲义');

    const upRes = await fetch(`${baseUrl}/api/v1/kbs/${kbId}/imports`, {
      method: 'POST',
      headers: authHeaders,
      body: form,
    });
    const upText = await upRes.text();
    assert.ok(upRes.ok, `Upload PDF ${lec.filename} failed (${upRes.status}): ${upText}`);
    const doc = JSON.parse(upText);

    const seedRes = await fetch(`${baseUrl}/api/v1/p1/documents/${doc.id}/seed-pages`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...authHeaders,
      },
      body: JSON.stringify({ pages: lec.pages }),
    });
    const seedText = await seedRes.text();
    assert.ok(seedRes.ok, `Seed pages for ${lec.filename} failed (${seedRes.status}): ${seedText}`);
    const seed = JSON.parse(seedText);

    totalChunks += seed.chunk_count || 0;
    totalGraphNodes = Math.max(totalGraphNodes, seed.graph_nodes || 0);
    totalGraphEdges += seed.graph_edges || 0;
    docs.push({
      lessonNo: lec.lesson_no,
      id: doc.id,
      title: lec.title,
      filename: lec.filename,
      pageCount: lec.page_count,
      charCount: lec.char_count,
      sizeBytes: lec.size_bytes,
      chunkCount: seed.chunk_count,
      parentCount: seed.parent_count,
    });
  }

  for (const item of FAQ_ITEMS) {
    const faqRes = await fetch(`${baseUrl}/api/v1/kbs/${kbId}/faqs`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...authHeaders },
      body: JSON.stringify(item),
    });
    assert.ok(faqRes.ok, `Seed FAQ failed: ${await faqRes.text()}`);
  }

  // Query final deduplicated graph view
  const graphRes = await fetch(`${baseUrl}/api/v1/graph?kb_id=${encodeURIComponent(kbId)}`, {
    headers: authHeaders,
  });
  const graphData = graphRes.ok ? await graphRes.json() : { nodes: [], edges: [] };

  return {
    lectureCount: docs.length,
    totalPages: corpus.total_pages,
    totalChars: corpus.total_chars,
    totalChunks,
    graphNodeCount: Array.isArray(graphData.nodes) ? graphData.nodes.length : 0,
    graphEdgeCount: Array.isArray(graphData.edges) ? graphData.edges.length : 0,
    docs,
  };
}

function extractCandidateTags(text) {
  const tags = [];
  const re = /\[\[(c\d+)\]\]|\[(c\d+)(?:\s*\||\])/g;
  let m;
  while ((m = re.exec(text)) !== null) {
    const tag = m[1] || m[2];
    if (tag && !tags.includes(tag)) tags.push(tag);
  }
  if (tags.length === 0) return ['c1'];
  return tags;
}

function buildSmartReply(systemPrompt, userPrompt, protocolTag) {
  const combined = `${systemPrompt || ''}\n${userPrompt || ''}`;

  // 1) Deep Research planner (must return strict JSON action)
  if (combined.includes('深度查阅') && combined.includes('"action"')) {
    const stepMatch = combined.match(/已执行\s*(\d+)\s*\/\s*(\d+)\s*步/);
    const stepPos = stepMatch ? Number(stepMatch[1]) : 1;
    if (stepPos <= 1) {
      return JSON.stringify({
        action: 'search_kb',
        query: 'ATAM SAAM 质量属性场景 敏感点 权衡点 效用树',
      });
    }
    if (stepPos === 2) {
      return JSON.stringify({
        action: 'query_graph',
        entity: 'ATAM 权衡分析',
      });
    }
    if (stepPos === 3) {
      return JSON.stringify({
        action: 'list_documents',
      });
    }
    return JSON.stringify({ action: 'answer' });
  }

  // 2) Wiki page synthesis
  if (combined.includes('撰写主题百科条目') || combined.includes('知识库百科整理助手')) {
    const topicMatch = combined.match(/当前主题为「([^」]+)」/);
    const topic = topicMatch ? topicMatch[1] : '软件体系结构核心主题';
    const relatedMatch = combined.match(/可选关联主题：\s*([^\n]+)/);
    const relatedRaw = relatedMatch ? relatedMatch[1].trim() : '无';
    const cTags = extractCandidateTags(combined);
    const c1 = cTags[0] || 'c1';
    const c2 = cTags[1] || c1;
    const relLine = relatedRaw && relatedRaw !== '无' ? `\n\n三、出处与关联主题\n本主题与 ${relatedRaw} 紧密衔接，共同构成《软件体系结构》课程从建模、风格选择到质量评估的完整知识闭环 [${c2}]。` : '';
    return (
      `一、核心概念\n` +
      `围绕「${topic}」，课程讲义系统阐明了软件体系结构中的构件、连接件与配置约束，以及面向可修改性、可用性与性能等关键质量属性的设计策略 [${c1}]。\n\n` +
      `二、关键方法与工程要点\n` +
      `1. 抽象与解耦：通过分层结构、风格约束与接口隔离控制变更扩散半径，使底层实现演化不冲击上层核心业务 [${c1}]。\n` +
      `2. 可度量评估：结合质量属性场景（QAS）与 ATAM / SAAM 评估框架，在设计早期识别敏感点、权衡点与潜在架构风险 [${c2}]。` +
      relLine
    );
  }

  // 3) Reading page explanation / translation
  if (combined.includes('按页对照翻译')) {
    const titleMatch = combined.match(/资料标题：([^\n]+)/);
    const pageMatch = combined.match(/页码：第\s*(\d+)\s*页/);
    const afterMarker = String(systemPrompt || '').split(/页码：第\s*\d+\s*页\s*<<<DOCUMENT>>>/)[1] || '';
    const rawDocText = afterMarker.split('<<<END>>>')[0] || '';
    const title = titleMatch ? titleMatch[1].trim() : '课程讲义';
    const pageNo = pageMatch ? pageMatch[1] : '1';
    const excerpt = rawDocText.replace(/\s+/g, ' ').trim().slice(0, 140) || '软件体系结构评估是保证体系结构决策恰当的关键环节，重点采用 ATAM 与 SAAM 评估方法并关注性能、可靠性、安全性与可修改性等质量属性。';
    return (
      `【本页精读与导学｜${title} · 第 ${pageNo} 页】\n\n` +
      `1. 核心知识点提炼：本页系统介绍了软件体系结构评估的动因与核心框架，明确指出体系结构决策位于软件生命周期最早期且影响深远，需要借助 ATAM、SAAM 等专门方法加以验证。\n` +
      `2. 原文要点梳理：${excerpt}……\n` +
      `3. 与本助教架构的联系：本页导学内容经独立 LLM 适配网关（provider.Gateway）流式解析生成，切换底层协议或模型时对照阅读模块无需修改业务代码。`
    );
  }

  // 4) Deep Research final synthesis or QA turn
  const cTags = extractCandidateTags(combined);
  const c1 = `[[${cTags[0] || 'c1'}]]`;
  const c2 = `[[${cTags[1] || cTags[0] || 'c1'}]]`;
  const c3 = `[[${cTags[2] || cTags[1] || cTags[0] || 'c1'}]]`;

  if (/ATAM|SAAM|评估|权衡|效用树/i.test(userPrompt)) {
    const prefix = protocolTag === 'anthropic' ? '【Anthropic 协议热切换响应】' : '';
    return (
      `${prefix}依据《软件体系结构》第 9 课讲义，ATAM（体系结构权衡分析方法）与 SAAM（软件体系结构分析方法）均属于基于场景的体系结构评估方法，但侧重点与分析深度存在明显差异 ${c1}：\n\n` +
      `1. 关注质量属性范围不同：SAAM 最初聚焦可修改性等单一质量属性的场景验证；ATAM 则面向可用性、可修改性、性能、安全性等多质量属性之间的相互制约与权衡 ${c1}。\n` +
      `2. 效用树与三类关键点：ATAM 通过质量属性效用树（Utility Tree）对场景划分重要度与难度优先级，进而系统识别敏感点（Sensitivity Point）、权衡点（Trade-off Point）与风险点（Risk） ${c2}。\n` +
      `3. 工程落地对应：在本课程 AI 助教架构中，超时阈值与重试次数构成敏感点，首字发出后禁止重试及向量故障回退词法检索体现了输出一致性与可用性之间的典型权衡 ${c3}。`
    );
  }

  if (/动态|Dynamic Wright|重配置|ABSD/i.test(userPrompt)) {
    return (
      `依据《软件体系结构》第 7 课与第 8 课讲义，动态软件体系结构允许系统在运行期完成构件替换、连接重配置与协议演进，而无需中断停机重部署 ${c1}。\n\n` +
      `1. 动态描述机制：Dynamic Wright 通过 Configuror 与接触点刻画运行期体系结构拓扑变化 ${c1}。\n` +
      `2. 本系统实现映射：本 AI 助教的独立 LLM 适配层在运行期原子更新活跃协议指针，使 OpenAI 兼容与 Anthropic 协议之间实现毫秒级无重启热切换 ${c2}。`
    );
  }

  if (/MDA|CIM|PIM|PSM|4\+1|建模/i.test(userPrompt)) {
    return (
      `依据《软件体系结构》第 2 课与第 4 课讲义，MDA（模型驱动架构）将系统抽象为计算无关模型（CIM）、平台无关模型（PIM）与平台相关模型（PSM）三层，通过模型转换隔离底层技术平台差异 ${c1}；` +
      `而 Philippe Kruchten 提出的 4+1 视图模型（逻辑视图、开发视图、进程视图、物理视图与场景视图）则从多利益相关方视角完整刻画软件体系结构 ${c2}。`
    );
  }

  // Default: Quality attributes + Architecture styles + Adapter decoupling (multi-lecture synthesis)
  const prefix = protocolTag === 'mock' ? '【本地 Mock LLM 基线响应】' : '';
  return (
    `${prefix}结合《软件体系结构》第 3 课、第 5 课与第 9 课讲义，软件质量属性可通过包含刺激源、刺激、环境、制品、响应与响应度量六要素的质量属性场景（QAS）进行精确定义 ${c1}。\n\n` +
    `在体系结构风格层面，分层体系结构、管道-过滤器与事件驱动（隐式调用）风格通过明确层级边界与接口抽象降低模块间直接依赖 ${c2}。` +
    `本课程 AI 助教进一步引入独立 LLM 适配层（Ports & Adapters），将 OpenAI 兼容、Anthropic 等异构厂商协议完全收敛在统一网关内部，使问答、检索、图谱与维基等业务模块零协议直连，支持运行期热切换与故障隔离降级 ${c3}。`
  );
}

export function createMockOpenAI(state, opts = {}) {
  const stallMs = opts.stallMs || 3200;
  const protocolTag = opts.protocolTag || 'openai';
  return http.createServer((req, res) => {
    const url = (req.url || '').split('?')[0];
    let body = '';
    req.on('data', (c) => { body += c; });
    req.on('end', () => {
      if (url.endsWith('/embeddings')) {
        state.openaiEmbedHits = (state.openaiEmbedHits || 0) + 1;
        if (state.embedMode === 'http_503') {
          res.writeHead(503, { 'Content-Type': 'application/json' });
          res.end(JSON.stringify({ error: { message: 'embedding overloaded' } }));
          return;
        }
        let parsed = {};
        try { parsed = JSON.parse(body || '{}'); } catch {}
        const inputs = Array.isArray(parsed.input) ? parsed.input : [String(parsed.input || '')];
        const data = inputs.map((t, index) => ({ index, embedding: deterministicEmbedding(t) }));
        res.writeHead(200, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ data, usage: { prompt_tokens: inputs.length * 14, total_tokens: inputs.length * 14 } }));
        return;
      }

      if (url.endsWith('/chat/completions')) {
        if (protocolTag === 'mock') {
          state.mockBaselineHits = (state.mockBaselineHits || 0) + 1;
        } else {
          state.openaiChatHits = (state.openaiChatHits || 0) + 1;
        }
        if (state.chatMode === 'http_503') {
          res.writeHead(503, { 'Content-Type': 'application/json' });
          res.end(JSON.stringify({ error: { message: 'upstream model unavailable' } }));
          return;
        }
        if (state.chatMode === 'http_401') {
          res.writeHead(401, { 'Content-Type': 'application/json' });
          res.end(JSON.stringify({ error: { message: 'invalid api key' } }));
          return;
        }
        if (state.chatMode === 'timeout') {
          setTimeout(() => {
            if (!res.writableEnded) {
              res.writeHead(200, { 'Content-Type': 'application/json' });
              res.end(JSON.stringify({ choices: [{ message: { content: 'too late' } }] }));
            }
          }, stallMs);
          return;
        }

        let parsed = {};
        try { parsed = JSON.parse(body || '{}'); } catch {}
        const msgs = Array.isArray(parsed.messages) ? parsed.messages : [];
        const sysMsg = msgs.find((m) => m.role === 'system')?.content || '';
        const usrMsg = msgs.filter((m) => m.role === 'user').map((m) => m.content).join('\n');
        const answer = buildSmartReply(sysMsg, usrMsg, protocolTag);

        if (state.chatMode === 'stream_drop') {
          res.writeHead(200, {
            'Content-Type': 'text/event-stream',
            'Content-Length': '2048',
          });
          res.write('data: {"choices":[{"delta":{"content":"根据《软件体系结构》课程讲义，先输出前半段答案 [[c1]]："}}]}\n\n');
          setTimeout(() => {
            res.socket?.destroy();
          }, 35);
          return;
        }

        if (!parsed.stream) {
          setTimeout(() => {
            res.writeHead(200, { 'Content-Type': 'application/json' });
            res.end(JSON.stringify({
              choices: [{ message: { content: answer } }],
              usage: { prompt_tokens: 240, completion_tokens: Math.max(40, Math.round(answer.length / 2)) },
            }));
          }, 28);
          return;
        }

        res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' });
        const chunkLen = Math.max(24, Math.ceil(answer.length / 5));
        const parts = [];
        for (let k = 0; k < answer.length; k += chunkLen) {
          parts.push(answer.slice(k, k + chunkLen));
        }
        let i = 0;
        const timer = setInterval(() => {
          if (i >= parts.length) {
            res.write('data: [DONE]\n\n');
            res.end();
            clearInterval(timer);
            return;
          }
          res.write(`data: ${JSON.stringify({ choices: [{ delta: { content: parts[i] } }] })}\n\n`);
          i += 1;
        }, 20);
        return;
      }

      res.writeHead(404);
      res.end('not found');
    });
  });
}

export function createMockAnthropic(state) {
  return http.createServer((req, res) => {
    const url = (req.url || '').split('?')[0];
    let body = '';
    req.on('data', (c) => { body += c; });
    req.on('end', () => {
      if (!url.endsWith('/messages')) {
        res.writeHead(404);
        res.end('not found');
        return;
      }
      if (!req.headers['x-api-key'] || req.headers['anthropic-version'] !== '2023-06-01') {
        res.writeHead(401, { 'Content-Type': 'application/json' });
        res.end(JSON.stringify({ error: { type: 'authentication_error', message: 'missing anthropic headers' } }));
        return;
      }
      state.anthropicChatHits = (state.anthropicChatHits || 0) + 1;
      let parsed = {};
      try { parsed = JSON.parse(body || '{}'); } catch {}
      const sysMsg = typeof parsed.system === 'string' ? parsed.system : '';
      const usrMsg = Array.isArray(parsed.messages)
        ? parsed.messages.map((m) => (typeof m.content === 'string' ? m.content : '')).join('\n')
        : '';
      const answer = buildSmartReply(sysMsg, usrMsg, 'anthropic');

      if (!parsed.stream) {
        setTimeout(() => {
          res.writeHead(200, { 'Content-Type': 'application/json' });
          res.end(JSON.stringify({
            content: [{ type: 'text', text: answer }],
            usage: { input_tokens: 230, output_tokens: Math.max(48, Math.round(answer.length / 2)) },
          }));
        }, 36);
        return;
      }

      res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-cache' });
      const chunkLen = Math.max(24, Math.ceil(answer.length / 5));
      const parts = [];
      for (let k = 0; k < answer.length; k += chunkLen) {
        parts.push(answer.slice(k, k + chunkLen));
      }
      let i = 0;
      const timer = setInterval(() => {
        if (i >= parts.length) {
          res.write('event: message_delta\ndata: {"type":"message_delta","usage":{"output_tokens":96}}\n\n');
          res.write('event: message_stop\ndata: {"type":"message_stop"}\n\n');
          res.end();
          clearInterval(timer);
          return;
        }
        res.write(
          `event: content_block_delta\ndata: ${JSON.stringify({
            type: 'content_block_delta',
            delta: { type: 'text_delta', text: parts[i] },
          })}\n\n`,
        );
        i += 1;
      }, 24);
    });
  });
}
