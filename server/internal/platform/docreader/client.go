package docreader

import (
	"context"
	"io"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"yanzhi/server/internal/apperr"
	pb "yanzhi/server/internal/platform/docreader/pb"
)

type Client struct {
	addr    string
	token   string
	timeout time.Duration
}

func New(addr, token string, timeout time.Duration) *Client {
	return &Client{addr: addr, token: token, timeout: timeout}
}

type Result struct {
	PageCount        int
	HasPhysicalPages bool
	Pages            []Page
	Images           []ExtractedImage
	PageImages       []PageImage
	Tables           []TableSchema
	Skipped          []int
	ErrCode          string
}

func (c *Client) ParsePDF(ctx context.Context, documentID, requestID string, data []byte) (Result, error) {
	return c.Parse(ctx, ParseInput{
		RequestID:     requestID,
		DocumentID:    documentID,
		SourceType:    "pdf",
		FileName:      "upload.pdf",
		Data:          data,
		MaxPages:      apperr.MaxPDFPages,
		ExtractImages: true,
		PageImageDPI:  150,
	})
}

func (c *Client) Parse(ctx context.Context, in ParseInput) (Result, error) {
	if c == nil || c.addr == "" {
		return Result{}, apperr.ErrDocreaderDown
	}
	dialCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	conn, err := grpc.DialContext(dialCtx, c.addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(64<<20),
			grpc.MaxCallSendMsgSize(64<<20),
		),
	)
	if err != nil {
		return Result{}, apperr.ErrDocreaderDown
	}
	defer conn.Close()
	callCtx := metadata.AppendToOutgoingContext(dialCtx, "x-docreader-token", c.token)
	stream, err := pb.NewDocReaderClient(conn).Parse(callCtx)
	if err != nil {
		return Result{}, down(err)
	}
	maxPages := in.MaxPages
	if maxPages <= 0 {
		maxPages = apperr.MaxPDFPages
	}
	header := &pb.ParseRequest{Part: &pb.ParseRequest_Header{Header: &pb.ParseHeader{
		RequestId:     in.RequestID,
		DocumentId:    in.DocumentID,
		SourceType:    mapSourceType(in.SourceType),
		FileName:      in.FileName,
		SourceUrl:     in.SourceURL,
		SizeBytes:     int64(len(in.Data)),
		MaxPages:      int32(maxPages),
		ExtractImages: in.ExtractImages,
		PageImageDpi:  int32(in.PageImageDPI),
	}}}
	if err := stream.Send(header); err != nil {
		return Result{}, down(err)
	}
	for off := 0; off < len(in.Data); off += 1 << 20 {
		end := off + (1 << 20)
		if end > len(in.Data) {
			end = len(in.Data)
		}
		if err := stream.Send(&pb.ParseRequest{Part: &pb.ParseRequest_Data{Data: in.Data[off:end]}}); err != nil {
			return Result{}, down(err)
		}
	}
	if err := stream.CloseSend(); err != nil {
		return Result{}, down(err)
	}
	var result Result
	result.HasPhysicalPages = true
	for {
		ev, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Result{}, down(err)
		}
		if info := ev.GetInfo(); info != nil {
			result.PageCount = int(info.GetPageCount())
			result.HasPhysicalPages = info.GetHasPhysicalPages()
		}
		if page := ev.GetPage(); page != nil {
			p := Page{PageNo: int(page.GetPageNo())}
			if page.GetHasText() {
				for _, b := range page.GetBlocks() {
					kind := "paragraph"
					switch b.GetKind() {
					case pb.Block_TABLE:
						kind = "table"
					case pb.Block_HEADING:
						kind = "heading"
					case pb.Block_FIGURE:
						kind = "figure"
					case pb.Block_TRANSCRIPT:
						kind = "transcript"
					}
					p.Blocks = append(p.Blocks, Block{Kind: kind, Text: b.GetText()})
				}
			} else {
				result.Skipped = append(result.Skipped, int(page.GetPageNo()))
			}
			result.Pages = append(result.Pages, p)
		}
		if img := ev.GetImage(); img != nil {
			result.Images = append(result.Images, ExtractedImage{
				PageNo:   int(img.GetPageNo()),
				Index:    int(img.GetIndex()),
				MimeType: img.GetMimeType(),
				Data:     img.GetData(),
			})
		}
		if tbl := ev.GetTable(); tbl != nil {
			cols := make([]TableColumn, 0, len(tbl.GetColumns()))
			for _, c := range tbl.GetColumns() {
				cols = append(cols, TableColumn{
					Name:         c.GetName(),
					InferredType: c.GetInferredType(),
				})
			}
			result.Tables = append(result.Tables, TableSchema{
				PageNo:  int(tbl.GetPageNo()),
				Name:    tbl.GetName(),
				Columns: cols,
			})
		}
		if pi := ev.GetPageImage(); pi != nil {
			result.PageImages = append(result.PageImages, PageImage{
				PageNo: int(pi.GetPageNo()),
				Data:   pi.GetPng(),
			})
		}
		if pe := ev.GetError(); pe != nil {
			switch pe.GetCode() {
			case pb.ParseError_ENCRYPTED:
				result.ErrCode = "ENCRYPTED"
			case pb.ParseError_TOO_MANY_PAGES:
				result.ErrCode = "TOO_MANY_PAGES"
			case pb.ParseError_UNSUPPORTED_FORMAT:
				result.ErrCode = "UNSUPPORTED_FORMAT"
			case pb.ParseError_TRANSCRIBE_FAILED:
				result.ErrCode = "TRANSCRIBE_FAILED"
			default:
				result.ErrCode = "CORRUPTED"
			}
		}
	}
	return result, nil
}

func mapSourceType(st string) pb.SourceType {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case "pdf":
		return pb.SourceType_PDF
	case "docx":
		return pb.SourceType_DOCX
	case "pptx":
		return pb.SourceType_PPTX
	case "xlsx":
		return pb.SourceType_XLSX
	case "csv":
		return pb.SourceType_CSV
	case "epub":
		return pb.SourceType_EPUB
	case "html", "url":
		return pb.SourceType_HTML
	case "markdown":
		return pb.SourceType_MARKDOWN
	case "text":
		return pb.SourceType_TEXT
	case "image":
		return pb.SourceType_IMAGE
	case "audio":
		return pb.SourceType_AUDIO
	default:
		return pb.SourceType_SOURCE_TYPE_UNSPECIFIED
	}
}

func (c *Client) Healthy(ctx context.Context) bool {
	if c == nil || c.addr == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := grpc.DialContext(ctx, c.addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithBlock(),
	)
	if err != nil {
		return false
	}
	defer conn.Close()
	resp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{})
	return err == nil && resp.GetStatus() == healthpb.HealthCheckResponse_SERVING
}

func down(err error) error {
	if st, ok := status.FromError(err); ok {
		switch st.Code() {
		case codes.Unavailable, codes.DeadlineExceeded, codes.Unauthenticated:
			return apperr.ErrDocreaderDown
		}
	}
	if err == nil {
		return nil
	}
	return apperr.ErrDocreaderDown
}
