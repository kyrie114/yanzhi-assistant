CREATE TABLE IF NOT EXISTS faqs (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kb_id uuid NOT NULL REFERENCES knowledge_bases (id) ON DELETE CASCADE,
    question text NOT NULL,
    answer text NOT NULL,
    question_embedding vector,
    embedding_generation bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS faq_variants (
    id uuid PRIMARY KEY,
    faq_id uuid NOT NULL REFERENCES faqs (id) ON DELETE CASCADE,
    kind text NOT NULL CHECK (kind IN ('similar', 'negative')),
    text text NOT NULL,
    embedding vector
);

CREATE INDEX IF NOT EXISTS faqs_owner_kb
    ON faqs (owner_id, kb_id, updated_at DESC);

CREATE INDEX IF NOT EXISTS faq_variants_faq_kind
    ON faq_variants (faq_id, kind);
