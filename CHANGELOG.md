# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- A document added from the coming Customer Management, Project Management or Invoicing tells the app by its name in the
  language of the page.

## [0.9.0] - 2026-12-26

### Security

- Signing out of Business Suite or another of its apps now also signs you out here, and an open page leads to the
  sign-in. Before, the tracker stayed signed in for up to 7 days, also for the next person at a shared computer. The provider
  must have the back-channel logout URL, which the suite sets. Sessions from before the update end as before.

### Added

- **Isolated mode.** `ISOLATED_MODE=true` stops every connection from the tracker to other servers: no emails, single
  sign-on, suite features or tasks, whatever the other settings say. Administrators see it on every page and in
  *Settings*, and everything else works as usual. If nobody has a password yet, `ADMIN_EMAIL` and `ADMIN_PASSWORD` give
  an administrator one at the start.
- The example data of Business Suite can now have working links between the apps: the insurance certificate leads
  to its contract, the safety card to its onboarding and the sent task to its checklist, when the suite gives the links.
- The README tells in which operating modes the tracker works, and what it exchanges with each JSP-IT application.
- **Only my tasks** in the suite dashboard's Today shows the documents you are responsible for.

### Changed

- On narrow screens the menu opens from a **Menu** button, and no page scrolls sideways. The link back to
  the suite is always first in the header and says **Business Suite**, also on a phone. Every page calls the suite so.
- In Finnish, the tracker and the other apps of Business Suite are called by their Finnish names everywhere, as here
  *Asiakirjaseuranta*. Earlier the names were partly in English.

### Fixed

- The tracker now follows the language chosen in Business Suite: it opens in that language, and a page opened from
  another app, a bookmark or an email changes to it, unless you have already typed something on it. A language chosen in
  the tracker under *Account* is now used in the whole suite.
- The suite dashboard's Today showed old reminders as overdue. Now only the documents that have expired are overdue there,
  the same ones that the tracker counts as expired, until they are renewed or archived.

## [0.8.5] - 2026-12-26

### Changed

- The example data that JSP-IT Business Suite adds is now that of the example company the suite's apps share: its
  people, the site and the records the documents came from are the same as in the other apps. It also has the safety
  card of the newcomer in Employee Onboarding.

### Fixed

- The renewal of a new document could be linked to the old, perhaps already completed task of a deleted document with
  the same expiry date, because the database gives a deleted number again. What is sent now also tells the documents
  apart by when they were added. Renewals sent earlier keep their identifier, so sending them again still gives the
  same task.

## [0.8.4] - 2026-12-25

### Security

- A sign-in link whose return address had a tab after the first slash could send the person to another site after signing in, because browsers leave the tab out. Return addresses with control characters now lead to the start page.

## [0.8.3] - 2026-12-25

### Changed

- The new apps of JSP-IT Business Suite are shown by their names, JSP-StaffManager and JSP-Timesheet, and not by their
  ids. Cashflow Planner was missing from the same list and is now there too.
- Updated golang.org/x/crypto to 0.62.0.

## [0.8.2] - 2026-12-14

### Fixed

- The suite's example data (`POST /api/suite/demo`) is now the same in English and Finnish, with the same number of
  records. It used the tracker's default categories only when they were in the language of the example data, and
  otherwise added six categories of its own in the other language (42 records instead of 36 on a Finnish tracker
  with English example data). It now uses the default categories in either language as they are, and adds a
  category only when neither name exists. Removing the example data still removes only what it added.

### Changed

- The README screenshots now also come in Finnish (`docs/screenshots/fi/`), taken by the same script run.

## [0.8.1] - 2026-12-13

### Changed

- Updated golang.org/x/crypto to 0.61.0 (and golang.org/x/sys to 0.51.0, which it needs). No visible changes.

## [0.8.0] - 2026-12-13

### Added

- **Documents from other suite apps**: with single sign-on, other JSP-IT Business Suite apps add documents that
  expire to the tracker with the person's own access token, such as the insurance certificate or licence a contract
  in Contract Reminder requires or a newcomer's work permit in Employee Onboarding (integration contract 1,
  "Document endpoints"):
  - `GET /api/suite/documents/targets` lists the categories a new document can go to, and *No category*; a viewer,
    who may not add documents, gets an empty list.
  - `POST /api/suite/documents` adds a document with its title, category, number, owner, issuer, dates, responsible
    person (an active user with the email address, or else the caller), notes and source. Editors and administrators
    may post. The values are checked as the document form checks them. `Idempotency-Key` gives the same document for
    the same key and body from the same person (200 with `Idempotent-Replayed: true`) and 422
    `idempotency_key_reused` for another body.
  - `GET /api/suite/documents?ids=` tells how up to 50 documents are doing: expiry date, status (valid, expiring,
    expired, no expiry date or archived), the date of the latest renewal, the responsible person and the address.
    Confidential documents only to administrators and their responsible person.
  - Errors follow the JSP-IT interoperability standard 1.0.0: `{"error", "message"}` in the language of
    `Accept-Language`, with `issues` for `validation`.
- A document made by another app shows "From <app>: <title>" with a link back.
- The suite export and import keep each document's source and idempotency key (`sourceApp`, `sourceTitle`,
  `sourceUrl`, `suiteKey`, `suiteFingerprint`; `sourceUrl` rewritten with `urlRewrites`), and the suite's example data
  has two documents from other apps, without links.

## [0.7.0] - 2026-12-13

### Added

- **Send the renewal as a task**: with single sign-on and `SUITE_TASK_URLS`, editors and administrators send the
  renewal of an expiring or expired document as a task ("Renew <document>") to another JSP-IT Business Suite app,
  such as a new checklist in Business Checklists or an onboarding in progress in Employee Onboarding. The task gets
  a due date (by default the expiry date, or today for an expired document), the document's details (only its name
  for a confidential one), the responsible person as the assignee and a link back to the document. Sending the
  renewal of the same expiry date again to the same app gives the same task there; after a renewal is recorded, the
  new expiry date can be sent as a new task.
- The document shows "Sent as a task to <app>: <title>" with a link to the task and its status there (not done
  yet, done or cancelled), asked when an editor opens the document, at most once a minute per task. A task that is
  done does not renew the document by itself: the page asks to record the renewal with the new expiry date.
- When the other app is down, refuses or the person's sign-in for other apps has ended, the page tells so and
  nothing is sent or lost; one app failing never hides the others.
- The suite export and import keep the sent tasks with their links and status (`documentTasks`, links rewritten
  with `urlRewrites`), and the suite's example data has one renewal sent as a task.

### Changed

- The person's tokens from single sign-on are now kept in the server's memory also when only `SUITE_TASK_URLS` is
  set (before: only with `SUITE_URL`).

## [0.6.0] - 2026-12-13

### Added

- `GET /api/suite/notifications`: the person's notifications for the bell of JSP-IT Business Suite, newest first:
  reminder steps of documents the person gets reminders of (one notification per document that comes back at each
  later step), those documents once they have expired, and renewals that someone else recorded of documents the
  person is responsible for. Only documents the person may see, never what the person did themselves, in Finnish
  and English, `since` (by default 30 days back) and at most 100 items.
- The suite's bell and the administrators' messages in the tracker's pages: with single sign-on and `SUITE_URL`,
  a bell with the number of unread notifications next to the link back to the suite, opening the suite's
  notification panel, and the messages as notices under the top bar with "Read more" and "Dismiss". They load
  after the page, refresh every five minutes while the page is visible, and stay away when the dashboard is down,
  slow or refuses. Keyboard and screen reader friendly, in light and dark mode.
- `SUITE_INTERNAL_URL`: the dashboard's address for the tracker's own calls, by default `SUITE_URL`.

### Changed

- Single sign-on keeps the person's access and refresh tokens in the server's memory (never in the browser or in
  logs) when `SUITE_URL` is set, refreshes them when they expire within 30 seconds and forgets them at sign-out.
  The bell's own refreshes do not count as activity, so an open page does not keep an idle session alive.

## [0.5.1] - 2026-12-11

### Security

- Built with Go 1.27.5, which fixes six vulnerabilities in the Go standard library that reach the tracker's code,
  among them excessive memory use when parsing forms and uploads (GO-2026-7037, GO-2026-7038, GO-2026-7039,
  GO-2026-7049, GO-2026-7051, GO-2026-7052). The CI and release builds now always use the newest Go patch release.

## [0.5.0] - 2026-12-08

### Added

- `GET /api/suite/export`: everything the organization keeps in the tracker as one JSON document, for moving to
  another JSP-IT Business Suite installation: the organization name, categories, documents with their original IDs,
  renewal history and the reminder log, and the people they refer to by email address. Example data, sessions,
  passwords and single sign-on subjects are left out.
- `GET` and `POST /api/suite/import`: whether the tracker is empty, and the import of such a document into an empty
  tracker in one transaction. People are matched by email address or created without a password, example data is
  removed first, the categories and the organization name are replaced, suite links in references can be rewritten,
  and the imported reminder log keeps reminders that were sent already from going out again. Both need the `admin`
  role.

## [0.4.1] - 2026-12-08

### Changed

- The suite is now called JSP-IT Business Suite: in the sign-in texts, the link back to the suite and the documentation.

## [0.4.0] - 2026-12-08

### Added

- `GET /api/suite/agenda`: the feed's expiries and reminders for every day of a range, for the suite's calendars.
- `GET`, `POST` and `DELETE /api/suite/demo`: marked example data that JSP Business Suite adds and removes again.
  The reminder scheduler never sends email about demo documents, to anyone.

### Fixed

- The suite feed shows administrators the reminders of documents whose responsible user is deactivated: the
  administrators get those reminders by email.

## [0.3.0] - 2026-12-07

### Added

- `GET /api/suite/feed`: the day's items and today's activity for the JSP Business Suite dashboard feed.
- The feed lists the documents that expire on the day, the reminders the person gets on the day and the renewals
  recorded during the day so far, with who recorded them, limited to the documents the person may see.

## [0.2.2] - 2026-12-06

### Changed

- With single sign-on on and password sign-in off (`AUTH_LOCAL_LOGIN=false`), the sign-in page goes straight to
  single sign-on, so a person already signed in to JSP Business Suite gets in without a click. After signing out,
  and when there is a sign-in error, the page stays, with its message and the sign-in button.

## [0.2.1] - 2026-12-06

### Fixed

- The `linux/arm64` container image contained the `amd64` program and did not start on ARM computers. CI now checks
  the program's architecture in the arm64 image.

## [0.2.0] - 2026-12-06

Single sign-on and JSP Business Suite integration.

### Added

- Single sign-on with any OpenID Connect provider (`OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`): the
  authorization code flow with PKCE, a single sign-on button on the sign-in page and sign-out at the provider. People
  are linked to users by the provider's subject or by a verified email address, or created at their first
  sign-in, and get their role (`viewer`, `editor` or `admin`) from the provider's client roles.
- `AUTH_LOCAL_LOGIN=false` for single sign-on only: no password sign-in, password changes or adding users in the
  tracker, and no `ADMIN_EMAIL` needed on the first start.
- `GET /api/suite/summary` for the JSP Business Suite dashboard: expired documents, documents expiring soon,
  documents that need the person's attention and all documents, with the person's own permissions.
- `SUITE_URL` shows a link back to the suite dashboard.
- Container images for `linux/amd64` and `linux/arm64` on GitHub Container Registry
  (`ghcr.io/jsp-it/document-expiry-tracker`).

### Changed

- The database gets a column for the single sign-on subject of users and the ID token of sessions (migration 2,
  applied automatically).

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

[Unreleased]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.9.0...HEAD
[0.9.0]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.8.5...v0.9.0
[0.8.5]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.8.4...v0.8.5
[0.8.4]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.8.3...v0.8.4
[0.8.3]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.8.2...v0.8.3
[0.8.2]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.8.1...v0.8.2
[0.8.1]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.5.1...v0.6.0
[0.5.1]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.4.1...v0.5.0
[0.4.1]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.2.2...v0.3.0
[0.2.2]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/JSP-IT/document-expiry-tracker/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/JSP-IT/document-expiry-tracker/releases/tag/v0.1.0
