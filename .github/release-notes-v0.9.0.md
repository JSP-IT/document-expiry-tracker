Document Expiry Tracker 0.9.0 fits Business Suite 0.19.0: one language and one sign-out in the whole suite, the same link back in every header, and a more complete **Today** on the dashboard. Without the suite the app works as before, and it can also be isolated from all networks.

## Security

- Signing out of Business Suite or another of its apps now also signs you out here, and an open page leads to the sign-in. Before, the tracker stayed signed in for up to 7 days, also for the next person at a shared computer. The provider must have the back-channel logout URL, which the suite sets. Sessions from before the update end as before.

## Added

- **Isolated mode.** `ISOLATED_MODE=true` stops every connection from the tracker to other servers: no emails, single sign-on, suite features or tasks, whatever the other settings say. Administrators see it on every page and in *Settings*, and everything else works as usual. If nobody has a password yet, `ADMIN_EMAIL` and `ADMIN_PASSWORD` give an administrator one at the start.
- The example data of Business Suite can now have working links between the apps: the insurance certificate leads to its contract, the safety card to its onboarding and the sent task to its checklist, when the suite gives the links.
- The README tells in which operating modes the tracker works, and what it exchanges with each JSP-IT application.
- **Only my tasks** in the suite dashboard's Today shows the documents you are responsible for.

## Changed

- On narrow screens the menu opens from a **Menu** button, and no page scrolls sideways. The link back to the suite is always first in the header and says **Business Suite**, also on a phone. Every page calls the suite so.
- In Finnish, the tracker and the other apps of Business Suite are called by their Finnish names everywhere, as here *Asiakirjaseuranta*. Earlier the names were partly in English.

## Fixed

- The tracker now follows the language chosen in Business Suite: it opens in that language, and a page opened from another app, a bookmark or an email changes to it, unless you have already typed something on it. A language chosen in the tracker under *Account* is now used in the whole suite.
- The suite dashboard's Today showed old reminders as overdue. Now only the documents that have expired are overdue there, the same ones that the tracker counts as expired, until they are renewed or archived.

## Upgrading

Take a backup first, as before every update. Then pull the new image and restart the container, or replace the application. The database is updated by itself at the start. `ISOLATED_MODE` is a new, optional setting; without it nothing changes.

Business Suite 0.19.0 uses this version. Update there the whole suite and run its `upgrade.sh`, which makes signing out reach every app; an older suite stays with version 0.8.

Use `ghcr.io/jsp-it/document-expiry-tracker:0.9.0` (or `:0.9`). Check the downloads with `sha256sum -c SHA256SUMS --ignore-missing`.
