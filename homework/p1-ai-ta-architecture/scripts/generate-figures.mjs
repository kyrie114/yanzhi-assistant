import fs from 'node:fs';
import path from 'node:path';

const LAB_DIR = 'D:/develop/py_code/yanzhi-assistant/homework/p1-ai-ta-architecture';
const FIG_DIR = path.join(LAB_DIR, 'figures');
const RESULTS_PATH = path.join(LAB_DIR, 'experiments', 'results.json');

fs.mkdirSync(FIG_DIR, { recursive: true });
const results = JSON.parse(fs.readFileSync(RESULTS_PATH, 'utf8'));

// Editorial-academic palette (clean, restrained, cohesive across all 6 figures)
const C = {
  bg: '#FFFFFF',
  paper: '#FAF9F5',
  stone: '#F3F1EA',
  line: '#D8D3C7',
  lineStrong: '#B7B0A1',
  ink: '#1C232B',
  sub: '#4E5B66',
  muted: '#7A8590',

  blue: '#2B5B84',
  blueSoft: '#EEF3F8',
  blueBorder: '#9BB7D0',

  teal: '#2A7061',
  tealSoft: '#EDF5F2',
  tealBorder: '#9AC7BC',

  terra: '#C05A3D',
  terraSoft: '#FBF1ED',
  terraBorder: '#E2B3A4',

  amber: '#B4711D',
  amberSoft: '#FCF5EA',
  amberBorder: '#E4C494',

  graySoft: '#F4F5F6',
  grayBorder: '#CBD2D9',
};

const FONT = `"Microsoft YaHei", "PingFang SC", "Hiragino Sans GB", "Noto Sans SC", "Segoe UI", sans-serif`;

function esc(s) {
  return String(s ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function svgWrap(w, h, inner) {
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}" width="${w}" height="${h}" font-family='${FONT}'>
  <defs>
    <marker id="arr-ink" viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="7.5" markerHeight="7.5" orient="auto-start-reverse">
      <path d="M 1 1.2 L 9 5 L 1 8.8 z" fill="${C.ink}"/>
    </marker>
    <marker id="arr-blue" viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="7.5" markerHeight="7.5" orient="auto-start-reverse">
      <path d="M 1 1.2 L 9 5 L 1 8.8 z" fill="#1F4E79"/>
    </marker>
    <marker id="arr-teal" viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="7.5" markerHeight="7.5" orient="auto-start-reverse">
      <path d="M 1 1.2 L 9 5 L 1 8.8 z" fill="#1E6053"/>
    </marker>
    <marker id="arr-terra" viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="7.5" markerHeight="7.5" orient="auto-start-reverse">
      <path d="M 1 1.2 L 9 5 L 1 8.8 z" fill="#B3472B"/>
    </marker>
    <marker id="arr-amber" viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="7.5" markerHeight="7.5" orient="auto-start-reverse">
      <path d="M 1 1.2 L 9 5 L 1 8.8 z" fill="#9A5D12"/>
    </marker>
  </defs>
  <rect x="0" y="0" width="${w}" height="${h}" fill="${C.bg}"/>
  ${inner}
</svg>`;
}

function box(x, y, w, h, { fill = '#FFFFFF', stroke = C.lineStrong, sw = 1.2, rx = 8, dash = '' } = {}) {
  return `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx="${rx}" fill="${fill}" stroke="${stroke}" stroke-width="${sw}"${dash ? ` stroke-dasharray="${dash}"` : ''}/>`;
}

function text(x, y, str, { size = 13, weight = 400, fill = C.ink, anchor = 'middle' } = {}) {
  return `<text x="${x}" y="${y}" font-size="${size}" font-weight="${weight}" fill="${fill}" text-anchor="${anchor}">${esc(str)}</text>`;
}

// ============================================================
// Fig 1 (fig02): Two Core Architecture Comparison (Prompt-Focused)
// ============================================================
function genCandidateComparison() {
  const W = 980;
  const H = 452;
  const colW = 446;
  const gap = 36;
  const x1 = 26;
  const x2 = x1 + colW + gap;
  const topY = 56;
  const colH = 260;

  const inner = `
    ${text(W / 2, 33, '两种核心体系结构方案对比', { size: 17.5, weight: 700, fill: C.ink })}

    <!-- Left: Direct Coupling -->
    ${box(x1, topY, colW, colH, { fill: C.paper, stroke: C.terraBorder, sw: 1.5, rx: 12 })}
    <path d="M ${x1 + 12} ${topY} L ${x1 + colW - 12} ${topY} Q ${x1 + colW} ${topY} ${x1 + colW} ${topY + 12} L ${x1 + colW} ${topY + 12} L ${x1} ${topY + 12} Q ${x1} ${topY} ${x1 + 12} ${topY} Z" fill="#C46A52"/>
    ${text(x1 + colW / 2, topY + 38, '方案一：业务模块直接依赖具体 LLM', { size: 14.5, weight: 700, fill: '#9A3D24' })}
    ${text(x1 + colW / 2, topY + 58, '紧耦合直连 · 变更扩散 · 故障穿透', { size: 11.5, fill: C.sub })}

    ${box(x1 + 32, topY + 80, 114, 38, { fill: '#FFFFFF', stroke: C.grayBorder, sw: 1.4, rx: 7 })}
    ${text(x1 + 89, topY + 103, '问答业务模块', { size: 12, weight: 600 })}
    ${box(x1 + 166, topY + 80, 114, 38, { fill: '#FFFFFF', stroke: C.grayBorder, sw: 1.4, rx: 7 })}
    ${text(x1 + 223, topY + 103, '检索业务模块', { size: 12, weight: 600 })}
    ${box(x1 + 300, topY + 80, 114, 38, { fill: '#FFFFFF', stroke: C.grayBorder, sw: 1.4, rx: 7 })}
    ${text(x1 + 357, topY + 103, '笔记摘要模块', { size: 12, weight: 600 })}

    <!-- Tangled thick arrows -->
    <line x1="${x1 + 89}" y1="${topY + 118}" x2="${x1 + 120}" y2="${topY + 178}" stroke="#B3472B" stroke-width="1.8" marker-end="url(#arr-terra)"/>
    <line x1="${x1 + 89}" y1="${topY + 118}" x2="${x1 + 292}" y2="${topY + 178}" stroke="#B3472B" stroke-width="1.6" stroke-dasharray="5 3" marker-end="url(#arr-terra)"/>
    <line x1="${x1 + 223}" y1="${topY + 118}" x2="${x1 + 150}" y2="${topY + 178}" stroke="#B3472B" stroke-width="1.8" marker-end="url(#arr-terra)"/>
    <line x1="${x1 + 357}" y1="${topY + 118}" x2="${x1 + 324}" y2="${topY + 178}" stroke="#B3472B" stroke-width="1.8" marker-end="url(#arr-terra)"/>
    <rect x="${x1 + 144}" y="${topY + 139}" width="158" height="20" rx="4" fill="#FFFFFF" stroke="${C.terraBorder}" stroke-width="0.9"/>
    ${text(x1 + 223, topY + 153, '硬编码厂商地址与协议头', { size: 10.6, fill: '#9A3D24', weight: 600 })}

    ${box(x1 + 42, topY + 182, 166, 40, { fill: C.terraSoft, stroke: '#C46A52', sw: 1.5, rx: 7 })}
    ${text(x1 + 125, topY + 206, '具体大模型接口甲', { size: 12, weight: 600, fill: '#9A3D24' })}
    ${box(x1 + 238, topY + 182, 166, 40, { fill: C.terraSoft, stroke: '#C46A52', sw: 1.5, rx: 7 })}
    ${text(x1 + 321, topY + 206, '具体大模型接口乙', { size: 12, weight: 600, fill: '#9A3D24' })}

    ${text(x1 + colW / 2, topY + 244, '无统一超时、降级与隔离边界，上游故障直接波及业务层', { size: 11, fill: '#9A3D24' })}

    <!-- Right: Independent LLM Adapter / Service -->
    ${box(x2, topY, colW, colH, { fill: C.blueSoft, stroke: '#1F4E79', sw: 2.0, rx: 12 })}
    <path d="M ${x2 + 12} ${topY} L ${x2 + colW - 12} ${topY} Q ${x2 + colW} ${topY} ${x2 + colW} ${topY + 12} L ${x2 + colW} ${topY + 12} L ${x2} ${topY + 12} Q ${x2} ${topY} ${x2 + 12} ${topY} Z" fill="#1F4E79"/>
    ${text(x2 + colW / 2, topY + 38, '方案二：独立 LLM Adapter / Service 架构', { size: 14.5, weight: 700, fill: '#1F4E79' })}
    ${text(x2 + colW / 2, topY + 58, '依赖倒置 · 热切换 · 故障隔离边界清晰', { size: 11.5, weight: 600, fill: '#1E6053' })}

    ${box(x2 + 32, topY + 80, 114, 34, { fill: '#FFFFFF', stroke: '#4A8B7C', sw: 1.4, rx: 7 })}
    ${text(x2 + 89, topY + 101, '问答业务模块', { size: 12, weight: 600, fill: '#1E6053' })}
    ${box(x2 + 166, topY + 80, 114, 34, { fill: '#FFFFFF', stroke: '#4A8B7C', sw: 1.4, rx: 7 })}
    ${text(x2 + 223, topY + 101, '检索业务模块', { size: 12, weight: 600, fill: '#1E6053' })}
    ${box(x2 + 300, topY + 80, 114, 34, { fill: '#FFFFFF', stroke: '#4A8B7C', sw: 1.4, rx: 7 })}
    ${text(x2 + 357, topY + 101, '笔记摘要模块', { size: 12, weight: 600, fill: '#1E6053' })}

    <line x1="${x2 + 89}" y1="${topY + 114}" x2="${x2 + 150}" y2="${topY + 139}" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>
    <line x1="${x2 + 223}" y1="${topY + 114}" x2="${x2 + 223}" y2="${topY + 139}" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>
    <line x1="${x2 + 357}" y1="${topY + 114}" x2="${x2 + 296}" y2="${topY + 139}" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>

    ${box(x2 + 38, topY + 142, 370, 38, { fill: '#1F4E79', stroke: '#1F4E79', rx: 7 })}
    ${text(x2 + colW / 2, topY + 165, '统一模型适配器网关 · 超时 · 降级 · 热切换 · 故障隔离', { size: 12, weight: 600, fill: '#FFFFFF' })}

    <line x1="${x2 + 150}" y1="${topY + 180}" x2="${x2 + 125}" y2="${topY + 196}" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>
    <line x1="${x2 + 296}" y1="${topY + 180}" x2="${x2 + 321}" y2="${topY + 196}" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>

    ${box(x2 + 42, topY + 199, 166, 26, { fill: '#FFFFFF', stroke: '#6E95B8', sw: 1.3, rx: 5 })}
    ${text(x2 + 125, topY + 216, 'OpenAI 兼容 / Mock LLM', { size: 10.6, fill: '#1F4E79', weight: 600 })}
    ${box(x2 + 238, topY + 199, 166, 26, { fill: '#FFFFFF', stroke: '#6E95B8', sw: 1.3, rx: 5 })}
    ${text(x2 + 321, topY + 216, 'Anthropic / Gemini / Ollama', { size: 10.6, fill: '#1F4E79', weight: 600 })}

    ${text(x2 + colW / 2, topY + 244, '上层业务零协议依赖，支持不重启切换与友好降级', { size: 11, fill: '#1E6053', weight: 600 })}

    <!-- Bottom 3-attribute comparison strip -->
    ${box(26, 336, 928, 96, { fill: '#FFFFFF', stroke: C.lineStrong, sw: 1.2, rx: 10 })}
    <line x1="26" y1="366" x2="954" y2="366" stroke="${C.lineStrong}" stroke-width="1"/>
    <line x1="176" y1="336" x2="176" y2="432" stroke="${C.line}" stroke-width="1"/>
    <line x1="565" y1="336" x2="565" y2="432" stroke="${C.line}" stroke-width="1"/>

    <rect x="27" y="337" width="926" height="29" rx="9" fill="${C.stone}"/>
    ${text(101, 356, '核心比较维度', { size: 11.8, weight: 700, fill: C.ink })}
    ${text(370, 356, '业务模块直接依赖具体 LLM', { size: 11.8, weight: 700, fill: '#9A3D24' })}
    ${text(760, 356, '独立 LLM Adapter / Service 架构', { size: 11.8, weight: 700, fill: '#1F4E79' })}

    ${text(101, 386, '可修改性', { size: 11.5, weight: 700, fill: C.ink })}
    ${text(370, 386, '更换模型需修改多个业务模块并重新编译', { size: 11.2, fill: C.sub })}
    ${text(760, 386, '业务零修改、服务零重启，毫秒级跨协议热切换', { size: 11.2, fill: '#1E6053', weight: 600 })}

    ${text(101, 405, '可用性', { size: 11.5, weight: 700, fill: C.ink })}
    ${text(370, 405, '超时与重试策略分散，易长时挂死或错误透传', { size: 11.2, fill: C.sub })}
    ${text(760, 405, '统一有界超时、向量降级回退与友好中文失败提示', { size: 11.2, fill: '#1E6053', weight: 600 })}

    ${text(101, 424, '故障隔离', { size: 11.5, weight: 700, fill: C.ink })}
    ${text(370, 424, '外部模型异常易波及资料浏览与出处展示', { size: 11.2, fill: C.sub })}
    ${text(760, 424, '依据先推与常见问答旁路，非模型业务 100% 独立可用', { size: 11.2, fill: '#1E6053', weight: 600 })}
  `;
  fs.writeFileSync(path.join(FIG_DIR, 'fig02-candidate-comparison.svg'), svgWrap(W, H, inner), 'utf8');
}

// ============================================================
// Fig 2 (fig01): Minimal Chain + Layered System Architecture
// ============================================================
function genArchitecture() {
  const W = 980;
  const H = 602;
  const L = 32;
  const BW = W - 64;

  const inner = `
    ${text(W / 2, 32, '课程 AI 助教最小链路与分层体系结构', { size: 17, weight: 700, fill: C.ink })}

    <!-- Highlighted 4-Step Minimal Chain Banner -->
    ${box(L, 50, BW, 42, { fill: C.stone, stroke: C.lineStrong, sw: 1.2, rx: 9 })}
    ${text(L + 20, 75, '核心最小链路', { size: 11.5, weight: 700, fill: '#1F4E79', anchor: 'start' })}
    ${box(L + 132, 59, 152, 24, { fill: '#FFFFFF', stroke: '#1E6053', sw: 1.2, rx: 5 })}
    ${text(L + 208, 75, '1. 课程文档导入', { size: 11.5, weight: 600, fill: '#1E6053' })}
    <line x1="${L + 288}" y1="71" x2="${L + 318}" y2="71" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>
    ${box(L + 324, 59, 152, 24, { fill: '#FFFFFF', stroke: '#1E6053', sw: 1.2, rx: 5 })}
    ${text(L + 400, 75, '2. RAG 混合检索', { size: 11.5, weight: 600, fill: '#1E6053' })}
    <line x1="${L + 480}" y1="71" x2="${L + 510}" y2="71" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>
    ${box(L + 516, 59, 168, 24, { fill: '#1F4E79', stroke: '#1F4E79', rx: 5 })}
    ${text(L + 600, 75, '3. LLM 回答生成', { size: 11.5, weight: 600, fill: '#FFFFFF' })}
    <line x1="${L + 688}" y1="71" x2="${L + 718}" y2="71" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>
    ${box(L + 724, 59, 174, 24, { fill: '#FFFFFF', stroke: '#B3472B', sw: 1.2, rx: 5 })}
    ${text(L + 811, 75, '4. 显示依据与出处', { size: 11.5, weight: 600, fill: '#B3472B' })}

    <!-- Layer 1: Presentation -->
    ${box(L, 108, BW, 70, { fill: C.paper, stroke: C.lineStrong, sw: 1.2, rx: 10 })}
    ${text(L + 18, 130, '表现层', { size: 12, weight: 700, fill: C.sub, anchor: 'start' })}
    ${box(L + 98, 121, 182, 44, { fill: '#FFFFFF', stroke: C.grayBorder, sw: 1.3, rx: 8 })}
    ${text(L + 189, 147, '课程资料库导入与浏览', { size: 12.2, weight: 600 })}
    ${box(L + 296, 121, 182, 44, { fill: C.blueSoft, stroke: '#1F4E79', sw: 1.4, rx: 8 })}
    ${text(L + 387, 147, '智能问答与出处展示', { size: 12.2, weight: 600, fill: '#1F4E79' })}
    ${box(L + 494, 121, 182, 44, { fill: '#FFFFFF', stroke: C.grayBorder, sw: 1.3, rx: 8 })}
    ${text(L + 585, 147, '模型切换配置管理台', { size: 12.2, weight: 600 })}
    ${box(L + 692, 121, 204, 44, { fill: '#FFFFFF', stroke: C.grayBorder, sw: 1.3, rx: 8 })}
    ${text(L + 794, 147, '文档切片与阅读核对', { size: 12.2, weight: 600 })}

    <!-- Arrows L1 -> L2 -->
    <line x1="${L + 189}" y1="165" x2="${L + 189}" y2="195" stroke="${C.ink}" stroke-width="1.5" marker-end="url(#arr-ink)"/>
    <line x1="${L + 387}" y1="165" x2="${L + 387}" y2="195" stroke="#1F4E79" stroke-width="1.7" marker-end="url(#arr-blue)"/>
    <line x1="${L + 585}" y1="165" x2="${L + 585}" y2="195" stroke="${C.ink}" stroke-width="1.5" marker-end="url(#arr-ink)"/>
    <line x1="${L + 794}" y1="165" x2="${L + 794}" y2="195" stroke="${C.ink}" stroke-width="1.5" marker-end="url(#arr-ink)"/>

    <!-- Layer 2: Access -->
    ${box(L, 198, BW, 54, { fill: C.stone, stroke: C.lineStrong, sw: 1.2, rx: 10 })}
    ${text(L + 18, 229, '接口接入层', { size: 12, weight: 700, fill: C.sub, anchor: 'start' })}
    ${box(L + 130, 209, 210, 32, { fill: '#FFFFFF', stroke: C.grayBorder, sw: 1.3, rx: 6 })}
    ${text(L + 235, 229, '统一鉴权与路由分发', { size: 12, weight: 600, fill: C.ink })}
    ${box(L + 368, 209, 230, 32, { fill: '#FFFFFF', stroke: '#1F4E79', sw: 1.3, rx: 6 })}
    ${text(L + 483, 229, '流式事件推送通道', { size: 12, weight: 600, fill: '#1F4E79' })}
    ${box(L + 626, 209, 250, 32, { fill: '#FFFFFF', stroke: C.grayBorder, sw: 1.3, rx: 6 })}
    ${text(L + 751, 229, '脱敏调用日志与指标接口', { size: 12, weight: 600, fill: C.ink })}

    <!-- Arrows L2 -> L3 -->
    <line x1="${L + 235}" y1="241" x2="${L + 235}" y2="270" stroke="${C.ink}" stroke-width="1.5" marker-end="url(#arr-ink)"/>
    <line x1="${L + 483}" y1="241" x2="${L + 483}" y2="270" stroke="#1F4E79" stroke-width="1.7" marker-end="url(#arr-blue)"/>
    <line x1="${L + 751}" y1="241" x2="${L + 751}" y2="270" stroke="${C.ink}" stroke-width="1.5" marker-end="url(#arr-ink)"/>

    <!-- Layer 3: Business Orchestration -->
    ${box(L, 273, BW, 84, { fill: C.tealSoft, stroke: '#1E6053', sw: 1.4, rx: 10 })}
    ${text(L + 18, 296, '业务编排层', { size: 12, weight: 700, fill: '#1E6053', anchor: 'start' })}
    ${text(W - 48, 296, '不直接依赖任何具体 LLM 厂商协议', { size: 11.2, fill: '#1E6053', weight: 600, anchor: 'end' })}

    ${box(L + 20, 305, 198, 40, { fill: '#FFFFFF', stroke: '#4A8B7C', sw: 1.3, rx: 7 })}
    ${text(L + 119, 329, '常见问答快路径', { size: 12.2, weight: 600, fill: '#1E6053' })}

    ${box(L + 238, 305, 214, 40, { fill: '#FFFFFF', stroke: '#4A8B7C', sw: 1.3, rx: 7 })}
    ${text(L + 345, 329, '问答编排与出处核验', { size: 12.2, weight: 600, fill: '#1E6053' })}

    ${box(L + 472, 305, 210, 40, { fill: '#FFFFFF', stroke: '#4A8B7C', sw: 1.3, rx: 7 })}
    ${text(L + 577, 329, 'RAG 混合检索引擎', { size: 12.2, weight: 600, fill: '#1E6053' })}

    ${box(L + 702, 305, 194, 40, { fill: '#FFFFFF', stroke: '#4A8B7C', sw: 1.3, rx: 7 })}
    ${text(L + 799, 329, '课程文档与切片业务', { size: 12.2, weight: 600, fill: '#1E6053' })}

    <line x1="${L + 238}" y1="325" x2="${L + 219}" y2="325" stroke="#1E6053" stroke-width="1.5" marker-end="url(#arr-teal)"/>

    <!-- Bypass arrow directly from Layer 3 left to Data layer -->
    <path d="M ${L + 100} 345 L ${L + 100} 508" stroke="#1E6053" stroke-width="1.9" stroke-dasharray="6 4" fill="none" marker-end="url(#arr-teal)"/>
    <rect x="${L + 36}" y="362" width="128" height="22" rx="4" fill="#FFFFFF" stroke="#1E6053" stroke-width="1.1"/>
    ${text(L + 100, 377, '故障隔离旁路直达', { size: 10.6, fill: '#1E6053', weight: 600 })}

    <!-- Arrows L3 -> L4 -->
    <line x1="${L + 345}" y1="345" x2="${L + 345}" y2="388" stroke="#1F4E79" stroke-width="1.9" marker-end="url(#arr-blue)"/>
    <line x1="${L + 577}" y1="345" x2="${L + 577}" y2="388" stroke="#1F4E79" stroke-width="1.9" marker-end="url(#arr-blue)"/>
    <rect x="${L + 392}" y="357" width="140" height="21" rx="4" fill="#FFFFFF" stroke="#1F4E79" stroke-width="1"/>
    ${text(L + 462, 371, '仅依赖抽象端口契约', { size: 10.6, fill: '#1F4E79', weight: 600 })}

    <!-- Layer 4: Independent LLM Adapter / Service -->
    ${box(L + 172, 391, BW - 172, 92, { fill: C.blueSoft, stroke: '#1F4E79', sw: 1.9, dash: '7 4', rx: 10 })}
    ${text(L + 190, 413, '独立 LLM Adapter / Service 隔离层', { size: 12, weight: 700, fill: '#1F4E79', anchor: 'start' })}
    ${text(W - 48, 413, '依赖倒置与故障隔离边界', { size: 11, fill: '#1F4E79', weight: 600, anchor: 'end' })}

    ${box(L + 192, 423, 174, 46, { fill: '#FFFFFF', stroke: '#6E95B8', sw: 1.3, rx: 7 })}
    ${text(L + 279, 450, '统一模型端口', { size: 12.2, weight: 600, fill: '#1F4E79' })}

    <line x1="${L + 366}" y1="446" x2="${L + 394}" y2="446" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>

    ${box(L + 397, 423, 210, 46, { fill: '#FFFFFF', stroke: '#6E95B8', sw: 1.3, rx: 7 })}
    ${text(L + 502, 450, '热切换 · 超时 · 降级调度', { size: 12.2, weight: 600, fill: '#1F4E79' })}

    <line x1="${L + 607}" y1="446" x2="${L + 634}" y2="446" stroke="#1F4E79" stroke-width="1.8" marker-end="url(#arr-blue)"/>

    ${box(L + 637, 423, 258, 46, { fill: '#FFFFFF', stroke: '#6E95B8', sw: 1.3, rx: 7 })}
    ${text(L + 766, 442, '多协议适配器注册中心', { size: 12, weight: 600, fill: '#1F4E79' })}
    ${text(L + 766, 460, 'OpenAI 兼容 · Anthropic · Gemini · Ollama', { size: 10, fill: C.sub })}

    <!-- Arrow L4 -> External LLM Services -->
    <line x1="${L + 766}" y1="469" x2="${L + 766}" y2="509" stroke="#B3472B" stroke-width="1.9" marker-end="url(#arr-terra)"/>
    <rect x="${L + 782}" y="479" width="76" height="20" rx="4" fill="#FFFFFF" stroke="#B3472B" stroke-width="1"/>
    ${text(L + 820, 493, '隔离调用', { size: 10.5, fill: '#B3472B', weight: 600 })}

    <!-- Layer 5a: Storage -->
    ${box(L, 512, 438, 66, { fill: C.paper, stroke: C.lineStrong, sw: 1.4, rx: 10 })}
    ${text(L + 219, 538, '存储与课程知识库层', { size: 12.5, weight: 700, fill: C.ink })}
    ${text(L + 219, 560, '课程原文 · 文本切片 · 向量索引 · 常见问答', { size: 11.2, fill: C.sub })}

    <!-- Layer 5b: External LLMs -->
    ${box(L + 492, 512, BW - 492, 66, { fill: C.terraSoft, stroke: '#B3472B', sw: 1.4, rx: 10 })}
    ${text(L + 704, 538, '外部大模型与 Mock LLM 服务', { size: 12.5, weight: 700, fill: '#9A3D24' })}
    ${text(L + 704, 560, '云端异构模型 · 本地基线服务 · 故障模拟端点', { size: 11.2, fill: C.sub })}
  `;
  fs.writeFileSync(path.join(FIG_DIR, 'fig01-c4-architecture.svg'), svgWrap(W, H, inner), 'utf8');
}

// ============================================================
// Fig 3 (fig03): Crisp High-Contrast UML Sequence Diagram
// ============================================================
function genSequence() {
  const W = 980;
  const H = 568;
  const lanes = [
    { x: 106, label: '学生端', color: '#1F4E79', fill: '#EEF4F9' },
    { x: 300, label: '问答编排', color: '#1E6053', fill: '#EDF6F3' },
    { x: 494, label: '检索与常见问答', color: '#1E6053', fill: '#EDF6F3' },
    { x: 688, label: 'LLM 适配网关', color: '#1F4E79', fill: '#EEF4F9' },
    { x: 878, label: '外部大模型', color: '#B3472B', fill: '#FDF2EE' },
  ];
  const topY = 58;
  const botY = 540;

  let inner = text(W / 2, 33, '问答链路与多层故障降级时序', { size: 17.5, weight: 700, fill: C.ink });

  // 1) Draw subtle phase background bands FIRST so lifelines & arrows sit crisply ON TOP
  const phases = [
    { y: 108, h: 114, fill: '#F2F9F6', border: '#A7D0C4', accent: '#1E6053', title: '阶段一  常见问答快路径' },
    { y: 234, h: 128, fill: '#F1F6FB', border: '#A8C4DE', accent: '#1F4E79', title: '阶段二  检索回退与依据先推' },
    { y: 374, h: 152, fill: '#FDF5F2', border: '#E6BCB0', accent: '#B3472B', title: '阶段三  超时重试与友好降级' },
  ];
  for (const ph of phases) {
    inner += `<rect x="24" y="${ph.y}" width="932" height="${ph.h}" rx="8" fill="${ph.fill}" stroke="${ph.border}" stroke-width="1.2"/>`;
    inner += `<rect x="24" y="${ph.y}" width="5" height="${ph.h}" rx="2.5" fill="${ph.accent}"/>`;
    inner += `<rect x="38" y="${ph.y + 8}" width="176" height="21" rx="4" fill="#FFFFFF" stroke="${ph.border}" stroke-width="1"/>`;
    inner += text(126, ph.y + 22, ph.title, { size: 11.2, weight: 700, fill: ph.accent });
  }

  // 2) Draw CONTINUOUS, high-contrast vertical lifelines ON TOP of phase bands
  for (const ln of lanes) {
    inner += `<line x1="${ln.x}" y1="${topY + 36}" x2="${ln.x}" y2="${botY}" stroke="#7B8894" stroke-width="1.6" stroke-dasharray="6 4"/>`;
  }

  // 3) Draw UML activation bars on active intervals
  const act = (x, y, h, color) =>
    `<rect x="${x - 5.5}" y="${y}" width="11" height="${h}" rx="2" fill="#FFFFFF" stroke="${color}" stroke-width="1.7"/>`;
  inner += act(106, 148, 56, '#1F4E79');
  inner += act(300, 148, 56, '#1E6053');
  inner += act(494, 174, 30, '#1E6053');

  inner += act(300, 274, 70, '#1E6053');
  inner += act(494, 274, 42, '#1E6053');
  inner += act(688, 304, 16, '#1F4E79');
  inner += act(106, 332, 16, '#1F4E79');

  inner += act(300, 412, 96, '#1E6053');
  inner += act(688, 412, 96, '#1F4E79');
  inner += act(878, 434, 46, '#B3472B');
  inner += act(106, 466, 42, '#1F4E79');

  // Helper to draw crisp arrow + white halo label pill (zero clash with lifelines)
  const msg = (x1, x2, y, label, { color = C.ink, marker = 'arr-ink', dash = '', labelW = 160 } = {}) => {
    const startX = x1 < x2 ? x1 + 6 : x1 - 6;
    const endX = x1 < x2 ? x2 - 6 : x2 + 6;
    const midX = (startX + endX) / 2;
    return `
      <line x1="${startX}" y1="${y}" x2="${endX}" y2="${y}" stroke="${color}" stroke-width="2.0"${dash ? ` stroke-dasharray="${dash}"` : ''} marker-end="url(#${marker})"/>
      <rect x="${midX - labelW / 2}" y="${y - 21}" width="${labelW}" height="17" rx="3.5" fill="#FFFFFF" fill-opacity="0.96"/>
      ${text(midX, y - 9, label, { size: 11.2, weight: 600, fill: color })}
    `;
  };

  // 4) Draw crisp high-contrast sequence messages
  // Phase 1
  inner += msg(106, 300, 158, '发起课程提问', { color: '#1C232B', marker: 'arr-ink', labelW: 92 });
  inner += msg(300, 494, 180, '精确匹配常见问题', { color: '#1E6053', marker: 'arr-teal', labelW: 116 });
  inner += msg(494, 106, 204, '命中时直接返回答案，跳过 LLM 调用', { color: '#1E6053', marker: 'arr-teal', dash: '6 3', labelW: 220 });

  // Phase 2
  inner += msg(300, 494, 282, '执行向量与词法混合检索', { color: '#1F4E79', marker: 'arr-blue', labelW: 150 });
  inner += msg(494, 688, 310, '向量异常时自动降级为词法检索', { color: '#9A5D12', marker: 'arr-amber', dash: '6 3', labelW: 186 });
  inner += msg(300, 106, 340, '先行推送候选原文依据', { color: '#1F4E79', marker: 'arr-blue', labelW: 140 });

  // Phase 3
  inner += msg(300, 688, 418, '调用当前生效的协议适配器', { color: '#1F4E79', marker: 'arr-blue', labelW: 162 });
  inner += msg(688, 878, 444, '流式请求与有界超时重试', { color: '#B3472B', marker: 'arr-terra', labelW: 148 });
  inner += msg(878, 106, 474, '正常流式输出回答并解析原文出处', { color: '#1E6053', marker: 'arr-teal', labelW: 204 });
  inner += msg(688, 106, 504, '异常或中断时停止重试并友好提示，保留已有出处', { color: '#B3472B', marker: 'arr-terra', dash: '6 3', labelW: 274 });

  // 5) Draw lane header boxes last so they anchor cleanly
  for (const ln of lanes) {
    inner += box(ln.x - 70, topY, 140, 36, { fill: ln.fill, stroke: ln.color, sw: 1.7, rx: 7 });
    inner += text(ln.x, topY + 23, ln.label, { size: 12.2, weight: 700, fill: ln.color });
  }

  fs.writeFileSync(path.join(FIG_DIR, 'fig03-fault-degradation-sequence.svg'), svgWrap(W, H, inner), 'utf8');
}

// ============================================================
// Fig 4 (fig04): Module Decoupling & Protocol Matrix
// ============================================================
function genModuleMap() {
  const W = 980;
  const H = 410;

  const pkgNames = {
    qa: '问答编排',
    retrieval: '混合检索',
    reading: '原文阅读',
    chunks: '文档切片',
    notes: '笔记摘要',
    faq: '常见问答',
    wiki: '知识维基',
    research: '深度查阅',
    ingest: '文档导入',
    graph: '知识图谱',
    provider: '统一模型网关',
  };

  const pkgs = results.staticCoupling;
  let inner = text(W / 2, 34, '业务模块解耦统计与协议支持矩阵', { size: 17, weight: 700, fill: C.ink });

  // Left card: Decoupling Bar Chart
  inner += box(28, 56, 476, 330, { fill: C.paper, stroke: C.line, rx: 10 });
  inner += text(266, 82, '直接引用厂商协议次数统计', { size: 13.5, weight: 700, fill: C.ink });

  const barX = 148;
  const maxBarW = 285;
  const rowY0 = 104;
  const rowH = 24;

  pkgs.forEach((p, idx) => {
    const y = rowY0 + idx * rowH;
    const isGw = p.package === 'provider';
    const label = pkgNames[p.package] || p.package;
    const refs = p.directVendorProtocolRefs;
    const bw = refs === 0 ? 4 : Math.max(24, (refs / 38) * maxBarW);
    inner += text(barX - 10, y + 14, label, {
      size: 11.5,
      weight: isGw ? 700 : 500,
      fill: isGw ? C.blue : C.sub,
      anchor: 'end',
    });
    inner += `<rect x="${barX}" y="${y + 4}" width="${maxBarW}" height="12" rx="4" fill="#ECEAE2"/>`;
    inner += `<rect x="${barX}" y="${y + 4}" width="${bw}" height="12" rx="4" fill="${isGw ? C.blue : C.teal}"/>`;
    inner += text(barX + maxBarW + 10, y + 14, `${refs} 处`, {
      size: 11,
      weight: 600,
      fill: isGw ? C.blue : C.teal,
      anchor: 'start',
    });
  });

  // Right card: Protocol Capability Matrix
  inner += box(528, 56, 424, 330, { fill: C.paper, stroke: C.line, rx: 10 });
  inner += text(740, 82, '多协议适配器能力矩阵', { size: 13.5, weight: 700, fill: C.ink });

  const cols = ['OpenAI 兼容', 'Anthropic', 'Gemini', 'Ollama'];
  const rows = [
    { name: '对话生成', vals: [true, true, true, true] },
    { name: '向量编码', vals: [true, false, true, true] },
    { name: '重排打分', vals: [true, false, false, false] },
    { name: '视觉理解', vals: [true, true, true, false] },
  ];

  const tx0 = 552;
  const ty0 = 112;
  const labelW = 92;
  const cw = 72;
  const rh = 48;

  // Header background
  inner += `<rect x="${tx0}" y="${ty0}" width="${labelW + cw * 4}" height="38" rx="6" fill="${C.stone}"/>`;
  inner += text(tx0 + labelW / 2, ty0 + 23, '能力类型', { size: 11.5, weight: 700, fill: C.ink });
  cols.forEach((c, ci) => {
    inner += text(tx0 + labelW + ci * cw + cw / 2, ty0 + 23, c, { size: 10.5, weight: 700, fill: C.blue });
  });

  rows.forEach((r, ri) => {
    const ry = ty0 + 42 + ri * rh;
    inner += `<rect x="${tx0}" y="${ry}" width="${labelW + cw * 4}" height="${rh - 4}" rx="6" fill="#FFFFFF" stroke="${C.line}" stroke-width="0.8"/>`;
    inner += text(tx0 + labelW / 2, ry + 26, r.name, { size: 12, weight: 600, fill: C.ink });
    r.vals.forEach((ok, ci) => {
      const cx = tx0 + labelW + ci * cw + cw / 2;
      if (ok) {
        inner += `<circle cx="${cx}" cy="${ry + 22}" r="11" fill="${C.tealSoft}" stroke="${C.tealBorder}" stroke-width="1"/>`;
        inner += `<path d="M ${cx - 4.5} ${ry + 22} l 3.2 3.2 l 6 -6" fill="none" stroke="${C.teal}" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>`;
      } else {
        inner += text(cx, ry + 26, '—', { size: 13, fill: C.muted });
      }
    });
  });

  inner += text(740, 365, '全部协议变更均收敛于适配层内部', { size: 11.2, fill: C.sub });

  fs.writeFileSync(path.join(FIG_DIR, 'fig04-adapter-module-map.svg'), svgWrap(W, H, inner), 'utf8');
}

const SCENARIO_LABEL = {
  primary_openai: '主模型正常对话',
  real_deepseek: '主模型正常对话',
  switched_anthropic: '热切换异构模型',
  real_mimo_anthropic: '热切换异构模型',
  switched_mock: '热切换 Mock LLM',
  baseline_openai: '本地基线对照',
  fault_http_503: '上游服务过载',
  fault_timeout: '上游响应超时',
  fault_http_401: '上游鉴权失败',
  fault_conn_refused: '上游服务断连',
  fault_embed_503: '向量服务降级',
  fault_stream_drop: '流式中途中断',
};

// ============================================================
// Fig 11 (fig11): Latency & Retry Chart (Clean Chinese Labels)
// ============================================================
function genLatencyChart() {
  const W = 960;
  const H = 415;
  const scenarios = results.scenarios;
  const observedMax = Math.max(...scenarios.map((s) => s.meanLatencyMs || 0), 1000);
  const maxMs = observedMax > 10000 ? 20000 : observedMax > 5500 ? 10000 : 6000;
  const stepMs = maxMs / 4;
  const ticks = [0, stepMs, stepMs * 2, stepMs * 3, maxMs];
  const chartX = 162;
  const chartW = 580;
  const rowY0 = 92;
  const rowH = 32;

  let inner = text(W / 2, 34, '九类运行场景端到端延迟与重试统计', { size: 17, weight: 700, fill: C.ink });

  // Clean inline legend
  const legY = 62;
  inner += `<rect x="305" y="${legY - 9}" width="12" height="12" rx="3" fill="${C.teal}"/>`;
  inner += text(323, legY + 1, '正常与热切换', { size: 11.2, fill: C.sub, anchor: 'start' });
  inner += `<rect x="422" y="${legY - 9}" width="12" height="12" rx="3" fill="${C.blue}"/>`;
  inner += text(440, legY + 1, '容错与降级', { size: 11.2, fill: C.sub, anchor: 'start' });
  inner += `<rect x="530" y="${legY - 9}" width="12" height="12" rx="3" fill="${C.terra}"/>`;
  inner += text(548, legY + 1, '超时重试放大', { size: 11.2, fill: C.sub, anchor: 'start' });

  // Grid ticks
  for (const t of ticks) {
    const tx = chartX + (t / maxMs) * chartW;
    inner += `<line x1="${tx}" y1="${rowY0 - 8}" x2="${tx}" y2="${rowY0 + scenarios.length * rowH - 4}" stroke="${t === 0 ? C.lineStrong : C.line}" stroke-width="${t === 0 ? 1.2 : 0.8}"${t === 0 ? '' : ' stroke-dasharray="3 3"'}/>`;
    inner += text(tx, rowY0 + scenarios.length * rowH + 14, `${t} ms`, { size: 10.5, fill: C.muted });
  }

  scenarios.forEach((s, idx) => {
    const y = rowY0 + idx * rowH;
    const isOk = s.fault === 'none';
    const isTimeout = s.fault === 'timeout';
    const barColor = isTimeout ? C.terra : isOk ? C.teal : C.blue;
    const bw = Math.max(6, Math.min(chartW, (s.meanLatencyMs / maxMs) * chartW));
    const cnLabel = SCENARIO_LABEL[s.id] || s.id;

    inner += text(chartX - 12, y + 16, cnLabel, { size: 11.8, weight: 600, fill: C.ink, anchor: 'end' });
    inner += `<rect x="${chartX}" y="${y + 4}" width="${bw}" height="16" rx="4" fill="${barColor}" opacity="0.9"/>`;
    inner += text(chartX + chartW + 16, y + 16, `${s.meanLatencyMs.toFixed(1)} ms`, {
      size: 11.2,
      weight: 600,
      fill: isTimeout ? C.terra : C.ink,
      anchor: 'start',
    });
    inner += text(chartX + chartW + 114, y + 16, `重试 ${s.meanChatAttempts.toFixed(2)} 次`, {
      size: 10.8,
      fill: C.sub,
      anchor: 'start',
    });
  });

  fs.writeFileSync(path.join(FIG_DIR, 'fig11-exp-latency-chart.svg'), svgWrap(W, H, inner), 'utf8');
}

// ============================================================
// Fig 12 (fig12): Business Isolation & Availability Chart
// ============================================================
function genIsolationChart() {
  const W = 960;
  const H = 370;
  const faults = results.scenarios.filter((s) => s.fault !== 'none');

  const chartX = 68;
  const chartY = 92;
  const chartW = 852;
  const chartH = 205;
  const groupW = chartW / faults.length;

  let inner = text(W / 2, 34, '故障场景下的业务隔离与可用率', { size: 17, weight: 700, fill: C.ink });

  // Clean Legend
  const legendItems = [
    { label: '检索依据保留率', color: C.blue },
    { label: '常见问答可用率', color: C.teal },
    { label: '资料与图谱浏览', color: '#6E9A8E' },
    { label: '对话生成成功率', color: C.terra },
  ];
  let lx = 232;
  for (const li of legendItems) {
    inner += `<rect x="${lx}" y="53" width="12" height="12" rx="3" fill="${li.color}"/>`;
    inner += text(lx + 18, 63, li.label, { size: 11.2, fill: C.sub, anchor: 'start' });
    lx += 130;
  }

  // Horizontal grid
  for (const pct of [0, 25, 50, 75, 100]) {
    const gy = chartY + chartH - (pct / 100) * chartH;
    inner += `<line x1="${chartX}" y1="${gy}" x2="${chartX + chartW}" y2="${gy}" stroke="${pct === 0 ? C.lineStrong : C.line}" stroke-width="${pct === 0 ? 1.2 : 0.8}"${pct === 0 ? '' : ' stroke-dasharray="3 3"'}/>`;
    inner += text(chartX - 10, gy + 4, `${pct}%`, { size: 10.5, fill: C.muted, anchor: 'end' });
  }

  faults.forEach((f, idx) => {
    const gx = chartX + idx * groupW;
    const bw = 21;
    const gap = 8;
    const startX = gx + (groupW - (bw * 4 + gap * 3)) / 2;
    const vals = [
      { v: f.retrievalPreservedRate, color: C.blue },
      { v: f.faqAvailabilityRate, color: C.teal },
      {
        v: Math.min(
          f.kbAvailabilityRate,
          f.docAvailabilityRate,
          f.chunksAvailabilityRate,
          f.graphAvailabilityRate ?? 100,
          f.wikiReadAvailabilityRate ?? 100,
        ),
        color: '#6E9A8E',
      },
      { v: f.chatSuccessRate, color: C.terra },
    ];
    vals.forEach((bar, bi) => {
      const bx = startX + bi * (bw + gap);
      const bh = bar.v === 0 ? 3 : (bar.v / 100) * chartH;
      const by = chartY + chartH - bh;
      inner += `<rect x="${bx}" y="${by}" width="${bw}" height="${bh}" rx="3" fill="${bar.color}" opacity="${bar.v === 0 ? 0.35 : 0.92}"/>`;
      inner += text(bx + bw / 2, by - 6, `${bar.v}%`, { size: 8.4, fill: bar.v === 0 ? C.terra : C.sub, weight: 600 });
    });
    const cnLabel = SCENARIO_LABEL[f.id] || f.id;
    inner += text(gx + groupW / 2, chartY + chartH + 24, cnLabel, { size: 11.5, weight: 600, fill: C.ink });
  });

  fs.writeFileSync(path.join(FIG_DIR, 'fig12-exp-isolation-chart.svg'), svgWrap(W, H, inner), 'utf8');
}

genCandidateComparison();
genArchitecture();
genSequence();
genModuleMap();
genLatencyChart();
genIsolationChart();
console.log('Generated 6 redesigned macro editorial SVGs in', FIG_DIR);
