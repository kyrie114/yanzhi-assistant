-- 来源同步配置与已同步条目去重表：支持公开网页与 RSS 订阅每日最多一次自动/手动增量同步。
CREATE TABLE IF NOT EXISTS sync_sources (
    id              uuid PRIMARY KEY,
    owner_id        uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kb_id           uuid NOT NULL REFERENCES knowledge_bases (id) ON DELETE CASCADE,
    kind            text NOT NULL CHECK (kind IN ('webpage', 'rss')),
    url             text NOT NULL,
    title           text NOT NULL,
    status          text NOT NULL CHECK (status IN ('idle', 'ok', 'failed')),
    last_error      text,
    last_synced_at  timestamptz,
    last_synced_day text,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS sync_sources_kb_idx
    ON sync_sources (kb_id, created_at DESC);

CREATE INDEX IF NOT EXISTS sync_sources_owner_idx
    ON sync_sources (owner_id, created_at DESC);

CREATE TABLE IF NOT EXISTS sync_source_items (
    source_id   uuid NOT NULL REFERENCES sync_sources (id) ON DELETE CASCADE,
    item_key    text NOT NULL,
    document_id uuid REFERENCES documents (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, item_key)
);
