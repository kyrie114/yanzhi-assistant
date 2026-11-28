CREATE TABLE IF NOT EXISTS chunk_revisions (
    id uuid PRIMARY KEY,
    chunk_id uuid NOT NULL REFERENCES chunks (id) ON DELETE CASCADE,
    version_no integer NOT NULL CHECK (version_no >= 1),
    text text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS chunk_revisions_chunk_version
    ON chunk_revisions (chunk_id, version_no);

CREATE INDEX IF NOT EXISTS chunk_revisions_chunk_created
    ON chunk_revisions (chunk_id, created_at DESC);
