-- 问答回答反馈表：每轮问答至多保留一条最新反馈，支持点赞与五选一点踩原因。
CREATE TABLE IF NOT EXISTS qa_feedback (
    turn_id    uuid PRIMARY KEY REFERENCES qa_turns (id) ON DELETE CASCADE,
    owner_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    rating     text NOT NULL CHECK (rating IN ('up', 'down')),
    reason     text CHECK (reason IS NULL OR reason IN ('wrong_citation', 'off_topic', 'incomplete', 'wrong_relation', 'other')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT qa_feedback_reason_consistency CHECK (
        (rating = 'up' AND reason IS NULL) OR (rating = 'down')
    )
);

CREATE INDEX IF NOT EXISTS qa_feedback_updated_at_idx
    ON qa_feedback (updated_at DESC);
