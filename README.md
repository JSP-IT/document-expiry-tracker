# Document Expiry Tracker

[![CI](https://github.com/JSP-IT/document-expiry-tracker/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/JSP-IT/document-expiry-tracker/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/JSP-IT/document-expiry-tracker)](https://github.com/JSP-IT/document-expiry-tracker/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
![Go 1.27](https://img.shields.io/badge/Go-1.27-00add8)
![htmx](https://img.shields.io/badge/htmx-2-3d72d7)
![SQLite](https://img.shields.io/badge/SQLite-embedded-003b57)

> **Part of [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite)**: JSP-IT business apps as one self-hosted suite, with single sign-on, a shared dashboard and one Docker Compose setup. Document Expiry Tracker also works on its own, as described below.

A self-hosted tracker for **documents that expire**: employee qualifications and cards, safety training,
equipment inspections, business permits, insurance certificates and professional certifications. It shows what
has **expired** or is **expiring soon**, sends **email reminders** before the expiry date, keeps a **renewal
history**, and exports **CSV and PDF status reports**. Finnish and English. In Finnish the app is called
*Asiakirjaseuranta*.

One small binary or Docker image with an embedded SQLite database. No external services, fonts, scripts or
telemetry; email reminders use your own SMTP server.

![Overview: documents by status, the documents that need attention and recent renewals](docs/screenshots/dashboard.png)

> **Status: v0.8.5** (fixes a mix-up between sent tasks). Version 0.8 takes documents from Contract Reminder and Employee Onboarding in [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite), such as the insurance certificate a contract requires or a newcomer's work permit, with a link back, and tells those apps how the documents are doing; version 0.7 sends the renewal of an expiring document as a task to Business Checklists or Employee Onboarding in [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite) and shows the task's status on the document; version 0.6 sends the tracker's notifications to the bell of [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite) and shows the suite's bell and the administrators' messages in the tracker's own pages; version 0.5 lets [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite) move the tracker's data to another suite installation; version 0.4 added the agenda for the suite's calendars and example data that the suite adds and removes; version 0.3 added the dashboard feed and version 0.2 single sign-on (OpenID Connect) and the suite integration. See the [changelog](CHANGELOG.md).

> **Not a compliance system.** The tracker reminds and reports based on the dates you enter. It does not check the
> documents themselves, and its reports do not prove that legal or contractual requirements are met.

## Contents

- [Features](#features)
- [Screenshots](#screenshots)
- [Quick start](#quick-start)
- [Operating Modes and Deployment Options](#operating-modes-and-deployment-options)
- [Integrations with other JSP-IT applications](#integrations-with-other-jsp-it-applications)
- [Practical examples](#practical-examples)
- [How statuses and reminders work](#how-statuses-and-reminders-work)
- [Renewals](#renewals)
- [Roles and confidential documents](#roles-and-confidential-documents)
- [Single sign-on and JSP-IT Business Suite](#single-sign-on-and-jsp-it-business-suite)
- [Email (SMTP)](#email-smtp)
- [Configuration](#configuration)
- [Backup and restore](#backup-and-restore)
- [Security](#security)
- [Privacy](#privacy)
- [Architecture](#architecture)
- [Development](#development)
- [License](#license)

## Features

- **Documents** with a category, number or identifier, whom or what they concern (a person, a machine, a site or
  the company), a responsible person, issuer, issue and expiry dates, where the original is kept (a link or a
  description), notes and extra reminder recipients. Documents without an expiry date are tracked too.
- **Statuses** at a glance: expired, expiring soon, valid and no expiry date, with days left on every list.
- **Categories** with default reminder days (for example 90, 30 and 7 days before expiry) and a default renewal
  period. A document can have its own reminders and renewal period. Six example categories are created on first
  start.
- **Email reminders**: each reminder step is sent once to each recipient, plus one notice after the expiry date.
  One recipient gets one digest email, even with many documents due. Failed emails are retried.
- **Renewals**: record a renewal with suggested new dates; the old dates go to the document's history. In
  JSP-IT Business Suite, send the renewal as a task to a checklist or an onboarding and see its status.
- **Documents from other suite apps**: in JSP-IT Business Suite, a contract or an onboarding adds the certificate,
  licence or permit it needs, with a link back, and shows its expiry status.
- **Calendar**: a month view of expiry dates (Monday first) and a list of the month's expiries.
- **Search and filters** by text, category, responsible person, status and archived documents. Filters stay in the
  address, so a filtered list can be bookmarked.
- **Reports**: CSV (opens correctly in Excel with Finnish or English settings) and a PDF status report grouped by
  status, both for the current filter.
- **Roles**: administrators, editors and viewers. **Confidential documents** are visible only to administrators and
  the responsible person, and reminder emails do not name them.
- **Archive** documents that are no longer needed: they stop sending reminders but keep their history.
- **Finnish and English** user interface, emails and reports; each user chooses their language.
- Works **without JavaScript**; htmx makes the filters and the calendar faster where JavaScript is on. Works on
  phones; light and dark mode follow the device.

## Screenshots

| | |
| --- | --- |
| ![Document list with filters](docs/screenshots/documents.png) | ![Calendar](docs/screenshots/calendar.png) |
| Documents with search and filters, and CSV and PDF downloads. | Month calendar of expiry dates. |
| ![A document with its reminders, renewal form and history](docs/screenshots/document.png) | ![Editing a document](docs/screenshots/document-form.png) |
| A document: details, reminders, renewal and history. | The document editor. |
| ![Finnish overview](docs/screenshots/dashboard-fi.png) | ![Dark mode](docs/screenshots/dashboard-dark.png) |
| The overview in Finnish. | Dark mode. |
| ![Categories](docs/screenshots/categories.png) | ![Phone](docs/screenshots/mobile.png) |
| Categories with default reminders and renewal periods. | On a phone. |

## Quick start

### Docker (recommended)

```bash
git clone https://github.com/JSP-IT/document-expiry-tracker.git
cd document-expiry-tracker
# Edit ADMIN_EMAIL and ADMIN_PASSWORD in compose.yaml first.
docker compose up -d
```

Open http://localhost:8080 and sign in with `ADMIN_EMAIL` and `ADMIN_PASSWORD`. The first start creates the
administrator and the six example categories in the language of `DEFAULT_LANGUAGE`. After that the password
setting is ignored; remove it from `compose.yaml` (or use `ADMIN_PASSWORD_FILE` with a Docker secret).

The database is in the `tracker-data` volume (`/data/tracker.db` in the container). The image runs as a non-root
user, has no shell and reports its health to Docker.

Ready-made images for `linux/amd64` and `linux/arm64` are published with each release as
`ghcr.io/jsp-it/document-expiry-tracker:<version>` (for example `0.8.5`, or `0.8` for the latest 0.8 release).

### Demo data

Start with `DEMO_DATA=true` to add made-up people and 14 example documents in all states, with renewal history.
Demo data is added only to a database without documents. The demo people (`maria@example.com`,
`tom@example.com`, `vera@example.com`) cannot sign in until an administrator sets a password for them.
In [JSP-IT Business Suite](#single-sign-on-and-jsp-it-business-suite) an administrator adds and removes example data
from the suite instead.

```bash
docker run --rm -p 127.0.0.1:8080:8080 -e ADMIN_EMAIL=admin@example.com -e ADMIN_PASSWORD=try-it-out-2026 \
  -e DEMO_DATA=true -e DEFAULT_LANGUAGE=fi document-expiry-tracker:local
```

### From a release

Download the archive for your system from the [releases](https://github.com/JSP-IT/document-expiry-tracker/releases)
(Linux x64 and Arm64, Windows x64, macOS Apple silicon), check it against `SHA256SUMS`, unpack it and run:

```bash
ADMIN_EMAIL=you@example.com ADMIN_PASSWORD='a long password' ./document-expiry-tracker
```

On Windows PowerShell:

```powershell
$env:ADMIN_EMAIL = "you@example.com"; $env:ADMIN_PASSWORD = "a long password"; .\document-expiry-tracker.exe
```

It listens on http://127.0.0.1:8080 and keeps its database in `data/tracker.db` next to where you start it. The
binaries have no dependencies.

### From source

Requires [Go 1.27](https://go.dev/dl/).

```bash
ADMIN_EMAIL=admin@example.com ADMIN_PASSWORD=local-dev-password DEMO_DATA=true go run ./cmd/document-expiry-tracker
```

### Commands

| Command | |
| --- | --- |
| `document-expiry-tracker` or `serve` | Run the web server. |
| `document-expiry-tracker backup FILE` | Write a consistent copy of the database to `FILE` while the server runs. |
| `document-expiry-tracker demo` | Add the demo data to an empty database. |
| `document-expiry-tracker healthcheck` | Exit 0 if the local server answers (used by the Docker health check). |
| `document-expiry-tracker version` | Print the version. |

## Operating Modes and Deployment Options

Document Expiry Tracker works completely on its own, without JSP-IT Business Suite or any other app. The default mode is
a **standalone server with the tracker's own user accounts**: email, single sign-on and the suite are off until you set
them.

| Mode | Support | In this app |
| --- | --- | --- |
| Standalone | Supported | The default. No other app, no single sign-on and no internet needed. |
| Server | Supported | One server and one database for the whole organization; people use it with a browser at the same time. |
| Local | Not supported | The data is never kept in the browser. You can still run the server on your own computer: the binary answers only on that computer unless you set `HOST`. |
| Offline | Not supported | The browser needs a connection to the tracker's server. The server itself needs no internet. |
| Isolated | Supported **from the next release** | `ISOLATED_MODE=true`: the server makes no connections to other servers. See [Isolated mode](#isolated-mode). |
| Headless | Not supported | The [commands](#commands) are for maintenance; the statuses and reports need the server. |
| Suite-integrated | Supported | Optional: single sign-on, the dashboard, calendars, notifications, tasks and documents from other apps. See [Integrations](#integrations-with-other-jsp-it-applications). |

| | |
| --- | --- |
| Needs a server | Yes: one Docker container or one program file, with no separate database. |
| Internet | Not needed. Only a mail server or a sign-in service on the internet needs it. |
| Local network | People's browsers must reach the server. |
| Sign-in | The tracker's own accounts (email address and password). Single sign-on is optional, beside the passwords or instead of them. |
| Where the data is | In one SQLite file on your server: `/data/tracker.db` in the Docker volume `tracker-data`, or `data/tracker.db` next to the program. |
| Data this app owns | The tracked documents and their dates, the categories, the renewal history and the log of sent reminders. |
| Synchronization | None. A document and the contract, onboarding or task it is linked to are separate records in their own apps. |
| Backup and restore | One command while the tracker runs. See [Backup and restore](#backup-and-restore). |

### When something is not available

- **No internet:** the tracker works as usual. If the mail server is on the internet, a failed reminder is tried again
  after an hour, at most five times.
- **The tracker's own server is off:** nobody can use the tracker. A reminder whose day passed meanwhile is sent when the
  server is back.
- **The sign-in service is off:** people who are signed in go on working. New single sign-ons fail with a message; a
  password works if password sign-in is on.
- **The suite's dashboard or another app is off:** only the bell, the messages or sending a task is missing. Nothing is
  lost: a sent task keeps its last known status and its link.

### Examples

- **A small company on its own.** One container on the office server, passwords for three people and the company's own mail
  server for the reminders. No other app is installed.
- **In the suite.** The office signs in once for all the apps, sees the expired documents on the shared dashboard and
  sends the renewal of an inspection as a task to Business Checklists.
- **A closed network.** A workshop follows the inspections of its machines in a network without internet, with
  `ISOLATED_MODE=true`. People check the overview and the calendar, because no emails are sent.

### Isolated mode

*From the next release.* `ISOLATED_MODE=true` stops every connection from the tracker to other servers, whatever the
other settings say:

- **Off:** reminder emails, single sign-on, the suite's bell and messages, and tasks to other apps. The addresses under
  `/api/suite/` answer 404, as they do without single sign-on.
- **Works as usual:** documents, renewals, the calendar, reports, users and backups. Links that people open themselves
  still open in their browser.
- **Easy to see:** administrators see the badge *Isolated* on every page and an explanation in *Settings*. The log names
  the settings that are ignored at start, never their values.
- **Signing in:** passwords always work; `AUTH_LOCAL_LOGIN=false` is ignored. If no administrator has a password because
  everybody has used single sign-on, set `ADMIN_EMAIL` and `ADMIN_PASSWORD` for the start: an existing administrator with
  that address gets the password, and a new address becomes an administrator. The tracker does not start without a way in,
  and it gives nobody else more rights. That administrator can then set passwords for the others in *Users*.
- **Reminders are not queued.** When you turn the mode off, a document gets at most the one reminder that is due on that
  day, not all the missed ones.

The tracker stays one server with one database: several servers cannot share the file, and there is no version for using
it without a connection to the server. What the modes mean in every JSP-IT app is told in
[Operating modes](https://github.com/JSP-IT/jsp-business-suite/blob/main/docs/operating-modes.md).

## Integrations with other JSP-IT applications

Every integration is optional, and the tracker does all its own work without them. They need
[single sign-on](#single-sign-on-and-jsp-it-business-suite), which JSP-IT Business Suite sets up for you.

| Application | Integration | Data exchanged | Requirements |
| --- | --- | --- | --- |
| [Contract Reminder](https://github.com/JSP-IT/contract-reminder) | A document that a contract needs is tracked here | **In:** the document's name, dates, number, notes and a link to the contract. **Out:** its expiry status | `SUITE_DOCUMENTS_URL` in Contract Reminder; editor or administrator here |
| [Employee Onboarding](https://github.com/JSP-IT/employee-onboarding) | A newcomer's card or permit is tracked here | **In:** the same details and a link to the onboarding. **Out:** its expiry status | `SUITE_DOCUMENTS_URL` in Employee Onboarding; editor or administrator here |
| [Business Checklists](https://github.com/JSP-IT/business-checklists) and Employee Onboarding | A renewal is sent as a task | **Out:** the title, due date, the document's details, the assignee's email address and a link. **In:** the task's status | `SUITE_TASK_URLS` here; editor or administrator here and the right to add tasks there |
| [Business Calendar](https://github.com/JSP-IT/business-calendar) | Expiries and reminder days in the shared calendar | **Out:** the names and dates of the documents that the person may see | `SUITE_AGENDA_URLS` in Business Calendar |
| [Meeting Minutes](https://github.com/JSP-IT/meeting-minutes) | Coming expiries as topics of a meeting | **Out:** the names and dates of the documents that the person may see | `SUITE_AGENDA_URLS` in Meeting Minutes |
| [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite) | Dashboard, notifications, example data and moving to another installation | **Out:** numbers, the day's events, notifications and, for an administrator, an export file. **In:** the number of unread notifications, the administrators' messages and an import file. **Both ways:** the person's language | `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` and `BASE_URL`; `SUITE_URL` for the bell |

Practical examples:

- **Contract Reminder.** The cleaning contract requires a liability insurance certificate. The person who takes care of the
  contract adds the certificate to the tracker from the contract's page. The tracker reminds before it expires, and the
  contract's page shows whether the certificate is valid.
- **Employee Onboarding.** A newcomer shows an occupational safety card on the first day. It is added to the tracker from
  the onboarding, so its expiry in five years is not forgotten when the onboarding is over.
- **Business Checklists.** The inspection of a lifting platform expires in two weeks. An editor presses *Send the renewal as
  a task*, and the maintenance team gets it with its due date. When the task is done, the document tells so, and the
  editor records the new expiry date.
- **Business Calendar and Meeting Minutes.** The expiries of the month are in the same calendar as other work, and the
  weekly meeting takes the next ones on its agenda.

**Setting up.** The suite sets the addresses and the sign-in for its own apps. If you connect the apps yourself, see
[Single sign-on](#single-sign-on-and-jsp-it-business-suite), [Renewals as tasks](#renewals-as-tasks-in-other-suite-apps),
[Documents from other suite apps](#documents-from-other-suite-apps) and [Configuration](#configuration).

**Sign-in and roles.** An app always asks with the signed-in person's own right. Another app's user sees and changes only
what the same person may see and change in the tracker, and a confidential document stays with its responsible person and
the administrators.

**Whose data it is.** The tracker owns the documents, their dates and renewals. The contract, the onboarding and the task
stay in their own apps; the tracker keeps only their title, link and last known status. Nothing is copied back and
forth: a task that is done does not renew the document, and deleting a contract does not delete its certificate. Sending
the same document or task again does not make another one.

**When the other app is away** or isolated, the page says that it is not reachable and nothing is sent; try again later.
In the tracker's own [isolated mode](#isolated-mode) all of these are off, and the tracker does not answer the other
apps' requests.

**Limits.** There is no general programming interface with its own keys: the addresses for the suite accept only a
person's sign-in. The document files themselves are not moved, because the tracker does not store them.

All connections between the apps are listed in
[App connections](https://github.com/JSP-IT/jsp-business-suite/blob/main/docs/app-connections.md).

## Practical examples

**Safety cards of the staff.** In *Workplace safety* (reminders 60, 30 and 7 days before, renewed every 5 years),
add a *Hot work card* for each person: *Concerns* is the person, the responsible person is their supervisor,
*Number* is the card number and *Where the document is kept* is "HR binder 3" or a link to the scanned copy. The
supervisor gets an email 60, 30 and 7 days before each card expires, and one more after it has expired if nothing
was done. When the person has passed the course again, open the card, choose *Record a renewal*: the new expiry
date is suggested five years ahead, and the old dates move to the history.

**Periodic inspections.** In *Equipment inspections* (reminders 30, 7 and 0 days before, every 12 months), add
*Forklift 2 periodic inspection* with the inspection company as the issuer. Put the service partner's address in
*Other reminder recipients* so that they can book the inspection. The calendar shows which machines are due each
month.

**Insurance certificates for customers.** Customers often ask for a valid liability insurance certificate. In
*Insurance certificates*, track the certificate and download the PDF report of the category to send with a tender,
or check the list filtered to *Expiring soon* every month.

**Sensitive documents.** A security clearance or a medical certificate can be marked *confidential*: only the
responsible person and the administrators see it, and the reminder emails say "a confidential document" instead of
its name.

## How statuses and reminders work

All dates are calendar dates in the server's time zone (`TZ`).

| Status | When |
| --- | --- |
| **Valid** | The expiry date is further away than the document's largest reminder day (30 days without reminders). A document is valid through its expiry date. |
| **Expiring soon** | The expiry date is at most the largest reminder day away: with reminders 90, 30 and 7, from 90 days before the expiry date. Without reminders, from 30 days before. |
| **Expired** | The expiry date has passed. |
| **No expiry date** | The document does not expire. |

Archived documents have no status, are not counted on the overview and get no reminders.

**Reminder days** are days before the expiry date, at most 8 of them between 0 and 730 (0 is the expiry day).
Every `REMINDER_INTERVAL_MINUTES` (default 60) the tracker checks each document:

- The most urgent reminder whose day has come is due. With reminders 90, 30 and 7 and the expiry 20 days away,
  the 30-day reminder is due. If the server was off on a reminder's day, the reminder is sent when it is back.
- After the expiry date, one more reminder ("after expiry") is sent within 30 days.
- Each reminder goes **once** to each recipient for each expiry date, however often the check runs; the delivery
  log in the database makes sure of it, also across restarts. A renewal gives a new expiry date, so the reminders
  start over.
- Recipients are the responsible person (if their account is active) and the document's other recipients. A
  document with neither goes to the administrators.
- One recipient gets one email with all their due documents, in their own language (other recipients in
  `DEFAULT_LANGUAGE`).
- A failed email is retried after an hour, up to 5 times. Each document's page shows the delivery log.
- *Settings → Send due reminders now* runs the check at once.

## Renewals

*Record a renewal* on a document suggests the new dates from its renewal period:

- renewed **before or on** the expiry date: the new expiry date is the old one plus the period, so renewing early
  loses no time;
- renewed **after** the expiry date (or without one): the renewal date plus the period.

You can change the suggested dates. The new expiry date must be after the old one, and the renewal date cannot be
in the future. The old dates, the note and who recorded it are kept in the history. A renewal also brings an
archived document back.

## Roles and confidential documents

| | Viewer | Editor | Administrator |
| --- | --- | --- | --- |
| See documents, calendar and categories; download reports | ✓ | ✓ | ✓ |
| Add, edit, renew and archive documents | | ✓ | ✓ |
| Manage categories | | ✓ | ✓ |
| Delete documents | | | ✓ |
| Manage users and settings | | | ✓ |

A **confidential** document is visible only to the administrators and its responsible person: it is left out of
other users' lists, calendar, overview and reports, and its page answers "not found" to them. An editor can make a
document confidential only when they are its responsible person, so that they do not lose sight of it themselves.

## Single sign-on and JSP-IT Business Suite

The tracker can sign people in through an OpenID Connect provider such as Keycloak, Microsoft Entra ID or any
other standard provider. In [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite) this is set up for
you: one sign-in for all the suite's apps, the suite dashboard shows the tracker's numbers and the day's
expiries, reminders and renewals, and the suite's calendars show the expiries and reminders.

Register the tracker at the provider as a confidential client with:

- redirect URI `BASE_URL/auth/oidc/callback`, post-logout redirect URI `BASE_URL/`;
- back-channel logout URL `BASE_URL/auth/oidc/backchannel-logout` (or the same path at an address that the provider's
  server reaches), with the session's `sid` in the logout token;
- PKCE (`S256`) and the scopes `openid profile email`;
- the person's roles for the client in the claim `resource_access.<client id>.roles` (Keycloak's client roles):
  `viewer`, `editor` or `admin`. With several roles the most privileged one counts.

Then set `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` and `BASE_URL` (see
[Configuration](#configuration)). The sign-in page gets a single sign-on button.

- **People and roles.** At each sign-in the tracker finds the person's user by the provider's subject, or links an
  existing user with the same email address if the provider has verified it, or creates a new user. The name, email
  address and role come from the provider at every sign-in. A person without any of the three roles gets no access.
  A user deactivated in the tracker stays out.
- **Single sign-on only.** With `AUTH_LOCAL_LOGIN=false` there is no password sign-in: people, passwords and
  roles are managed at the provider, and the tracker needs no `ADMIN_EMAIL` or `ADMIN_PASSWORD`. The first person
  with the `admin` role administers the tracker. The sign-in page then goes straight to the provider, so a person
  who is already signed in there gets in without a click. It stays, with the sign-in button, when it has a message
  to show, such as a sign-in error or the notice after signing out.
- **Signing out** also ends the session at the provider. When a person signs out somewhere else, such as on the suite's
  dashboard, or an administrator ends their session at the provider, the provider tells the tracker, and the sessions here
  that came from the same sign-in end at once (OpenID Connect Back-Channel Logout). An open page then leads to the sign-in
  at the next click. Another browser of the person and password sign-ins are not touched. If the provider cannot reach the
  tracker, the session lasts until it expires.
- **Suite summary.** `GET /api/suite/summary` answers the suite dashboard with the numbers of expired documents,
  documents expiring soon, documents that need the person's attention and all documents, counted with the
  person's own permissions. It accepts only the provider's access tokens whose audience includes the tracker's
  client. See the suite's [integration contract](https://github.com/JSP-IT/jsp-business-suite/blob/main/docs/integration.md).
- **Suite feed.** `GET /api/suite/feed?date=YYYY-MM-DD&tz=Europe/Helsinki` gives the suite dashboard's "Today" list
  for the day (by default today in the tracker's time zone): the documents that expire on the day, the reminders
  the person gets on the day (as the responsible person, as another recipient, or as an administrator for documents
  without recipients), and the renewals recorded during the day so far, with who recorded them. Only documents the
  person may see are included, at most 50 items. `mine` tells whether the person is responsible for the document. It
  works like the summary: the same tokens, roles and languages.
- **Suite agenda.** `GET /api/suite/agenda?from=YYYY-MM-DD&to=YYYY-MM-DD&tz=Europe/Helsinki` gives the same
  expiries and reminders as the feed for every day from `from` to `to` (at most 92 days, at most 500 items), as
  all-day items at the start of their day in `tz` (by default the tracker's time zone), sorted by time. An item has
  the same `id` as in the feed of its day. An expired document stays on its expiry date with the tone `danger` until it
  is renewed or archived, so the expired documents of the summary are the ones that the dashboard's Today shows as
  overdue. A reminder whose day has passed is `neutral`. Any role may use it; it lists everything the person may see, so
  `scope=all` gives the same items.
- **Suite demo data.** `POST /api/suite/demo?tz=Europe/Helsinki` adds example data for trying the suite: 22
  documents of a made-up small company in every state, with renewal history and two renewals recorded earlier
  today, in the language of `Accept-Language`. The administrator who adds it is responsible for some of the
  documents. The other people are made up (`maija.virtanen@demo.invalid` and so on): they are inactive, have no
  password and are never linked by single sign-on, so they cannot sign in. Every row the demo adds is marked as
  demo data in the database. `DELETE /api/suite/demo` removes those rows and nothing else; a real document that
  refers to them loses the reference (its demo category or responsible person). Posting again replaces the demo
  data with a fresh set, and `GET /api/suite/demo` tells whether it is there. The answers have in `demo.records` the
  addresses of the two example documents that other apps' example data links to. `PUT /api/suite/demo/links` with
  `{"links": {"<key>": "https://…"}}` sets where the example documents and the example task that came from or went to
  other apps lead: only on example rows, known keys are `contract-clubroom`, `onboarding-antti` and
  `task-document-renewal`, others are ignored, and 400 answers another shape, more than 100 links or an address that is
  not `http` or `https` or is longer than 2000 characters. Changing the example data needs the `admin`
  role, reading any role. Demo documents never cause reminder emails, to anyone; the suite's summary, feed and
  agenda show them like other documents.
- **Suite export and import.** See [Moving to another suite installation](#moving-to-another-suite-installation).

### Notifications and messages in the suite

- **Notifications for the suite's bell.** `GET /api/suite/notifications?since=<RFC 3339 time>` (by default 30 days
  back) gives the suite dashboard what the person should know, newest first, at most 100: a reminder step of a
  document the person gets reminders of (`document_reminder`, one per document, its time the day of the latest step
  reached, so each later step makes it new again), such a document that has expired (`document_expired`, from the
  day after its expiry date) and a renewal that someone else recorded of a document the person is responsible for
  (`document_renewed_by_other`). The recipients and steps are those of the reminder emails; a document without
  reminder steps sends none. Only documents the person may see are included, and nothing the person did
  themselves. It works like the summary: the same tokens, roles and languages, 404 without single sign-on, 400 for
  an invalid `since`.
- **The suite's bell and messages in the tracker.** With single sign-on and `SUITE_URL`, each page shows next to
  the link back to the suite a bell with the person's number of unread notifications, which opens the suite's
  notification panel, and the suite administrators' messages as notices under the top bar, each with a "Dismiss"
  button. The page's script asks the tracker (`GET /suite-bar`, refreshed every five minutes while the page is
  visible), and the tracker asks the dashboard with the person's own access token, at most once a minute per
  session and with a 3-second limit. The tokens from single sign-on are kept in the tracker's memory only, never in
  the browser or in logs, refreshed when they expire within 30 seconds and forgotten at sign-out; after a restart,
  or after a password sign-in, the bell appears again at the next single sign-on. When the dashboard is down, slow
  or refuses, the page shows only the link back to the suite. Set `SUITE_INTERNAL_URL` when the tracker reaches the
  dashboard at another address than the browser, for example `http://portal:8080` inside the suite's Compose
  network.
- **The suite's language.** The tracker follows the language the person chose in the suite: from `lang=fi` or `lang=en`
  in the address of the sign-in (`/auth/oidc/login?next=…&lang=…`) and from `language` in the dashboard's answer for the
  bell. It is saved like a choice under *Account*, and an untouched page loads itself again once to be in it. When people
  change their own language in the tracker, the tracker tells the dashboard (`PUT /api/suite-bar/language`, with their own
  token and a 3-second limit). Without single sign-on or `SUITE_URL` the tracker's language is its own.

### Renewals as tasks in other suite apps

With single sign-on and `SUITE_TASK_URLS` (the internal addresses of the apps that take tasks, for example
`http://checklists:3000,http://onboarding:8080` in the suite), an expiring or expired document offers *Send the
renewal as a task* to editors and administrators who may change it:

- **Where it goes.** The page asks every app in `SUITE_TASK_URLS` where the person may add tasks
  (`GET /api/suite/tasks/targets`), for example a new one-off checklist in Business Checklists or an onboarding in
  progress in Employee Onboarding, and shows an app that is down or refuses as "not reachable right now" without
  hiding the others.
- **The task.** `POST /api/suite/tasks` with the title "Renew <document>" ("Uusittava: <document>" in Finnish), a
  due date the person can change (by default the expiry date, or today for an expired document; the next reminder
  date is shown as a hint), the expiry date and the document's number, owner and issuer (only the name of a
  confidential document), the responsible person's email address as the assignee, and a link back to the document.
  The idempotency key `document-expiry-tracker:renewal:<document id>-<expiry date>-<added>:<app>` (`<added>` comes from
  the time when the document was added, so a deleted document's number never gives its task) makes sending the renewal
  of the same expiry date again to the same app give the same task there; after a renewal, the new expiry date can
  be sent as a new task.
- **The status.** The document shows "Sent as a task to <app>: <title>" with a link to the task, who sent it and
  its status there: not done yet, done (with the date) or cancelled. The tracker asks the apps
  (`GET /api/suite/tasks?ids=`) when an editor opens the document, at most once a minute per task, and no longer
  once the task is done or cancelled. A task that is done does **not** renew the document: the new expiry date is
  still recorded with *Record a renewal*, and the page says so.
- **Failures.** When the other app is down or refuses, or the person's sign-in for other apps has ended (a password
  sign-in, or a session from before a restart), the page says so, with a link to sign in again, and nothing is sent
  or lost. The calls go from the tracker's server with the person's own access token (5 seconds per call, no
  redirects followed); the other apps' answers are checked and shown as text, and only `http` and `https` links are
  followed.
- **Export, import and example data.** The suite export has the sent tasks with their links and status
  (`documentTasks`), and the import keeps them, rewriting the links with `urlRewrites`. The suite's example data has
  one renewal sent as a task to Business Checklists. It has a link only when the suite has given one, and its status is
  never asked.

### Documents from other suite apps

Other apps of the suite add the documents that expire to the tracker, so that their expiry dates are tracked and
reminded like any other document: Contract Reminder the insurance certificate or licence that a contract requires,
Employee Onboarding a newcomer's hygiene passport, occupational safety card, work permit or driving licence. The
other app calls the tracker from its server with the person's own access token, so the tracker's own roles and
rules apply, and later asks how the documents are doing to show it next to the contract or the onboarding. The
endpoints need single sign-on (404 without it); the tracker needs no setting of its own for them.

- **Where it can go.** `GET /api/suite/documents/targets` lists the categories by name (`category:<id>`, with the
  category's description or its reminders as the detail) and last `none`, *No category*. Editors and administrators
  get the list; a viewer, who may not add documents, gets an empty one.
- **Adding.** `POST /api/suite/documents` (`application/json`) with `target` and `title` (required), `identifier`,
  `owner`, `issuer` (at most 200 characters each), `issueDate` and `expiryDate` (`YYYY-MM-DD` or `null`),
  `responsible` (an email address), `notes` (at most 4000 characters) and `source` (`app`, `title`, and an `http` or
  `https` `url` back to the record). Editors and administrators may post (403 `forbidden` otherwise). The responsible
  person is the active user with that email address, or else the caller; the answer tells who it is. The values are
  checked as the document form checks them (400 `validation` with `issues`); an unknown category is 404
  `not_found`. A document made this way is like any other: it is not confidential (an administrator or its
  responsible editor can make it so), it gets the category's reminders, and its page shows "From Contract
  Reminder: Office cleaning" with a link back. Answer 201 with the document.
- **Idempotency.** With `Idempotency-Key` (`^[A-Za-z0-9_.:-]{1,80}$`) the same key from the same person gives the
  document made earlier, as it is now, with 200 and `Idempotent-Replayed: true`; the same key with another body
  gives 422 `idempotency_key_reused` and makes nothing. The key is kept with the document: once the document is
  deleted, the key makes a new one.
- **Status.** `GET /api/suite/documents?ids=12,13` (any role, 1 to 50 ids) answers the documents that still exist
  and that the person may see, in the order of `ids`: a confidential document only to administrators and its
  responsible person. Each has `id`, `title`, `category`, `identifier`, `owner`, `expiryDate`, `status`
  (`valid`, `expiring` within its warning period, `expired`, `no_expiry` or `archived`), `renewedOn` (the date of
  its latest renewal, or `null`), `responsible` (an email address or `null`) and `url`. A renewal shows as a later
  `expiryDate`, a `valid` status and `renewedOn`.
- **Errors** follow the JSP-IT interoperability standard: `{"error": "…", "message": "…"}`, the message in the
  language of `Accept-Language`, with 401 `unauthorized` or `invalid_token`, 403 `forbidden`, 400 `invalid_json` or
  `validation`, 404 `not_found`, 422 `idempotency_key_reused` and 503 `unavailable`.
- **Export, import and example data.** The suite export keeps each document's `sourceApp`, `sourceTitle`,
  `sourceUrl`, `suiteKey` and `suiteFingerprint`, so links and idempotency keys survive a move, and `urlRewrites`
  move `sourceUrl`. The suite's example data has two documents from other apps (an insurance certificate from a
  contract and a newcomer's occupational safety card from an onboarding). They have links only when the suite has given
  them.

### Moving to another suite installation

The suite moves an organization's data from one installation to another, for example from a hosted suite to its own
server, with one export and one import: its dashboard gathers every app's export into one encrypted package and
later feeds it to the apps of an empty installation. See the [JSP-IT Business Suite
README](https://github.com/JSP-IT/jsp-business-suite#readme). For the tracker this is:

- `GET /api/suite/export` answers everything the organization keeps in the tracker as one JSON document
  (`format` `document-expiry-tracker-suite-export`, `formatVersion` 1). Example data, sessions, passwords and
  single sign-on subjects are left out; a real record that refers to example data comes without the reference, as
  if the example data had been removed.
- `GET /api/suite/import` tells whether the tracker is empty: it has no documents, renewals or reminder log of its
  own. People, the organization name, the categories and example data do not count, so a new tracker with its
  default categories is empty. `blocking` counts what is in the way.
- `POST /api/suite/import` with `{"contract": 1, "exportId": "…", "document": {…}, "urlRewrites": [{"from": "…",
  "to": "…"}]}` stores the document in an empty tracker (409 `not_empty` otherwise), all or nothing in one
  transaction, after checking all of it as the tracker's forms would (400 `invalid_document` or
  `unsupported_format`). Example data is removed first. Records keep their IDs, so links to them keep working. Each
  person is the user with the same email address (case-insensitive), or a new user without a password and with the
  `viewer` role, who gets their role at their first single sign-on. The categories and the organization name are
  replaced by the imported ones. `urlRewrites` change the start of document references, links back to documents'
  sources and links to sent tasks that point to the old suite's apps. The import sends no email, and the imported reminder log keeps reminders that were sent already
  from going out again. The body may be up to 64 MiB.
- Both need the `admin` role.

The export's `data`, with dates as `YYYY-MM-DD` and times in UTC (RFC 3339); people are `ref`s to the export's
`users` (`{"ref", "email", "name", "active", "prefs": {"language"}}`), sorted by ID:

```json
{
  "settings": {"orgName": "Example Ltd"},
  "categories": [{"id": 3, "name": "Equipment inspections", "description": "", "reminderDays": [30, 7, 0], "renewalMonths": 12}],
  "documents": [{"id": 12, "title": "Forklift inspection", "categoryId": 3, "identifier": "INSP-1904", "owner": "Forklift 2",
    "responsible": "u2", "issuer": "Inspection company", "issueDate": "2026-01-15", "expiryDate": "2027-01-15",
    "reminderDays": null, "renewalMonths": null, "reference": "https://intranet.example.com/inspections/1904",
    "notes": "", "extraRecipients": "maintenance@example.com", "confidential": false, "archived": false,
    "createdAt": "2026-01-16T08:00:00Z", "updatedAt": "2026-01-16T08:00:00Z", "createdBy": "u1", "updatedBy": "u1",
    "sourceApp": "", "sourceTitle": "", "sourceUrl": "", "suiteKey": null, "suiteFingerprint": ""}],
  "renewals": [{"id": 5, "documentId": 12, "renewedOn": "2026-01-15", "previousIssueDate": "2025-01-14",
    "previousExpiryDate": "2026-01-14", "newIssueDate": "2026-01-15", "newExpiryDate": "2027-01-15", "note": "",
    "renewedBy": "u2", "createdAt": "2026-01-16T08:00:00Z"}],
  "reminderDeliveries": [{"id": 9, "documentId": 12, "expiryDate": "2026-01-14", "step": 30, "recipient": "maija@example.com",
    "status": "sent", "attempts": 1, "lastError": "", "createdAt": "2025-12-15T06:00:00Z", "updatedAt": "2025-12-15T06:00:00Z"}]
}
```

`reminderDays` and `renewalMonths` of a document are `null` when it follows its category. `counts` gives the number
of categories, documents, renewals and reminder deliveries.

## Email (SMTP)

Reminders are off until `SMTP_HOST` is set, and always in [isolated mode](#isolated-mode). Use an account or relay of your own mail service.

```bash
# Port 587 with STARTTLS (the default; the tracker refuses to send if the server does not offer STARTTLS)
SMTP_HOST=smtp.example.com
SMTP_PORT=587
SMTP_SECURITY=starttls
SMTP_USERNAME=tracker@example.com
SMTP_PASSWORD_FILE=/run/secrets/smtp_password
SMTP_FROM="Document Expiry Tracker <tracker@example.com>"
BASE_URL=https://tracker.example.com   # adds a link to each document in the emails
```

Use `SMTP_SECURITY=tls` for port 465. `SMTP_SECURITY=none` is only for a relay on the same host or a trusted
network, and is refused together with a user name so that the password is never sent unencrypted. *Settings →
Send a test email to me* checks the configuration.

## Configuration

All settings are environment variables. A value can also be read from a file with `ADMIN_PASSWORD_FILE` and
`SMTP_PASSWORD_FILE`.

| Variable | Default | |
| --- | --- | --- |
| `ADMIN_EMAIL`, `ADMIN_PASSWORD` | – | The first administrator, created when the database has no users. Password at least 10 characters. |
| `ADMIN_NAME` | `Administrator` | Name of the first administrator. |
| `DEFAULT_LANGUAGE` | `en` | `en` or `fi`: the first administrator, the example categories, the sign-in page (when the browser does not ask for a supported language) and emails to other recipients. |
| `TZ` | system | Time zone for dates, for example `Europe/Helsinki`. |
| `HOST`, `PORT` | `127.0.0.1`, `8080` | Listening address. The Docker image uses `0.0.0.0`. |
| `DATABASE_PATH` | `data/tracker.db` | SQLite database file. The Docker image uses `/data/tracker.db`. |
| `BASE_URL` | – | Public address, for links in emails. An `https://` address turns on secure cookies. |
| `COOKIE_SECURE` | from `BASE_URL` | `true` sends the session cookie only over HTTPS (with the `__Host-` prefix) and adds HSTS. |
| `TRUST_PROXY` | `false` | `true` behind a reverse proxy: the client address for sign-in throttling is read from `X-Forwarded-For`. |
| `SESSION_IDLE_HOURS` | `8` | Sign out after this long without activity. |
| `SESSION_MAX_DAYS` | `7` | Sign out after this long in any case. |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_SECURITY`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM` | –, `587`, `starttls` | See [Email](#email-smtp). |
| `REMINDER_INTERVAL_MINUTES` | `60` | How often reminders are checked (5–1440). |
| `DEMO_DATA` | `false` | Add the demo data to an empty database. Never in production. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `ISOLATED_MODE` | `false` | From the next release. `true` stops every connection to other servers and wins over the email, single sign-on and suite settings; a value that is not clear stops the start. See [Isolated mode](#isolated-mode). |
| `OIDC_ISSUER` | – | Single sign-on provider, for example `https://auth.example.com/realms/jsp-suite`. Turns single sign-on on; needs `BASE_URL`. See [Single sign-on](#single-sign-on-and-jsp-it-business-suite). |
| `OIDC_CLIENT_ID` | `document-expiry-tracker` | The tracker's client id at the provider. |
| `OIDC_CLIENT_SECRET` | – | The client secret (or `OIDC_CLIENT_SECRET_FILE`). |
| `OIDC_PROVIDER_NAME` | – | Name on the sign-in button, for example `Business Suite`. |
| `AUTH_LOCAL_LOGIN` | `true` | `false` turns off password sign-in and user and password management when single sign-on is on. Ignored in isolated mode. |
| `SUITE_URL` | – | Address of the JSP-IT Business Suite dashboard, linked from the header. With single sign-on also the suite's bell and messages. |
| `SUITE_INTERNAL_URL` | `SUITE_URL` | The dashboard's address for the tracker's own calls (the bell and messages), for example `http://portal:8080` in the suite's Compose network. |
| `SUITE_TASK_URLS` | – | Internal base addresses of the JSP-IT Business Suite apps that take renewals as tasks, comma separated, for example `http://checklists:3000,http://onboarding:8080`. Needs single sign-on; empty hides the feature. See [Renewals as tasks](#renewals-as-tasks-in-other-suite-apps). |

Behind a reverse proxy, pass the original `Host` header (for example `proxy_set_header Host $host;` in nginx): the
tracker refuses form posts whose `Origin` does not match it.

## Backup and restore

The `backup` command writes a consistent copy while the tracker runs:

```bash
docker compose exec tracker document-expiry-tracker backup /data/backup-2026-12-06.db
docker compose cp tracker:/data/backup-2026-12-06.db .
```

Without Docker: `./document-expiry-tracker backup backups/tracker-2026-12-06.db`. Back up regularly and keep copies
elsewhere. To restore, stop the tracker, replace `tracker.db` with the backup (and remove any `tracker.db-wal` and
`tracker.db-shm` files next to it), and start it again. Newer versions update the database automatically on start;
take a backup before upgrading.

## Security

- Single sign-on uses the authorization code flow with PKCE, `state` and `nonce`; ID tokens are checked for their
  signature, issuer, audience, expiry and nonce. The suite endpoints (summary, feed, agenda, notifications, demo
  data, export and import) accept only signed access tokens for the tracker's client. The person's tokens for the
  suite's bell and for sending renewals as tasks stay in the server's memory and are never sent to the browser or
  logged.
- Passwords are hashed with Argon2id. Five failed sign-ins from one address or for one account block sign-in for 15
  minutes; unknown addresses take as long to check as known ones.
- Sessions are random tokens stored only as hashes, in an `HttpOnly`, `SameSite=Lax` cookie (`Secure` and
  `__Host-` with HTTPS), with idle and absolute time limits. Changing a password signs out the other sessions.
- Every form and htmx request carries a CSRF token, and posts from other origins are refused.
- Strict Content Security Policy without inline scripts or styles, `X-Frame-Options: DENY`, `nosniff`,
  `Referrer-Policy: same-origin`, no caching of pages.
- Authorization is checked on the server for every action; confidential documents are filtered in the database
  queries.
- Links in documents must be `http` or `https` (no `javascript:`, `data:`, `file:` or credentials) and open with
  `noopener noreferrer`; other references are shown as text.
- CSV exports neutralise spreadsheet formulas. Email subjects cannot inject headers.

See [SECURITY.md](SECURITY.md) for reporting vulnerabilities.

## Privacy

The tracker stores names, email addresses and whatever you write about the documents, all in your own database. It
does not store the documents themselves. Logs contain no document details. Nothing is sent anywhere except the
reminder emails, to the recipients you set, and, in JSP-IT Business Suite, the export that an administrator
starts to move the data to another suite installation, and the person's own access token, with which the tracker
asks the suite's dashboard for the person's bell and messages and, when the person sends a renewal as a task, the
task's text, due date and assignee to the app the person chooses. In [isolated mode](#isolated-mode) the server sends
nothing at all. Use the confidential flag for documents that reveal personal matters,
and delete documents and users you no longer need.

## Architecture

- Go standard library HTTP server with server-rendered `html/template` pages; [htmx](https://htmx.org/) 2 and
  [Pico CSS](https://picocss.com/) 2 are vendored and embedded in the binary.
- SQLite through [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) (pure Go, no cgo), with migrations run on
  start, WAL mode and foreign keys.
- PDF reports with [go-pdf/fpdf](https://codeberg.org/go-pdf/fpdf); Argon2id from `golang.org/x/crypto`.
- `internal/domain` has the date, status, reminder and renewal rules; `internal/store` the database;
  `internal/reminders` the scheduler and SMTP; `internal/outbound` the gate that every connection to another server
  goes through; `internal/web` the pages; `internal/export` the reports;
  `internal/suitebar` the suite's bell and messages; `internal/suitetasks` the calls that send renewals as tasks.

## Development

```bash
go test -race ./...                  # unit and HTTP tests
go vet ./... && gofmt -l .
go run ./scripts/checklicenses       # dependency licences and THIRD_PARTY_LICENSES.txt
docker build -t document-expiry-tracker:local .
```

`scripts/screenshots.mjs` takes the screenshots from two demo containers, English and Finnish, and saves a Finnish
version of every English screenshot in `docs/screenshots/fi/` with the same file name. See
[CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Third-party licences are in [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt) and
[docs/dependency-licenses.md](docs/dependency-licenses.md).
