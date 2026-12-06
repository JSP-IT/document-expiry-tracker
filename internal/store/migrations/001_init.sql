CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    email         TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    name          TEXT    NOT NULL,
    password_hash TEXT    NOT NULL,
    role          TEXT    NOT NULL CHECK (role IN ('admin', 'editor', 'viewer')),
    language      TEXT    NOT NULL DEFAULT 'en' CHECK (language IN ('en', 'fi')),
    active        INTEGER NOT NULL DEFAULT 1,
    created_at    TEXT    NOT NULL,
    last_login_at TEXT
);

-- Only a hash of the session token is stored, so a copy of the database does not give access.
CREATE TABLE sessions (
    token_hash   TEXT    PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    csrf_token   TEXT    NOT NULL,
    created_at   TEXT    NOT NULL,
    last_seen_at TEXT    NOT NULL
);
CREATE INDEX sessions_user ON sessions (user_id);

CREATE TABLE categories (
    id             INTEGER PRIMARY KEY,
    name           TEXT    NOT NULL UNIQUE COLLATE NOCASE,
    description    TEXT    NOT NULL DEFAULT '',
    reminder_days  TEXT    NOT NULL DEFAULT '30',
    renewal_months INTEGER NOT NULL DEFAULT 0 CHECK (renewal_months BETWEEN 0 AND 600)
);

-- Documents are records about documents kept elsewhere: the tracker never stores the documents themselves,
-- only where they are (reference).
CREATE TABLE documents (
    id                  INTEGER PRIMARY KEY,
    title               TEXT    NOT NULL,
    category_id         INTEGER REFERENCES categories (id) ON DELETE SET NULL,
    identifier          TEXT    NOT NULL DEFAULT '',
    owner               TEXT    NOT NULL DEFAULT '',
    responsible_user_id INTEGER REFERENCES users (id) ON DELETE SET NULL,
    issuer              TEXT    NOT NULL DEFAULT '',
    issue_date          TEXT,
    expiry_date         TEXT,
    reminder_days       TEXT,    -- NULL: the category's reminders
    renewal_months      INTEGER CHECK (renewal_months IS NULL OR renewal_months BETWEEN 0 AND 600), -- NULL: the category's period
    reference           TEXT    NOT NULL DEFAULT '',
    notes               TEXT    NOT NULL DEFAULT '',
    extra_recipients    TEXT    NOT NULL DEFAULT '',
    confidential        INTEGER NOT NULL DEFAULT 0,
    archived            INTEGER NOT NULL DEFAULT 0,
    created_at          TEXT    NOT NULL,
    updated_at          TEXT    NOT NULL,
    created_by          INTEGER REFERENCES users (id) ON DELETE SET NULL,
    updated_by          INTEGER REFERENCES users (id) ON DELETE SET NULL
);
CREATE INDEX documents_expiry ON documents (archived, expiry_date);
CREATE INDEX documents_responsible ON documents (responsible_user_id);

CREATE TABLE renewals (
    id                   INTEGER PRIMARY KEY,
    document_id          INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    renewed_on           TEXT    NOT NULL,
    previous_issue_date  TEXT,
    previous_expiry_date TEXT,
    new_issue_date       TEXT,
    new_expiry_date      TEXT    NOT NULL,
    note                 TEXT    NOT NULL DEFAULT '',
    renewed_by           INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at           TEXT    NOT NULL
);
CREATE INDEX renewals_document ON renewals (document_id, renewed_on);

-- One row per reminder and recipient. The unique key makes sure a reminder is delivered once per expiry date,
-- however often or in how many processes the scheduler runs.
CREATE TABLE reminder_deliveries (
    id          INTEGER PRIMARY KEY,
    document_id INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    expiry_date TEXT    NOT NULL,
    step        INTEGER NOT NULL, -- days before the expiry date; -1 after it
    recipient   TEXT    NOT NULL COLLATE NOCASE,
    status      TEXT    NOT NULL CHECK (status IN ('pending', 'sent', 'failed')),
    attempts    INTEGER NOT NULL DEFAULT 0,
    last_error  TEXT    NOT NULL DEFAULT '',
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL,
    UNIQUE (document_id, expiry_date, step, recipient)
);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
