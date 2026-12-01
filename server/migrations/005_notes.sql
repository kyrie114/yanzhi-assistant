CREATE TABLE IF NOT EXISTS notes (
    id uuid PRIMARY KEY,
    document_id uuid NOT NULL UNIQUE REFERENCES documents (id) ON DELETE CASCADE,
    owner_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    current_version_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS note_versions (
    id uuid PRIMARY KEY,
    note_id uuid NOT NULL REFERENCES notes (id) ON DELETE CASCADE,
    version_no integer NOT NULL CHECK (version_no >= 1),
    body jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS note_versions_note_version
    ON note_versions (note_id, version_no);

CREATE INDEX IF NOT EXISTS note_versions_note_created
    ON note_versions (note_id, version_no DESC);

CREATE INDEX IF NOT EXISTS notes_owner_document
    ON notes (owner_id, document_id);
