# Quick Start

This guide covers **deploying Folio with Docker Compose** and changing common configuration such as your domain, SMTP server, AI models, and office editor.

## Contents

1. [Requirements](#requirements)
2. [Deploy with Docker Compose](#deploy-with-docker-compose)
3. [Create the first account](#create-the-first-account)
4. [Where configuration lives](#where-configuration-lives)
5. [Configure `.env`](#configure-env)
6. [Configure your own SMTP server](#configure-your-own-smtp-server)
7. [Configure a domain and HTTPS](#configure-a-domain-and-https)
8. [Configure Ollama and AI models](#configure-ollama-and-ai-models)
9. [Enable the office editor](#enable-the-office-editor)
10. [Configure external S3 storage](#configure-external-s3-storage)
11. [Runtime configuration in the admin panel](#runtime-configuration-in-the-admin-panel)
12. [Update, stop, and back up](#update-stop-and-back-up)
13. [Troubleshooting configuration](#troubleshooting-configuration)

---

## Requirements

- **Docker Desktop** on Windows or macOS, or **Docker Engine + Docker Compose v2** on Linux.
- **Git** to clone the repository.
- At least **8 GB of RAM** recommended for the full development stack.
- An **SMTP server** for production email delivery (for local development, Mailpit is included).
- **Ollama** on the host if you want AI search and chat.
- A reverse proxy with TLS in production.

The bundled `docker-compose.yaml` starts:

- Folio backend (API + WebDAV/CalDAV)
- Folio web frontend via Caddy
- PostgreSQL
- Ory Kratos (authentication) and Mailpit (development email catcher)
- RustFS (S3-compatible file storage)
- OpenSearch (full-text search)
- Qdrant (vector search for AI)
- KeyDB (background queues)
- Collabora (optional office document editor)

---

## Deploy with Docker Compose

### 1. Clone the repository

```bash
git clone https://github.com/FlameInTheDark/folio.git
cd folio
```

### 2. Create `.env`

Linux / macOS:

```bash
cp .env.example .env
```

Windows PowerShell:

```powershell
Copy-Item .env.example .env
```

Open `.env` and replace the required placeholder values with long random secrets:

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

Use **alphanumeric** passwords to avoid URL-encoding issues in database connection strings. Keep `APP_ENCRYPTION_KEY` stable after first start — it encrypts stored secrets such as AI provider API keys.

### 3. Start the stack

```bash
docker compose up -d --build
```

The first build downloads images and compiles the backend and frontend. Check startup:

```bash
docker compose ps
docker compose logs -f backend
```

`kratos-migrate` and `volume-permission-helper` exit after completing their setup; this is expected. When the backend is ready, open:

```text
http://localhost:3000
```

Database migrations run automatically when the backend starts.

### 4. Check the default local addresses

| Address | Purpose |
| --- | --- |
| `http://localhost:3000` | Folio web app / API |
| `http://localhost:3000/dav/` | WebDAV (when enabled) |
| `http://localhost:3000/caldav/` | CalDAV (when enabled) |
| `http://localhost:3000/.well-known/caldav` | CalDAV discovery |
| `http://localhost:8025` | Mailpit — catches all local development email |
| `http://localhost:9980` | Collabora editor (when enabled) |

---

## Create the first account

Open `http://localhost:3000`, choose **Create account**, and register.

- With the default development configuration, verification emails are delivered to **Mailpit** at `http://localhost:8025`, not to a real inbox.
- The **first registered account automatically becomes a system administrator** and gets access to **Admin panel**.
- If you configure your own SMTP server (see below), verification and invitation emails will go to real inboxes instead.

---

## Where configuration lives

| File / place | What it controls |
| --- | --- |
| `.env` | Docker Compose inputs: database passwords, public URL, SMTP, Ollama, S3, WOPI, encryption key, webhook secret |
| `docker-compose.yaml` | Services, ports, container environment mappings, volumes |
| `kratos/kratos.yml` | Public auth URLs, allowed browser origins, Kratos secrets, courier sender address |
| **Admin panel** in the app | Runtime settings stored in PostgreSQL: workspace, invitation policy, feature toggles, quotas, AI provider/models, security |
| `config.yml` | Alternative config file for running the backend directly without Docker Compose (ignored by Git) |

Docker Compose reads `.env` and passes those values into the backend and Kratos containers. After changing `.env`, recreate affected containers with `docker compose up -d` — `docker compose restart` does **not** reload changed environment variables.

---

## Configure `.env`

### Core variables

| Variable | Default | Description |
| --- | --- | --- |
| `POSTGRES_PASSWORD` | — | PostgreSQL superuser password |
| `KRATOS_DB_PASSWORD` | — | Password for the `kratos` database user |
| `APP_DB_PASSWORD` | — | Password for the `app` database user |
| `QDRANT_API_KEY` | — | Qdrant API key |
| `OPENSEARCH_ADMIN_PASS` | — | Initial OpenSearch admin password |
| `KEYDB_PASSWORD` | `change_me_keydb` | KeyDB password |
| `RUSTFS_ACCESS_KEY` | `rustfsadmin` | Bundled S3 storage access key |
| `RUSTFS_SECRET_KEY` | `rustfsadmin` | Bundled S3 storage secret key |
| `APP_ENCRYPTION_KEY` | placeholder | Encrypts stored secrets (AI API keys, etc.) |
| `PUBLIC_BASE_URL` | `http://localhost:3000` | Public URL used in invitation links |
| `SERVER_CORS_ORIGIN` | `http://localhost:3000,http://storage.localhost:9000` | Comma-separated allowed browser origins |
| `KRATOS_ADMIN_URL` | `http://kratos:4434` | Kratos admin URL used by the backend |
| `KRATOS_WEBHOOK_SECRET` | dev placeholder | Must match the registration webhook secret in `kratos/kratos.yml` |
| `WEBDAV_ADDRESS` | `:8081` | Internal WebDAV/CalDAV listener address |

### Keeping values consistent

When changing a password in `.env`, change the matching value everywhere it is used:

- `POSTGRES_PASSWORD` is only used when PostgreSQL initializes a fresh data volume.
- `RUSTFS_ACCESS_KEY` / `RUSTFS_SECRET_KEY` are used by both RustFS and the backend (unless you override `S3_ACCESS_KEY` / `S3_SECRET_KEY`).
- `KRATOS_DB_PASSWORD` is used by Kratos and `kratos-migrate`.
- `KRATOS_WEBHOOK_SECRET` must stay identical to the `hook: web_hook` value in `kratos/kratos.yml`.

If you change database passwords **after** the Postgres volume was created, the existing database keeps the old passwords. For a development reset, see [Troubleshooting configuration](#troubleshooting-configuration).

Apply `.env` changes:

```bash
docker compose up -d
```

---

## Configure your own SMTP server

Folio sends email from **two services**:

1. **Folio backend** — workspace invitation emails.
2. **Ory Kratos** — account verification, password recovery, and other identity emails.

Configure both so all account and invitation emails use your real SMTP server instead of the development Mailpit container.

### 1. Add SMTP settings to `.env`

Use port **587 with STARTTLS** (recommended). The backend SMTP client supports STARTTLS and optional username/password authentication; implicit TLS on port 465 is not supported for backend invitations.

```dotenv
# Folio backend — workspace invitations
SMTP_HOST=smtp.example.com
SMTP_PORT=587
SMTP_USERNAME=folio@example.com
SMTP_PASSWORD=replace-with-your-smtp-password
SMTP_FROM_ADDRESS=no-reply@example.com
SMTP_FROM_NAME=Folio

# Ory Kratos — account verification and recovery emails
KRATOS_SMTP_CONNECTION_URI=smtp://folio%40example.com:replace-with-your-smtp-password@smtp.example.com:587/?disable_starttls=false
```

Notes:

- In `KRATOS_SMTP_CONNECTION_URI`, **URL-encode** the username and password. For example, `@` becomes `%40`, and many special characters must be percent-encoded. Using an app-specific password without special characters avoids most issues.
- If your Kratos courier uses implicit TLS on port 465, use `smtps://...` for `KRATOS_SMTP_CONNECTION_URI`; backend invitations should still use port 587 with STARTTLS.
- `SMTP_FROM_ADDRESS` should be an address your SMTP provider allows you to send from.

### 2. Set the Kratos sender address

Edit `kratos/kratos.yml` so the courier sender matches your domain:

```yaml
courier:
  smtp:
    from_address: no-reply@example.com
    from_name: Folio
```

### 3. Recreate the services

```bash
docker compose up -d backend kratos
```

Changing `.env` requires recreating containers; a simple `restart` will not pick up the new values.

### 4. Verify

Trigger an invitation from **Admin panel → Members** or register a new user, then check:

```bash
docker compose logs backend
docker compose logs kratos
```

If sending fails, backend logs show a warning for invitation delivery and Kratos logs show courier errors.

### Local development defaults

If you leave the SMTP variables unset, the stack uses Mailpit:

```text
SMTP_HOST=mailpit
SMTP_PORT=1025
KRATOS_SMTP_CONNECTION_URI=smtp://mailpit:1025/?disable_starttls=true
```

Mailpit's web UI is available at `http://localhost:8025`. If you switch to a real SMTP server, don't expose Mailpit's port publicly.

---

## Configure a domain and HTTPS

For production, run Folio behind a reverse proxy with TLS and update the public URLs everywhere they appear.

### 1. Update `.env`

```dotenv
PUBLIC_BASE_URL=https://folio.example.com
SERVER_CORS_ORIGIN=https://folio.example.com,https://storage.example.com
```

### 2. Update `kratos/kratos.yml`

Replace the development `http://localhost:3000` values with your public HTTPS URL:

- `serve.public.base_url`
- `serve.public.cors.allowed_origins`
- `selfservice.default_browser_return_url`
- `selfservice.allowed_return_urls`
- every self-service `ui_url` (`error`, `settings`, `recovery`, `verification`, `logout`, `login`, `registration`)
- `selfservice.flows.logout.after.default_browser_return_url`

Keep Kratos served under the same public origin as Folio so cookies and redirects work.

### 3. Secure Kratos secrets

In `kratos/kratos.yml`, replace the development secrets:

```yaml
secrets:
  cookie:
    - "replace-with-a-long-random-secret"
  cipher:
    - "32-character-long-secret-here!!!"   # must be exactly 32 characters
  pagination:
    - "replace-with-a-long-random-secret"
```

Also update the webhook secret in the registration hook and set the same value in `.env`:

```dotenv
KRATOS_WEBHOOK_SECRET=your-new-webhook-secret
```

### 4. Reverse proxy and ports

Terminate HTTPS at your reverse proxy and forward to the Folio proxy container on port `3000`. In production, avoid publishing internal ports for PostgreSQL, OpenSearch, Qdrant, KeyDB, RustFS, Mailpit, Collabora, and the backend API.

If you change `PUBLIC_BASE_URL`, `SERVER_CORS_ORIGIN`, or `KRATOS_WEBHOOK_SECRET`:

```bash
docker compose up -d backend kratos
```

---

## Configure Ollama and AI models

AI search and chat run through an Ollama server. The backend reaches the host machine via `host.docker.internal`.

### Option A — configure defaults in `.env`

```dotenv
OLLAMA_HOST=http://host.docker.internal:11434
OLLAMA_TEXT_MODEL=gemma4:e4b
OLLAMA_EMBEDDING=embeddinggemma-2:latest
OLLAMA_EMBEDDING_DIMENSIONS=768
OLLAMA_MAX_CONCURRENT=1
OLLAMA_CHAT_MAX_CONCURRENT=1
OLLAMA_TIMEOUT_SECONDS=180
```

Pull the models on the host:

```bash
ollama pull gemma4:e4b
ollama pull embeddinggemma-2:latest
```

Recreate the backend:

```bash
docker compose up -d backend
```

If `OLLAMA_EMBEDDING_DIMENSIONS` changes, keep it consistent with the embedding model and Qdrant collection dimensions; existing files need to be re-indexed, and a fresh Qdrant collection may be needed if the vector size changed.

### Option B — configure in the admin panel

After signing in as an administrator, open **Admin panel → AI**:

- Toggle **AI search and chat**.
- Add or edit Ollama servers with **Add a server** and **Test connection**.
- Choose the **Chat** model and the **File search** (embedding) model.
- Change indexing, media processing, descriptions, and retrieval thresholds.
- Use **Index all files again** after changing embedding settings.

AI provider settings and selected models are stored in the database. Prefer configuring them in the admin panel when Folio is already running; use `.env` mainly for initial defaults and the Ollama address.

---

## Enable the office editor

Collabora is included in `docker-compose.yaml`, but WOPI integration is disabled by default.

Add these values to `.env`:

```dotenv
WOPI_EDITOR_INTERNAL_URL=http://collabora:9980
WOPI_EDITOR_PUBLIC_URL=http://localhost:9980
WOPI_BASE_URL=http://backend:8080
WOPI_TOKEN_SECRET=replace-with-a-long-random-value
WOPI_TOKEN_TTL_SECONDS=3600
```

Apply the change:

```bash
docker compose up -d --build backend proxy
```

For production, set `WOPI_EDITOR_PUBLIC_URL` to the HTTPS URL your browser uses to reach Collabora, and make sure Collabora and the backend can reach each other. Check backend logs for `office editor enabled`.

---

## Configure external S3 storage

The bundled RustFS container is the default S3-compatible storage. To use an external S3-compatible service, set these in `.env`:

```dotenv
S3_ENDPOINT=https://s3.example.com
S3_ACCESS_KEY=your-access-key
S3_SECRET_KEY=your-secret-key
S3_BUCKET=folio-files
S3_REGION=us-east-1
```

Recreate the backend after changing storage:

```bash
docker compose up -d backend
```

The `S3_ENDPOINT` must be reachable from both the backend container (for uploads/downloads) and the user's browser (for previews/downloads). Configure the bucket's CORS policy to allow your Folio origin. Existing files in the bundled RustFS volume do not migrate automatically to the new bucket.

---

## Runtime configuration in the admin panel

Some settings are stored in PostgreSQL and configured from the web UI rather than `.env`. Sign in as an administrator and open **Admin panel**:

- **General** — workspace name, contact email, invitation-only registration, Calendar and Network drives (WebDAV) toggles.
- **Members** — invite users, choose admin roles, expiry, disable/reactivate accounts, revoke sessions.
- **Storage** — per-member quota, maximum upload size, Trash retention days, versioning.
- **AI** — provider server, models, indexing rules, re-indexing, media limits, retrieval thresholds.
- **Security** — require two-step verification (TOTP), session lifetime, activity log retention.
- **Activity** — review admin audit events.

Personal settings such as avatar, timezone, password, MFA, and device passwords are configured by each user under **Settings**.

---

## Update, stop, and back up

### Update Folio

```bash
git pull
docker compose up -d --build
```

### Useful Makefile targets

```bash
make restart-backend    # rebuild and restart the backend container
make restart-frontend   # rebuild and restart the frontend (proxy) container
make help
```

### Stop or remove containers

```bash
docker compose stop          # stop, keep containers and data
docker compose down          # remove containers and networks, keep volumes
docker compose down -v       # DESTRUCTIVE: also delete all data volumes
```

### Data volumes

| Volume | Contains |
| --- | --- |
| `folio_pgdata` | PostgreSQL databases (users, nodes, settings, calendar, chat history) |
| `folio_rustfs_data` | Uploaded file blobs |
| `folio_qdrant` | AI embeddings |
| `folio_opensearch_data` | Full-text search index |
| `folio_keydb_data` | Background queue state |

Back up at least PostgreSQL and the object storage volume (or configure external S3 backups), along with `.env`, `kratos/kratos.yml`, and `APP_ENCRYPTION_KEY`. Search and vector indexes can be rebuilt from files.

---

## Troubleshooting configuration

### My `.env` changes are not applied

Environment variables are read when containers are created. Use:

```bash
docker compose up -d backend kratos
```

Do not rely on `docker compose restart` after changing `.env`.

### Database authentication fails after changing passwords

PostgreSQL only runs `postgres/init.sh` on a fresh volume. If you changed `POSTGRES_PASSWORD`, `KRATOS_DB_PASSWORD`, or `APP_DB_PASSWORD` after first boot, either update the existing database roles to match or, on a development install only, recreate volumes:

```bash
docker compose down -v
docker compose up -d --build
```

**Warning:** `down -v` permanently deletes all local data.

### SMTP emails are not arriving

1. Check `docker compose logs backend kratos`.
2. Confirm `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, and `SMTP_PASSWORD` are set and the backend container was recreated.
3. Use port `587` with STARTTLS for backend invitations.
4. Check that the username and password in `KRATOS_SMTP_CONNECTION_URI` are URL-encoded.
5. Verify `SMTP_FROM_ADDRESS` and `courier.smtp.from_address` are allowed by your SMTP provider.
6. Remember that with the default Mailpit configuration, emails never leave the local stack and appear at `http://localhost:8025`.

### AI is unavailable after changing Ollama settings

1. Confirm Ollama is reachable on the host: `curl http://localhost:11434/api/tags`.
2. Confirm the configured models exist: `ollama list`.
3. Inside Docker, the host is `host.docker.internal`; if Ollama runs in another container, use that service's URL.
4. Recreate the backend after `.env` changes: `docker compose up -d backend`.
5. Check **Admin panel → AI** status lines and use **Test connection**.
6. Re-index files after changing the embedding model or dimensions.

### First login doesn't show Admin panel

The first registered account becomes administrator automatically. If an older database has users but no administrator, restart the backend; startup promotes the oldest user when no admin exists:

```bash
docker compose restart backend
```

### Complete reset of a local installation

```bash
docker compose down -v
docker compose up -d --build
```

This deletes all containers, networks, and data volumes. You will need to create the first account again.
