-- 受信任外部检索 API 密钥表：仅存密钥前缀与 SHA-256 哈希，绝不落盘明文密钥。
CREATE TABLE IF NOT EXISTS retrieval_api_keys (
    id           uuid PRIMARY KEY,
    owner_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text NOT NULL,
    key_prefix   text NOT NULL,
    key_hash     text NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);

CREATE INDEX IF NOT EXISTS retrieval_api_keys_owner_created_idx
    ON retrieval_api_keys (owner_id, created_at DESC);
