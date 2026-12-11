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
# edit .env: POSTGRES_PASSWORD, PUBLIC_URL, OAUTH_STATE_SECRET (openssl rand -base64 48)
docker compose up -d --build
```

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

### Google login (optional)

1. In the Google Cloud console, create an OAuth client of type "Web application".
2. Add the authorized redirect URI `${PUBLIC_URL}/auth/google/callback`, for example `https://piggy.example.org/auth/google/callback`.
3. Put the client ID and secret in `.env` as `OAUTH_GOOGLE_CLIENT_ID` and `OAUTH_GOOGLE_CLIENT_SECRET`, then run `docker compose up -d`.
4. Invite the identity of a user: `docker compose exec app /piggybank user link --username you --oauth google:you@example.com`.

### Try the production stack locally

`mise run compose:up` builds the image and starts the stack from `.env.example` on `http://localhost:<port>` (the port is printed). `mise run compose:down` removes it with its data.
