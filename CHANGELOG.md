# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-12-06

First release.

### Added

- Documents with a category, number or identifier, whom or what they concern, a responsible person, issuer, issue
  and expiry dates, a reference to where the original is kept (an http(s) link or a description), notes, extra
  reminder recipients and a confidential flag. Documents without an expiry date are supported.
- Statuses: expired, expiring soon (within the largest reminder day, 30 days without reminders), valid and no
  expiry date, with days left on every list.
- Categories with default reminder days and renewal period, which a document can override. Six example categories
  (employee qualifications, workplace safety, equipment inspections, business permits, insurance certificates,
  professional certifications) on first start.
- Email reminders over SMTP (STARTTLS, TLS or a local relay): each reminder step once per recipient and expiry
  date, a notice after expiry, one digest email per recipient in their language, retries for failed emails and a
  delivery log on each document. Recipients are the responsible person and the extra recipients, otherwise the
  administrators.
- Renewals with suggested dates from the renewal period and a renewal history.
- Overview of statuses, the documents that need attention and recent renewals.
- Month calendar of expiry dates with a list of the month's expiries.
- Search and filters by text, category, responsible person, status and archive, kept in the address.
- CSV export (Excel-friendly in Finnish and English, formulas neutralised) and a PDF status report grouped by status.
- Roles (administrator, editor, viewer), user management and confidential documents visible only to
  administrators and the responsible person.
- Archive and restore.
- Finnish and English user interface, emails and reports, chosen per user.
- Security: Argon2id passwords, sign-in throttling, hashed session tokens with idle and absolute limits, CSRF
  tokens and origin checks, strict Content Security Policy, safe reference links.
- Demo data (`DEMO_DATA=true` or the `demo` command), a `backup` command for consistent online backups and a
  `healthcheck` command.
- Docker image (distroless, non-root, health check) and Compose file; release binaries for Linux (x64, Arm64),
  Windows (x64) and macOS (Apple silicon).

[Unreleased]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/JSP-IT/document-expiry-tracker/releases/tag/v0.1.0
