First release of Document Expiry Tracker, a self-hosted tracker for documents that expire: employee qualifications and cards, safety training, equipment inspections, business permits, insurance certificates and professional certifications. It shows what has expired or is expiring soon, sends email reminders before the expiry date, keeps a renewal history and exports CSV and PDF status reports. Finnish and English.

## Highlights

- **Statuses at a glance**: expired, expiring soon, valid and no expiry date, with days left, on the overview, the document list and a month calendar.
- **Categories** with default reminder days (for example 90, 30 and 7 days before expiry) and renewal periods; each document can override them. Six example categories are created on first start.
- **Email reminders** over your own SMTP server: each reminder step is sent once per recipient, plus a notice after expiry, as one digest email per person in their own language. Failed emails are retried and every document has a delivery log.
- **Renewals** with suggested new dates and a full history.
- **Reports**: Excel-friendly CSV and a PDF status report for any filter.
- **Roles and confidential documents**: administrators, editors and viewers; confidential documents are visible only to administrators and the responsible person, and emails do not name them.
- **Secure by default**: Argon2id passwords, sign-in throttling, CSRF protection, strict Content Security Policy, safe links. No external services or telemetry.
- **Easy to run**: one small binary or a distroless Docker image with an embedded SQLite database, health check and online backup command.

The tracker reminds and reports based on the dates you enter; it is not a compliance system and its reports do not prove that requirements are met.

## Getting started

```bash
git clone https://github.com/JSP-IT/document-expiry-tracker.git
cd document-expiry-tracker
# Set ADMIN_EMAIL and ADMIN_PASSWORD in compose.yaml, then:
docker compose up -d
```

Open http://localhost:8080 and sign in. Add `DEMO_DATA=true` to try it with example documents. See the [README](https://github.com/JSP-IT/document-expiry-tracker#readme) for SMTP settings, practical examples, backups and running without Docker.

## Downloads

`document-expiry-tracker-v0.1.0-<os>-<arch>` archives for Linux (x64, Arm64), Windows (x64) and macOS (Apple silicon) contain a single binary with no dependencies, plus the README, licence and third-party licences. Check them against `SHA256SUMS`.

See the [changelog](https://github.com/JSP-IT/document-expiry-tracker/blob/main/CHANGELOG.md) for details.
