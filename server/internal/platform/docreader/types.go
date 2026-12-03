package docreader

// Block is a parsed document block, independent of ingestion and chunk packing.
type Block struct {
	Kind string
	Text string
}

// Page carries the original physical page number and parsed text blocks.
type Page struct {
	PageNo int
	Blocks []Block
}

// ExtractedImage carries an embedded or standalone raster extracted from a document.
type ExtractedImage struct {
	PageNo   int
	Index    int
	MimeType string
	Data     []byte
}

// PageImage carries a scanned PDF page raster without an embedded text layer.
type PageImage struct {
	PageNo int
	Data   []byte
}

// TableColumn describes one normalized column extracted from a spreadsheet or table.
type TableColumn struct {
	Name         string `json:"name"`
	InferredType string `json:"inferred_type"`
}

// TableSchema holds structured metadata for one extracted table.
type TableSchema struct {
	PageNo  int
	Name    string
	Columns []TableColumn
}

// ParseInput parameterizes a streaming Parse call across all supported source types.
type ParseInput struct {
	RequestID     string
	DocumentID    string
	SourceType    string
	FileName      string
	SourceURL     string
	Data          []byte
	MaxPages      int
	ExtractImages bool
	PageImageDPI  int
}
