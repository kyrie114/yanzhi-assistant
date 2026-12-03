CREATE TABLE IF NOT EXISTS document_tables (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    page_no integer NOT NULL DEFAULT 1,
    name text NOT NULL,
    columns jsonb NOT NULL DEFAULT '[]',
    chunk_id uuid REFERENCES chunks (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS document_tables_document ON document_tables (document_id, page_no);
