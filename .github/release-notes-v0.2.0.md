Document Expiry Tracker 0.2.0 adds single sign-on and makes the tracker part of [JSP Business Suite](https://github.com/JSP-IT/jsp-business-suite): one sign-in for the suite's apps and the tracker's numbers on the suite dashboard.

## Highlights

- **Single sign-on** with any OpenID Connect provider, such as Keycloak or Microsoft Entra ID: authorization code flow with PKCE, a sign-in button and sign-out at the provider. Set `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` and `BASE_URL`.
- **People and roles from the provider**: users are linked by the provider's subject or a verified email address, or created at their first sign-in, and get their role (viewer, editor or admin) from the provider's client roles at every sign-in.
- **Single sign-on only** with `AUTH_LOCAL_LOGIN=false`: no passwords in the tracker and no first administrator to configure.
- **Suite summary endpoint** `GET /api/suite/summary`: expired documents, documents expiring soon, documents that need your attention and all documents, counted with your own permissions.
- **Container images** for `linux/amd64` and `linux/arm64`: `ghcr.io/jsp-it/document-expiry-tracker:0.2.0`.

## Upgrading

The database is migrated automatically on start. Without the new settings the tracker works exactly as before.

See the [changelog](https://github.com/JSP-IT/document-expiry-tracker/blob/main/CHANGELOG.md) for details.

## Downloads

Archives for Linux (amd64, arm64), Windows (amd64) and macOS (Apple silicon), each with the binary, README, licence, changelog and third-party licences. Check them against `SHA256SUMS`.
