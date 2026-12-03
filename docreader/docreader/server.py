import os
import tempfile
from concurrent import futures
from pathlib import Path

from docreader.stubs import ensure_pb

ensure_pb()

import grpc
from docreader.parser.formats import Transcriber, parse_document
from docreader.parser.pdf import (
    EmptyPage,
    Figure,
    FileCode,
    FileError,
    Heading,
    Ok,
    Paragraph,
    Table,
    TextPage,
    Transcript,
)
from docreader.pb import docreader_pb2 as pb
from docreader.pb import docreader_pb2_grpc as pb_grpc
from docreader.pb import health_pb2
from docreader.pb import health_pb2_grpc

_MAX_MESSAGE = 64 << 20

_KIND = {
    Heading: pb.Block.HEADING,
    Paragraph: pb.Block.PARAGRAPH,
    Table: pb.Block.TABLE,
    Figure: pb.Block.FIGURE,
    Transcript: pb.Block.TRANSCRIPT,
}

_SOURCE_NAME = {
    pb.SourceType.PDF: "pdf",
    pb.SourceType.DOCX: "docx",
    pb.SourceType.PPTX: "pptx",
    pb.SourceType.XLSX: "xlsx",
    pb.SourceType.CSV: "csv",
    pb.SourceType.EPUB: "epub",
    pb.SourceType.HTML: "html",
    pb.SourceType.MARKDOWN: "markdown",
    pb.SourceType.TEXT: "text",
    pb.SourceType.IMAGE: "image",
    pb.SourceType.AUDIO: "audio",
}

_CODE = {
    FileCode.ENCRYPTED: pb.ParseError.ENCRYPTED,
    FileCode.TOO_MANY_PAGES: pb.ParseError.TOO_MANY_PAGES,
    FileCode.CORRUPTED: pb.ParseError.CORRUPTED,
    FileCode.UNSUPPORTED_FORMAT: pb.ParseError.UNSUPPORTED_FORMAT,
    FileCode.TRANSCRIBE_FAILED: pb.ParseError.TRANSCRIBE_FAILED,
}

_ERROR_TEXT = {
    pb.ParseError.ENCRYPTED: "encrypted",
    pb.ParseError.TOO_MANY_PAGES: "too_many_pages",
    pb.ParseError.CORRUPTED: "corrupted",
    pb.ParseError.UNSUPPORTED_FORMAT: "unsupported_format",
    pb.ParseError.TRANSCRIBE_FAILED: "transcribe_failed",
}


def _call_token(context) -> str | None:
    for key, value in context.invocation_metadata():
        if key == "x-docreader-token":
            return value
    return None


def _drain(request_iterator):
    header = None
    chunks = []
    for request in request_iterator:
        part = request.WhichOneof("part")
        if part == "header" and header is None:
            header = request.header
        elif part == "data":
            chunks.append(request.data)
    return header, b"".join(chunks)


def _error(code: int) -> pb.ParseEvent:
    return pb.ParseEvent(error=pb.ParseError(code=code, message=_ERROR_TEXT[code]))


def _events(outcome):
    if isinstance(outcome, FileError):
        yield _error(_CODE[outcome.code])
        return
    if not isinstance(outcome, Ok):
        raise TypeError(type(outcome))
    yield pb.ParseEvent(
        info=pb.DocumentInfo(
            page_count=outcome.info.page_count,
            has_physical_pages=outcome.info.has_physical_pages,
        )
    )
    for page in outcome.pages:
        if isinstance(page, EmptyPage):
            yield pb.ParseEvent(page=pb.Page(page_no=page.page_no, has_text=False))
            continue
        if not isinstance(page, TextPage):
            raise TypeError(type(page))
        blocks = [
            pb.Block(kind=_KIND[type(block)], text=block.text) for block in page.blocks
        ]
        yield pb.ParseEvent(
            page=pb.Page(page_no=page.page_no, has_text=True, blocks=blocks)
        )
    for img in outcome.extracted_images:
        yield pb.ParseEvent(
            image=pb.ExtractedImage(
                page_no=img.page_no,
                index=img.index,
                mime_type=img.mime_type,
                data=img.data,
            )
        )
    for tbl in outcome.tables:
        yield pb.ParseEvent(
            table=pb.TableSchema(
                page_no=tbl.page_no,
                name=tbl.name,
                columns=[
                    pb.TableSchema.Column(name=c.name, inferred_type=c.inferred_type)
                    for c in tbl.columns
                ],
            )
        )
    for pimg in outcome.page_images:
        yield pb.ParseEvent(
            page_image=pb.PageImage(page_no=pimg.page_no, png=pimg.data)
        )


class _Health(health_pb2_grpc.HealthServicer):
    def Check(self, request, context):
        return health_pb2.HealthCheckResponse(
            status=health_pb2.HealthCheckResponse.SERVING
        )


class DocReaderServicer(pb_grpc.DocReaderServicer):
    def __init__(
        self,
        token: str,
        temp_dir: str | os.PathLike[str] | None = None,
        transcriber: Transcriber | None = None,
    ) -> None:
        self._token = token
        self._temp_dir = None if temp_dir is None else Path(temp_dir)
        self._transcriber = transcriber

    def Parse(self, request_iterator, context):
        if _call_token(context) != self._token:
            context.abort(grpc.StatusCode.UNAUTHENTICATED, "unauthenticated")
        header, body = _drain(request_iterator)
        if header is None or body == b"":
            yield _error(pb.ParseError.CORRUPTED)
            return
        source_name = _SOURCE_NAME.get(header.source_type)
        if source_name is None:
            yield _error(pb.ParseError.UNSUPPORTED_FORMAT)
            return
        outcome = self._parse_spooled(
            source_name=source_name,
            body=body,
            file_name=header.file_name,
            max_pages=header.max_pages or 300,
            extract_images=bool(header.extract_images),
            page_image_dpi=int(header.page_image_dpi),
        )
        yield from _events(outcome)

    def _parse_spooled(
        self,
        *,
        source_name: str,
        body: bytes,
        file_name: str,
        max_pages: int,
        extract_images: bool,
        page_image_dpi: int,
    ):
        base = self._temp_dir if self._temp_dir is not None else Path(tempfile.gettempdir())
        fd, name = tempfile.mkstemp(prefix="docreader-", dir=base)
        os.close(fd)
        path = Path(name)
        try:
            with path.open("wb") as handle:
                handle.write(body)
            read_back = path.read_bytes()
            return parse_document(
                source_name,
                read_back,
                file_name=file_name,
                max_pages=max_pages,
                extract_images=extract_images,
                page_image_dpi=page_image_dpi,
                transcriber=self._transcriber,
            )
        finally:
            path.unlink(missing_ok=True)


def serve(listen: str, token: str) -> None:
    if token == "":
        raise ValueError("empty token")
    server = grpc.server(
        futures.ThreadPoolExecutor(max_workers=8),
        options=[
            ("grpc.max_send_message_length", _MAX_MESSAGE),
            ("grpc.max_receive_message_length", _MAX_MESSAGE),
        ],
    )
    pb_grpc.add_DocReaderServicer_to_server(DocReaderServicer(token), server)
    health_pb2_grpc.add_HealthServicer_to_server(_Health(), server)
    server.add_insecure_port(listen)
    server.start()
    server.wait_for_termination()


def main() -> None:
    listen = os.environ.get("DOCREADER_LISTEN", "0.0.0.0:50051")
    token = os.environ.get("DOCREADER_TOKEN", "")
    serve(listen, token)


if __name__ == "__main__":
    main()
