-- Which modules this workspace uses, and what it calls things. A row only exists
-- once someone flips a switch; until then each module has its built-in default.
CREATE TABLE modules (
    key        TEXT PRIMARY KEY,
    enabled    INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    updated_at TEXT NOT NULL
) STRICT;

CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
