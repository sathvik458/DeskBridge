-- Machine marks set graded_at too, so it can't tell an auto-marked quiz from one
-- the tutor has checked. Only the tutor's mark stops an unsubmit.
ALTER TABLE attempts ADD COLUMN tutor_marked INTEGER NOT NULL DEFAULT 0 CHECK (tutor_marked IN (0, 1));

UPDATE attempts SET tutor_marked = 1 WHERE graded_at IS NOT NULL AND graded_at <> submitted_at;
