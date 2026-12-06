-- Single sign-on (OpenID Connect): the provider's subject of a linked user, and the ID token of a session for
-- signing out at the provider.
ALTER TABLE users ADD COLUMN oidc_subject TEXT;
CREATE UNIQUE INDEX users_oidc_subject ON users (oidc_subject) WHERE oidc_subject IS NOT NULL;
ALTER TABLE sessions ADD COLUMN id_token TEXT NOT NULL DEFAULT '';
