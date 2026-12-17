-- Assignments and tests. An assessment holds its questions; a student's attempt
-- holds their answers, and the integrity log of a timed test.
CREATE TABLE assessments (
    id             TEXT PRIMARY KEY,
    tutor_id       TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind           TEXT NOT NULL CHECK (kind IN ('assignment', 'test')),
    state          TEXT NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'published')),
    title          TEXT NOT NULL,
    instructions   TEXT NOT NULL DEFAULT '',
    opens_at       TEXT,
    due_at         TEXT,
    late_until     TEXT,
    minutes        INTEGER CHECK (minutes IS NULL OR minutes BETWEEN 1 AND 600),
    everyone       INTEGER NOT NULL DEFAULT 1 CHECK (everyone IN (0, 1)),
    shuffle        INTEGER NOT NULL DEFAULT 0 CHECK (shuffle IN (0, 1)),
    results        TEXT NOT NULL DEFAULT 'after_due' CHECK (results IN ('on_submit', 'after_due', 'manual')),
    max_leaves     INTEGER NOT NULL DEFAULT 0 CHECK (max_leaves BETWEEN 0 AND 50),
    paper_path     TEXT UNIQUE,
    paper_name     TEXT,
    released_at    TEXT,
    warned_day_at  TEXT,
    warned_hour_at TEXT,
    published_at   TEXT,
    archived_at    TEXT,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,

    CHECK (state = 'draft' OR due_at IS NOT NULL),
    CHECK (late_until IS NULL OR (due_at IS NOT NULL AND late_until >= due_at)),
    CHECK (kind = 'assignment' OR late_until IS NULL)
) STRICT;

CREATE INDEX idx_assessments_due ON assessments (due_at) WHERE state = 'published' AND archived_at IS NULL;

CREATE TABLE assessment_students (
    assessment_id TEXT NOT NULL REFERENCES assessments (id) ON DELETE CASCADE,
    student_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (assessment_id, student_id)
) STRICT;

CREATE TABLE questions (
    id            TEXT PRIMARY KEY,
    assessment_id TEXT NOT NULL REFERENCES assessments (id) ON DELETE CASCADE,
    position      INTEGER NOT NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('choice', 'multi', 'short', 'long', 'file')),
    prompt        TEXT NOT NULL,
    choices       TEXT NOT NULL DEFAULT '[]',
    accepted      TEXT NOT NULL DEFAULT '[]',
    points        INTEGER NOT NULL DEFAULT 1 CHECK (points BETWEEN 0 AND 1000),

    UNIQUE (assessment_id, position)
) STRICT;

CREATE TABLE attempts (
    id            TEXT PRIMARY KEY,
    assessment_id TEXT NOT NULL REFERENCES assessments (id) ON DELETE CASCADE,
    student_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    started_at    TEXT NOT NULL,
    deadline_at   TEXT,
    submitted_at  TEXT,
    late          INTEGER NOT NULL DEFAULT 0 CHECK (late IN (0, 1)),
    auto          INTEGER NOT NULL DEFAULT 0 CHECK (auto IN (0, 1)),
    leaves        INTEGER NOT NULL DEFAULT 0 CHECK (leaves >= 0),
    score         INTEGER,
    graded_at     TEXT,
    feedback      TEXT,

    UNIQUE (assessment_id, student_id),
    CHECK (graded_at IS NULL OR submitted_at IS NOT NULL)
) STRICT;

CREATE INDEX idx_attempts_open ON attempts (deadline_at) WHERE submitted_at IS NULL;

CREATE TABLE answers (
    attempt_id  TEXT NOT NULL REFERENCES attempts (id) ON DELETE CASCADE,
    question_id TEXT NOT NULL REFERENCES questions (id) ON DELETE CASCADE,
    picked      TEXT,
    text        TEXT,
    file_path   TEXT UNIQUE,
    file_name   TEXT,
    file_size   INTEGER,
    points      INTEGER,
    note        TEXT,
    saved_at    TEXT NOT NULL,

    PRIMARY KEY (attempt_id, question_id)
) STRICT;

CREATE TABLE attempt_events (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    attempt_id TEXT NOT NULL REFERENCES attempts (id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('left', 'back', 'fullscreen_off', 'paste', 'auto_submit')),
    at         TEXT NOT NULL
) STRICT;

CREATE INDEX idx_attempt_events ON attempt_events (attempt_id, id);
