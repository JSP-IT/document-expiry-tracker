-- Renewals sent as tasks to other JSP-IT Business Suite apps (SUITE_TASK_URLS), such as Business Checklists and
-- Employee Onboarding: one row per document, expiry date and app. The renewal of one expiry date sent again to the
-- same app gives the same task there (an idempotency key) and updates this row; after a renewal, the new expiry
-- date can be sent as a new task. status is the task's status there as last told: '' (not asked yet), open, done
-- or cancelled. Deleted with the document.
CREATE TABLE document_tasks (
    document_id       INTEGER NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    expiry_date       TEXT    NOT NULL, -- the expiry date the renewal was for
    app               TEXT    NOT NULL,
    app_name          TEXT    NOT NULL,
    task_id           TEXT    NOT NULL,
    task_url          TEXT    NOT NULL DEFAULT '',
    title             TEXT    NOT NULL,
    sent_at           TEXT    NOT NULL,
    sent_by           INTEGER REFERENCES users (id) ON DELETE SET NULL,
    status            TEXT    NOT NULL DEFAULT '' CHECK (status IN ('', 'open', 'done', 'cancelled')),
    done_at           TEXT,
    status_checked_at TEXT,
    demo              INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (document_id, expiry_date, app)
);
