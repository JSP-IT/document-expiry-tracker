Document Expiry Tracker 0.8.3 shows the new apps of JSP-IT Business Suite by their names. Updating is worth it if you use the suite with JSP-StaffManager or JSP-Timesheet; otherwise it can wait.

## Changed

- The new apps of JSP-IT Business Suite are shown by their names, JSP-StaffManager and JSP-Timesheet, and not by their ids.
- Cashflow Planner was missing from the same list and is now there too.
- golang.org/x/crypto 0.62.0.

## Upgrading

Pull the new image and restart the container, or replace the application. No new settings and no database changes. JSP-IT Business Suite uses the image tag `:0.8`, so `docker compose pull && docker compose up -d` there brings this version.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.8.3` (or `:0.8`). Check the downloads with `sha256sum -c SHA256SUMS --ignore-missing`.
