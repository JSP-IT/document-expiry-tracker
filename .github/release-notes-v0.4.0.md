Document Expiry Tracker 0.4.0 prepares the tracker for the calendars of [JSP Business Suite](https://github.com/JSP-IT/jsp-business-suite) and for trying the suite with example data: an agenda of expiries and reminders for any range of days, and demo data that an administrator adds and removes from the suite without touching real data.

## Highlights

- **Suite agenda endpoint** `GET /api/suite/agenda?from=YYYY-MM-DD&to=YYYY-MM-DD&tz=<time zone>`: the documents that expire and the reminders the person gets on every day of a range of up to 92 days, as all-day items with the same IDs as in the dashboard feed. Only the documents you may open in the tracker are included.
- **Suite demo data** `POST`, `GET` and `DELETE /api/suite/demo`: 22 example documents of a made-up small company in every state (expired, expiring today, this week, this month and later), with renewal history and two renewals recorded earlier today, in Finnish or English. The administrator who adds them is responsible for some, so their own numbers and their day show something. Adding and removing need the `admin` role.
- **Removable without a trace**: every row the demo adds is marked in the database, and removing it deletes those rows and nothing else. A real document that refers to demo data keeps its data and only loses the reference.
- **No email about demo data**: the reminder scheduler skips demo documents, so pressing the demo button never sends reminder emails to anyone.
- **Made-up people cannot sign in**: the demo people have `.invalid` email addresses, no password and are inactive, and single sign-on never links anyone to them.
- **Reminders of deactivated people**: the suite feed now shows administrators the reminders of documents whose responsible user is deactivated, as administrators get those reminders by email.

## Upgrading

The database is migrated automatically on start (a demo mark on users, categories, documents and renewals). Nothing to configure: without single sign-on the new endpoints answer 404 and the tracker works exactly as before.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.4.0` (or `:0.4`). See the [changelog](https://github.com/JSP-IT/document-expiry-tracker/blob/main/CHANGELOG.md) for details.

## Downloads

Archives for Linux (amd64, arm64), Windows (amd64) and macOS (Apple silicon), each with the binary, README, licence, changelog and third-party licences. Check them with `sha256sum -c SHA256SUMS --ignore-missing`.
