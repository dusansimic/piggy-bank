# syntax=docker/dockerfile:1

# --- web: build the SPA ----------------------------------------------------
# (testdata/ holds JSON cases shared by Go and frontend tests; tsc type-checks the tests too.)
FROM docker.io/library/node:26.15.0-slim AS web
RUN npm install --global pnpm@12.28.0
WORKDIR /src
# Manifests first, so the dependency layer is cached. The e2e package manifest is needed for
# --frozen-lockfile, but the filter below installs only the frontend (no Playwright browsers).
COPY pnpm-workspace.yaml pnpm-lock.yaml ./
COPY frontend/package.json frontend/
COPY e2e/package.json e2e/
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter frontend...
COPY testdata testdata
COPY frontend frontend
RUN pnpm --filter frontend build

# --- go: build the server with the SPA embedded ----------------------------
FROM docker.io/library/golang:1.27.5 AS go
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY backend ./
COPY --from=web /src/frontend/dist/ internal/web/dist/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /piggybank ./cmd/piggybank

# --- final -----------------------------------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=go /piggybank /piggybank
ENV MIGRATE_ON_START=true API_PORT=8080
EXPOSE 8080
ENTRYPOINT ["/piggybank"]
CMD ["serve"]
