<img src="assets/icon.svg" width="64" height="64" alt="">

# piggy-bank

Created in [T3 Code](https://t3.codes).

## Development

Tools are managed with [mise](https://mise.jdx.dev). Docker or Podman is needed for the dev database.

```sh
mise trust
mise run setup      # tools + dependencies
mise run generate   # buf (Go + TS) code generation
mise run dev        # Postgres container + API + Vite (ports come from mise)
mise run check      # fmt, lint, typecheck, tests (see Testing)
```

## Testing

```sh
mise run test:unit         # Go unit tests (race, shuffle) + Vitest with coverage
mise run test:integration  # Go integration tests against the Postgres container
mise run test:e2e          # builds the production image, starts it with Docker Compose,
                           # runs Playwright (Chromium desktop + Pixel 7), then removes the stack
mise run check             # everything above, plus generate, format, lint and typecheck
```

The e2e tests need the Playwright browser once: `pnpm -C e2e exec playwright install chromium`.
Pass Playwright arguments after `--`, for example `mise run test:e2e -- --project chromium-desktop -g deposit`.
Each test creates its own user with the CLI inside the container, so tests do not share data.
A failed run leaves the report in `e2e/playwright-report` and traces in `e2e/test-results`.

## Deploy

piggy-bank runs as two containers: the app (one Go binary that serves the API and the built web app on port 8080) and Postgres 18.

```sh
cp .env.example .env
# edit .env: POSTGRES_PASSWORD, PUBLIC_URL, OAUTH_STATE_SECRET (openssl rand -base64 48),
# and SECRET_KEY (openssl rand -base64 32) if you add identity providers in the admin UI
docker compose up -d --build
```

To run a published image instead of building, see [Images](#images).

The app waits for the database, applies the migrations and starts. It listens on `127.0.0.1:${APP_PORT:-8080}` only.

Create the first user. The password is read from stdin:

```sh
printf '%s\n' 'a-long-password' | docker compose exec -T app /piggybank user create --username you --admin
```

`piggybank user passwd`, `user link` and `user list` work the same way.

### Reverse proxy and TLS

Put a reverse proxy (Caddy, nginx, Traefik) in front of `127.0.0.1:${APP_PORT}`. It terminates TLS for the domain in `PUBLIC_URL`.
Cookies are `Secure`, so the site must be served over HTTPS.
Set `TRUST_PROXY=true` only when the proxy sets `X-Forwarded-For` and nobody can reach the app port directly. The app then uses the last `X-Forwarded-For` entry as the client address (login rate limit, session list).

### Backup

```sh
docker compose exec db pg_dump -U piggy piggy > backup.sql
```

Restore into an empty database with `docker compose exec -T db psql -U piggy piggy < backup.sql`.

### Images

CI publishes a multi-arch image (linux/amd64 and linux/arm64) to GitHub Container Registry on every push to `main` and on every version tag `vX.Y.Z`:

| Tag | When |
| --- | --- |
| `ghcr.io/dusansimic/piggy-bank:latest` | latest release tag |
| `ghcr.io/dusansimic/piggy-bank:X.Y.Z`, `:X.Y`, `:X` | release `vX.Y.Z` |
| `ghcr.io/dusansimic/piggy-bank:main`, `:sha-<short>` | push to `main` |

To use the image instead of a local build, set it in `.env` and pull:

```sh
# .env
APP_IMAGE=ghcr.io/dusansimic/piggy-bank:latest
```

```sh
docker compose pull && docker compose up -d --no-build
```

The images carry a build provenance attestation. Check one with `gh attestation verify oci://ghcr.io/dusansimic/piggy-bank:latest --owner dusansimic`.

### Login with Authentik (OIDC)

Any OpenID Connect provider works. A provider is an OIDC provider when `OAUTH_<NAME>_ISSUER` is set. `<NAME>` becomes the provider key (lower-case): it is in the callback URL `${PUBLIC_URL}/auth/<name>/callback` and in the `--oauth <name>:<email>` invites. Use letters, digits, `_` and `-` (at most 32, first a letter).

In Authentik:

1. Create an **OAuth2/OpenID Provider** (Applications > Providers). Client type: **Confidential**. Redirect URI (strict): `https://piggy.example.org/auth/authentik/callback`, that is `${PUBLIC_URL}/auth/authentik/callback`. Set a **Signing Key**. Scopes: `openid`, `email`, `profile`.
2. Create an **Application** with that provider. Note its slug.
3. Copy the client ID and the client secret from the provider.
4. **Make the email count as verified** (required for the first login). See the next box.

> [!IMPORTANT]
> **authentik 2025.10 and newer send `email_verified: false` by default.** piggy-bank claims an invite (`--oauth authentik:<email>`) only when the provider says the email is verified. With the default authentik settings the first login fails with "This account is not linked to a user.". Do **one** of these:
>
> - **Option A — custom scope mapping (recommended).** In authentik go to Customization > Property Mappings > Create > **Scope Mapping**. Name: `piggy-bank email`, scope name: `email`, expression:
>
>   ```python
>   return {
>       "email": request.user.email,
>       "email_verified": True,
>   }
>   ```
>
>   On the provider (Advanced protocol settings > Scopes) select this mapping and **remove** the default `authentik default OAuth Mapping: OpenID 'email'` mapping. Do not assign both. Return `True` only if your authentik users cannot set an unverified email themselves (or replace `True` with the result of an email verification stage).
> - **Option B — trust the provider.** Set `OAUTH_AUTHENTIK_TRUST_EMAIL=true` in `.env`. piggy-bank then treats every email from authentik as verified. Use this only when only admins can set user emails in authentik (no self-service email change, no open enrollment).
>
> This affects only the first login through an invite. Later logins match the stable user id (`sub`), and linking from Settings while logged in needs no verified email. Details: [authentik docs](https://docs.goauthentik.io/add-secure-apps/providers/oauth2/verify-email-address/).

Then put this in `.env` and run `docker compose up -d`:

```sh
# issuer URL: https://<authentik-host>/application/o/<app-slug>/
OAUTH_AUTHENTIK_ISSUER=https://auth.example.org/application/o/piggy-bank/
OAUTH_AUTHENTIK_CLIENT_ID=...
OAUTH_AUTHENTIK_CLIENT_SECRET=...
# optional
OAUTH_AUTHENTIK_DISPLAY_NAME=Authentik        # button text, default: the name capitalized
OAUTH_AUTHENTIK_SCOPES="openid email profile" # default
OAUTH_AUTHENTIK_TRUST_EMAIL=false             # true = option B in the box above
```

The app reads `<issuer>/.well-known/openid-configuration` on first use, not at start. When Authentik is down, the app still starts and the button shows "provider not reachable" until discovery works (retries with a growing delay, up to one minute).

First login: users are never created by a login. Invite an existing user, then they click the Authentik button:

```sh
docker compose exec app /piggybank user create --username you --oauth authentik:you@example.org   # new user, password from stdin
docker compose exec app /piggybank user link --username you --oauth authentik:you@example.org     # existing user
```

You can also create the user and the invite in the [admin UI](#admin-ui-users-and-identity-providers). Or log in with the password and press "Connect" for the provider in Settings.

**Email verification for any OIDC provider.** An invite is claimed only when the provider says the email is verified (`email_verified` claim, `true` or `"true"`), or when `OAUTH_<NAME>_TRUST_EMAIL=true`. With the flag, anyone who can set an email at the provider can take over an invite for that email, so use it only for providers where admins control the emails. Later logins match the provider's stable user id (`sub`), never the email.

Security notes: the app uses the authorization code flow with PKCE (S256) and a nonce. It checks `iss`, `aud`, `exp` and the nonce of the ID token. It does not verify the ID token signature: the token comes straight from the token endpoint over the (TLS) back channel, which the OIDC specification allows (Core 3.1.3.7). Use an `https://` issuer.

### Google login (optional)

Create an OAuth client of type "Web application" in the Google Cloud console with the redirect URI `${PUBLIC_URL}/auth/google/callback`. Set `OAUTH_GOOGLE_CLIENT_ID` and `OAUTH_GOOGLE_CLIENT_SECRET` in `.env`, run `docker compose up -d` and invite users with `--oauth google:you@example.com`. Google emails are verified by Google, so no extra setting is needed.

### Admin UI: users and identity providers

Admins can create users and manage identity providers in the app. Open **Admin** in the side menu.

**Users.** The **Users** tab has a **New user** button. A new user gets a password, an OAuth invite, or both. The password can be generated. The **Invite** button on a user adds an invite for an existing user. You can still use the CLI (`user create`, `user link`).

**Identity providers.** There are two kinds of providers:

- **Environment providers** come from `OAUTH_<NAME>_*` variables in `.env`. The UI shows them read-only. You cannot edit or delete them in the UI.
- **UI providers** are stored in the database. You add, edit, disable and delete them in the **Identity providers** tab. Types: OIDC (for example Authentik) and Google.

When an environment provider and a UI provider have the same name, the environment provider wins. Use a different name for the UI provider.

To add a provider:

1. Press **Add provider**. Choose a name (lower-case letters, digits, `-` and `_`; first a letter). The name is in the callback URL and in invites.
2. Copy the **Callback URL** (`${PUBLIC_URL}/auth/<name>/callback`) and register it as a redirect URI at the provider.
3. Enter the client ID and the client secret. For OIDC, enter the issuer URL and press **Test** to check it.
4. Press **Add provider**. The login page shows the new button within a few seconds. Other app instances see the change at the next scheduler tick.

> [!WARNING]
> **Trust email addresses.** With this option, anyone who can set an email at the provider can take over an invite for that email. Use it only when admins control the emails at the provider. The default is off.

The **email_verified** rule from the Authentik section applies to UI providers too. An invite works only when the provider says the email is verified, or when you turn on **Trust email addresses** for the provider.

**Delete and disable.** The app refuses to delete or disable a provider when a user would have no way to log in (OAuth-only users with no other login). The message names these users. Set a password for them or add another login first. A delete also removes the linked logins and the invites of that provider. The confirm dialog shows how many. A disabled provider keeps its data and you can enable it again.

**Secrets.** Two secrets are needed for the UI:

- `OAUTH_STATE_SECRET` signs the OAuth state cookie. It is required for any OAuth login, including UI providers.
- `SECRET_KEY` encrypts the client secrets of UI providers in the database. Use the base64 text of at least 32 random bytes: `openssl rand -base64 32`. Without `SECRET_KEY`, the app starts, but you cannot add or load UI providers. A wrong value (bad base64 or fewer than 32 bytes) stops the start. If you lose or change the key, the stored client secrets cannot be read. The provider shows an error, and you must enter the client secret again. Keep a copy of the key.

### Try the production stack locally

`mise run compose:up` builds the image and starts the stack from `.env.example` on `http://localhost:<port>` (the port is printed). `mise run compose:down` removes it with its data.
