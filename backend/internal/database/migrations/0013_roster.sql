-- A student's place on the tutor's roster: how to reach them and what they pay.
-- Money is stored in minor units (paise, fils, cents) so sums never drift.
CREATE TABLE enrolments (
    student_id    TEXT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    tutor_id      TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    phone         TEXT,
    fee_minor     INTEGER NOT NULL DEFAULT 0 CHECK (fee_minor >= 0),
    currency      TEXT NOT NULL DEFAULT 'INR' CHECK (length(currency) = 3),
    joined_on     TEXT NOT NULL,
    note          TEXT,
    setup_hash    TEXT,
    setup_expires TEXT,
    archived_at   TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,

    CHECK ((setup_hash IS NULL) = (setup_expires IS NULL))
) STRICT;

CREATE INDEX idx_enrolments_tutor ON enrolments (tutor_id) WHERE archived_at IS NULL;

INSERT INTO enrolments (student_id, tutor_id, joined_on, created_at, updated_at)
SELECT s.id,
       (SELECT id FROM users WHERE role = 'tutor' ORDER BY created_at, id LIMIT 1),
       substr(s.created_at, 1, 10), s.created_at, s.created_at
FROM users s
WHERE s.role = 'student'
  AND EXISTS (SELECT 1 FROM users WHERE role = 'tutor');
