-- A class is the repeating plan ("Mon to Fri, 4pm, 90 minutes"). A meeting is one
-- actual occurrence of it, which is what reminders, attendance and recordings hang on.
CREATE TABLE classes (
    id          TEXT PRIMARY KEY,
    tutor_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    weekdays    INTEGER NOT NULL CHECK (weekdays BETWEEN 0 AND 127),
    starts_at   TEXT NOT NULL CHECK (length(starts_at) = 5),
    minutes     INTEGER NOT NULL CHECK (minutes BETWEEN 5 AND 600),
    zone        TEXT NOT NULL,
    first_day   TEXT NOT NULL,
    last_day    TEXT,
    join_link   TEXT,
    everyone    INTEGER NOT NULL DEFAULT 1 CHECK (everyone IN (0, 1)),
    archived_at TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,

    CHECK (last_day IS NULL OR last_day >= first_day),
    CHECK (weekdays > 0 OR (last_day IS NOT NULL AND last_day = first_day))
) STRICT;

CREATE TABLE class_students (
    class_id   TEXT NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
    student_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    PRIMARY KEY (class_id, student_id)
) STRICT;

CREATE INDEX idx_class_students_student ON class_students (student_id);

CREATE TABLE meetings (
    id           TEXT PRIMARY KEY,
    class_id     TEXT NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
    starts_at    TEXT NOT NULL,
    ends_at      TEXT NOT NULL,
    cancelled_at TEXT,
    warned_at    TEXT,
    opened_at    TEXT,

    UNIQUE (class_id, starts_at),
    CHECK (ends_at > starts_at)
) STRICT;

CREATE INDEX idx_meetings_starts ON meetings (starts_at);

CREATE TABLE attendance (
    meeting_id TEXT NOT NULL REFERENCES meetings (id) ON DELETE CASCADE,
    student_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    joined_at  TEXT NOT NULL,
    how        TEXT NOT NULL CHECK (how IN ('joined', 'marked')),
    PRIMARY KEY (meeting_id, student_id)
) STRICT;
