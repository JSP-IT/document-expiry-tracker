Document Expiry Tracker 0.8.5 fixes a mix-up between tasks. Updating is worth it if you send renewals as tasks to other apps of JSP-IT Business Suite.

## Fixed

- The renewal of a new document could be linked to the old task of a deleted document with the same expiry date.
- Renewals sent earlier keep their tasks.

## Changed

- The example data that JSP-IT Business Suite adds is now about one example company in every app, with the same people, rooms and customers.

## Upgrading

Replace the image or the package and restart. No new settings. The database is updated by itself at the start; take a backup first, as before every update. JSP-IT Business Suite uses the image tag `:0.8`, so `docker compose pull && docker compose up -d` there brings this version.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.8.5` (or `:0.8`). Check the downloads with `sha256sum -c SHA256SUMS --ignore-missing`.
