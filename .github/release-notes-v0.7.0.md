Document Expiry Tracker 0.7.0 sends renewals as tasks to other apps of [JSP-IT Business Suite](https://github.com/JSP-IT/jsp-business-suite): an expiring or expired document's renewal becomes a task in Business Checklists or in an onboarding in Employee Onboarding, and the document shows how the task is doing.

## Highlights

- **Send the renewal as a task**: on an expiring or expired document, editors and administrators choose where the renewal goes, for example a new checklist in Business Checklists or an onboarding in progress in Employee Onboarding. The task "Renew <document>" gets a due date (by default the expiry date, or today when the document has expired), the document's details, the responsible person as the assignee and a link back to the document.
- **The status comes back**: the document shows "Sent as a task to <app>: <title>" with a link to the task and its status there: not done yet, done or cancelled. The tracker asks when an editor opens the document, at most once a minute per task.
- **Renewing stays in the tracker**: a task that is done does not change the document. The page asks you to record the renewal with the new expiry date, so that the reminders stop; after that, the next renewal can be sent as a new task.
- **Safe to repeat**: sending the renewal of the same expiry date again to the same app gives the same task there, not a second one.
- **Never in the way**: when the other app is down or refuses, the page says so and nothing is lost; one app failing never hides the others. Without single sign-on or `SUITE_TASK_URLS` nothing changes.
- **Moves with the data**: the suite export and import keep the sent tasks with their links and status, and the suite's example data shows one renewal sent as a task.
- Confidential documents send only their name, never their other details. Finnish and English, light and dark mode, keyboard and screen reader friendly.

## Upgrading

A database migration adds the table of sent tasks when the tracker starts. In the suite, set `SUITE_TASK_URLS` to the internal addresses of the apps that take tasks, for example `http://checklists:3000,http://onboarding:8080` inside the suite's Compose network. People who are signed in when you upgrade sign in again before they can send tasks.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.7.0` (or `:0.7`). See the [changelog](https://github.com/JSP-IT/document-expiry-tracker/blob/main/CHANGELOG.md) for details.

## Downloads

Archives for Linux (amd64, arm64), Windows (amd64) and macOS (Apple silicon), each with the binary, README, licence, changelog and third-party licences. Check them with `sha256sum -c SHA256SUMS --ignore-missing`.
