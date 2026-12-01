CREATE TABLE IF NOT EXISTS wiki_generations (
    id uuid PRIMARY KEY,
    kb_id uuid NOT NULL REFERENCES knowledge_bases (id) ON DELETE CASCADE,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status text NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    total_pages integer NOT NULL DEFAULT 0,
    completed_pages integer NOT NULL DEFAULT 0,
    error_message text,
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

CREATE INDEX IF NOT EXISTS wiki_generations_kb_created
    ON wiki_generations (kb_id, created_at DESC);

CREATE TABLE IF NOT EXISTS wiki_pages (
    id uuid PRIMARY KEY,
    kb_id uuid NOT NULL REFERENCES knowledge_bases (id) ON DELETE CASCADE,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    slug text NOT NULL,
    title text NOT NULL,
    current_version_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kb_id, slug)
);

CREATE INDEX IF NOT EXISTS wiki_pages_kb_updated
    ON wiki_pages (kb_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS wiki_page_versions (
    id uuid PRIMARY KEY,
    page_id uuid NOT NULL REFERENCES wiki_pages (id) ON DELETE CASCADE,
    version_no integer NOT NULL CHECK (version_no >= 1),
    body text NOT NULL,
    sources jsonb NOT NULL,
    origin text NOT NULL CHECK (origin IN ('generated', 'edited', 'restored')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (page_id, version_no)
);

CREATE INDEX IF NOT EXISTS wiki_page_versions_page_version
    ON wiki_page_versions (page_id, version_no DESC);

CREATE TABLE IF NOT EXISTS wiki_links (
    from_page_id uuid NOT NULL REFERENCES wiki_pages (id) ON DELETE CASCADE,
    to_page_id uuid NOT NULL REFERENCES wiki_pages (id) ON DELETE CASCADE,
    PRIMARY KEY (from_page_id, to_page_id)
);

CREATE INDEX IF NOT EXISTS wiki_links_to_page
    ON wiki_links (to_page_id);
