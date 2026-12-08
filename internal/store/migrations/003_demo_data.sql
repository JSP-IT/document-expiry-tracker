-- Example data added for JSP Business Suite (POST /api/suite/demo) is marked, so that it can be removed again
-- without touching real data.
ALTER TABLE users ADD COLUMN demo INTEGER NOT NULL DEFAULT 0;
ALTER TABLE categories ADD COLUMN demo INTEGER NOT NULL DEFAULT 0;
ALTER TABLE documents ADD COLUMN demo INTEGER NOT NULL DEFAULT 0;
ALTER TABLE renewals ADD COLUMN demo INTEGER NOT NULL DEFAULT 0;
