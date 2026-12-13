-- Documents made by other JSP-IT Business Suite apps (POST /api/suite/documents), such as the insurance certificate
-- a contract in Contract Reminder requires or a newcomer's work permit in Employee Onboarding. source_* is the record
-- there, shown with a link on the document. suite_key is the caller's Idempotency-Key, per person (created_by), and
-- suite_fingerprint the hash of the request it came with: the same key from the same person gives the same document.
ALTER TABLE documents ADD COLUMN source_app TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN source_title TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN source_url TEXT NOT NULL DEFAULT '';
ALTER TABLE documents ADD COLUMN suite_key TEXT;
ALTER TABLE documents ADD COLUMN suite_fingerprint TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX documents_suite_key ON documents (created_by, suite_key) WHERE suite_key IS NOT NULL;
