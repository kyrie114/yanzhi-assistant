-- 用户回答使用偏好表：记录系统探测或用户添加的称呼/语言偏好，仅在用户确认后（confirmed）参与后续问答。
CREATE TABLE IF NOT EXISTS user_preferences (
    id           uuid PRIMARY KEY,
    owner_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('address', 'language')),
    value        text NOT NULL,
    status       text NOT NULL CHECK (status IN ('pending', 'confirmed')),
    source_text  text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    confirmed_at timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS user_preferences_owner_status_idx
    ON user_preferences (owner_id, status, updated_at DESC);
