# Deployment and Server Configuration

Use this when an administrator asks about Docker, `.env`, `config.yml`, SMTP, domains/HTTPS, Ollama, Collabora/WOPI, S3, backups, or server troubleshooting. The administrator runs these commands on the host/server; you explain them and do not claim to execute them.

## Where configuration lives

| Place | Controls |
| --- | --- |
| `.env` | Docker Compose inputs: database passwords, `APP_ENCRYPTION_KEY`, `PUBLIC_BASE_URL`, CORS origins, SMTP, Kratos URLs/secrets, Ollama host/models, S3, WOPI, KeyDB, Qdrant, OpenSearch. |
| `docker-compose.yaml` | Services, ports, container env mappings, volumes. |
| `kratos/kratos.yml` | Kratos public URLs, CORS, cookie/cipher/pagination secrets, courier SMTP, registration webhook secret. |
| Admin panel | Runtime PostgreSQL settings: workspace, registration, toggles, quotas, AI providers/models, security/retention. |
| `config.yml` | Alternative backend configuration when running the backend outside Docker Compose. |

After `.env` changes, recreate affected containers (`docker compose up -d backend kratos` etc.); `docker compose restart` does not reload changed environment variables.

## First run and Docker Compose

- Requirements: Docker Desktop (Windows/macOS) or Docker Engine + Compose v2 (Linux), Git, at least 8 GB RAM recommended, Ollama on host for AI, SMTP server for production email (Mailpit is bundled for local).
- Services: backend API/WebDAV/CalDAV, proxy/Caddy frontend, PostgreSQL, Kratos auth + Mailpit (dev), RustFS S3, OpenSearch, Qdrant, KeyDB, optional Collabora.
- Create `.env` from `.env.example`; replace placeholder secrets with long random values. Keep `APP_ENCRYPTION_KEY` stable—it encrypts stored secrets like AI provider API keys.
- Start: `docker compose up -d --build`. Migrations run automatically on backend start (goose). `kratos-migrate` and `volume-permission-helper` are one-shot containers that exit after setup.
- Default local addresses: web/API `http://localhost:3000`, WebDAV `/dav/`, CalDAV `/caldav/` and `/.well-known/caldav`, Mailpit `http://localhost:8025`, Collabora `http://localhost:9980`.
- First registered account becomes administrator; first-run promotion also happens on backend restart when no admin exists.

## Core `.env` values

- `POSTGRES_PASSWORD`, `KRATOS_DB_PASSWORD`, `APP_DB_PASSWORD`: database credentials. Change before first boot ideally; changing after volume initialization needs matching DB role updates or development-only volume reset (`docker compose down -v`, destructive).
- `APP_ENCRYPTION_KEY`: encrypts stored secrets (keep stable).
- `PUBLIC_BASE_URL`: public URL used in invitation/device/CalDAV links (default `http://localhost:3000`).
- `SERVER_CORS_ORIGIN` (or `SERVER_CORS_ORIGINS` per deployment config): comma-separated allowed origins.
- `KRATOS_ADMIN_URL`: backend-to-Kratos admin URL (`http://kratos:4434` in Compose). `KRATOS_WEBHOOK_SECRET` must match the registration webhook secret in `kratos/kratos.yml`.
- `WEBDAV_ADDRESS`: internal WebDAV/CalDAV listener (`:8081`).
- Keep credentials consistent across `.env`, Compose `${...}` mappings, `kratos/kratos.yml`, and service configs.

## SMTP and email

- Folio backend sends workspace invitations; Kratos sends verification/password recovery emails. Configure both for real email.
- Backend `.env`: `SMTP_HOST`, `SMTP_PORT` (port 587 with STARTTLS recommended; implicit TLS 465 not supported by backend invitations), `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM_ADDRESS`, `SMTP_FROM_NAME`.
- Kratos: `KRATOS_SMTP_CONNECTION_URI` e.g. `smtp://user:password@smtp.example.com:587/?disable_starttls=false`; URL-encode username/password (`@` → `%40`). Use `smtps://` if Kratos courier needs implicit TLS. Set `courier.smtp.from_address` in `kratos/kratos.yml`.
- Apply: `docker compose up -d backend kratos`. Verify with Admin panel → Members invite or a new registration, and check `docker compose logs backend kratos`.
- Local default Mailpit captures all mail; check `http://localhost:8025`.

## Domain and HTTPS

- Update `.env`: `PUBLIC_BASE_URL=https://folio.example.com`, CORS origins for the HTTPS domain.
- Update `kratos/kratos.yml`: `serve.public.base_url`, CORS origins, default/allowed return URLs, all self-service `ui_url` values, logout return URL. Keep Kratos under the same public origin as Folio.
- Replace Kratos development secrets: cookie, cipher (exactly 32 characters), pagination; update webhook secret consistently with `.env`.
- Terminate HTTPS at a reverse proxy forwarding to Folio proxy port 3000. In production do not publish internal ports for PostgreSQL, OpenSearch, Qdrant, KeyDB, RustFS, Mailpit, Collabora, or backend API.
- WebDAV on Windows requires HTTPS addresses.

## AI / Ollama

- `.env` defaults: `OLLAMA_HOST=http://host.docker.internal:11434`, `OLLAMA_TEXT_MODEL`, `OLLAMA_EMBEDDING`, `OLLAMA_EMBEDDING_DIMENSIONS`, concurrency/timeout values. Pull models on the host (`ollama pull ...`). Recreate backend after changes.
- Runtime configuration is preferred after startup: Admin panel → AI lets you add/test providers (Ollama, OpenRouter, OpenAI-compatible), choose separate chat/embedding provider and model, toggle media/descriptions, tune ingestion/retrieval, and reindex all files.
- If embedding dimensions/model change, existing Qdrant vectors can be incompatible and files need reindexing; a fresh collection may be needed when dimensions change.
- Confirm `curl http://localhost:11434/api/tags` and `ollama list` on host; inside Docker host is `host.docker.internal` unless Ollama runs elsewhere.

## Office editor (Collabora/WOPI)

- Disabled by default. `.env`: `WOPI_EDITOR_INTERNAL_URL=http://collabora:9980`, `WOPI_EDITOR_PUBLIC_URL=https://...` (browser-reachable), `WOPI_BASE_URL=http://backend:8080`, `WOPI_TOKEN_SECRET=<long random>`, `WOPI_TOKEN_TTL_SECONDS=3600`.
- Apply `docker compose up -d --build backend proxy`; check backend logs for `office editor enabled`. Collabora and backend must reach each other and browser must reach public editor URL.

## S3 storage

- Bundled RustFS is default. External S3: `S3_ENDPOINT`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_BUCKET`, `S3_REGION`.
- Endpoint must be reachable from backend container and browser; configure bucket CORS for Folio origin. Existing bundled storage data does not migrate automatically.

## Updates, backups, and reset

- Update: `git pull` then `docker compose up -d --build`.
- Back up at least PostgreSQL volumes/databases and object storage (RustFS volume or external S3), plus `.env`, `kratos/kratos.yml`, and `APP_ENCRYPTION_KEY`. Search/vector indexes can be rebuilt.
- Stop: `docker compose stop`. Remove containers/networks keeping data: `docker compose down`. Destructive full reset: `docker compose down -v` deletes all data volumes—only for development after explicit warning.
- `make restart-backend` / `make restart-frontend` rebuild/restart respective containers; `make help` lists targets.

## Server troubleshooting quick checks

- Check `docker compose ps` and `docker compose logs backend kratos proxy`; migrations log `goose: successfully migrated database to version ...`.
- `.env` not applied: recreate containers with `docker compose up -d ...`.
- Database auth fails after password change: update existing DB roles or development reset.
- Mail missing: logs, SMTP variables, Kratos URI encoding, sender address, Mailpit vs real SMTP.
- AI unavailable: Ollama reachability/models, Admin panel status/Test connection, reindex after embedding changes.
- Admin panel missing for first user: ensure no admin exists and restart backend to promote oldest user.
