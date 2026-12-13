-- Identity providers that an admin manages in the UI. Env providers have no row.
-- user_identities.provider stays a plain text column (no FK).

-- +goose Up
CREATE TYPE auth_provider_kind AS ENUM ('oidc', 'google');

CREATE TABLE auth_providers (
  name              text PRIMARY KEY CHECK (name ~ '^[a-z][a-z0-9_-]{0,31}$'), -- immutable
  kind              auth_provider_kind NOT NULL,                               -- immutable
  display_name      text NOT NULL DEFAULT '',                                  -- '' = default name
  issuer            text,                                                      -- oidc only
  client_id         text NOT NULL,
  client_secret_enc bytea NOT NULL,                                            -- encrypted secret
  scopes            text[] NOT NULL DEFAULT '{openid,email,profile}',          -- oidc only
  trust_email       boolean NOT NULL DEFAULT false,                            -- oidc only
  enabled           boolean NOT NULL DEFAULT true,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'oidc') = (issuer IS NOT NULL)),
  CHECK (kind = 'oidc' OR (trust_email = false))
);

-- +goose Down
DROP TABLE auth_providers;
DROP TYPE auth_provider_kind;
