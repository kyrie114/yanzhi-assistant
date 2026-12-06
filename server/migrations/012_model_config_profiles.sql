-- 支持多协议 LLM 厂商适配与同类型多套命名模型配置（每类至多一套生效）
ALTER TABLE model_configs
    ADD COLUMN IF NOT EXISTS id uuid,
    ADD COLUMN IF NOT EXISTS name text,
    ADD COLUMN IF NOT EXISTS protocol text NOT NULL DEFAULT 'openai',
    ADD COLUMN IF NOT EXISTS is_active boolean NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();

UPDATE model_configs
SET id = COALESCE(id, gen_random_uuid()),
    name = COALESCE(NULLIF(trim(name), ''), model_name),
    created_at = COALESCE(created_at, updated_at);

ALTER TABLE model_configs
    ALTER COLUMN id SET NOT NULL,
    ALTER COLUMN name SET NOT NULL;

ALTER TABLE model_configs
    DROP CONSTRAINT IF EXISTS model_configs_pkey;

ALTER TABLE model_configs
    ADD CONSTRAINT model_configs_pkey PRIMARY KEY (id);

ALTER TABLE model_configs
    DROP CONSTRAINT IF EXISTS model_configs_protocol_check;

ALTER TABLE model_configs
    ADD CONSTRAINT model_configs_protocol_check
    CHECK (protocol IN ('openai', 'anthropic', 'gemini', 'ollama'));

CREATE UNIQUE INDEX IF NOT EXISTS model_configs_one_active_per_kind
    ON model_configs (kind)
    WHERE is_active;

CREATE INDEX IF NOT EXISTS model_configs_kind_updated
    ON model_configs (kind, is_active DESC, updated_at DESC);
