Document Expiry Tracker 0.8.0 takes documents from other apps of [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite): a contract in Contract Reminder or an onboarding in Employee Onboarding adds the certificate, insurance, licence or permit it needs to the tracker, with a link back, and shows how the document is doing.

## Highlights

- **Documents from other apps**: Contract Reminder adds, for example, the insurance certificate a contract requires, and Employee Onboarding a newcomer's hygiene passport, occupational safety card, work permit or driving licence. The document gets its category, number, owner, dates and responsible person, and its expiry date is tracked and reminded like any other.
- **A link both ways**: the document shows "From Contract Reminder: <contract>" with a link back, and the other app links to the document.
- **The status goes back**: the other app asks how its documents are doing (valid, expiring, expired, renewed) and shows it on the contract or the onboarding.
- **Your rules apply**: the other app calls the tracker with the person's own sign-in. Editors and administrators may add documents, and a confidential document stays visible only to administrators and its responsible person.
- **Safe to repeat**: sending the same document again gives the same document, not a second one.
- **Moves with the data**: the suite export and import keep the links back and the idempotency keys, and the suite's example data shows two documents from other apps.
- Errors follow the JSP-IT interoperability standard, in Finnish and English.

## Upgrading

A database migration adds the source columns of documents when the tracker starts. The tracker needs no new setting: the endpoints are on whenever single sign-on is. In the suite, set `SUITE_DOCUMENTS_URL` in Contract Reminder and Employee Onboarding to the tracker's internal address, for example `http://documents:8080`.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.8.0` (or `:0.8`). See the [changelog](https://github.com/JSP-IT/document-expiry-tracker/blob/main/CHANGELOG.md) for details.

## Downloads

Archives for Linux (amd64, arm64), Windows (amd64) and macOS (Apple silicon), each with the binary, README, licence, changelog and third-party licences. Check them with `sha256sum -c SHA256SUMS --ignore-missing`.
