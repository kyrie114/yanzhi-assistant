import csv
import json
import os
import re
import urllib.request
import zipfile
from html.parser import HTMLParser
from io import BytesIO, StringIO
from pathlib import Path, PurePosixPath
from typing import Callable
from xml.etree import ElementTree as ET

from docreader.parser.pdf import (
    Block,
    DocumentInfo,
    EmptyPage,
    ExtractedImg,
    FileCode,
    FileError,
    Heading,
    Ok,
    Paragraph,
    ParseOutcome,
    Table,
    TableCol,
    TableMeta,
    TextPage,
    Transcript,
    parse_pdf,
    trim_ends,
)

Transcriber = Callable[[bytes, str], str]

_DATE_RE = re.compile(r"^\d{4}[-/]\d{1,2}[-/]\d{1,2}([ T]\d{2}:\d{2}(:\d{2})?)?$")
_NUM_RE = re.compile(r"^[+-]?\d+(\.\d+)?%?$")
_SLIDE_NUM_RE = re.compile(r"slide(\d+)\.xml$", re.IGNORECASE)
_IMAGE_MIMES = {
    ".png": "image/png",
    ".jpg": "image/jpeg",
    ".jpeg": "image/jpeg",
    ".webp": "image/webp",
}


def _decode_text(data: bytes) -> str:
    for enc in ("utf-8-sig", "utf-8", "gb18030", "latin-1"):
        try:
            return data.decode(enc)
        except UnicodeDecodeError:
            continue
    return data.decode("utf-8", errors="replace")


def _stem(file_name: str, fallback: str) -> str:
    name = PurePosixPath(file_name.replace("\\", "/")).stem if file_name else ""
    return trim_ends(name) or fallback


def _infer_type(values: list[str]) -> str:
    non_empty = [trim_ends(v) for v in values if trim_ends(v) != ""]
    if not non_empty:
        return "text"
    if all(v.lower() in ("true", "false", "yes", "no") for v in non_empty):
        return "boolean"
    if all(_NUM_RE.match(v.replace(",", "")) for v in non_empty):
        return "number"
    if all(_DATE_RE.match(v) for v in non_empty):
        return "date"
    return "text"


def _rows_to_table(rows: list[list[str]], table_name: str) -> tuple[Table | None, TableMeta | None]:
    cleaned: list[list[str]] = []
    for row in rows:
        cells = [trim_ends(str(c)) for c in row]
        if any(c != "" for c in cells):
            cleaned.append(cells)
    if not cleaned:
        return None, None
    width = max(len(r) for r in cleaned)
    normalized = [r + [""] * (width - len(r)) for r in cleaned]
    lines = [" | ".join(r) for r in normalized]
    text = trim_ends("\n".join(lines))
    if not text:
        return None, None
    header = normalized[0]
    body = normalized[1:]
    cols: list[TableCol] = []
    for col_idx in range(width):
        col_name = header[col_idx] or f"col_{col_idx + 1}"
        col_vals = [r[col_idx] for r in body]
        cols.append(TableCol(name=col_name, inferred_type=_infer_type(col_vals)))
    return Table(text), TableMeta(page_no=1, name=table_name, columns=tuple(cols))


def _single_page_ok(
    blocks: list[Block],
    *,
    extracted_images: list[ExtractedImg] | None = None,
    tables: list[TableMeta] | None = None,
) -> Ok:
    page = TextPage(1, tuple(blocks)) if blocks else EmptyPage(1)
    return Ok(
        info=DocumentInfo(page_count=1, has_physical_pages=False),
        pages=(page,),
        extracted_images=tuple(extracted_images or ()),
        tables=tuple(tables or ()),
    )


def parse_text(data: bytes) -> ParseOutcome:
    raw = _decode_text(data).replace("\r\n", "\n").replace("\r", "\n")
    blocks: list[Block] = []
    for part in re.split(r"\n\s*\n", raw):
        trimmed = trim_ends(part)
        if trimmed:
            blocks.append(Paragraph(trimmed))
    return _single_page_ok(blocks)


def _is_md_table_sep(line: str) -> bool:
    stripped = line.strip().strip("|").strip()
    if not stripped:
        return False
    parts = [p.strip() for p in stripped.split("|")]
    return all(bool(re.match(r"^:?-{3,}:?$", p)) for p in parts)


def _split_md_row(line: str) -> list[str]:
    stripped = line.strip()
    if stripped.startswith("|"):
        stripped = stripped[1:]
    if stripped.endswith("|"):
        stripped = stripped[:-1]
    return [trim_ends(c) for c in stripped.split("|")]


def parse_markdown(data: bytes, file_name: str = "notes.md") -> ParseOutcome:
    raw = _decode_text(data).replace("\r\n", "\n").replace("\r", "\n")
    lines = raw.split("\n")
    blocks: list[Block] = []
    tables: list[TableMeta] = []
    para_buf: list[str] = []
    table_idx = 0

    def flush_para() -> None:
        if para_buf:
            text = trim_ends("\n".join(para_buf))
            if text:
                blocks.append(Paragraph(text))
            para_buf.clear()

    i = 0
    while i < len(lines):
        line = lines[i]
        stripped = line.strip()
        if stripped == "":
            flush_para()
            i += 1
            continue
        heading_match = re.match(r"^#{1,6}\s+(.*)$", stripped)
        if heading_match:
            flush_para()
            h_text = trim_ends(heading_match.group(1))
            if h_text:
                blocks.append(Heading(h_text))
            i += 1
            continue
        if "|" in stripped and i + 1 < len(lines) and _is_md_table_sep(lines[i + 1]):
            flush_para()
            rows = [_split_md_row(stripped)]
            i += 2
            while i < len(lines) and "|" in lines[i] and lines[i].strip() != "":
                rows.append(_split_md_row(lines[i]))
                i += 1
            table_idx += 1
            tbl, meta = _rows_to_table(rows, f"{_stem(file_name, 'table')}_{table_idx}")
            if tbl is not None:
                blocks.append(tbl)
            if meta is not None:
                tables.append(meta)
            continue
        para_buf.append(line)
        i += 1

    flush_para()
    return _single_page_ok(blocks, tables=tables)


class _SafeHTMLParser(HTMLParser):
    _SKIP_TAGS = frozenset({"script", "style", "noscript", "iframe", "svg", "template"})
    _HEADING_TAGS = frozenset({"h1", "h2", "h3", "h4", "h5", "h6"})
    _BLOCK_TAGS = frozenset({"p", "li", "blockquote", "pre", "div", "article", "section"})

    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self._skip_depth = 0
        self._in_heading = False
        self._in_table = False
        self._in_cell = False
        self._buf: list[str] = []
        self._cell_buf: list[str] = []
        self._current_row: list[str] = []
        self._current_table: list[list[str]] = []
        self.blocks: list[Block] = []
        self.tables: list[TableMeta] = []
        self._table_idx = 0

    def _flush_text(self, as_heading: bool) -> None:
        text = trim_ends(re.sub(r"\s+", " ", "".join(self._buf)))
        self._buf.clear()
        if not text:
            return
        self.blocks.append(Heading(text) if as_heading else Paragraph(text))

    def handle_starttag(self, tag: str, attrs) -> None:
        t = tag.lower()
        if t in self._SKIP_TAGS:
            self._skip_depth += 1
            return
        if self._skip_depth > 0:
            return
        if t == "table":
            self._flush_text(self._in_heading)
            self._in_table = True
            self._current_table = []
        elif self._in_table and t == "tr":
            self._current_row = []
        elif self._in_table and t in ("td", "th"):
            self._in_cell = True
            self._cell_buf = []
        elif t in self._HEADING_TAGS:
            self._flush_text(self._in_heading)
            self._in_heading = True
        elif t in self._BLOCK_TAGS or t == "br":
            self._flush_text(self._in_heading)

    def handle_endtag(self, tag: str) -> None:
        t = tag.lower()
        if t in self._SKIP_TAGS:
            if self._skip_depth > 0:
                self._skip_depth -= 1
            return
        if self._skip_depth > 0:
            return
        if self._in_table and t in ("td", "th"):
            self._current_row.append(trim_ends(re.sub(r"\s+", " ", "".join(self._cell_buf))))
            self._cell_buf.clear()
            self._in_cell = False
        elif self._in_table and t == "tr":
            if self._current_row:
                self._current_table.append(self._current_row)
                self._current_row = []
        elif self._in_table and t == "table":
            self._in_table = False
            self._table_idx += 1
            tbl, meta = _rows_to_table(self._current_table, f"html_table_{self._table_idx}")
            if tbl is not None:
                self.blocks.append(tbl)
            if meta is not None:
                self.tables.append(meta)
            self._current_table = []
        elif t in self._HEADING_TAGS:
            self._flush_text(True)
            self._in_heading = False
        elif t in self._BLOCK_TAGS:
            self._flush_text(False)

    def handle_data(self, data: str) -> None:
        if self._skip_depth > 0:
            return
        if self._in_table:
            if self._in_cell:
                self._cell_buf.append(data)
            return
        self._buf.append(data)

    def finish(self) -> None:
        self._flush_text(self._in_heading)


def parse_html(data: bytes) -> ParseOutcome:
    text = _decode_text(data)
    parser = _SafeHTMLParser()
    parser.feed(text)
    parser.close()
    parser.finish()
    return _single_page_ok(parser.blocks, tables=parser.tables)


def parse_csv(data: bytes, file_name: str = "table.csv") -> ParseOutcome:
    raw = _decode_text(data)
    reader = csv.reader(StringIO(raw))
    rows = [list(r) for r in reader]
    tbl, meta = _rows_to_table(rows, _stem(file_name, "csv_table"))
    blocks: list[Block] = [tbl] if tbl is not None else []
    tables: list[TableMeta] = [meta] if meta is not None else []
    return _single_page_ok(blocks, tables=tables)


def _local_name(tag: str) -> str:
    return tag.rsplit("}", 1)[-1] if "}" in tag else tag


def _col_index(cell_ref: str) -> int:
    letters = "".join(ch for ch in cell_ref if ch.isalpha()).upper()
    idx = 0
    for ch in letters:
        idx = idx * 26 + (ord(ch) - ord("A") + 1)
    return max(0, idx - 1)


def parse_xlsx(data: bytes, file_name: str = "workbook.xlsx") -> ParseOutcome:
    try:
        zf = zipfile.ZipFile(BytesIO(data))
    except zipfile.BadZipFile:
        return FileError(FileCode.CORRUPTED)
    with zf:
        names = set(zf.namelist())
        shared_strings: list[str] = []
        if "xl/sharedStrings.xml" in names:
            try:
                ss_root = ET.fromstring(zf.read("xl/sharedStrings.xml"))
                for si in ss_root:
                    if _local_name(si.tag) != "si":
                        continue
                    parts = [elem.text or "" for elem in si.iter() if _local_name(elem.tag) == "t"]
                    shared_strings.append("".join(parts))
            except ET.ParseError:
                return FileError(FileCode.CORRUPTED)

        sheet_titles: list[str] = []
        if "xl/workbook.xml" in names:
            try:
                wb_root = ET.fromstring(zf.read("xl/workbook.xml"))
                for elem in wb_root.iter():
                    if _local_name(elem.tag) == "sheet":
                        sheet_titles.append(elem.attrib.get("name", ""))
            except ET.ParseError:
                pass

        sheet_paths = sorted(
            n for n in names if n.startswith("xl/worksheets/sheet") and n.endswith(".xml")
        )
        if not sheet_paths:
            return FileError(FileCode.CORRUPTED)

        blocks: list[Block] = []
        tables: list[TableMeta] = []
        for idx, sheet_path in enumerate(sheet_paths):
            try:
                root = ET.fromstring(zf.read(sheet_path))
            except ET.ParseError:
                return FileError(FileCode.CORRUPTED)
            rows: list[list[str]] = []
            for row_elem in root.iter():
                if _local_name(row_elem.tag) != "row":
                    continue
                row_map: dict[int, str] = {}
                next_col = 0
                for c in row_elem:
                    if _local_name(c.tag) != "c":
                        continue
                    ref = c.attrib.get("r", "")
                    col = _col_index(ref) if ref else next_col
                    next_col = col + 1
                    cell_type = c.attrib.get("t", "")
                    val = ""
                    if cell_type == "inlineStr":
                        val = "".join(t.text or "" for t in c.iter() if _local_name(t.tag) == "t")
                    else:
                        v_elem = next((ch for ch in c if _local_name(ch.tag) == "v"), None)
                        raw_v = (v_elem.text or "") if v_elem is not None else ""
                        if cell_type == "s" and raw_v.isdigit():
                            s_idx = int(raw_v)
                            val = shared_strings[s_idx] if 0 <= s_idx < len(shared_strings) else ""
                        elif cell_type == "b":
                            val = "true" if raw_v == "1" else "false"
                        else:
                            val = raw_v
                    row_map[col] = val
                if row_map:
                    max_c = max(row_map.keys())
                    rows.append([row_map.get(c_i, "") for c_i in range(max_c + 1)])
            sheet_name = (
                sheet_titles[idx]
                if idx < len(sheet_titles) and sheet_titles[idx]
                else f"{_stem(file_name, 'sheet')}_{idx + 1}"
            )
            tbl, meta = _rows_to_table(rows, sheet_name)
            if tbl is not None:
                blocks.append(tbl)
            if meta is not None:
                tables.append(meta)
        return _single_page_ok(blocks, tables=tables)


def _extract_zip_media(zf: zipfile.ZipFile, prefix: str) -> list[ExtractedImg]:
    imgs: list[ExtractedImg] = []
    media_files = sorted(n for n in zf.namelist() if n.startswith(prefix))
    for name in media_files:
        ext = PurePosixPath(name).suffix.lower()
        mime = _IMAGE_MIMES.get(ext)
        if not mime:
            continue
        raw = zf.read(name)
        if raw:
            imgs.append(ExtractedImg(page_no=1, index=len(imgs), mime_type=mime, data=raw))
    return imgs


def parse_docx(data: bytes, *, extract_images: bool = False) -> ParseOutcome:
    try:
        zf = zipfile.ZipFile(BytesIO(data))
    except zipfile.BadZipFile:
        return FileError(FileCode.CORRUPTED)
    with zf:
        if "word/document.xml" not in zf.namelist():
            return FileError(FileCode.CORRUPTED)
        try:
            root = ET.fromstring(zf.read("word/document.xml"))
        except ET.ParseError:
            return FileError(FileCode.CORRUPTED)
        body = next((e for e in root.iter() if _local_name(e.tag) == "body"), root)
        blocks: list[Block] = []
        tables: list[TableMeta] = []
        table_idx = 0
        for child in body:
            tag = _local_name(child.tag)
            if tag == "p":
                text = trim_ends("".join(t.text or "" for t in child.iter() if _local_name(t.tag) == "t"))
                if not text:
                    continue
                is_heading = False
                for elem in child.iter():
                    if _local_name(elem.tag) == "pStyle":
                        val = next((v for k, v in elem.attrib.items() if k.endswith("val")), "")
                        if "heading" in val.lower() or "title" in val.lower():
                            is_heading = True
                            break
                blocks.append(Heading(text) if is_heading else Paragraph(text))
            elif tag == "tbl":
                rows: list[list[str]] = []
                for tr in child:
                    if _local_name(tr.tag) != "tr":
                        continue
                    cells: list[str] = []
                    for tc in tr:
                        if _local_name(tc.tag) != "tc":
                            continue
                        cell_text = trim_ends(
                            "".join(t.text or "" for t in tc.iter() if _local_name(t.tag) == "t")
                        )
                        cells.append(cell_text)
                    if cells:
                        rows.append(cells)
                table_idx += 1
                tbl, meta = _rows_to_table(rows, f"docx_table_{table_idx}")
                if tbl is not None:
                    blocks.append(tbl)
                if meta is not None:
                    tables.append(meta)
        images = _extract_zip_media(zf, "word/media/") if extract_images else []
        return _single_page_ok(blocks, extracted_images=images, tables=tables)


def parse_pptx(data: bytes, *, extract_images: bool = False) -> ParseOutcome:
    try:
        zf = zipfile.ZipFile(BytesIO(data))
    except zipfile.BadZipFile:
        return FileError(FileCode.CORRUPTED)
    with zf:
        slides: list[tuple[int, str]] = []
        for name in zf.namelist():
            if not name.startswith("ppt/slides/"):
                continue
            m = _SLIDE_NUM_RE.search(name)
            if m:
                slides.append((int(m.group(1)), name))
        if not slides:
            return FileError(FileCode.CORRUPTED)
        slides.sort(key=lambda item: item[0])
        blocks: list[Block] = []
        tables: list[TableMeta] = []
        table_idx = 0
        for _, slide_name in slides:
            try:
                root = ET.fromstring(zf.read(slide_name))
            except ET.ParseError:
                return FileError(FileCode.CORRUPTED)
            for elem in root.iter():
                local = _local_name(elem.tag)
                if local == "tbl":
                    rows: list[list[str]] = []
                    for tr in elem:
                        if _local_name(tr.tag) != "tr":
                            continue
                        cells = [
                            trim_ends("".join(t.text or "" for t in tc.iter() if _local_name(t.tag) == "t"))
                            for tc in tr
                            if _local_name(tc.tag) == "tc"
                        ]
                        if cells:
                            rows.append(cells)
                    table_idx += 1
                    tbl, meta = _rows_to_table(rows, f"pptx_table_{table_idx}")
                    if tbl is not None:
                        blocks.append(tbl)
                    if meta is not None:
                        tables.append(meta)
                elif local == "txBody":
                    parts: list[str] = []
                    for p in elem:
                        if _local_name(p.tag) != "p":
                            continue
                        line = trim_ends("".join(t.text or "" for t in p.iter() if _local_name(t.tag) == "t"))
                        if line:
                            parts.append(line)
                    if parts:
                        blocks.append(Paragraph("\n".join(parts)))
        images = _extract_zip_media(zf, "ppt/media/") if extract_images else []
        return _single_page_ok(blocks, extracted_images=images, tables=tables)


def parse_epub(data: bytes) -> ParseOutcome:
    try:
        zf = zipfile.ZipFile(BytesIO(data))
    except zipfile.BadZipFile:
        return FileError(FileCode.CORRUPTED)
    with zf:
        names = set(zf.namelist())
        chapter_paths: list[str] = []
        if "META-INF/container.xml" in names:
            try:
                c_root = ET.fromstring(zf.read("META-INF/container.xml"))
                opf_path = ""
                for elem in c_root.iter():
                    if _local_name(elem.tag) == "rootfile":
                        opf_path = elem.attrib.get("full-path", "")
                        break
                if opf_path and opf_path in names:
                    opf_dir = str(PurePosixPath(opf_path).parent)
                    opf_root = ET.fromstring(zf.read(opf_path))
                    manifest: dict[str, str] = {}
                    for elem in opf_root.iter():
                        if _local_name(elem.tag) == "item":
                            item_id = elem.attrib.get("id", "")
                            href = elem.attrib.get("href", "")
                            if item_id and href:
                                resolved = href if opf_dir in ("", ".") else f"{opf_dir}/{href}"
                                manifest[item_id] = resolved
                    for elem in opf_root.iter():
                        if _local_name(elem.tag) == "itemref":
                            idref = elem.attrib.get("idref", "")
                            target = manifest.get(idref, "")
                            if target in names:
                                chapter_paths.append(target)
            except ET.ParseError:
                pass
        if not chapter_paths:
            chapter_paths = sorted(
                n for n in names if n.lower().endswith((".xhtml", ".html", ".htm"))
            )
        if not chapter_paths:
            return FileError(FileCode.CORRUPTED)
        blocks: list[Block] = []
        tables: list[TableMeta] = []
        for path in chapter_paths:
            res = parse_html(zf.read(path))
            if isinstance(res, Ok):
                for page in res.pages:
                    if isinstance(page, TextPage):
                        blocks.extend(page.blocks)
                tables.extend(res.tables)
        return _single_page_ok(blocks, tables=tables)


def sniff_image_mime(data: bytes) -> str | None:
    if data.startswith(b"\x89PNG\r\n\x1a\n"):
        return "image/png"
    if data.startswith(b"\xff\xd8\xff"):
        return "image/jpeg"
    if len(data) >= 12 and data[:4] == b"RIFF" and data[8:12] == b"WEBP":
        return "image/webp"
    return None


def parse_image(data: bytes) -> ParseOutcome:
    mime = sniff_image_mime(data)
    if mime is None:
        return FileError(FileCode.CORRUPTED)
    return _single_page_ok(
        [],
        extracted_images=[ExtractedImg(page_no=1, index=0, mime_type=mime, data=data)],
    )


def _valid_audio_header(data: bytes) -> bool:
    if len(data) < 12:
        return False
    if data[:4] == b"RIFF" and data[8:12] == b"WAVE":
        return True
    if data[:3] == b"ID3":
        return True
    if data[0] == 0xFF and (data[1] & 0xE0) == 0xE0:
        return True
    if data[4:8] == b"ftyp":
        return True
    return False


def _http_transcribe(data: bytes, file_name: str, endpoint: str, api_key: str, model: str) -> str:
    boundary = "----YanZhiAudioBoundary7MA4YWxkTrZu0gW"
    safe_name = Path(file_name or "audio.wav").name
    parts = [
        (
            f"--{boundary}\r\n"
            f'Content-Disposition: form-data; name="model"\r\n\r\n'
            f"{model}\r\n"
        ).encode("utf-8"),
        (
            f"--{boundary}\r\n"
            f'Content-Disposition: form-data; name="file"; filename="{safe_name}"\r\n'
            f"Content-Type: application/octet-stream\r\n\r\n"
        ).encode("utf-8"),
        data,
        f"\r\n--{boundary}--\r\n".encode("utf-8"),
    ]
    body = b"".join(parts)
    url = endpoint.rstrip("/")
    if not url.endswith("/audio/transcriptions"):
        url += "/audio/transcriptions"
    req = urllib.request.Request(url, data=body, method="POST")
    req.add_header("Content-Type", f"multipart/form-data; boundary={boundary}")
    if api_key:
        req.add_header("Authorization", f"Bearer {api_key}")
    with urllib.request.urlopen(req, timeout=60) as resp:
        raw = resp.read().decode("utf-8", errors="replace")
    parsed = json.loads(raw)
    return str(parsed.get("text", ""))


def parse_audio(
    data: bytes,
    file_name: str = "audio.wav",
    *,
    transcriber: Transcriber | None = None,
) -> ParseOutcome:
    if not _valid_audio_header(data):
        return FileError(FileCode.CORRUPTED)
    try:
        if transcriber is not None:
            text = transcriber(data, file_name)
        else:
            endpoint = os.environ.get("DOCREADER_ASR_ENDPOINT", "").strip()
            if not endpoint:
                return FileError(FileCode.TRANSCRIBE_FAILED)
            api_key = os.environ.get("DOCREADER_ASR_API_KEY", "").strip()
            model = os.environ.get("DOCREADER_ASR_MODEL", "whisper-1").strip() or "whisper-1"
            text = _http_transcribe(data, file_name, endpoint, api_key, model)
    except Exception:
        return FileError(FileCode.TRANSCRIBE_FAILED)
    trimmed = trim_ends(text or "")
    if not trimmed:
        return FileError(FileCode.TRANSCRIBE_FAILED)
    return _single_page_ok([Transcript(trimmed)])


def parse_document(
    source_type: str,
    data: bytes,
    *,
    file_name: str = "",
    max_pages: int = 300,
    extract_images: bool = False,
    page_image_dpi: int = 0,
    transcriber: Transcriber | None = None,
) -> ParseOutcome:
    st = source_type.lower().strip()
    if st == "pdf":
        return parse_pdf(
            data,
            max_pages,
            extract_images=extract_images,
            page_image_dpi=page_image_dpi,
        )
    if st == "docx":
        return parse_docx(data, extract_images=extract_images)
    if st == "pptx":
        return parse_pptx(data, extract_images=extract_images)
    if st == "xlsx":
        return parse_xlsx(data, file_name=file_name)
    if st == "csv":
        return parse_csv(data, file_name=file_name)
    if st == "epub":
        return parse_epub(data)
    if st == "html":
        return parse_html(data)
    if st == "markdown":
        return parse_markdown(data, file_name=file_name)
    if st == "text":
        return parse_text(data)
    if st == "image":
        return parse_image(data)
    if st == "audio":
        return parse_audio(data, file_name=file_name, transcriber=transcriber)
    return FileError(FileCode.UNSUPPORTED_FORMAT)
