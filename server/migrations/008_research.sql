CREATE TABLE IF NOT EXISTS research_tasks (
    id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    question text NOT NULL,
    scope jsonb NOT NULL,
    status text NOT NULL CHECK (status IN ('running', 'stopped', 'failed', 'completed')),
    step_limit integer NOT NULL DEFAULT 8 CHECK (step_limit >= 1 AND step_limit <= 20),
    stop_requested boolean NOT NULL DEFAULT false,
    failed_step integer,
    answer text,
    request_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

CREATE INDEX IF NOT EXISTS research_tasks_owner_created
    ON research_tasks (owner_id, created_at DESC);

CREATE TABLE IF NOT EXISTS research_steps (
    id uuid PRIMARY KEY,
    task_id uuid NOT NULL REFERENCES research_tasks (id) ON DELETE CASCADE,
    position integer NOT NULL CHECK (position >= 1),
    action text NOT NULL CHECK (action IN (
        'search_kb',
        'read_chunks',
        'list_documents',
        'query_graph',
        'search_wiki',
        'table_columns',
        'answer'
    )),
    params_summary jsonb NOT NULL DEFAULT '{}',
    result_refs jsonb NOT NULL DEFAULT '[]',
    status text NOT NULL CHECK (status IN ('running', 'succeeded', 'failed')),
    started_at timestamptz NOT NULL DEFAULT now(),
    elapsed_ms integer,
    UNIQUE (task_id, position)
);

CREATE INDEX IF NOT EXISTS research_steps_task_position
    ON research_steps (task_id, position ASC);

CREATE TABLE IF NOT EXISTS research_citations (
    id uuid PRIMARY KEY,
    task_id uuid NOT NULL REFERENCES research_tasks (id) ON DELETE CASCADE,
    chunk_id uuid REFERENCES chunks (id) ON DELETE SET NULL,
    document_id uuid,
    title_snapshot text NOT NULL,
    page_start integer,
    label text NOT NULL
);

CREATE INDEX IF NOT EXISTS research_citations_task
    ON research_citations (task_id);
