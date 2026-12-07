Document Expiry Tracker 0.3.0 brings the tracker to the "Today" feed of the [JSP Business Suite](https://github.com/JSP-IT/jsp-business-suite) dashboard: each person sees what expires on their day, the reminders they get and the renewals recorded today, next to the other apps of the suite.

## Highlights

- **Suite feed endpoint** `GET /api/suite/feed?date=YYYY-MM-DD&tz=<time zone>`: the documents that expire on the day, the reminders the person gets on the day (as the responsible person, as another recipient, or as an administrator for documents without recipients) and the renewals recorded during the day so far, with who recorded them.
- **Your own permissions**: the feed includes only the documents you may open in the tracker, so confidential documents stay with administrators and their responsible person.
- **Finnish and English**, like the summary: the language follows `Accept-Language`.

## Upgrading

Nothing to migrate or configure: the feed uses the existing data and the single sign-on settings of 0.2. Without single sign-on the endpoint answers 404 and the tracker works exactly as before.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.3.0` (or `:0.3`). See the [changelog](https://github.com/JSP-IT/document-expiry-tracker/blob/main/CHANGELOG.md) for details.

## Downloads

Archives for Linux (amd64, arm64), Windows (amd64) and macOS (Apple silicon), each with the binary, README, licence, changelog and third-party licences. Check them with `sha256sum -c SHA256SUMS --ignore-missing`.
