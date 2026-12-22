import json
import os
import re
import sys
from pathlib import Path

REPO_ROOT = Path(r"D:\develop\py_code\yanzhi-assistant")
sys.path.insert(0, str(REPO_ROOT / "docreader"))

from docreader.parser.pdf import parse_pdf  # noqa: E402

PDF_DIR = REPO_ROOT / "homework" / "p1-ai-ta-architecture" / "course-materials" / "pdfs"
OUT_JSON = REPO_ROOT / "homework" / "p1-ai-ta-architecture" / "course-materials" / "lectures.json"

# Clean repeated navigation outline lines that appear on slide headers
OUTLINE_NOISE = {
    "◇ 软件体系结构概论",
    "◇ 模型驱动的软件开发概述",
    "◇ 软件质量",
    "◇ 软件体系结构建模",
    "◇ 软件体系结构风格",
    "◇ 软件体系结构描述",
    "◇ 动态软件体系结构",
    "◇ 基于体系结构的软件开发",
    "◇ 软件体系结构评估",
}

LECTURE_META = {
    1: {"title": "第01课：软件体系结构课程概述", "authors": ["课程讲义"], "year": 2026},
    2: {"title": "第02课：模型驱动的软件开发（MDA）", "authors": ["课程讲义"], "year": 2026},
    3: {"title": "第03课：软件质量与质量属性", "authors": ["课程讲义"], "year": 2026},
    4: {"title": "第04课：软件体系结构建模", "authors": ["课程讲义"], "year": 2026},
    5: {"title": "第05课：软件体系结构风格", "authors": ["课程讲义"], "year": 2026},
    6: {"title": "第06课：软件体系结构描述（ADL）", "authors": ["课程讲义"], "year": 2026},
    7: {"title": "第07课：动态软件体系结构", "authors": ["课程讲义"], "year": 2026},
    8: {"title": "第08课：基于体系结构的软件开发（ABSD）", "authors": ["课程讲义"], "year": 2026},
    9: {"title": "第09课：软件体系结构的评估（ATAM/SAAM）", "authors": ["课程讲义"], "year": 2026},
}


def clean_page_text(blocks) -> str:
    lines = []
    for b in blocks:
        raw = getattr(b, "text", str(b)) or ""
        for ln in raw.splitlines():
            s = re.sub(r"\s+", " ", ln).strip()
            if not s or s in OUTLINE_NOISE:
                continue
            lines.append(s)
    text = "\n".join(lines).strip()
    # Collapse excessive blank lines
    text = re.sub(r"\n{3,}", "\n\n", text)
    return text


def main():
    pdf_files = sorted(PDF_DIR.glob("第*课*.pdf"))
    if not pdf_files:
        raise SystemExit(f"No lecture PDFs found in {PDF_DIR}")

    lectures = []
    total_pages = 0
    total_chars = 0

    for fp in pdf_files:
        m = re.search(r"第(\d+)课", fp.name)
        lesson_no = int(m.group(1)) if m else len(lectures) + 1
        meta = LECTURE_META.get(lesson_no, {"title": fp.stem, "authors": ["课程讲义"], "year": 2026})

        raw_bytes = fp.read_bytes()
        res = parse_pdf(raw_bytes, 500)
        parsed_pages = res[0] if isinstance(res, tuple) else getattr(res, "pages", res)

        pages_out = []
        lecture_chars = 0
        for p in parsed_pages:
            page_no = int(getattr(p, "page_no", len(pages_out) + 1))
            txt = clean_page_text(getattr(p, "blocks", []))
            if not txt:
                # Keep fallback raw block text so page count stays exact
                txt = " ".join((getattr(b, "text", "") or "").strip() for b in getattr(p, "blocks", [])).strip()
            if not txt:
                txt = f"{meta['title']} 第 {page_no} 页"
            lecture_chars += len(txt)
            pages_out.append({"page_no": page_no, "text": txt})

        total_pages += len(pages_out)
        total_chars += lecture_chars
        lectures.append(
            {
                "lesson_no": lesson_no,
                "filename": fp.name,
                "pdf_path": str(fp),
                "size_bytes": len(raw_bytes),
                "title": meta["title"],
                "authors": meta["authors"],
                "year": meta["year"],
                "page_count": len(pages_out),
                "char_count": lecture_chars,
                "pages": pages_out,
            }
        )
        print(f"[Lesson {lesson_no:02d}] {fp.name}: {len(pages_out)} pages, {lecture_chars} chars")

    lectures.sort(key=lambda x: x["lesson_no"])
    OUT_JSON.parent.mkdir(parents=True, exist_ok=True)
    OUT_JSON.write_text(
        json.dumps(
            {
                "course": "软件体系结构",
                "lecture_count": len(lectures),
                "total_pages": total_pages,
                "total_chars": total_chars,
                "lectures": lectures,
            },
            ensure_ascii=False,
            indent=2,
        ),
        encoding="utf-8",
    )
    print(f"\nSaved {OUT_JSON} ({len(lectures)} lectures, {total_pages} pages, {total_chars} chars)")


if __name__ == "__main__":
    main()
