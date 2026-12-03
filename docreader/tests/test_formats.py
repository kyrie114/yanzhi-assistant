import zipfile
from io import BytesIO

from pypdf import PdfWriter
from pypdf.generic import (
    DictionaryObject,
    NameObject,
    NumberObject,
    StreamObject,
)

from docreader.parser.formats import parse_audio, parse_document, sniff_image_mime
from docreader.parser.pdf import (
    DocumentInfo,
    EmptyPage,
    ExtractedImg,
    FileCode,
    FileError,
    Heading,
    Ok,
    PageImg,
    Paragraph,
    Table,
    TableCol,
    TableMeta,
    TextPage,
    Transcript,
    parse_pdf,
)


def _zip_bytes(files: dict[str, bytes | str]) -> bytes:
    buf = BytesIO()
    with zipfile.ZipFile(buf, "w", compression=zipfile.ZIP_DEFLATED) as zf:
        for name, content in files.items():
            zf.writestr(name, content)
    return buf.getvalue()


def _mini_png() -> bytes:
    return b"\x89PNG\r\n\x1a\n" + b"\x00\x00\x00\rIHDR" + b"\x00" * 16


def _mini_jpeg() -> bytes:
    return b"\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00\xff\xd9"


def _mini_webp() -> bytes:
    return b"RIFF\x18\x00\x00\x00WEBPVP8 "


def _scanned_pdf_with_xobject() -> bytes:
    writer = PdfWriter()
    page1 = writer.add_blank_page(width=200, height=200)
    page2 = writer.add_blank_page(width=200, height=200)

    for idx, page in enumerate((page1, page2)):
        img_stream = StreamObject()
        img_stream.update(
            {
                NameObject("/Type"): NameObject("/XObject"),
                NameObject("/Subtype"): NameObject("/Image"),
                NameObject("/Width"): NumberObject(2),
                NameObject("/Height"): NumberObject(1),
                NameObject("/ColorSpace"): NameObject("/DeviceRGB"),
                NameObject("/BitsPerComponent"): NumberObject(8),
            }
        )
        img_stream._data = bytes([255, 0, 0, 0, 255, 0]) if idx == 0 else bytes([0, 0, 255, 255, 255, 0])
        page[NameObject("/Resources")] = DictionaryObject(
            {NameObject("/XObject"): DictionaryObject({NameObject("/Im1"): writer._add_object(img_stream)})}
        )
    buf = BytesIO()
    writer.write(buf)
    return buf.getvalue()


def _text_pdf_with_jpeg_xobject() -> bytes:
    writer = PdfWriter()
    page = writer.add_blank_page(width=612, height=792)
    font = DictionaryObject(
        {
            NameObject("/Type"): NameObject("/Font"),
            NameObject("/Subtype"): NameObject("/Type1"),
            NameObject("/BaseFont"): NameObject("/Helvetica"),
        }
    )
    jpeg_obj = StreamObject()
    jpeg_obj.update(
        {
            NameObject("/Type"): NameObject("/XObject"),
            NameObject("/Subtype"): NameObject("/Image"),
            NameObject("/Width"): NumberObject(1),
            NameObject("/Height"): NumberObject(1),
            NameObject("/ColorSpace"): NameObject("/DeviceRGB"),
            NameObject("/BitsPerComponent"): NumberObject(8),
            NameObject("/Filter"): NameObject("/DCTDecode"),
        }
    )
    jpeg_obj._data = _mini_jpeg()
    page[NameObject("/Resources")] = DictionaryObject(
        {
            NameObject("/Font"): DictionaryObject({NameObject("/F1"): writer._add_object(font)}),
            NameObject("/XObject"): DictionaryObject({NameObject("/Im1"): writer._add_object(jpeg_obj)}),
        }
    )
    stream = StreamObject()
    stream._data = b"BT /F1 12 Tf 72 720 Td (FigurePageText) Tj ET"
    page[NameObject("/Contents")] = writer._add_object(stream)
    buf = BytesIO()
    writer.write(buf)
    return buf.getvalue()


def test_markdown_and_text():
    md = "# 测试标题\n\n第一段包含导入测试内容。\n\n| ColA | Score |\n| --- | --- |\n| Alpha | 95 |\n".encode("utf-8")
    out = parse_document("markdown", md, file_name="notes.md")
    assert isinstance(out, Ok)
    assert out.info == DocumentInfo(page_count=1, has_physical_pages=False)
    assert out.pages == (
        TextPage(
            1,
            (
                Heading("测试标题"),
                Paragraph("第一段包含导入测试内容。"),
                Table("ColA | Score\nAlpha | 95"),
            ),
        ),
    )
    assert len(out.tables) == 1
    assert out.tables[0].columns == (
        TableCol("ColA", "text"),
        TableCol("Score", "number"),
    )

    txt = parse_document("text", "第一段\n\n第二段".encode("gb18030"))
    assert isinstance(txt, Ok)
    assert txt.info.has_physical_pages is False
    assert txt.pages == (TextPage(1, (Paragraph("第一段"), Paragraph("第二段"))),)

    empty_txt = parse_document("text", b"   \n\t ")
    assert empty_txt == Ok(DocumentInfo(1, has_physical_pages=False), (EmptyPage(1),))


def test_html_strips_scripts_and_extracts_tables():
    html = b"""
    <html><head><style>.x{color:red}</style><script>window.pwn=1;alert('xss')</script></head>
    <body>
      <h1>Paper Overview</h1>
      <p>Clean body text here.</p>
      <noscript>fallback</noscript>
      <table><tr><th>Metric</th><th>Value</th></tr><tr><td>Accuracy</td><td>99.5</td></tr></table>
    </body></html>
    """
    out = parse_document("html", html)
    assert isinstance(out, Ok)
    assert out.info.has_physical_pages is False
    blocks = out.pages[0].blocks
    assert Heading("Paper Overview") in blocks
    assert Paragraph("Clean body text here.") in blocks
    assert Table("Metric | Value\nAccuracy | 99.5") in blocks
    joined = " ".join(b.text for b in blocks)
    assert "alert" not in joined
    assert "window.pwn" not in joined
    assert ".x{color:red}" not in joined
    assert len(out.tables) == 1


def test_csv_and_xlsx_extract_cells_and_table_schema():
    csv_data = "\ufeffItem,Active,Created,Score\nTable-Cell-77,true,2026-01-15,42.5\n".encode("utf-8")
    csv_out = parse_document("csv", csv_data, file_name="metrics.csv")
    assert isinstance(csv_out, Ok)
    assert "Table-Cell-77" in csv_out.pages[0].blocks[0].text
    assert csv_out.tables[0] == TableMeta(
        page_no=1,
        name="metrics",
        columns=(
            TableCol("Item", "text"),
            TableCol("Active", "boolean"),
            TableCol("Created", "date"),
            TableCol("Score", "number"),
        ),
    )

    xlsx_bytes = _zip_bytes(
        {
            "xl/workbook.xml": '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheets><sheet name="Results" sheetId="1"/></sheets></workbook>',
            "xl/sharedStrings.xml": '<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><t>Key</t></si><si><t>Val</t></si><si><t>Table-Cell-77</t></si></sst>',
            "xl/worksheets/sheet1.xml": '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row><row r="2"><c r="A2" t="s"><v>2</v></c><c r="B2" t="inlineStr"><is><t>100</t></is></c></row></sheetData></worksheet>',
        }
    )
    xlsx_out = parse_document("xlsx", xlsx_bytes, file_name="data.xlsx")
    assert isinstance(xlsx_out, Ok)
    assert "Table-Cell-77" in xlsx_out.pages[0].blocks[0].text
    assert xlsx_out.tables[0].name == "Results"
    assert parse_document("xlsx", b"not-a-zip") == FileError(FileCode.CORRUPTED)


def test_docx_pptx_and_epub():
    docx_bytes = _zip_bytes(
        {
            "word/document.xml": (
                '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">'
                "<w:body>"
                '<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>DocTitle</w:t></w:r></w:p>'
                "<w:p><w:r><w:t>BodyParagraph</w:t></w:r></w:p>"
                "<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Col1</w:t></w:r></w:p></w:tc></w:tr></w:tbl>"
                "</w:body></w:document>"
            ),
            "word/media/image1.png": _mini_png(),
        }
    )
    docx_out = parse_document("docx", docx_bytes, extract_images=True)
    assert isinstance(docx_out, Ok)
    assert docx_out.pages[0].blocks[0] == Heading("DocTitle")
    assert docx_out.pages[0].blocks[1] == Paragraph("BodyParagraph")
    assert docx_out.pages[0].blocks[2] == Table("Col1")
    assert len(docx_out.extracted_images) == 1
    assert docx_out.extracted_images[0].mime_type == "image/png"

    pptx_bytes = _zip_bytes(
        {
            "ppt/slides/slide2.xml": '<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>SecondSlide</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>',
            "ppt/slides/slide1.xml": '<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>FirstSlide</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>',
            "ppt/media/img1.jpg": _mini_jpeg(),
        }
    )
    pptx_out = parse_document("pptx", pptx_bytes, extract_images=True)
    assert isinstance(pptx_out, Ok)
    assert [b.text for b in pptx_out.pages[0].blocks] == ["FirstSlide", "SecondSlide"]
    assert len(pptx_out.extracted_images) == 1
    assert pptx_out.extracted_images[0].mime_type == "image/jpeg"

    epub_bytes = _zip_bytes(
        {
            "META-INF/container.xml": '<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>',
            "OEBPS/content.opf": '<package xmlns="http://www.idpf.org/2007/opf"><manifest><item id="c1" href="ch1.xhtml"/></manifest><spine><itemref idref="c1"/></spine></package>',
            "OEBPS/ch1.xhtml": "<html><body><script>bad()</script><p>Chapter One Text</p></body></html>",
        }
    )
    epub_out = parse_document("epub", epub_bytes)
    assert isinstance(epub_out, Ok)
    assert epub_out.pages[0].blocks == (Paragraph("Chapter One Text"),)


def test_image_and_audio_formats():
    assert sniff_image_mime(_mini_png()) == "image/png"
    assert sniff_image_mime(_mini_jpeg()) == "image/jpeg"
    assert sniff_image_mime(_mini_webp()) == "image/webp"
    assert sniff_image_mime(b"bad") is None

    img_out = parse_document("image", _mini_png())
    assert isinstance(img_out, Ok)
    assert img_out.info == DocumentInfo(1, has_physical_pages=False)
    assert img_out.pages == (EmptyPage(1),)
    assert len(img_out.extracted_images) == 1
    assert parse_document("image", b"not-img") == FileError(FileCode.CORRUPTED)

    wav_bytes = b"RIFF\x24\x00\x00\x00WAVEfmt "
    assert parse_audio(wav_bytes, "note.wav", transcriber=lambda _d, _n: "  AUDIO-LINE-3  ") == Ok(
        info=DocumentInfo(1, has_physical_pages=False),
        pages=(TextPage(1, (Transcript("AUDIO-LINE-3"),)),),
    )
    assert parse_audio(wav_bytes, "note.wav") == FileError(FileCode.TRANSCRIBE_FAILED)
    assert parse_audio(wav_bytes, "note.wav", transcriber=lambda _d, _n: "") == FileError(
        FileCode.TRANSCRIBE_FAILED
    )

    def _boom(_d, _n):
        raise RuntimeError("asr down")

    assert parse_audio(b"ID3" + b"\x00" * 16, "a.mp3", transcriber=_boom) == FileError(
        FileCode.TRANSCRIBE_FAILED
    )
    assert parse_audio(b"garbage-bytes", "bad.wav") == FileError(FileCode.CORRUPTED)
    assert parse_document("unknown", b"abc") == FileError(FileCode.UNSUPPORTED_FORMAT)


def test_scanned_and_embedded_image_pdfs():
    scanned = _scanned_pdf_with_xobject()
    out_scanned = parse_pdf(scanned, max_pages=300, extract_images=True, page_image_dpi=150)
    assert isinstance(out_scanned, Ok)
    assert out_scanned.info == DocumentInfo(page_count=2, has_physical_pages=True)
    assert out_scanned.pages == (EmptyPage(1), EmptyPage(2))
    assert len(out_scanned.page_images) == 2
    assert out_scanned.page_images[0].page_no == 1
    assert out_scanned.page_images[0].data.startswith(b"\x89PNG")
    assert out_scanned.page_images[1].page_no == 2

    mixed = _text_pdf_with_jpeg_xobject()
    out_mixed = parse_pdf(mixed, max_pages=300, extract_images=True)
    assert isinstance(out_mixed, Ok)
    assert len(out_mixed.extracted_images) == 1
    assert out_mixed.extracted_images[0].mime_type == "image/jpeg"
    assert out_mixed.page_images == ()
