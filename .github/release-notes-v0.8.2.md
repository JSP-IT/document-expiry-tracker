Document Expiry Tracker 0.8.2 fixes the example data that JSP-IT Business Suite adds: it is now the same in English and Finnish. Worth updating if you use the suite's example data.

## Fixed

- The suite's example data (`POST /api/suite/demo`) has the same records in English and Finnish. It used the tracker's default categories only when they were in the language of the example data, and otherwise added six categories of its own in the other language (42 records instead of 36 on a Finnish tracker with English example data). It now uses the default categories in either language as they are and adds a category only when neither name exists. Removing the example data still removes only what it added, never the organisation's own categories or documents.

## Changed

- The README screenshots now also come in Finnish (`docs/screenshots/fi/`).

## Upgrading

No settings or database changes. Replace the binary or the image and restart.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.8.2` (or `:0.8`). Check the downloads with `sha256sum -c SHA256SUMS --ignore-missing`.
