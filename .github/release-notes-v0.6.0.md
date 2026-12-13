Document Expiry Tracker 0.6.0 joins the notifications of [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite): the tracker tells the suite's bell what each person should know, and its own pages show the suite's bell and the administrators' messages.

## Highlights

- **Notifications for the suite's bell** `GET /api/suite/notifications`: what the person should know, newest first, from the data the tracker already has. A reminder step of a document the person gets reminders of (one notification per document, which comes back as new at each later step and after a renewal), the document once it has expired, and a renewal that someone else recorded of a document the person is responsible for.
- **Personal and permission-aware**: the same recipients and steps as the reminder emails, only documents the person may see, never what the person did themselves. Finnish and English, at most 100 items, `since` by default 30 days back.
- **The suite's bell in the tracker**: next to the link back to the suite, a bell with the number of unread notifications that opens the suite's notification panel. A screen reader hears the number in words, and a new notification is announced while the page is open.
- **The administrators' messages** as notices under the top bar, with the severity in words, "Read more" and "Dismiss". A dismissal goes to the suite, so the message goes away in every app.
- **Never in the way**: the bell and the messages load after the page, wait at most 3 seconds and stay away when the suite's dashboard is down, slow or refuses. Without single sign-on or `SUITE_URL` nothing changes.
- **Tokens stay on the server**: the person's tokens from single sign-on are kept in the tracker's memory only, refreshed when they are about to expire and forgotten at sign-out. The tracker asks the dashboard at most once a minute per session, and the bell's refreshes do not keep an idle session alive.

## Upgrading

No database migration. In the suite, set `SUITE_INTERNAL_URL` when the tracker reaches the dashboard at another address than the browser, for example `http://portal:8080` inside the suite's Compose network; without it the tracker uses `SUITE_URL`. People who are signed in when you upgrade see the bell after their next single sign-on.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.6.0` (or `:0.6`). See the [changelog](https://github.com/JSP-IT/document-expiry-tracker/blob/main/CHANGELOG.md) for details.

## Downloads

Archives for Linux (amd64, arm64), Windows (amd64) and macOS (Apple silicon), each with the binary, README, licence, changelog and third-party licences. Check them with `sha256sum -c SHA256SUMS --ignore-missing`.
