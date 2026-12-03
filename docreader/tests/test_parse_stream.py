from concurrent import futures

import grpc
import pytest

from docreader.pb import docreader_pb2 as pb
from docreader.pb import docreader_pb2_grpc as pb_grpc
from docreader.server import DocReaderServicer
from test_pdf import pdf_bytes, surrogate_pdf


def _requests(
    data: bytes,
    source_type: int = pb.SourceType.PDF,
    file_name: str = "upload.pdf",
    extract_images: bool = False,
    page_image_dpi: int = 0,
):
    yield pb.ParseRequest(
        header=pb.ParseHeader(
            request_id="r",
            document_id="d",
            source_type=source_type,
            file_name=file_name,
            size_bytes=len(data),
            max_pages=300,
            extract_images=extract_images,
            page_image_dpi=page_image_dpi,
        )
    )
    yield pb.ParseRequest(data=data)


@pytest.fixture
def stub(tmp_path):
    server = grpc.server(futures.ThreadPoolExecutor(max_workers=2))
    pb_grpc.add_DocReaderServicer_to_server(
        DocReaderServicer("token", temp_dir=tmp_path),
        server,
    )
    port = server.add_insecure_port("127.0.0.1:0")
    server.start()
    channel = grpc.insecure_channel(f"127.0.0.1:{port}")
    try:
        yield pb_grpc.DocReaderStub(channel), tmp_path
    finally:
        channel.close()
        server.stop(0)


def test_text_pdf_keeps_physical_pages(stub):
    client, temp = stub
    call = client.Parse(
        _requests(pdf_bytes(["Alpha", "   \n\n  ", "Beta"])),
        metadata=(("x-docreader-token", "token"),),
        timeout=5,
    )
    events = list(call)
    assert call.code() == grpc.StatusCode.OK
    assert [event.WhichOneof("event") for event in events] == [
        "info",
        "page",
        "page",
        "page",
    ]
    assert events[0].info.page_count == 3
    assert events[0].info.has_physical_pages is True
    assert [(event.page.page_no, event.page.has_text) for event in events[1:]] == [
        (1, True),
        (2, False),
        (3, True),
    ]
    assert events[1].page.blocks[0].text == "Alpha"
    assert events[1].page.blocks[0].kind == pb.Block.PARAGRAPH
    assert len(events[2].page.blocks) == 0
    assert events[3].page.blocks[0].text == "Beta"
    assert list(temp.iterdir()) == []


def test_unreadable_and_surrogate_finish_ok_as_corrupted(stub):
    client, temp = stub
    base = pdf_bytes(["Alpha"])
    samples = (
        base.replace(b"/Length ", b"/Filter /NotARealFilter /Length ", 1),
        surrogate_pdf(),
    )
    for data in samples:
        call = client.Parse(
            _requests(data),
            metadata=(("x-docreader-token", "token"),),
            timeout=5,
        )
        events = list(call)
        assert call.code() == grpc.StatusCode.OK
        assert [event.WhichOneof("event") for event in events] == ["error"]
        assert events[0].error.code == pb.ParseError.CORRUPTED
        assert list(temp.iterdir()) == []


def test_corrupt_stream_is_ok_with_one_corrupted_event(stub):
    client, temp = stub
    call = client.Parse(
        _requests(b"%PDF-1.4\n"),
        metadata=(("x-docreader-token", "token"),),
        timeout=5,
    )
    events = list(call)
    assert call.code() == grpc.StatusCode.OK
    assert [event.WhichOneof("event") for event in events] == ["error"]
    assert events[0].error.code == pb.ParseError.CORRUPTED
    assert b"%PDF-1.4" not in events[0].error.message.encode()
    assert list(temp.iterdir()) == []


def test_wrong_token_is_unauthenticated_and_leaves_no_file(stub):
    client, temp = stub
    with pytest.raises(grpc.RpcError) as caught:
        list(
            client.Parse(
                _requests(b"%PDF-1.4\n"),
                metadata=(("x-docreader-token", "nope"),),
                timeout=5,
            )
        )
    assert caught.value.code() == grpc.StatusCode.UNAUTHENTICATED
    assert list(temp.iterdir()) == []


def test_grpc_markdown_csv_image_and_audio_streams(tmp_path):
    server = grpc.server(futures.ThreadPoolExecutor(max_workers=2))
    pb_grpc.add_DocReaderServicer_to_server(
        DocReaderServicer(
            "token",
            temp_dir=tmp_path,
            transcriber=lambda _data, _name: "AUDIO-LINE-3 transcript line",
        ),
        server,
    )
    port = server.add_insecure_port("127.0.0.1:0")
    server.start()
    channel = grpc.insecure_channel(f"127.0.0.1:{port}")
    try:
        client = pb_grpc.DocReaderStub(channel)
        md_events = list(
            client.Parse(
                _requests(b"# Title\n\nHello markdown", pb.SourceType.MARKDOWN, "notes.md"),
                metadata=(("x-docreader-token", "token"),),
                timeout=5,
            )
        )
        assert md_events[0].info.has_physical_pages is False
        assert md_events[1].page.page_no == 1
        assert md_events[1].page.blocks[0].kind == pb.Block.HEADING

        csv_events = list(
            client.Parse(
                _requests(b"colA,colB\nTable-Cell-77,12\n", pb.SourceType.CSV, "t.csv"),
                metadata=(("x-docreader-token", "token"),),
                timeout=5,
            )
        )
        kinds = [e.WhichOneof("event") for e in csv_events]
        assert "table" in kinds
        tbl_ev = next(e.table for e in csv_events if e.WhichOneof("event") == "table")
        assert [c.inferred_type for c in tbl_ev.columns] == ["text", "number"]

        aud_events = list(
            client.Parse(
                _requests(b"RIFF\x24\x00\x00\x00WAVEfmt ", pb.SourceType.AUDIO, "a.wav"),
                metadata=(("x-docreader-token", "token"),),
                timeout=5,
            )
        )
        assert aud_events[1].page.blocks[0].kind == pb.Block.TRANSCRIPT
        assert aud_events[1].page.blocks[0].text == "AUDIO-LINE-3 transcript line"
    finally:
        channel.close()
        server.stop(0)
    assert list(temp_dir_iter := list(tmp_path.iterdir())) == [], temp_dir_iter
