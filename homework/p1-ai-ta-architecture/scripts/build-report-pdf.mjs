import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';

const REPO_ROOT = 'D:/develop/py_code/yanzhi-assistant';
const FRONTEND_DIR = path.join(REPO_ROOT, 'frontend');
const LAB_DIR = path.join(REPO_ROOT, 'homework', 'p1-ai-ta-architecture');
const MD_PATH = path.join(LAB_DIR, 'design-report.md');
const PDF_PATH = path.join(LAB_DIR, 'design-report.pdf');
const TOC_CACHE_PATH = path.join(LAB_DIR, '.toc-pages.json');

const require = createRequire(`${FRONTEND_DIR}/package.json`);
const { chromium } = require('playwright');

if (!fs.existsSync(MD_PATH)) {
  throw new Error(`Missing report markdown: ${MD_PATH}`);
}

const mdRaw = fs.readFileSync(MD_PATH, 'utf8').replace(/\r\n/g, '\n');

function escHtml(s) {
  return String(s ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function renderInline(raw) {
  // Parse **bold**, *italic*, `code`, and [link](url) safely in nesting order
  // so patterns like **`provider`** render as <strong><span class="mono">provider</span></strong>
  // with ZERO literal asterisks left behind.
  const input = String(raw ?? '');
  let out = '';
  let i = 0;
  while (i < input.length) {
    // Inline code `...`
    if (input[i] === '`') {
      const end = input.indexOf('`', i + 1);
      if (end > i) {
        out += `<span class="mono">${escHtml(input.slice(i + 1, end))}</span>`;
        i = end + 1;
        continue;
      }
    }
    // Bold **...** (recursively render inner inline syntax such as `code`)
    if (input[i] === '*' && input[i + 1] === '*') {
      const end = input.indexOf('**', i + 2);
      if (end > i + 2) {
        out += `<strong>${renderInline(input.slice(i + 2, end))}</strong>`;
        i = end + 2;
        continue;
      }
    }
    // Italic *...*
    if (input[i] === '*' && input[i + 1] !== '*') {
      const end = input.indexOf('*', i + 1);
      if (end > i + 1 && !input.slice(i + 1, end).includes('\n')) {
        out += `<em>${renderInline(input.slice(i + 1, end))}</em>`;
        i = end + 1;
        continue;
      }
    }
    // Markdown link [text](url)
    if (input[i] === '[') {
      const closeBracket = input.indexOf(']', i + 1);
      if (closeBracket > i + 1 && input[closeBracket + 1] === '(') {
        const closeParen = input.indexOf(')', closeBracket + 2);
        if (closeParen > closeBracket + 2) {
          const text = input.slice(i + 1, closeBracket);
          const href = input.slice(closeBracket + 2, closeParen);
          out += `<a href="${escHtml(href)}">${renderInline(text)}</a>`;
          i = closeParen + 1;
          continue;
        }
      }
    }
    out += escHtml(input[i]);
    i += 1;
  }
  return out;
}

function embedImage(alt, src) {
  const abs = path.isAbsolute(src) ? src : path.resolve(LAB_DIR, src);
  if (!fs.existsSync(abs)) {
    throw new Error(`Missing figure referenced in markdown: ${src} (resolved: ${abs})`);
  }
  const ext = path.extname(abs).toLowerCase();
  if (ext === '.svg') {
    const svg = fs.readFileSync(abs, 'utf8').replace(/<\?xml[^?]*\?>\s*/i, '');
    return `<figure class="fig fig-svg"><div class="svg-wrap">${svg}</div><figcaption>${escHtml(alt)}</figcaption></figure>`;
  }
  const mime = ext === '.jpg' || ext === '.jpeg' ? 'image/jpeg' : 'image/png';
  const b64 = fs.readFileSync(abs).toString('base64');
  return `<figure class="fig fig-img"><img src="data:${mime};base64,${b64}" alt="${escHtml(alt)}"/><figcaption>${escHtml(alt)}</figcaption></figure>`;
}

function isTableSeparator(line) {
  return /^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$/.test(line.trim());
}

function splitTableRow(line) {
  let t = line.trim();
  if (t.startsWith('|')) t = t.slice(1);
  if (t.endsWith('|')) t = t.slice(0, -1);
  return t.split('|').map((c) => c.trim());
}

function parsePureMarkdown(md) {
  const lines = md.split('\n');
  const blocks = [];
  const tocItems = [];
  let i = 0;

  while (i < lines.length) {
    const trimmed = lines[i].trim();
    if (!trimmed) {
      i += 1;
      continue;
    }

    // Fenced code block
    if (trimmed.startsWith('```')) {
      const lang = trimmed.slice(3).trim();
      const buf = [];
      i += 1;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        buf.push(lines[i]);
        i += 1;
      }
      blocks.push(`<pre class="code-block" data-lang="${escHtml(lang)}">${escHtml(buf.join('\n'))}</pre>`);
      i += 1;
      continue;
    }

    // Image line ![alt](src)
    const imgMatch = trimmed.match(/^!\[([^\]]*)\]\(([^)]+)\)$/);
    if (imgMatch) {
      blocks.push(embedImage(imgMatch[1], imgMatch[2]));
      i += 1;
      continue;
    }

    // Headings
    const hMatch = trimmed.match(/^(#{1,4})\s+(.*)$/);
    if (hMatch) {
      const level = hMatch[1].length;
      const text = hMatch[2].trim();
      let attr = '';
      if (level <= 2) {
        const idx = tocItems.length;
        tocItems.push({ idx, level, text });
        attr = ` id="sec-${idx}" data-toc-idx="${idx}"`;
      }
      const cls = level === 1 ? ' class="chapter-title"' : '';
      blocks.push(`<h${level}${attr}${cls}>${renderInline(text)}</h${level}>`);
      i += 1;
      continue;
    }

    // GFM table (attach preceding single-line "表 X-Y ..." paragraph as table caption if present)
    if (trimmed.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
      let captionHtml = '';
      if (blocks.length > 0 && /^<p class="tbl-cap">/.test(blocks[blocks.length - 1])) {
        captionHtml = blocks.pop();
      }
      const header = splitTableRow(lines[i]);
      i += 2;
      const rows = [];
      while (i < lines.length && lines[i].trim().includes('|') && lines[i].trim() !== '') {
        rows.push(splitTableRow(lines[i]));
        i += 1;
      }
      const isNumericLike = (txt) => {
        const plain = txt.replace(/\*|`/g, '').trim();
        return /^[\d.,%—–\-+\/ ]+(ms|次|%|行)?$/i.test(plain) || /^OpenAI 兼容$|^Anthropic$/.test(plain);
      };
      const thead = `<thead><tr>${header.map((c) => `<th>${renderInline(c)}</th>`).join('')}</tr></thead>`;
      const tbody = `<tbody>${rows.map((r) => `<tr>${r.map((c) => `<td${isNumericLike(c) ? ' class="num-cell"' : ''}>${renderInline(c)}</td>`).join('')}</tr>`).join('')}</tbody>`;
      const tblCls = header.length === 2 ? 'three-line two-col' : header.length >= 7 ? 'three-line dense' : 'three-line';
      blocks.push(`<div class="table-wrap">${captionHtml}<table class="${tblCls}">${thead}${tbody}</table></div>`);
      continue;
    }

    // Unordered list
    if (/^[-*]\s+/.test(trimmed)) {
      const items = [];
      while (i < lines.length && /^[-*]\s+/.test(lines[i].trim())) {
        items.push(lines[i].trim().replace(/^[-*]\s+/, ''));
        i += 1;
      }
      blocks.push(`<ul class="doc-list">${items.map((it) => `<li>${renderInline(it)}</li>`).join('')}</ul>`);
      continue;
    }

    // Ordered list
    if (/^\d+\.\s+/.test(trimmed)) {
      const items = [];
      while (i < lines.length && /^\d+\.\s+/.test(lines[i].trim())) {
        items.push(lines[i].trim().replace(/^\d+\.\s+/, ''));
        i += 1;
      }
      blocks.push(`<ol class="doc-list">${items.map((it) => `<li>${renderInline(it)}</li>`).join('')}</ol>`);
      continue;
    }

    // Paragraph
    const pBuf = [trimmed];
    i += 1;
    while (
      i < lines.length &&
      lines[i].trim() !== '' &&
      !/^(#{1,4}\s|```|[-*]\s|\d+\.\s|!\[)/.test(lines[i].trim()) &&
      !(lines[i].trim().includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1]))
    ) {
      pBuf.push(lines[i].trim());
      i += 1;
    }
    const pText = pBuf.join('');
    // Detect Chinese table caption paragraph: "表 1-1 ..."
    if (/^表\s*\d+[-—–]\d+\s+/.test(pText) && pText.length <= 60) {
      blocks.push(`<p class="tbl-cap">${renderInline(pText)}</p>`);
    } else if (/^\*\*关键词[：:]\*\*/.test(pText)) {
      blocks.push(`<p class="keywords">${renderInline(pText)}</p>`);
    } else {
      blocks.push(`<p class="body-p">${renderInline(pText)}</p>`);
    }
  }

  return { bodyHtml: blocks.join('\n'), tocItems };
}

function buildCoverHtml() {
  const crestPath = path.join(LAB_DIR, 'figures', 'hnu-crest.png');
  if (!fs.existsSync(crestPath)) {
    throw new Error(`Missing Hainan University crest image: ${crestPath}`);
  }
  const crestB64 = fs.readFileSync(crestPath).toString('base64');
  return `<section class="cover-page">
  <div class="cover-grade-row">
    <table class="cover-grade-box">
      <thead>
        <tr><th>评阅教师</th><th>设计成绩</th><th>评阅日期</th></tr>
      </thead>
      <tbody>
        <tr><td>&nbsp;</td><td>&nbsp;</td><td>&nbsp;</td></tr>
      </tbody>
    </table>
  </div>
  <div class="cover-center">
    <p class="cover-school">海南大学计算机科学与技术学院</p>
    <p class="cover-course">《软件体系结构》</p>
    <p class="cover-doc-type">课程大作业报告</p>
    <div class="cover-crest-wrap">
      <img class="cover-crest" src="data:image/png;base64,${crestB64}" alt="海南大学校徽"/>
    </div>
  </div>
  <table class="cover-info">
    <tr><td class="k">班　　级：</td><td class="v">26级硕士计算机科学与技术</td></tr>
    <tr><td class="k">成　　员：</td><td class="v">陆顺鑫（26210812000010，队长）</td></tr>
    <tr><td class="k"></td><td class="v">Salami Moses Victor（26550854040004）</td></tr>
    <tr><td class="k">指导老师：</td><td class="v">张雨</td></tr>
    <tr><td class="k">完成日期：</td><td class="v">2026年12月24日</td></tr>
  </table>
</section>`;
}

function buildTocHtml(tocItems, pageMap) {
  const rows = tocItems.map((it) => {
    const pg = pageMap && pageMap[it.idx] ? String(pageMap[it.idx]) : '00';
    const cls = it.level === 1 ? 'toc-l1' : 'toc-l2';
    return `<div class="toc-row ${cls}"><span class="toc-text">${escHtml(it.text)}</span><span class="toc-dots"></span><span class="toc-pg">${pg}</span></div>`;
  }).join('\n');
  return `<section class="toc-page">
  <p class="toc-heading">目　录</p>
  <div class="toc-list">
    ${rows}
  </div>
</section>`;
}

function wrapHtml(coverHtml, tocHtml, bodyHtml) {
  return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8"/>
<title>面向课程资料的 AI 助教：可替换 LLM 与故障降级</title>
<style>
  @page {
    size: A4;
    margin: 25mm 23mm 25mm 23mm;
  }
  @page :first {
    margin: 0;
  }
  * {
    box-sizing: border-box;
  }
  body {
    margin: 0;
    color: #000000;
    background: #ffffff;
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-size: 12pt;
    line-height: 1.56;
  }

  /* Cover Page - Official Hainan University Template */
  .cover-page {
    width: 210mm;
    height: 296mm;
    padding: 20mm 22mm 24mm 22mm;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    align-items: center;
    page-break-after: always;
    break-after: page;
    overflow: hidden;
  }
  .cover-grade-row {
    width: 100%;
    display: flex;
    justify-content: flex-end;
    margin-bottom: 4mm;
  }
  .cover-grade-box {
    width: 90mm;
    border-collapse: collapse;
    font-family: "SimSun", "宋体", serif;
    font-size: 10.5pt;
    color: #000000;
  }
  .cover-grade-box th,
  .cover-grade-box td {
    width: 30mm;
    border: 0.8pt solid #000000;
    text-align: center;
    vertical-align: middle;
    font-weight: 400;
  }
  .cover-grade-box th {
    height: 8.5mm;
    padding: 1.5mm 2mm;
  }
  .cover-grade-box td {
    height: 11.5mm;
    padding: 2mm;
  }
  .cover-center {
    text-align: center;
    width: 100%;
    margin: 2mm 0 4mm 0;
  }
  .cover-school {
    margin: 0 0 9mm 0;
    font-family: "SimHei", "黑体", sans-serif;
    font-size: 22pt;
    font-weight: 700;
    color: #000000;
    letter-spacing: 1px;
  }
  .cover-course {
    margin: 0 0 8mm 0;
    font-family: "SimHei", "黑体", sans-serif;
    font-size: 22pt;
    font-weight: 700;
    color: #000000;
    letter-spacing: 2px;
  }
  .cover-doc-type {
    margin: 0 0 11mm 0;
    font-family: "SimHei", "黑体", sans-serif;
    font-size: 22pt;
    font-weight: 700;
    letter-spacing: 2px;
    color: #000000;
  }
  .cover-crest-wrap {
    margin: 4mm auto 4mm auto;
    text-align: center;
  }
  .cover-crest {
    width: 36mm;
    height: auto;
    display: inline-block;
  }
  .cover-info {
    width: 138mm;
    border-collapse: collapse;
    margin: 0 auto 8mm auto;
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-size: 14pt;
  }
  .cover-info td {
    padding: 11px 4px 3px 4px;
    border: none;
    color: #000000;
    vertical-align: bottom;
    line-height: 1.45;
  }
  .cover-info td.k {
    width: 34mm;
    text-align: right;
    padding-right: 6px;
    font-family: "SimHei", "黑体", sans-serif;
    font-weight: 700;
    white-space: nowrap;
  }
  .cover-info td.v {
    text-align: center;
    border-bottom: 1pt solid #000000;
    padding-bottom: 3px;
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-weight: 400;
  }

  /* Word-Style TOC Page */
  .toc-page {
    page-break-after: always;
    break-after: page;
  }
  .toc-heading {
    margin: 6mm 0 10mm 0;
    text-align: center;
    font-family: "SimHei", "黑体", sans-serif;
    font-size: 16pt;
    font-weight: 700;
    color: #000000;
    letter-spacing: 6px;
  }
  .toc-list {
    width: 100%;
  }
  .toc-row {
    display: flex;
    align-items: baseline;
    line-height: 1.78;
    color: #000000;
  }
  .toc-l1 {
    font-family: "Times New Roman", "SimHei", "黑体", sans-serif;
    font-size: 11.5pt;
    font-weight: 700;
    margin-top: 4px;
  }
  .toc-l2 {
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-size: 10.5pt;
    padding-left: 18px;
  }
  .toc-text {
    flex-shrink: 0;
    white-space: nowrap;
  }
  .toc-dots {
    flex: 1 1 auto;
    border-bottom: 1px dotted #555555;
    margin: 0 6px;
    transform: translateY(-3px);
  }
  .toc-pg {
    flex-shrink: 0;
    min-width: 18px;
    text-align: right;
    font-family: "Times New Roman", serif;
    font-size: 10.5pt;
    font-weight: 400;
  }

  /* Body - Classic Chinese Academic Word Typography */
  .report-body {
    width: 100%;
  }
  .report-body h1.chapter-title {
    margin: 22pt 0 9pt 0;
    text-align: center;
    font-family: "Times New Roman", "SimHei", "黑体", sans-serif;
    font-size: 16pt;
    font-weight: 700;
    line-height: 1.35;
    color: #000000;
    page-break-after: avoid;
    break-after: avoid;
  }
  .report-body > h1.chapter-title:first-child {
    margin-top: 2mm;
  }
  /* Only break cleanly after Abstract into Chapter 1; let Chapters 2-4 flow naturally with zero giant whitespace voids */
  .report-body > h1#sec-1 {
    page-break-before: always;
    break-before: page;
    margin-top: 2mm;
  }
  .report-body h2 {
    margin: 14pt 0 7pt 0;
    text-align: left;
    font-family: "Times New Roman", "SimHei", "黑体", sans-serif;
    font-size: 13.5pt;
    font-weight: 700;
    line-height: 1.35;
    color: #000000;
    page-break-after: avoid;
    break-after: avoid;
  }
  .report-body h3 {
    margin: 10pt 0 5pt 0;
    text-align: left;
    font-family: "Times New Roman", "SimHei", "黑体", sans-serif;
    font-size: 12pt;
    font-weight: 700;
    line-height: 1.35;
    color: #000000;
    page-break-after: avoid;
    break-after: avoid;
  }
  .report-body p.body-p {
    margin: 0 0 7pt 0;
    text-indent: 2em;
    text-align: justify;
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-size: 12pt;
    line-height: 1.56;
    orphans: 3;
    widows: 3;
  }
  .report-body p.keywords {
    margin: 10pt 0 6pt 0;
    text-indent: 0;
    text-align: justify;
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-size: 11.5pt;
    line-height: 1.5;
  }
  .report-body .doc-list {
    margin: 3pt 0 7pt 0;
    padding-left: 2.2em;
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-size: 12pt;
    line-height: 1.5;
  }
  .report-body .doc-list li {
    margin-bottom: 3pt;
    text-align: justify;
  }
  /* Seamless inline technical identifiers matching Chinese Word typography */
  .mono {
    font-family: "Times New Roman", "SimSun", serif;
    font-size: 1em;
    color: #000000;
    background: none;
    border: none;
    padding: 0;
  }
  a {
    color: #000000;
    text-decoration: none;
  }

  /* Minimalist Word code block */
  pre.code-block {
    margin: 6pt 0 9pt 0;
    padding: 7pt 9pt;
    background: #fafafa;
    border: 0.5pt solid #b0b0b0;
    font-family: Consolas, "Courier New", monospace;
    font-size: 8.5pt;
    line-height: 1.42;
    color: #000000;
    white-space: pre-wrap;
    word-break: break-word;
    break-inside: avoid;
    page-break-inside: avoid;
  }

  /* Chinese Academic Three-Line Tables */
  .table-wrap {
    margin: 9pt 0 12pt 0;
  }
  p.tbl-cap {
    margin: 0 0 4pt 0;
    text-align: center;
    text-indent: 0;
    font-family: "Times New Roman", "SimHei", "黑体", sans-serif;
    font-size: 10.5pt;
    font-weight: 700;
    color: #000000;
    break-after: avoid;
    page-break-after: avoid;
  }
  table.three-line {
    width: 100%;
    border-collapse: collapse;
    border-top: 1.5pt solid #000000;
    border-bottom: 1.5pt solid #000000;
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-size: 9.2pt;
    line-height: 1.44;
    color: #000000;
  }
  table.three-line thead {
    display: table-header-group;
  }
  table.three-line tr {
    break-inside: avoid;
    page-break-inside: avoid;
  }
  table.three-line thead th {
    border-bottom: 0.75pt solid #000000;
    padding: 5pt 4pt;
    font-weight: 700;
    text-align: center;
    vertical-align: middle;
    background: #ffffff;
    color: #000000;
    white-space: nowrap;
  }
  table.three-line.dense {
    font-size: 8.6pt;
  }
  table.three-line.dense thead th,
  table.three-line.dense tbody td {
    padding: 4.5pt 3.5pt;
  }
  table.three-line tbody td {
    border: none;
    padding: 4.5pt 5pt;
    vertical-align: top;
    text-align: left;
    word-break: break-word;
    background: #ffffff;
    color: #000000;
  }
  table.three-line tbody td.num-cell {
    white-space: nowrap;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  table.three-line tbody td:first-child {
    font-weight: 400;
    white-space: nowrap;
  }
  table.three-line.two-col tbody td:first-child {
    width: 19%;
    text-align: center;
  }
  table.three-line.two-col tbody td:nth-child(2) {
    width: 81%;
  }
  /* Subtle horizontal row separators only on dense tables for readability */
  table.three-line tbody tr + tr td {
    border-top: 0.25pt solid #d9d9d9;
  }

  /* Figures */
  figure.fig {
    margin: 8pt 0 10pt 0;
    padding: 0;
    background: #ffffff;
    border: none;
    text-align: center;
    break-inside: avoid;
    page-break-inside: avoid;
  }
  figure.fig-svg .svg-wrap svg {
    width: 100%;
    max-height: 118mm;
    height: auto;
    display: block;
    margin: 0 auto;
  }
  figure.fig-img img {
    max-width: 100%;
    max-height: 112mm;
    width: auto;
    height: auto;
    display: block;
    margin: 0 auto;
    border: 0.5pt solid #cccccc;
  }
  figcaption {
    margin-top: 4pt;
    font-family: "Times New Roman", "SimSun", "宋体", serif;
    font-size: 10.5pt;
    color: #000000;
    text-align: center;
    line-height: 1.4;
  }
</style>
</head>
<body>
${coverHtml}
${tocHtml}
<main class="report-body">
${bodyHtml}
</main>
</body>
</html>`;
}

function countPdfPages(buf) {
  const s = buf.toString('latin1');
  const m = s.match(/\/Type\s*\/Page(?![a-zA-Z])/g);
  return m ? m.length : 0;
}

const { bodyHtml, tocItems } = parsePureMarkdown(mdRaw);
const coverHtml = buildCoverHtml();

const pdfOpts = {
  format: 'A4',
  printBackground: true,
  preferCSSPageSize: true,
  displayHeaderFooter: true,
  headerTemplate: '<div></div>',
  footerTemplate: `<div style="width:100%;font-size:9.5pt;color:#000000;text-align:center;font-family:'Times New Roman','SimSun',serif;"><span class="pageNumber"></span></div>`,
};

const browser = await chromium.launch({ headless: true });
let finalPageCount = 0;
const pageMap = {};
try {
  const page = await browser.newPage();

  // Pass 1: Load HTML with placeholder TOC page numbers and measure exact printed page of each heading.
  const pass1Html = wrapHtml(coverHtml, buildTocHtml(tocItems, null), bodyHtml);
  await page.setContent(pass1Html, { waitUntil: 'load' });
  await page.emulateMedia({ media: 'print' });

  for (const item of tocItems) {
    // Keep heading + its immediate next block element visible (respecting break-after: avoid), hide all subsequent siblings.
    await page.evaluate((idx) => {
      const target = document.getElementById(`sec-${idx}`);
      if (!target) return;
      const children = [...document.querySelectorAll('.report-body > *')];
      let hideAfter = -1;
      const tPos = children.indexOf(target);
      if (tPos >= 0) {
        hideAfter = tPos + 1 < children.length ? tPos + 1 : tPos;
      }
      children.forEach((el, i) => {
        if (i <= hideAfter) {
          el.style.removeProperty('display');
        } else {
          el.style.display = 'none';
        }
      });
    }, item.idx);
    const buf = await page.pdf(pdfOpts);
    pageMap[item.idx] = countPdfPages(buf);
  }

  // Pass 2: Restore all content with exact TOC page numbers and render final PDF.
  const finalHtml = wrapHtml(coverHtml, buildTocHtml(tocItems, pageMap), bodyHtml);
  await page.setContent(finalHtml, { waitUntil: 'load' });
  await page.emulateMedia({ media: 'print' });
  const finalBuf = await page.pdf(pdfOpts);
  fs.writeFileSync(PDF_PATH, finalBuf);
  finalPageCount = countPdfPages(finalBuf);

  fs.writeFileSync(TOC_CACHE_PATH, JSON.stringify({ tocItems, pageMap, totalPages: finalPageCount }, null, 2), 'utf8');
} finally {
  await browser.close();
}

const sizeKB = Math.round((fs.statSync(PDF_PATH).size / 1024) * 10) / 10;
console.log(`Generated PDF: ${PDF_PATH}`);
console.log(`Size: ${sizeKB} KB`);
console.log(`Page count: ${finalPageCount} (1 cover + 1 TOC + ${finalPageCount - 2} body pages)`);
console.log('TOC page map:', tocItems.map((it) => `${it.text} -> p.${pageMap[it.idx]}`).join(' | '));
if (finalPageCount < 22) {
  console.warn(`WARNING: Body pages (${finalPageCount - 2}) < 20.`);
}
