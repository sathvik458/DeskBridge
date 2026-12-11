-- Notes and recordings from a meeting, for whoever missed it or wants it again.
-- A recording is written in pieces while the tutor records, so it has a state.
CREATE TABLE materials (
    id           TEXT PRIMARY KEY,
    meeting_id   TEXT NOT NULL REFERENCES meetings (id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('note', 'recording')),
    title        TEXT NOT NULL,
    stored_path  TEXT NOT NULL UNIQUE,
    content_type TEXT NOT NULL,
    size_bytes   INTEGER NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    pieces       INTEGER NOT NULL DEFAULT 0 CHECK (pieces >= 0),
    state        TEXT NOT NULL CHECK (state IN ('writing', 'ready')),
    created_by   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,

    CHECK (kind = 'recording' OR state = 'ready')
) STRICT;

CREATE INDEX idx_materials_meeting ON materials (meeting_id);
CREATE INDEX idx_materials_writing ON materials (updated_at) WHERE state = 'writing';
