-- The idempotency key a renewal was sent with. The database gives the number of a deleted newest document to the next
-- one, so the key now also has a part made of the time when the document was added. '' tells that the renewal was sent
-- with the earlier key, made of the number alone, so that sending it again still gives the same task.
ALTER TABLE document_tasks ADD COLUMN send_key TEXT NOT NULL DEFAULT '';
