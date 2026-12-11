-- A hand-kept ledger. Nothing here moves money; the tutor records what arrived,
-- how, and which month it pays for.
CREATE TABLE payments (
    id           TEXT PRIMARY KEY,
    student_id   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    amount_minor INTEGER NOT NULL CHECK (amount_minor > 0),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    method       TEXT NOT NULL CHECK (method IN ('cash', 'upi', 'bank', 'card', 'other')),
    paid_on      TEXT NOT NULL CHECK (length(paid_on) = 10),
    for_month    TEXT NOT NULL CHECK (length(for_month) = 7),
    note         TEXT,
    created_at   TEXT NOT NULL
) STRICT;

CREATE INDEX idx_payments_month ON payments (for_month, student_id);
