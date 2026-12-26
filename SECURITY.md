# Security policy

## Reporting a vulnerability

Please **do not open a public issue** for security problems. Report them privately through GitHub's
[private vulnerability reporting](https://github.com/JSP-IT/document-expiry-tracker/security/advisories/new) for this
repository. Include the affected version, a description and, if possible, steps to reproduce. Do not include real
people's information.

We aim to acknowledge reports within 5 business days and will agree on a fix and disclosure timeline with you.

## Supported versions

| Version | Supported |
| --- | --- |
| 0.8.x | Yes |
| 0.7.x | No |
| 0.6.x | No |
| 0.5.x | No |
| 0.4.x | No |
| 0.3.x | No |
| 0.2.x | No |
| 0.1.x | No |

## Scope

Of particular interest: authentication or authorization bypass (including through single sign-on: a forged or foreign token, a role from another app's client, or linking to someone else's user; including a viewer changing documents, an editor
reaching user management, or anyone other than an administrator or the responsible person seeing a confidential
document in any page, export, calendar or email), session fixation or theft, cross-site request forgery,
cross-site scripting (including through document fields or references), SQL injection, unsafe links, reminder
emails sent to the wrong people or repeatedly, header injection in emails, formula injection in exports,
information disclosure in error messages or logs, and denial of service through a single request.

## How the tracker protects its data

- **Authentication:** every page except sign-in, the language switch, the health check and static files requires
  a signed-in user. Passwords are hashed with Argon2id (19 MiB, 2 iterations) and must be 10–200 characters. Five
  failed sign-ins per client address or per account within 15 minutes block further attempts for that address or
  account; unknown accounts take as long to check as known ones and get the same answer.
- **Single sign-on:** OpenID Connect authorization code flow with PKCE (S256), `state` and `nonce`. The ID token's
  signature, issuer, audience, expiry and nonce are checked. People are linked by the provider's subject, or by an
  email address only when the provider marks it verified and the user is not linked to another subject yet (never
  to a made-up demo user). The role comes only from the tracker's own client roles. The suite endpoints (summary,
  feed, agenda, notifications, demo data, export and import) accept only access tokens from the configured issuer
  whose audience includes the tracker's client, and count or list only what that person may see. For the suite's
  bell and for sending renewals as tasks, the person's access and refresh tokens are kept in the server's memory
  only (never in the browser, the database or logs), sent only to the configured dashboard and task app addresses
  without following redirects, and forgotten at sign-out; the other apps' answers are checked and their texts are
  shown as text, their links only when `http` or `https`. Only editors and administrators who may change the
  document send its renewal as a task, with a CSRF-protected form. Only the `admin` role may add or
  remove demo data, export everything or import. The export never contains passwords, sessions or single sign-on
  subjects, and an import creates people without a password, with the lowest role, linked at their first single
  sign-on by verified email address.
- **Sessions:** 256-bit random tokens, stored only as SHA-256 hashes, in an `HttpOnly`, `SameSite=Lax` cookie
  (`Secure` and `__Host-` prefixed when `COOKIE_SECURE=true`), ended after `SESSION_IDLE_HOURS` without activity and
  after `SESSION_MAX_DAYS` in any case. Changing a password, an administrator setting a new one or deactivating a
  user ends the user's other sessions.
  A single sign-on session also ends when the provider sends a signed logout token for it
  (`POST /auth/oidc/backchannel-logout`).
- **CSRF:** every state-changing request needs the session's CSRF token (form field or `X-CSRF-Token` header for
  htmx), and requests with a foreign `Origin` or `Sec-Fetch-Site: cross-site` are refused. The suite's demo data,
  import and document endpoints are the exception: they accept only a bearer token, never the session cookie. So is
  the provider's sign-out, which needs a logout token that the provider has signed.
- **Authorization:** checked on the server for every action. Confidential documents are filtered in the database
  queries for everyone except administrators and the responsible person, and they answer "not found" to others.
  Reminder emails name them only as "a confidential document".
- **Browser protections:** a strict Content Security Policy (`default-src 'self'`, no inline scripts or styles, no
  framing), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`,
  `Cross-Origin-Opener-Policy: same-origin`, HSTS with secure cookies, and `Cache-Control: no-store` for pages. htmx
  runs with `allowEval` and `allowScriptTags` off and only to the same origin.
- **Input:** length limits on every field and a 256 KiB request body limit; document references are either
  `http(s)` links without credentials or plain text, never other schemes. Email headers are built from validated
  addresses and a subject without line breaks. CSV cells that start with `=`, `+`, `-`, `@`, tab or carriage return
  are prefixed with an apostrophe.
- **Email:** STARTTLS is required in `starttls` mode, certificates are verified, and credentials are refused
  without encryption.
- **Connections to other servers:** all go through one gate in the code (`internal/outbound`). With
  `ISOLATED_MODE=true` it refuses every one of them before it is opened, and the log names the ignored settings
  without their values. The mode does not weaken the sign-in: only `ADMIN_EMAIL` and `ADMIN_PASSWORD` at the start can
  give an administrator a password, and only when no administrator has one.
- **Container:** a distroless image without a shell or package manager, running as a non-root user.

## Operating it securely

- Serve the tracker over HTTPS through a reverse proxy, set `BASE_URL=https://…` (which turns on secure cookies and
  HSTS) and `TRUST_PROXY=true`, and pass the original `Host` header. Do not set `TRUST_PROXY` without a proxy:
  clients could then choose the address used for sign-in throttling.
- Remove `ADMIN_PASSWORD` after the first start, or use `ADMIN_PASSWORD_FILE`; keep `SMTP_PASSWORD` in a file or
  secret.
- With single sign-on, keep `OIDC_CLIENT_SECRET` in a file or secret (`OIDC_CLIENT_SECRET_FILE`), serve the provider
  over HTTPS, and set `AUTH_LOCAL_LOGIN=false` if everyone signs in through the provider.
- Never set `DEMO_DATA` in production.
- Keep the data volume private and backed up, and keep the image up to date; Dependabot proposes updates to the Go
  modules, the base images and the workflows.
