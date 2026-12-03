CREATE TABLE IF NOT EXISTS chunk_questions (
    id uuid PRIMARY KEY,
    chunk_id uuid NOT NULL REFERENCES chunks (id) ON DELETE CASCADE,
    text text NOT NULL,
    embedding vector(1024),
    embedding_generation bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS chunk_questions_chunk ON chunk_questions (chunk_id);
CREATE INDEX IF NOT EXISTS chunk_questions_generation ON chunk_questions (embedding_generation);
