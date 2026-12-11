-- deskbridge: foreign-keys-off
-- SQLite can only change a CHECK by rebuilding the table; the marker above keeps
-- the drop from cascading, and foreign_key_check runs before commit.

CREATE TABLE users_next (
    id           TEXT PRIMARY KEY,
    username     TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    role         TEXT NOT NULL CHECK (role IN ('tutor', 'student')),
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    pass_hash    TEXT
) STRICT;

INSERT INTO users_next (id, username, display_name, role, created_at, updated_at, pass_hash)
SELECT id, username, display_name,
       CASE role WHEN 'supporter' THEN 'tutor' ELSE role END,
       created_at, updated_at, pass_hash
FROM users;

DROP TABLE users;
ALTER TABLE users_next RENAME TO users;

-- Only an account nobody has claimed is renamed, so nobody's sign-in name changes
-- under them.
UPDATE users SET username = 'tutor', display_name = 'Tutor'
WHERE id = 'default-supporter' AND pass_hash IS NULL AND username = 'supporter'
  AND NOT EXISTS (SELECT 1 FROM users WHERE username = 'tutor');

-- Every message now belongs to one student's thread with the tutor. Before this
-- there was only ever one student, so that is where the old ones go.
CREATE TABLE messages_next (
    id          TEXT PRIMARY KEY,
    student_id  TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    sender_id   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    session_id  TEXT REFERENCES study_sessions (id) ON DELETE SET NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('message', 'help_request', 'timing_request', 'announcement')),
    body        TEXT NOT NULL,
    proposed_at TEXT,
    read_at     TEXT,
    created_at  TEXT NOT NULL,

    CHECK ((kind = 'timing_request') OR proposed_at IS NULL)
) STRICT;

INSERT INTO messages_next (id, student_id, sender_id, session_id, kind, body, proposed_at, read_at, created_at)
SELECT m.id,
       CASE WHEN u.role = 'student' THEN m.sender_id
            ELSE (SELECT id FROM users WHERE role = 'student' ORDER BY created_at, id LIMIT 1) END,
       m.sender_id, m.session_id, m.kind, m.body, NULL, m.read_at, m.created_at
FROM messages m JOIN users u ON u.id = m.sender_id;

DROP TABLE messages;
ALTER TABLE messages_next RENAME TO messages;

CREATE INDEX idx_messages_thread ON messages (student_id, created_at);
CREATE INDEX idx_messages_unread ON messages (read_at) WHERE read_at IS NULL;
