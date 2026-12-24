import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { createRequire } from 'node:module';

const REPO_ROOT = 'D:/develop/py_code/yanzhi-assistant';
const FRONTEND_DIR = path.join(REPO_ROOT, 'frontend');
const LAB_DIR = path.join(REPO_ROOT, 'homework', 'p1-ai-ta-architecture');
const MD_PATH = path.join(LAB_DIR, 'design-report.md');
const DOCX_PATH = path.join(LAB_DIR, 'design-report.docx');
const TOC_CACHE_PATH = path.join(LAB_DIR, '.toc-pages.json');

const require = createRequire(`${FRONTEND_DIR}/package.json`);
const { chromium } = require('playwright');

if (!fs.existsSync(MD_PATH)) throw new Error(`Missing markdown: ${MD_PATH}`);

// Minimal pure-Node ZIP builder (STORE or DEFLATE) with CRC32
const crcTable = new Uint32Array(256);
for (let n = 0; n < 256; n++) {
  let c = n;
  for (let k = 0; k < 8; k++) c = (c & 1) ? (0xedb88320 ^ (c >>> 1)) : (c >>> 1);
  crcTable[n] = c >>> 0;
}
function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) c = crcTable[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}
function buildZip(entries) {
  const localParts = [];
  const centralParts = [];
  let offset = 0;
  for (const { name, data } of entries) {
    const nameBuf = Buffer.from(name, 'utf8');
    const raw = Buffer.isBuffer(data) ? data : Buffer.from(data, 'utf8');
    const compressed = zlib.deflateRawSync(raw);
    const crc = crc32(raw);

    const lh = Buffer.alloc(30 + nameBuf.length);
    lh.writeUInt32LE(0x04034b50, 0);
    lh.writeUInt16LE(20, 4);
    lh.writeUInt16LE(0, 6);
    lh.writeUInt16LE(8, 8);
    lh.writeUInt16LE(0, 10);
    lh.writeUInt16LE(0, 12);
    lh.writeUInt32LE(crc, 14);
    lh.writeUInt32LE(compressed.length, 18);
    lh.writeUInt32LE(raw.length, 22);
    lh.writeUInt16LE(nameBuf.length, 26);
    lh.writeUInt16LE(0, 28);
    nameBuf.copy(lh, 30);
    localParts.push(lh, compressed);

    const ch = Buffer.alloc(46 + nameBuf.length);
    ch.writeUInt32LE(0x02014b50, 0);
    ch.writeUInt16LE(20, 4);
    ch.writeUInt16LE(20, 6);
    ch.writeUInt16LE(0, 8);
    ch.writeUInt16LE(8, 10);
    ch.writeUInt16LE(0, 12);
    ch.writeUInt16LE(0, 14);
    ch.writeUInt32LE(crc, 16);
    ch.writeUInt32LE(compressed.length, 20);
    ch.writeUInt32LE(raw.length, 24);
    ch.writeUInt16LE(nameBuf.length, 28);
    ch.writeUInt16LE(0, 30);
    ch.writeUInt16LE(0, 32);
    ch.writeUInt16LE(0, 34);
    ch.writeUInt16LE(0, 36);
    ch.writeUInt32LE(0, 38);
    ch.writeUInt32LE(offset, 42);
    nameBuf.copy(ch, 46);
    centralParts.push(ch);

    offset += lh.length + compressed.length;
  }
  const centralLen = centralParts.reduce((s, b) => s + b.length, 0);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(0, 4);
  eocd.writeUInt16LE(0, 6);
  eocd.writeUInt16LE(entries.length, 8);
  eocd.writeUInt16LE(entries.length, 10);
  eocd.writeUInt32LE(centralLen, 12);
  eocd.writeUInt32LE(offset, 16);
  eocd.writeUInt16LE(0, 20);
  return Buffer.concat([...localParts, ...centralParts, eocd]);
}

function xmlEsc(s) {
  return String(s ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function pngDimensions(buf) {
  // PNG IHDR starts at byte 16 (width uint32 BE, height uint32 BE)
  return { w: buf.readUInt32BE(16), h: buf.readUInt32BE(20) };
}

function runsXml(text, opts = {}) {
  const {
    font = 'SimSun',
    ascii = 'Times New Roman',
    sz = 24, // half-points (24 = 12pt)
    bold = false,
    italic = false,
    underline = false,
  } = opts;
  const rPr = (isBold, isItalic, fAscii = ascii, fEA = font, size = sz) =>
    `<w:rPr><w:rFonts w:ascii="${fAscii}" w:hAnsi="${fAscii}" w:eastAsia="${fEA}" w:cs="${fAscii}"/>${isBold ? '<w:b/><w:bCs/>' : ''}${isItalic ? '<w:i/>' : ''}${underline ? '<w:u w:val="single"/>' : ''}<w:color w:val="000000"/><w:sz w:val="${size}"/><w:szCs w:val="${size}"/></w:rPr>`;

  // Parse nested inline markdown (**bold**, *italic*, `code`) safely so **`provider`** renders cleanly without literal **
  const input = String(text ?? '');
  const out = [];
  let i = 0;
  const emitRuns = (str, isBold, isItalic) => {
    let k = 0;
    let buf = '';
    const flush = () => {
      if (!buf) return;
      out.push(`<w:r>${rPr(isBold, isItalic)}<w:t xml:space="preserve">${xmlEsc(buf)}</w:t></w:r>`);
      buf = '';
    };
    while (k < str.length) {
      if (str[k] === '`') {
        const end = str.indexOf('`', k + 1);
        if (end > k) {
          flush();
          out.push(`<w:r>${rPr(isBold, isItalic, 'Consolas', font, Math.max(16, sz - 2))}<w:t xml:space="preserve">${xmlEsc(str.slice(k + 1, end))}</w:t></w:r>`);
          k = end + 1;
          continue;
        }
      }
      if (str[k] === '*' && str[k + 1] === '*') {
        const end = str.indexOf('**', k + 2);
        if (end > k + 2) {
          flush();
          emitRuns(str.slice(k + 2, end), true, isItalic);
          k = end + 2;
          continue;
        }
      }
      if (str[k] === '*' && str[k + 1] !== '*') {
        const end = str.indexOf('*', k + 1);
        if (end > k + 1 && !str.slice(k + 1, end).includes('\n')) {
          flush();
          emitRuns(str.slice(k + 1, end), isBold, true);
          k = end + 1;
          continue;
        }
      }
      buf += str[k];
      k += 1;
    }
    flush();
  };
  emitRuns(input, bold, italic);
  return out.join('');
}

function pXml(innerRuns, pPr = '') {
  return `<w:p>${pPr ? `<w:pPr>${pPr}</w:pPr>` : ''}${innerRuns}</w:p>`;
}

function pageBreakXml() {
  return `<w:p><w:r><w:br w:type="page"/></w:r></w:p>`;
}

function tableXml(header, rows, options = {}) {
  const { sz = 18, borders = 'three-line' } = options;
  const cols = header.length;
  const totalTwips = 9072; // ~16.0 cm printable width (A4 21cm - 2*2.5cm)
  const visLen = (s) => {
    const clean = String(s ?? '').replace(/\*|`/g, '');
    let w = 0;
    for (const ch of clean) w += ch.charCodeAt(0) > 127 ? 2 : 1.05;
    return w;
  };
  let colWidths;
  if (cols === 2) {
    colWidths = [1700, totalTwips - 1700];
  } else {
    const rawWeights = header.map((h, ci) => {
      const maxCell = rows.reduce((m, r) => Math.max(m, visLen(r[ci] || '')), visLen(h));
      return Math.max(7, Math.min(48, maxCell));
    });
    const sumW = rawWeights.reduce((a, b) => a + b, 0) || 1;
    colWidths = rawWeights.map((w) => Math.floor((w / sumW) * totalTwips));
    // Give rounding remainder to widest column
    const rem = totalTwips - colWidths.reduce((a, b) => a + b, 0);
    const maxIdx = colWidths.indexOf(Math.max(...colWidths));
    if (maxIdx >= 0) colWidths[maxIdx] += rem;
  }
  const grid = `<w:tblGrid>${colWidths.map((cw) => `<w:gridCol w:w="${cw}"/>`).join('')}</w:tblGrid>`;

  const tblBorders = borders === 'three-line'
    ? `<w:tblBorders>
        <w:top w:val="single" w:sz="12" w:space="0" w:color="000000"/>
        <w:bottom w:val="single" w:sz="12" w:space="0" w:color="000000"/>
        <w:left w:val="none"/><w:right w:val="none"/>
        <w:insideH w:val="single" w:sz="2" w:space="0" w:color="D9D9D9"/>
        <w:insideV w:val="none"/>
      </w:tblBorders>`
    : `<w:tblBorders>
        <w:top w:val="none"/><w:bottom w:val="none"/>
        <w:left w:val="none"/><w:right w:val="none"/>
        <w:insideH w:val="none"/><w:insideV w:val="none"/>
      </w:tblBorders>`;

  const tblPr = `<w:tblPr>
    <w:tblW w:w="${totalTwips}" w:type="dxa"/>
    <w:jc w:val="center"/>
    ${tblBorders}
    <w:tblCellMar>
      <w:top w:w="65" w:type="dxa"/><w:bottom w:w="65" w:type="dxa"/>
      <w:left w:w="80" w:type="dxa"/><w:right w:w="80" w:type="dxa"/>
    </w:tblCellMar>
  </w:tblPr>`;

  const cellXml = (text, isHeader, jc = 'left', cw = colWidths[0]) => {
    const tcBorders = isHeader
      ? `<w:tcBorders><w:bottom w:val="single" w:sz="6" w:space="0" w:color="000000"/></w:tcBorders>`
      : '';
    return `<w:tc>
      <w:tcPr><w:tcW w:w="${cw}" w:type="dxa"/>${tcBorders}<w:vAlign w:val="center"/></w:tcPr>
      ${pXml(runsXml(text, { sz, bold: isHeader }), `<w:spacing w:line="280" w:lineRule="auto" w:before="20" w:after="20"/><w:jc w:val="${jc}"/>`)}
    </w:tc>`;
  };

  const isNum = (t) => /^[\d.,%—–\-+\/ ]+(ms|次|%|行)?$/i.test(String(t ?? '').replace(/\*|`/g, '').trim());
  const headRow = `<w:tr><w:trPr><w:tblHeader/><w:cantSplit/></w:trPr>${header.map((h, ci) => cellXml(h, true, 'center', colWidths[ci])).join('')}</w:tr>`;
  const bodyRows = rows.map((r) => `<w:tr><w:trPr><w:cantSplit/></w:trPr>${r.map((c, ci) => cellXml(c, false, (cols === 2 && ci === 0) || isNum(c) ? 'center' : 'left', colWidths[ci])).join('')}</w:tr>`).join('');
  return `<w:tbl>${tblPr}${grid}${headRow}${bodyRows}</w:tbl>`;
}

function imageDrawingXml(rId, idNum, widthPx, heightPx, name, opts = {}) {
  // Fit cleanly within 15.6 cm wide x 10.6 cm tall (or custom cap for cover crest)
  const maxW = (opts.maxWCm ?? 15.6) / 2.54 * 914400; // EMUs
  const maxH = (opts.maxHCm ?? 10.6) / 2.54 * 914400;
  let cx = widthPx * 9525;
  let cy = heightPx * 9525;
  const scale = opts.fitToBox
    ? Math.min(maxW / cx, maxH / cy)
    : Math.min(maxW / cx, maxH / cy, 1);
  cx = Math.round(cx * scale);
  cy = Math.round(cy * scale);
  const pSpacing = opts.pSpacing ?? '<w:spacing w:before="120" w:after="60"/><w:keepNext/>';
  return `<w:p><w:pPr><w:jc w:val="center"/>${pSpacing}</w:pPr><w:r><w:drawing>
    <wp:inline distT="0" distB="0" distL="0" distR="0" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing">
      <wp:extent cx="${cx}" cy="${cy}"/>
      <wp:docPr id="${idNum}" name="${xmlEsc(name)}"/>
      <a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
        <a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">
          <pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">
            <pic:nvPicPr><pic:cNvPr id="${idNum}" name="${xmlEsc(name)}"/><pic:cNvPicPr/></pic:nvPicPr>
            <pic:blipFill><a:blip r:embed="${rId}" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>
            <pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="${cx}" cy="${cy}"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr>
          </pic:pic>
        </a:graphicData>
      </a:graphic>
    </wp:inline>
  </w:drawing></w:r></w:p>`;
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

const mdRaw = fs.readFileSync(MD_PATH, 'utf8').replace(/\r\n/g, '\n');
const tocData = fs.existsSync(TOC_CACHE_PATH) ? JSON.parse(fs.readFileSync(TOC_CACHE_PATH, 'utf8')) : { tocItems: [], pageMap: {} };

// Rasterize all referenced SVGs to crisp 2x PNG buffers in memory
const mediaEntries = []; // { fileName, data, w, h, rId }
const mediaBySrc = new Map();
let mediaSeq = 1;

const lines = mdRaw.split('\n');
const svgSources = [];
for (const l of lines) {
  const m = l.trim().match(/^!\[([^\]]*)\]\(([^)]+)\)$/);
  if (m && path.extname(m[2]).toLowerCase() === '.svg') svgSources.push(m[2]);
}

const svgPngBuffers = new Map();
if (svgSources.length > 0) {
  const browser = await chromium.launch({ headless: true });
  try {
    const page = await browser.newPage({ viewport: { width: 1100, height: 760 }, deviceScaleFactor: 2 });
    for (const src of svgSources) {
      const abs = path.resolve(LAB_DIR, src);
      const svg = fs.readFileSync(abs, 'utf8');
      await page.setContent(`<html><body style="margin:0;padding:0;background:#fff">${svg}</body></html>`);
      const buf = await page.locator('svg').screenshot();
      svgPngBuffers.set(src, buf);
    }
  } finally {
    await browser.close();
  }
}

function registerImage(src) {
  if (mediaBySrc.has(src)) return mediaBySrc.get(src);
  const abs = path.resolve(LAB_DIR, src);
  const isSvg = path.extname(src).toLowerCase() === '.svg';
  const buf = isSvg ? svgPngBuffers.get(src) : fs.readFileSync(abs);
  const { w, h } = pngDimensions(buf);
  const fileName = `image${mediaSeq}.png`;
  const rId = `rIdImg${mediaSeq}`;
  const item = { fileName, data: buf, w, h, rId, idNum: mediaSeq };
  mediaSeq += 1;
  mediaEntries.push(item);
  mediaBySrc.set(src, item);
  return item;
}

// Build Cover Page XML (Official Hainan University template, single page)
const crestImg = registerImage('figures/hnu-crest.png');
const gradeBoxTable = `<w:tbl>
  <w:tblPr>
    <w:tblW w:w="5100" w:type="dxa"/><w:jc w:val="right"/>
    <w:tblBorders>
      <w:top w:val="single" w:sz="6" w:space="0" w:color="000000"/>
      <w:left w:val="single" w:sz="6" w:space="0" w:color="000000"/>
      <w:bottom w:val="single" w:sz="6" w:space="0" w:color="000000"/>
      <w:right w:val="single" w:sz="6" w:space="0" w:color="000000"/>
      <w:insideH w:val="single" w:sz="6" w:space="0" w:color="000000"/>
      <w:insideV w:val="single" w:sz="6" w:space="0" w:color="000000"/>
    </w:tblBorders>
    <w:tblCellMar><w:top w:w="60" w:type="dxa"/><w:bottom w:w="60" w:type="dxa"/><w:left w:w="60" w:type="dxa"/><w:right w:w="60" w:type="dxa"/></w:tblCellMar>
  </w:tblPr>
  <w:tblGrid><w:gridCol w:w="1700"/><w:gridCol w:w="1700"/><w:gridCol w:w="1700"/></w:tblGrid>
  <w:tr><w:trPr><w:trHeight w:val="400" w:hRule="atLeast"/><w:cantSplit/></w:trPr>
    ${['评阅教师', '设计成绩', '评阅日期'].map((h) => `<w:tc><w:tcPr><w:tcW w:w="1700" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr>${pXml(runsXml(h, { font: 'SimSun', sz: 21 }), '<w:jc w:val="center"/><w:spacing w:before="0" w:after="0"/>')}</w:tc>`).join('')}
  </w:tr>
  <w:tr><w:trPr><w:trHeight w:val="560" w:hRule="atLeast"/><w:cantSplit/></w:trPr>
    ${[0, 1, 2].map(() => `<w:tc><w:tcPr><w:tcW w:w="1700" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr>${pXml('', '<w:jc w:val="center"/><w:spacing w:before="0" w:after="0"/>')}</w:tc>`).join('')}
  </w:tr>
</w:tbl>`;

const coverParas = [
  pXml(runsXml('海南大学计算机科学与技术学院', { font: 'SimHei', sz: 44, bold: true }), '<w:jc w:val="center"/><w:spacing w:before="420" w:after="220"/>'),
  pXml(runsXml('《软件体系结构》', { font: 'SimHei', sz: 44, bold: true }), '<w:jc w:val="center"/><w:spacing w:before="0" w:after="180"/>'),
  pXml(runsXml('课程大作业报告', { font: 'SimHei', sz: 44, bold: true }), '<w:jc w:val="center"/><w:spacing w:before="0" w:after="260"/>'),
  imageDrawingXml(crestImg.rId, crestImg.idNum, crestImg.w, crestImg.h, '海南大学校徽', { maxWCm: 3.4, maxHCm: 4.1, fitToBox: true, pSpacing: '<w:spacing w:before="80" w:after="420"/>' }),
];

const infoRows = [
  ['班　　级：', '26级硕士计算机科学与技术'],
  ['成　　员：', '陆顺鑫（26210812000010，队长）'],
  ['', 'Salami Moses Victor（26550854040004）'],
  ['指导老师：', '张雨'],
  ['完成日期：', '2026年12月24日'],
];
const coverTable = `<w:tbl>
  <w:tblPr>
    <w:tblW w:w="7600" w:type="dxa"/><w:jc w:val="center"/>
    <w:tblBorders><w:top w:val="none"/><w:bottom w:val="none"/><w:left w:val="none"/><w:right w:val="none"/><w:insideH w:val="none"/><w:insideV w:val="none"/></w:tblBorders>
    <w:tblCellMar><w:top w:w="90" w:type="dxa"/><w:bottom w:w="60" w:type="dxa"/><w:left w:w="60" w:type="dxa"/><w:right w:w="60" w:type="dxa"/></w:tblCellMar>
  </w:tblPr>
  <w:tblGrid><w:gridCol w:w="2100"/><w:gridCol w:w="5500"/></w:tblGrid>
  ${infoRows.map(([k, v]) => `<w:tr><w:trPr><w:cantSplit/></w:trPr>
    <w:tc><w:tcPr><w:tcW w:w="2100" w:type="dxa"/><w:vAlign w:val="bottom"/></w:tcPr>${pXml(runsXml(k, { font: 'SimHei', sz: 28, bold: true }), '<w:jc w:val="right"/><w:spacing w:before="0" w:after="0" w:line="300" w:lineRule="auto"/>')}</w:tc>
    <w:tc><w:tcPr><w:tcW w:w="5500" w:type="dxa"/><w:tcBorders><w:bottom w:val="single" w:sz="6" w:space="0" w:color="000000"/></w:tcBorders><w:vAlign w:val="bottom"/></w:tcPr>${pXml(runsXml(v, { font: 'SimSun', sz: 28 }), '<w:jc w:val="center"/><w:spacing w:before="0" w:after="0" w:line="300" w:lineRule="auto"/>')}</w:tc>
  </w:tr>`).join('')}
</w:tbl>`;

// Build TOC Page XML (dotted leaders + exact page numbers from PDF pass)
const tocParas = [
  pXml(runsXml('目　录', { font: 'SimHei', sz: 32, bold: true }), '<w:jc w:val="center"/><w:spacing w:before="200" w:after="360"/>'),
  ...(tocData.tocItems || []).map((it) => {
    const pg = String(tocData.pageMap?.[it.idx] ?? '');
    const isL1 = it.level === 1;
    const leftInd = isL1 ? 0 : 420;
    const tabs = `<w:tabs><w:tab w:val="right" w:leader="dot" w:pos="9072"/></w:tabs>`;
    const r = runsXml(it.text, { font: isL1 ? 'SimHei' : 'SimSun', sz: isL1 ? 23 : 21, bold: isL1 })
      + `<w:r><w:tab/></w:r>`
      + runsXml(pg, { font: 'SimSun', sz: 21, bold: false });
    return pXml(r, `${tabs}<w:ind w:left="${leftInd}"/><w:spacing w:before="${isL1 ? 90 : 20}" w:after="40" w:line="320" w:lineRule="auto"/>`);
  }),
];

// Parse body Markdown into Word XML elements
const bodyNodes = [];
let i = 0;
let h1Count = 0;

while (i < lines.length) {
  const trimmed = lines[i].trim();
  if (!trimmed) { i += 1; continue; }

  if (trimmed.startsWith('```')) {
    const buf = [];
    i += 1;
    while (i < lines.length && !lines[i].trim().startsWith('```')) {
      buf.push(lines[i]);
      i += 1;
    }
    const codeLines = buf.map((ln) =>
      pXml(
        `<w:r><w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:eastAsia="SimSun"/><w:color w:val="000000"/><w:sz w:val="17"/><w:szCs w:val="17"/></w:rPr><w:t xml:space="preserve">${xmlEsc(ln || ' ')}</w:t></w:r>`,
        '<w:shd w:val="clear" w:color="auto" w:fill="FAFAFA"/><w:pBdr><w:left w:val="single" w:sz="4" w:space="6" w:color="B0B0B0"/><w:right w:val="single" w:sz="4" w:space="6" w:color="B0B0B0"/></w:pBdr><w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"/>'
      )
    );
    bodyNodes.push(
      `<w:tbl><w:tblPr><w:tblW w:w="9072" w:type="dxa"/><w:tblBorders><w:top w:val="single" w:sz="4" w:color="B0B0B0"/><w:bottom w:val="single" w:sz="4" w:color="B0B0B0"/><w:left w:val="single" w:sz="4" w:color="B0B0B0"/><w:right w:val="single" w:sz="4" w:color="B0B0B0"/></w:tblBorders><w:tblCellMar><w:top w:w="90" w:type="dxa"/><w:bottom w:w="90" w:type="dxa"/><w:left w:w="130" w:type="dxa"/><w:right w:w="130" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid><w:gridCol w:w="9072"/></w:tblGrid><w:tr><w:trPr><w:cantSplit/></w:trPr><w:tc><w:tcPr><w:tcW w:w="9072" w:type="dxa"/><w:shd w:val="clear" w:fill="FAFAFA"/></w:tcPr>${buf.map((ln) => pXml(`<w:r><w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:eastAsia="SimSun"/><w:color w:val="000000"/><w:sz w:val="17"/><w:szCs w:val="17"/></w:rPr><w:t xml:space="preserve">${xmlEsc(ln || ' ')}</w:t></w:r>`, '<w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"/>')).join('')}</w:tc></w:tr></w:tbl>`
    );
    i += 1;
    continue;
  }

  const imgMatch = trimmed.match(/^!\[([^\]]*)\]\(([^)]+)\)$/);
  if (imgMatch) {
    const img = registerImage(imgMatch[2]);
    bodyNodes.push(imageDrawingXml(img.rId, img.idNum, img.w, img.h, imgMatch[1]));
    bodyNodes.push(pXml(runsXml(imgMatch[1], { font: 'SimSun', sz: 21 }), '<w:jc w:val="center"/><w:spacing w:before="40" w:after="160"/>'));
    i += 1;
    continue;
  }

  const hMatch = trimmed.match(/^(#{1,3})\s+(.*)$/);
  if (hMatch) {
    const lvl = hMatch[1].length;
    const text = hMatch[2].trim();
    if (lvl === 1) {
      // Only break cleanly after Abstract (before Chapter 1); let Chapters 2-4 flow naturally
      const pb = h1Count === 1 ? '<w:pageBreakBefore/>' : '';
      h1Count += 1;
      bodyNodes.push(pXml(runsXml(text, { font: 'SimHei', sz: 32, bold: true }), `<w:pStyle w:val="Heading1"/>${pb}<w:jc w:val="center"/><w:spacing w:before="${pb ? 80 : 320}" w:after="200"/><w:keepNext/>`));
    } else if (lvl === 2) {
      bodyNodes.push(pXml(runsXml(text, { font: 'SimHei', sz: 27, bold: true }), `<w:pStyle w:val="Heading2"/><w:spacing w:before="240" w:after="120"/><w:keepNext/>`));
    } else {
      bodyNodes.push(pXml(runsXml(text, { font: 'SimHei', sz: 24, bold: true }), `<w:pStyle w:val="Heading3"/><w:spacing w:before="160" w:after="80"/><w:keepNext/>`));
    }
    i += 1;
    continue;
  }

  if (trimmed.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
    const header = splitTableRow(lines[i]);
    i += 2;
    const rows = [];
    while (i < lines.length && lines[i].trim().includes('|') && lines[i].trim() !== '') {
      rows.push(splitTableRow(lines[i]));
      i += 1;
    }
    bodyNodes.push(tableXml(header, rows, { sz: header.length >= 10 ? 14 : 18 }));
    bodyNodes.push(pXml('', '<w:spacing w:before="0" w:after="120"/>'));
    continue;
  }

  if (/^[-*]\s+/.test(trimmed)) {
    while (i < lines.length && /^[-*]\s+/.test(lines[i].trim())) {
      const item = lines[i].trim().replace(/^[-*]\s+/, '');
      bodyNodes.push(pXml(runsXml(`•  ${item}`, { sz: 24 }), '<w:ind w:left="480" w:hanging="240"/><w:spacing w:after="60" w:line="360" w:lineRule="auto"/><w:jc w:val="both"/>'));
      i += 1;
    }
    continue;
  }

  if (/^\d+\.\s+/.test(trimmed)) {
    while (i < lines.length && /^\d+\.\s+/.test(lines[i].trim())) {
      const rawItem = lines[i].trim();
      bodyNodes.push(pXml(runsXml(rawItem, { sz: 24 }), '<w:ind w:left="480" w:hanging="300"/><w:spacing w:after="60" w:line="360" w:lineRule="auto"/><w:jc w:val="both"/>'));
      i += 1;
    }
    continue;
  }

  const pBuf = [trimmed];
  i += 1;
  while (
    i < lines.length &&
    lines[i].trim() !== '' &&
    !/^(#{1,3}\s|```|[-*]\s|\d+\.\s|!\[)/.test(lines[i].trim()) &&
    !(lines[i].trim().includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1]))
  ) {
    pBuf.push(lines[i].trim());
    i += 1;
  }
  const pText = pBuf.join('');
  if (/^表\s*\d+[-—–]\d+\s+/.test(pText) && pText.length <= 60) {
    bodyNodes.push(pXml(runsXml(pText, { font: 'SimHei', sz: 21, bold: true }), '<w:jc w:val="center"/><w:spacing w:before="140" w:after="60"/><w:keepNext/>'));
  } else if (/^\*\*关键词[：:]\*\*/.test(pText)) {
    bodyNodes.push(pXml(runsXml(pText, { sz: 23 }), '<w:spacing w:before="180" w:after="120" w:line="360" w:lineRule="auto"/><w:jc w:val="both"/>'));
  } else {
    bodyNodes.push(pXml(runsXml(pText, { sz: 24 }), '<w:ind w:firstLineChars="200" w:firstLine="480"/><w:spacing w:before="0" w:after="90" w:line="360" w:lineRule="auto"/><w:jc w:val="both"/>'));
  }
}

// Assemble OOXML files
const contentTypesXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Default Extension="png" ContentType="image/png"/>
  <Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>
  <Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>
  <Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>
</Types>`;

const rootRelsXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>
</Relationships>`;

const docRelsXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
  <Relationship Id="rIdFooter1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/>
  ${mediaEntries.map((m) => `<Relationship Id="${m.rId}" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/${m.fileName}"/>`).join('\n  ')}
</Relationships>`;

const stylesXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:docDefaults><w:rPrDefault><w:rPr>
    <w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="SimSun" w:cs="Times New Roman"/>
    <w:sz w:val="24"/><w:szCs w:val="24"/><w:color w:val="000000"/>
  </w:rPr></w:rPrDefault></w:docDefaults>
  <w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>
  <w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:basedOn w:val="Normal"/><w:pPr><w:outlineLvl w:val="0"/></w:pPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:basedOn w:val="Normal"/><w:pPr><w:outlineLvl w:val="1"/></w:pPr></w:style>
  <w:style w:type="paragraph" w:styleId="Heading3"><w:name w:val="heading 3"/><w:basedOn w:val="Normal"/><w:pPr><w:outlineLvl w:val="2"/></w:pPr></w:style>
</w:styles>`;

const footerXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:p><w:pPr><w:jc w:val="center"/></w:pPr>
    <w:fldSimple w:instr="PAGE"><w:r><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="SimSun"/><w:sz w:val="19"/><w:color w:val="000000"/></w:rPr><w:t>1</w:t></w:r></w:fldSimple>
  </w:p>
</w:ftr>`;

const sectPrFront = `<w:sectPr>
  <w:pgSz w:w="11906" w:h="16838"/>
  <w:pgMar w:top="1361" w:right="1361" w:bottom="1361" w:left="1361" w:header="720" w:footer="720" w:gutter="0"/>
  <w:titlePg/>
</w:sectPr>`;

const sectPrBody = `<w:sectPr>
  <w:footerReference w:type="default" r:id="rIdFooter1" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"/>
  <w:pgSz w:w="11906" w:h="16838"/>
  <w:pgMar w:top="1361" w:right="1361" w:bottom="1361" w:left="1361" w:header="720" w:footer="720" w:gutter="0"/>
</w:sectPr>`;

const documentXml = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <w:body>
    ${gradeBoxTable}
    ${coverParas.join('\n    ')}
    ${coverTable}
    ${pageBreakXml()}
    ${tocParas.join('\n    ')}
    <w:p><w:pPr>${sectPrFront}</w:pPr></w:p>
    ${bodyNodes.join('\n    ')}
    ${sectPrBody}
  </w:body>
</w:document>`;

const zipEntries = [
  { name: '[Content_Types].xml', data: contentTypesXml },
  { name: '_rels/.rels', data: rootRelsXml },
  { name: 'word/document.xml', data: documentXml },
  { name: 'word/_rels/document.xml.rels', data: docRelsXml },
  { name: 'word/styles.xml', data: stylesXml },
  { name: 'word/footer1.xml', data: footerXml },
  ...mediaEntries.map((m) => ({ name: `word/media/${m.fileName}`, data: m.data })),
];

const docxBuf = buildZip(zipEntries);
fs.writeFileSync(DOCX_PATH, docxBuf);
console.log(`Generated DOCX: ${DOCX_PATH} (${Math.round(docxBuf.length / 102.4) / 10} KB, ${mediaEntries.length} embedded images)`);
