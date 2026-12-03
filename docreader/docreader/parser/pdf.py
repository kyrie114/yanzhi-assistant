import struct
import zlib
from dataclasses import dataclass
from enum import Enum
from io import BytesIO
from typing import Union

from pypdf import PdfReader
from pypdf.errors import DependencyError, PyPdfError

_UNREADABLE = (PyPdfError, DependencyError, NotImplementedError)
_ENDS = frozenset(" \t\r\n")


class FileCode(Enum):
    ENCRYPTED = "encrypted"
    TOO_MANY_PAGES = "too_many_pages"
    CORRUPTED = "corrupted"
    UNSUPPORTED_FORMAT = "unsupported_format"
    TRANSCRIBE_FAILED = "transcribe_failed"


def trim_ends(value: str) -> str:
    i = 0
    j = len(value)
    while i < j and value[i] in _ENDS:
        i += 1
    while j > i and value[j - 1] in _ENDS:
        j -= 1
    return value[i:j]


def _text(value: str) -> str:
    if type(value) is not str:
        raise TypeError("text")
    text = trim_ends(value)
    if text == "":
        raise ValueError("blank text is not a block")
    return text


@dataclass(frozen=True)
class Heading:
    text: str

    def __post_init__(self) -> None:
        object.__setattr__(self, "text", _text(self.text))


@dataclass(frozen=True)
class Paragraph:
    text: str

    def __post_init__(self) -> None:
        object.__setattr__(self, "text", _text(self.text))


@dataclass(frozen=True)
class Table:
    text: str

    def __post_init__(self) -> None:
        object.__setattr__(self, "text", _text(self.text))


@dataclass(frozen=True)
class Figure:
    text: str

    def __post_init__(self) -> None:
        object.__setattr__(self, "text", _text(self.text))


@dataclass(frozen=True)
class Transcript:
    text: str

    def __post_init__(self) -> None:
        object.__setattr__(self, "text", _text(self.text))


Block = Union[Heading, Paragraph, Table, Figure, Transcript]


def _page_no(value: int) -> None:
    if type(value) is not int or value < 1:
        raise ValueError("page_no")


@dataclass(frozen=True)
class ExtractedImg:
    page_no: int
    index: int
    mime_type: str
    data: bytes

    def __post_init__(self) -> None:
        _page_no(self.page_no)


@dataclass(frozen=True)
class PageImg:
    page_no: int
    mime_type: str
    data: bytes

    def __post_init__(self) -> None:
        _page_no(self.page_no)


@dataclass(frozen=True)
class TableCol:
    name: str
    inferred_type: str


@dataclass(frozen=True)
class TableMeta:
    page_no: int
    name: str
    columns: tuple[TableCol, ...]

    def __post_init__(self) -> None:
        _page_no(self.page_no)


@dataclass(frozen=True)
class TextPage:
    page_no: int
    blocks: tuple[Block, ...]

    def __post_init__(self) -> None:
        _page_no(self.page_no)
        blocks = tuple(self.blocks)
        if len(blocks) < 1:
            raise ValueError("a text page needs a block")
        object.__setattr__(self, "blocks", blocks)


@dataclass(frozen=True)
class EmptyPage:
    page_no: int

    def __post_init__(self) -> None:
        _page_no(self.page_no)


Page = Union[TextPage, EmptyPage]


@dataclass(frozen=True)
class DocumentInfo:
    page_count: int
    has_physical_pages: bool = True

    def __post_init__(self) -> None:
        if type(self.page_count) is not int or self.page_count < 1:
            raise ValueError("page_count")


@dataclass(frozen=True)
class Ok:
    info: DocumentInfo
    pages: tuple[Page, ...]
    extracted_images: tuple[ExtractedImg, ...] = ()
    page_images: tuple[PageImg, ...] = ()
    tables: tuple[TableMeta, ...] = ()

    def __post_init__(self) -> None:
        pages = tuple(self.pages)
        if self.info.page_count != len(pages):
            raise ValueError("page_count is len(pages)")
        for index, page in enumerate(pages, start=1):
            if page.page_no != index:
                raise ValueError("page_no")
        object.__setattr__(self, "pages", pages)


@dataclass(frozen=True)
class FileError:
    code: FileCode

    def __post_init__(self) -> None:
        if not isinstance(self.code, FileCode):
            raise TypeError("code")


ParseOutcome = Union[Ok, FileError]


def _utf8(value: str) -> bool:
    try:
        value.encode("utf-8")
    except UnicodeEncodeError:
        return False
    return True


def _png_chunk(tag: bytes, payload: bytes) -> bytes:
    crc = zlib.crc32(tag + payload) & 0xFFFFFFFF
    return struct.pack(">I", len(payload)) + tag + payload + struct.pack(">I", crc)


def _encode_png(width: int, height: int, raw_pixels: bytes, channels: int) -> bytes | None:
    if width <= 0 or height <= 0 or channels not in (1, 3, 4):
        return None
    stride = width * channels
    expected = stride * height
    if len(raw_pixels) < expected:
        return None
    color_type = {1: 0, 3: 2, 4: 6}[channels]
    rows = bytearray()
    for y in range(height):
        rows.append(0)  # filter type 0
        start = y * stride
        rows.extend(raw_pixels[start : start + stride])
    ihdr = struct.pack(">IIBBBBB", width, height, 8, color_type, 0, 0, 0)
    idat = zlib.compress(bytes(rows))
    return b"\x89PNG\r\n\x1a\n" + _png_chunk(b"IHDR", ihdr) + _png_chunk(b"IDAT", idat) + _png_chunk(b"IEND", b"")


def _filter_names(obj) -> list[str]:
    flt = obj.get("/Filter")
    if flt is None:
        return []
    if hasattr(flt, "get_object"):
        flt = flt.get_object()
    if isinstance(flt, list):
        return [str(x) for x in flt]
    return [str(flt)]


def _color_channels(obj) -> int:
    cs = obj.get("/ColorSpace")
    if cs is None:
        return 3
    if hasattr(cs, "get_object"):
        cs = cs.get_object()
    s = str(cs)
    if "Gray" in s:
        return 1
    if "CMYK" in s:
        return 4
    return 3


def _decode_xobject_image(obj) -> tuple[str, bytes] | None:
    filters = _filter_names(obj)
    if any("DCTDecode" in f for f in filters):
        try:
            raw = obj._data  # raw JPEG stream without re-decoding via Pillow
            if isinstance(raw, (bytes, bytearray)) and len(raw) > 0:
                return ("image/jpeg", bytes(raw))
        except Exception:
            pass
    if any("JPXDecode" in f for f in filters):
        try:
            raw = obj._data
            if isinstance(raw, (bytes, bytearray)) and len(raw) > 0:
                return ("image/jp2", bytes(raw))
        except Exception:
            pass
    try:
        width = int(obj.get("/Width", 0))
        height = int(obj.get("/Height", 0))
        raw_pixels = obj.get_data()
    except Exception:
        return None
    if isinstance(raw_pixels, (bytes, bytearray)) and width > 0 and height > 0:
        channels = _color_channels(obj)
        png = _encode_png(width, height, bytes(raw_pixels), channels)
        if png is not None:
            return ("image/png", png)
    return None


def _extract_page_rasters(page) -> list[tuple[str, bytes]]:
    found: list[tuple[str, bytes]] = []
    try:
        resources = page.get("/Resources")
        if resources is None:
            return found
        if hasattr(resources, "get_object"):
            resources = resources.get_object()
        xobjects = resources.get("/XObject") if hasattr(resources, "get") else None
        if xobjects is None:
            return found
        if hasattr(xobjects, "get_object"):
            xobjects = xobjects.get_object()
        for key in xobjects:
            obj = xobjects[key]
            if hasattr(obj, "get_object"):
                obj = obj.get_object()
            if str(obj.get("/Subtype", "")) != "/Image":
                continue
            decoded = _decode_xobject_image(obj)
            if decoded is not None:
                found.append(decoded)
    except Exception:
        return found
    return found


def parse_pdf(
    data: bytes,
    max_pages: int,
    *,
    extract_images: bool = False,
    page_image_dpi: int = 0,
) -> ParseOutcome:
    if type(data) is not bytes:
        raise TypeError("data")
    if type(max_pages) is not int:
        raise TypeError("max_pages")
    want_page_images = extract_images or page_image_dpi > 0
    try:
        reader = PdfReader(BytesIO(data))
        if reader.is_encrypted:
            return FileError(FileCode.ENCRYPTED)
        count = len(reader.pages)
        if max_pages < 1 or count > max_pages:
            return FileError(FileCode.TOO_MANY_PAGES)
        if count < 1:
            return FileError(FileCode.CORRUPTED)
        pages: list[Page] = []
        extracted_images: list[ExtractedImg] = []
        page_images: list[PageImg] = []
        for index in range(count):
            pdf_page = reader.pages[index]
            extracted = pdf_page.extract_text()
            trimmed = trim_ends(extracted or "")
            page_no = index + 1
            if trimmed == "":
                pages.append(EmptyPage(page_no))
                if want_page_images:
                    rasters = _extract_page_rasters(pdf_page)
                    if rasters:
                        best_mime, best_data = max(rasters, key=lambda item: len(item[1]))
                        page_images.append(PageImg(page_no=page_no, mime_type=best_mime, data=best_data))
            elif not _utf8(trimmed):
                return FileError(FileCode.CORRUPTED)
            else:
                pages.append(TextPage(page_no, (Paragraph(trimmed),)))
                if extract_images:
                    rasters = _extract_page_rasters(pdf_page)
                    for img_idx, (mime, img_bytes) in enumerate(rasters):
                        extracted_images.append(
                            ExtractedImg(page_no=page_no, index=img_idx, mime_type=mime, data=img_bytes)
                        )
        return Ok(
            DocumentInfo(count, has_physical_pages=True),
            tuple(pages),
            extracted_images=tuple(extracted_images),
            page_images=tuple(page_images),
        )
    except _UNREADABLE:
        return FileError(FileCode.CORRUPTED)
