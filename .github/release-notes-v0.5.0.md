Document Expiry Tracker 0.5.0 lets [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite) move an organization's data to another suite installation, for example from a hosted suite to its own server, with one export and one import. No lock-in.

## Highlights

- **Suite export** `GET /api/suite/export`: everything the organization keeps in the tracker as one JSON document: the organization name, categories, documents with their original IDs, renewal history and the reminder log, and the people they refer to by email address. Example data, sessions, passwords and single sign-on subjects are left out.
- **Suite import** `GET` and `POST /api/suite/import`: the status tells whether the tracker is empty (no documents, renewals or reminder log of its own; people, settings, categories and example data do not count). The import checks the whole document as the tracker's own forms would, then stores it in one transaction: all or nothing.
- **People move by email address**: each person is the user with the same email address, or a new user without a password and with the `viewer` role, who gets their role from single sign-on at the first sign-in.
- **Links keep working**: records keep their IDs, and links in document references that point to the old suite's apps are rewritten to the new addresses.
- **No reminders twice**: the import sends no email, and the imported reminder log keeps reminders that were sent already from going out again.
- **Example data does not block**: the import removes the suite's example data first, in the same transaction. The imported categories and organization name replace the new tracker's defaults.
- Both endpoints need the `admin` role. The export's `data` is described in the README under "Moving to another suite installation".

## Upgrading

No database migration and nothing to configure: without single sign-on the new endpoints answer 404 and the tracker works exactly as before.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.5.0` (or `:0.5`). See the [changelog](https://github.com/JSP-IT/document-expiry-tracker/blob/main/CHANGELOG.md) for details.

## Downloads

Archives for Linux (amd64, arm64), Windows (amd64) and macOS (Apple silicon), each with the binary, README, licence, changelog and third-party licences. Check them with `sha256sum -c SHA256SUMS --ignore-missing`.
