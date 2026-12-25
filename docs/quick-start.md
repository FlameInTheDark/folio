# Quick Start

This guide covers deploying Folio with Docker Compose. There are two supported setups:

- **Production deployment** in `deployment/` using published registry images, external S3 storage, real SMTP, and automatic HTTPS. Use this for real installations.
- **Development stack** in the repository root using `docker-compose.yaml`. This builds the app locally and includes development-only services such as Mailpit and bundled RustFS. The root compose file is intentionally kept for development only.

See `deployment/README.md` for the full production reference.

## Contents

1. [Requirements](#requirements)
2. [Production deployment](#production-deployment)
3. [Production configuration](#production-configuration)
4. [Optional production services](#optional-production-services)
5. [Production updates and backups](#production-updates-and-backups)
6. [Development stack](#development-stack)
7. [Create the first account](#create-the-first-account)
8. [Runtime configuration in the admin panel](#runtime-configuration-in-the-admin-panel)
9. [Troubleshooting](#troubleshooting)

---

## Requirements

### Production

- Docker Engine with Docker Compose v2 on a Linux host (or equivalent).
- A domain name pointing at the server.
- Inbound TCP `80` and `443` reachable from the internet for Caddy automatic HTTPS; UDP `443` is optional for HTTP/3.
- An external S3-compatible bucket reachable over HTTPS from both the backend and user browsers.
- A real SMTP server for backend invitations and Kratos account emails.
- Access to `ghcr.io` (run `docker login ghcr.io` if the packages are private).
- Optional external Ollama for AI search/chat.

### Development

- Docker Desktop on Windows/macOS, or Docker Engine + Docker Compose v2 on Linux.
- Git to clone the repository.
- At least 8 GB RAM recommended for the full development stack.
- Optional Ollama on the host for AI search/chat.

---

## Production deployment

The production stack is in `deployment/`. It uses:

- `ghcr.io/flameinthedark/folio-backend:${FOLIO_VERSION}`
- `ghcr.io/flameinthedark/folio-frontend:${FOLIO_VERSION}`
- PostgreSQL, Ory Kratos, OpenSearch, Qdrant, and KeyDB
- Caddy in the frontend container for automatic HTTPS and same-origin routing
- External S3-compatible object storage (TLS required)
- External SMTP

It does not run Mailpit, RustFS, or Collabora by default. Optional overrides exist for self-hosted RustFS and Collabora.

### 1. Prepare configuration

From the repository checkout:

```bash
cd deployment
cp .env.example .env
chmod 600 .env
```

Fill in every required blank value in `deployment/.env`. Use hex/alphanumeric secrets to avoid URL-encoding and Compose interpolation problems, for example:

```bash
openssl rand -hex 32   # database, application, Kratos, and webhook secrets
openssl rand -hex 16   # KRATOS_CIPHER_SECRET: must be exactly 32 characters
```

Key values to set:

```dotenv
FOLIO_VERSION=1.0.0
FOLIO_DOMAIN=folio.example.com
ACME_EMAIL=admin@example.com

POSTGRES_PASSWORD=...
KRATOS_DB_PASSWORD=...
APP_DB_PASSWORD=...
QDRANT_API_KEY=...
KEYDB_PASSWORD=...
OPENSEARCH_ADMIN_PASS=...
APP_ENCRYPTION_KEY=...
KRATOS_WEBHOOK_SECRET=...
KRATOS_COOKIE_SECRET=...
KRATOS_CIPHER_SECRET=...
KRATOS_PAGINATION_SECRET=...

S3_ENDPOINT=https://s3.example.com
S3_ACCESS_KEY=...
S3_SECRET_KEY=...
S3_BUCKET=folio-files
S3_REGION=us-east-1

SMTP_HOST=smtp.example.com
SMTP_PORT=587
SMTP_USERNAME=...
SMTP_PASSWORD=...
SMTP_FROM_ADDRESS=no-reply@example.com
SMTP_FROM_NAME=Folio
KRATOS_SMTP_CONNECTION_URI=smtp://user%40example.com:password@smtp.example.com:587/?disable_starttls=false
```

`FOLIO_DOMAIN` must be a hostname only, without `https://` or a trailing slash. `FOLIO_VERSION` should be an exact published release tag, not `latest`.

Keep `APP_ENCRYPTION_KEY` stable after the first start: it encrypts stored secrets such as AI provider API keys. Use hex/alphanumeric passwords where possible; if a value contains `$`, escape it as `$$` for Docker Compose.

### 2. Prepare external S3

Before starting Folio:

- Create the bucket, for example `folio-files`.
- Use an HTTPS S3-compatible endpoint reachable from the backend container and from user browsers. Presigned upload/download URLs go directly from browsers to S3.
- Grant bucket-scoped permissions: `HeadBucket` plus object `Get`, `Put`, `Delete`, `Copy`, and `Head`. The backend does not require account-wide `ListBuckets` at startup.
- Configure bucket CORS for `https://${FOLIO_DOMAIN}` allowing `GET`, `PUT`, and `HEAD` with signed headers. Adapt `deployment/s3-cors.json.example` and apply it with your S3 provider/CLI.

### 3. Configure SMTP

Folio sends email from two services:

1. **Folio backend** — workspace invitation emails, using `SMTP_*` variables. Port `587` with STARTTLS is recommended.
2. **Ory Kratos** — account verification, password recovery, and other identity emails, using `KRATOS_SMTP_CONNECTION_URI` and `SMTP_FROM_ADDRESS` / `SMTP_FROM_NAME`.

For `KRATOS_SMTP_CONNECTION_URI`, URL-encode the username and password (`@` becomes `%40`, etc.). Use `smtp://...:587/?disable_starttls=false` for STARTTLS or `smtps://` for implicit TLS. `SMTP_FROM_ADDRESS` should be an address your SMTP provider allows you to send from.

### 4. Validate and start

From `deployment/`:

```bash
docker compose config
docker compose pull
docker compose up -d
docker compose ps
docker compose logs -f backend
```

Expected one-shot services:

- `kratos-config` exits after rendering `/etc/config/kratos/kratos.yml` from `deployment/.env` and the Kratos template.
- `kratos-migrate` exits after applying Kratos migrations.
- Folio database migrations run automatically when the backend starts.

Caddy obtains the TLS certificate automatically on first start if DNS and ports `80`/`443` are correct. Open:

```text
https://folio.example.com
```

Only the frontend publishes host ports. PostgreSQL, OpenSearch, Qdrant, KeyDB, Kratos, and the backend stay on the private Compose network.

### 5. Verify

- `https://folio.example.com/api/v1/instance` returns JSON.
- Registration/login emails arrive via your SMTP server.
- Uploading a file completes, and the browser can fetch the S3 presigned URL.
- WebDAV and CalDAV respond at:
  - `https://folio.example.com/dav/`
  - `https://folio.example.com/caldav/`
  - `https://folio.example.com/.well-known/caldav`

---

## Production configuration

### Where configuration lives

| File / place | Controls |
| --- | --- |
| `deployment/.env` | Image version, domain, ACME email, database/cache/search secrets, S3, SMTP, Ollama, WOPI, optional overrides |
| `deployment/docker-compose.yaml` | Production services, networks, volumes, healthchecks |
| `deployment/Caddyfile` | Public HTTPS site, API/Kratos proxy routes, SSE flushing, WebDAV/CalDAV routes, static frontend |
| `deployment/kratos/kratos.yml.template` | Kratos URLs, CORS, registration webhook, secrets, courier sender; rendered at startup |
| `deployment/kratos/identity.schema.json` | Kratos identity traits |
| `deployment/kratos/after-registration.jsonnet` | Registration webhook payload |
| `deployment/postgres/init.sh` | First-start creation of `kratos` and `app` databases/users |
| **Admin panel** | Runtime settings in PostgreSQL: workspace, invitations, storage, AI providers/models, security, Calendar/WebDAV toggles |

### Domain, HTTPS, and Caddy

`deployment/Caddyfile` uses `{$FOLIO_DOMAIN}` and `{$ACME_EMAIL}`. Caddy automatically redirects HTTP to HTTPS and obtains certificates. The frontend image supplies `/srv` static files; the deployment compose file mounts the production `Caddyfile` and persists `/data` and `/config` for certificates.

If an external load balancer terminates TLS, forward it to the frontend container's HTTP port and adjust `deployment/Caddyfile` accordingly. For the default setup, keep DNS pointing at the server and ports `80`/`443` open.

`PUBLIC_BASE_URL` and Kratos public URLs are both derived from `FOLIO_DOMAIN`; keep them consistent with the browser URL.

### Kratos production config

The `kratos-config` one-shot service renders `deployment/kratos/kratos.yml.template` with `envsubst` from the deployment environment and writes it to the `kratos_config` volume. `kratos-migrate` and `kratos` mount that volume read-only. `kratos` runs without the development `--dev` flag.

Kratos URLs all use `https://${FOLIO_DOMAIN}`. Its registration webhook calls `http://backend:8080/internal/kratos/after-registration` internally and uses the same `KRATOS_WEBHOOK_SECRET` as the backend.

If you change Kratos-related `.env` values, re-render and recreate:

```bash
docker compose up -d --force-recreate kratos-config kratos
```

### Database password changes

`POSTGRES_PASSWORD`, `KRATOS_DB_PASSWORD`, and `APP_DB_PASSWORD` are used by `postgres/init.sh` only when the PostgreSQL volume is initialized for the first time. Changing them later does not update existing database roles. Update them in PostgreSQL or recreate the volume only during initial setup.

### AI / Ollama

AI is external to the production compose stack. By default the backend uses `OLLAMA_HOST=http://host.docker.internal:11434`; the compose file maps the host gateway on Linux. Change `OLLAMA_HOST` if Ollama runs elsewhere.

Keep `QDRANT_EMBEDDING_DIMENSIONS` and `OLLAMA_EMBEDDING_DIMENSIONS` consistent. Changing embedding dimensions requires re-indexing and usually a new Qdrant collection.

---

## Optional production services

### Self-hosted RustFS (optional)

External S3 is recommended for production. For a single-host setup with a separate HTTPS reverse proxy/domain, start the optional override:

```bash
docker compose -f docker-compose.yaml -f docker-compose.rustfs.yaml \
  --profile bundled-s3 up -d
```

RustFS binds to `127.0.0.1:9000` by default and uses `S3_ACCESS_KEY`/`S3_SECRET_KEY`. Put an HTTPS reverse proxy on a separate domain in front of it, set `S3_ENDPOINT` to that public HTTPS URL, create the bucket, and configure CORS. Do not expose the console port publicly; the default production override disables the RustFS web console.

### Collabora office editor (optional)

Collabora is not included by default. Start the optional override:

```bash
docker compose -f docker-compose.yaml -f docker-compose.office.yaml up -d
```

Configure `.env`:

```dotenv
WOPI_EDITOR_INTERNAL_URL=http://collabora:9980
WOPI_EDITOR_PUBLIC_URL=https://collabora.example.com
WOPI_BASE_URL=http://backend:8080
WOPI_TOKEN_SECRET=replace-with-a-long-random-value
WOPI_TOKEN_TTL_SECONDS=3600
```

The override binds Collabora to `127.0.0.1:9980`; put an HTTPS reverse proxy on a separate domain in front of it and set `WOPI_EDITOR_PUBLIC_URL` to that public URL. Recreate the backend after changing `WOPI_*` values.

---

## Production updates and backups

### Update Folio

1. Back up PostgreSQL, external S3 data, and `deployment/.env`.
2. Change `FOLIO_VERSION` in `deployment/.env` to the new release tag.
3. From `deployment/`:

```bash
docker compose pull
docker compose up -d
```

Images are never built on the production host. Backend migrations run automatically on startup; back up first.

### Backup

Back up:

- PostgreSQL (`pgdata` volume) via `pg_dump`/`pg_dumpall` or a volume-aware backup.
- External S3 bucket via provider versioning/lifecycle/backup policy.
- `deployment/.env` and any external secrets/CORS configuration.

Project volumes are prefixed with `folio-prod_` by default:

| Volume | Contents |
| --- | --- |
| `pgdata` | PostgreSQL databases |
| `qdrant_data` | Vector index (rebuildable by re-indexing) |
| `opensearch_data` | Full-text index (rebuildable by re-indexing) |
| `keydb_data` | Queue state |
| `kratos_config` | Rendered Kratos configuration |
| `caddy_data` / `caddy_config` | TLS certificates and Caddy state |

---

## Development stack

The repository root `docker-compose.yaml` is for local development only and is unchanged by the production deployment setup.

It starts:

- Folio backend built from the local Dockerfile and web frontend via Caddy
- PostgreSQL
- Ory Kratos + Mailpit (development email catcher)
- RustFS (bundled S3-compatible storage)
- OpenSearch, Qdrant, KeyDB
- Collabora (optional editor config)

### 1. Create development `.env`

From the repository root:

```bash
cp .env.example .env
```

Set at least:

```dotenv
POSTGRES_PASSWORD=replace-with-a-long-random-value
KRATOS_DB_PASSWORD=replace-with-a-long-random-value
APP_DB_PASSWORD=replace-with-a-long-random-value
QDRANT_API_KEY=replace-with-a-long-random-value
RUSTFS_ACCESS_KEY=rustfsadmin
RUSTFS_SECRET_KEY=replace-with-a-long-random-value
OPENSEARCH_ADMIN_PASS=replace-with-a-long-random-value
KEYDB_PASSWORD=replace-with-a-long-random-value
APP_ENCRYPTION_KEY=replace-with-a-long-random-value
PUBLIC_BASE_URL=http://localhost:3000
```

### 2. Start

```bash
docker compose up -d --build
```

Check startup:

```bash
docker compose ps
docker compose logs -f backend
```

`kratos-migrate` and `volume-permission-helper` exit after setup; this is expected. Open:

```text
http://localhost:3000
```

Development addresses:

| Address | Purpose |
| --- | --- |
| `http://localhost:3000` | Folio web app / API |
| `http://localhost:3000/dav/` | WebDAV |
| `http://localhost:3000/caldav/` | CalDAV |
| `http://localhost:8025` | Mailpit email catcher |
| `http://localhost:9980` | Collabora (when enabled) |

With development defaults, verification emails go to Mailpit instead of a real inbox.

### 3. Development SMTP, Ollama, and office editor

- Dev SMTP defaults to Mailpit (`SMTP_HOST=mailpit`, port `1025`, `KRATOS_SMTP_CONNECTION_URI=smtp://mailpit:1025/?disable_starttls=true`). To test real email, set the same SMTP variables described in the production section and edit `kratos/kratos.yml` sender settings if needed.
- Dev AI uses Ollama on the host via `host.docker.internal:11434`; set `OLLAMA_HOST`/models in `.env` or Admin panel → AI.
- Dev office editor: set `WOPI_EDITOR_INTERNAL_URL=http://collabora:9980`, `WOPI_EDITOR_PUBLIC_URL=http://localhost:9980`, `WOPI_BASE_URL=http://backend:8080`, and `WOPI_TOKEN_SECRET=...` in `.env`, then `docker compose up -d backend proxy`.

### 4. Development data and reset

Development volumes:

| Volume | Contains |
| --- | --- |
| `folio_pgdata` | PostgreSQL |
| `folio_rustfs_data` | Uploaded file blobs |
| `folio_qdrant` | AI embeddings |
| `folio_opensearch_data` | Full-text index |
| `folio_keydb_data` | Queue state |

Useful commands:

```bash
docker compose stop          # stop, keep containers and data
docker compose down          # remove containers and networks, keep volumes
docker compose down -v       # DESTRUCTIVE: also delete all data volumes
```

`down -v` permanently deletes all local data. The development compose file and `.env.example` remain the development defaults; production uses `deployment/`.

---

## Create the first account

Open your deployment URL and choose **Create account** and register.

- The first registered account automatically becomes a system administrator and gets access to **Admin panel**.
- In production, registration emails use your configured SMTP server.
- In the development stack, emails are caught by Mailpit at `http://localhost:8025`.

---

## Runtime configuration in the admin panel

Some settings are stored in PostgreSQL and configured from the web UI rather than `.env`. Sign in as administrator and open **Admin panel**:

- **General** — workspace name, contact email, invitation-only registration, Calendar and WebDAV toggles.
- **Members** — invitations, admin roles, expiry, disable/reactivate accounts, revoke sessions.
- **Storage** — per-member quota, maximum upload size, Trash retention days, versioning.
- **AI** — provider servers, models, indexing rules, re-indexing, media limits, retrieval thresholds.
- **Security** — two-step verification (TOTP), session lifetime, activity log retention.
- **Activity** — admin audit events.

Personal settings such as avatar, timezone, password, MFA, and device passwords are under **Settings**.

---

## Troubleshooting

### TLS certificate not issued (production)

- Confirm DNS points at the host.
- Confirm inbound TCP `80` and `443` are reachable from the internet.
- Check `docker compose logs frontend`.

### Backend cannot reach S3 (production)

- Check `docker compose logs backend`.
- Confirm the bucket exists and `S3_ENDPOINT` is HTTPS and reachable inside the backend container.
- Confirm credentials allow `HeadBucket` and object operations.
- Check bucket CORS if browser uploads/downloads fail while backend logs are clean.

### Kratos emails or login redirects fail

- Confirm `FOLIO_DOMAIN` matches the browser URL.
- Confirm `KRATOS_SMTP_CONNECTION_URI` credentials are URL-encoded.
- Confirm `KRATOS_WEBHOOK_SECRET` matches backend configuration.
- After changing Kratos env values, run `docker compose up -d --force-recreate kratos-config kratos`.
- Check `docker compose logs kratos`.

### Development `.env` changes are not applied

Environment variables are read when containers are created. Use `docker compose up -d backend kratos`; a plain `restart` does not reload changed environment variables.

### Development database authentication fails after changing passwords

PostgreSQL only runs `postgres/init.sh` on a fresh volume. Update database roles manually, or on a development install recreate volumes with `docker compose down -v` (destructive).

### Complete reset of a development installation

```bash
docker compose down -v
docker compose up -d --build
```

This deletes local development containers, networks, and data volumes. You will need to create the first account again.
