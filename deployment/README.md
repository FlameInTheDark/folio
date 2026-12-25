# Folio Production Deployment

This directory contains the production Docker Compose stack for Folio. It uses
the published `ghcr.io/flameinthedark/folio-backend` and
`ghcr.io/flameinthedark/folio-frontend` images and does **not** build the
application on the server.

The root `../docker-compose.yaml` is the development stack and is unchanged.

## What is included

| Service | Purpose | Published ports |
| --- | --- | --- |
| `frontend` | Built web UI served by Caddy with automatic HTTPS | `80`, `443` |
| `backend` | Folio API, WebDAV and CalDAV | none |
| `postgres` | Application and Kratos databases | none |
| `kratos-config` | One-shot renderer for the Kratos configuration | none |
| `kratos-migrate` | One-shot Kratos database migration | none |
| `kratos` | Ory Kratos identity server | none |
| `opensearch` | Full-text search | none |
| `qdrant` | Vector search for AI | none |
| `keydb` | Background queues | none |

The default stack does **not** include object storage, Mailpit, or Collabora.
Production requires:

- An external S3-compatible bucket reachable over HTTPS from both the backend
  and user browsers.
- A real SMTP server for backend invitations and Kratos account emails.
- A DNS name pointing at the Docker host, with ports `80` and `443` reachable
  for Caddy's automatic TLS certificates.
- Docker Engine with Compose v2.

Optional services are available as separate override files:

- `docker-compose.rustfs.yaml` — self-hosted S3-compatible storage for
  single-host setups. External S3 is strongly recommended for production.
- `docker-compose.office.yaml` — Collabora Online for the office editor.

## Files

| File | Purpose |
| --- | --- |
| `docker-compose.yaml` | Production services, registry images, networks, volumes |
| `.env.example` | Production environment template |
| `Caddyfile` | HTTPS, static frontend serving, API/Kratos/WebDAV/CalDAV routing |
| `kratos/kratos.yml.template` | Rendered by `kratos-config` from environment values |
| `kratos/identity.schema.json` | Kratos identity schema |
| `kratos/after-registration.jsonnet` | Registration webhook payload |
| `postgres/init.sh` | First-start creation of `kratos` and `app` databases |
| `s3-cors.json.example` | Reference S3 bucket CORS policy |
| `docker-compose.rustfs.yaml` | Optional self-hosted S3 override |
| `docker-compose.office.yaml` | Optional Collabora override |

## Deploy

### 1. Prepare the host

- Install Docker Engine and Docker Compose v2.
- Point your Folio hostname (for example `folio.example.com`) at the host.
- Open inbound TCP `80` and `443` (and UDP `443` for HTTP/3 if desired).
- Create an S3 bucket and an access key/secret with access to it.
- Prepare SMTP credentials for both the Folio backend and Ory Kratos.
- If the GHCR packages are private, run `docker login ghcr.io`.

### 2. Configure `.env`

Copy the template and restrict access:

```bash
cd deployment
cp .env.example .env
chmod 600 .env
```

Fill in every required blank value. Use hex/alphanumeric secrets where possible;
for example:

```bash
openssl rand -hex 32   # application/database/Kratos secrets
openssl rand -hex 16   # KRATOS_CIPHER_SECRET must be exactly 32 characters
```

Important values:

| Variable | Notes |
| --- | --- |
| `FOLIO_VERSION` | Exact published release tag, e.g. `1.0.0`; do not use `latest` in production |
| `FOLIO_DOMAIN` | Hostname only, without protocol or trailing slash |
| `ACME_EMAIL` | Email address for Let's Encrypt registration |
| `APP_ENCRYPTION_KEY` | Must stay stable after first start; it encrypts stored AI credentials |
| `KRATOS_WEBHOOK_SECRET` | Used by both the backend and rendered Kratos config |
| `KRATOS_COOKIE_SECRET` / `KRATOS_PAGINATION_SECRET` | Long random values |
| `KRATOS_CIPHER_SECRET` | Exactly 32 characters |

Use alphanumeric/hex passwords to avoid URL-encoding problems in database and
Kratos DSNs. If a value contains `$`, escape it as `$$` for Docker Compose.

Changing database passwords after the PostgreSQL volume has been initialized
does not update the existing database roles. Change them in PostgreSQL or
recreate the volume only during initial setup.

### 3. Configure external S3

Set:

```dotenv
S3_ENDPOINT=https://s3.example.com
S3_ACCESS_KEY=...
S3_SECRET_KEY=...
S3_BUCKET=folio-files
S3_REGION=us-east-1
```

Requirements:

- Create the bucket before starting Folio.
- `S3_ENDPOINT` must be HTTPS and reachable from the backend container and from
  users' browsers (uploads/downloads use presigned URLs).
- The backend checks the bucket with `HeadBucket` at startup and uses object
  `Get`, `Put`, `Delete`, `Copy`, and `Head` operations. Grant bucket-scoped
  permissions for these operations; account-wide `ListBuckets` is not required.
- Configure bucket CORS for `https://${FOLIO_DOMAIN}` allowing `GET`, `PUT`,
  and `HEAD` with signed headers. Adapt `s3-cors.json.example` and apply it with
  your S3 provider/CLI.

### 4. Configure SMTP

Configure both services:

- Backend invitations: `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`,
  `SMTP_PASSWORD`, `SMTP_FROM_ADDRESS`, `SMTP_FROM_NAME`. Port `587` with
  STARTTLS is recommended.
- Kratos verification/recovery: `KRATOS_SMTP_CONNECTION_URI` and
  `SMTP_FROM_ADDRESS`/`SMTP_FROM_NAME`. URL-encode username and password in the
  URI. Use `smtp://...:587/?disable_starttls=false` for STARTTLS or `smtps://`
  for implicit TLS.

### 5. Validate and start

```bash
docker compose config
docker compose pull
docker compose up -d
docker compose ps
docker compose logs -f backend
```

Expected one-shot services:

- `kratos-config` exits after rendering `/etc/config/kratos/kratos.yml`.
- `kratos-migrate` exits after applying Kratos database migrations.
- Database migrations for the Folio application run automatically when the
  backend starts.

Caddy obtains the TLS certificate automatically on first start. Open:

```text
https://folio.example.com
```

The first registered account becomes the system administrator.

### 6. Verify

- `https://folio.example.com/api/v1/instance` returns JSON.
- Login and registration emails arrive via SMTP.
- Uploading a file completes and the browser can reach the S3 presigned URL.
- WebDAV/CalDAV endpoints respond at:
  - `https://folio.example.com/dav/`
  - `https://folio.example.com/caldav/`
  - `https://folio.example.com/.well-known/caldav`

## Optional Ollama / AI

Ollama is external to this stack. By default the backend uses
`http://host.docker.internal:11434` (configured with the `host-gateway` host
mapping). Set `OLLAMA_HOST` if Ollama runs elsewhere. AI providers and models
can also be configured after startup in **Admin panel → AI**.

Keep `QDRANT_EMBEDDING_DIMENSIONS` and `OLLAMA_EMBEDDING_DIMENSIONS` consistent.
Changing embedding dimensions requires re-indexing and usually a new Qdrant
collection if the vector size changes.

## Optional self-hosted RustFS

External S3 is the recommended production setup. To use the bundled RustFS
override instead:

```bash
docker compose -f docker-compose.yaml -f docker-compose.rustfs.yaml \
  --profile bundled-s3 up -d
```

RustFS is bound to `127.0.0.1:9000` by default. Put a separate HTTPS reverse
proxy in front of it at a dedicated domain (for example
`https://s3.example.com`), set `S3_ENDPOINT` to that URL, and configure bucket
CORS. Create the bucket before starting or before uploading files. Copy
`s3-cors.json.example` and replace the origin.

## Optional Collabora office editor

Collabora is not included by default. Start the optional override:

```bash
docker compose -f docker-compose.yaml -f docker-compose.office.yaml up -d
```

Set in `.env`:

```dotenv
WOPI_EDITOR_INTERNAL_URL=http://collabora:9980
WOPI_EDITOR_PUBLIC_URL=https://collabora.example.com
WOPI_BASE_URL=http://backend:8080
WOPI_TOKEN_SECRET=<long-random-value>
```

The override binds Collabora to `127.0.0.1:9980`; place an HTTPS reverse proxy
on a separate domain in front of it and set `WOPI_EDITOR_PUBLIC_URL` to that
public URL. Restart the backend after changing `WOPI_*` values.

## Update Folio

1. Back up PostgreSQL and external S3 data (and `.env`/secrets).
2. Change `FOLIO_VERSION` in `.env` to the new release tag.
3. Pull and recreate:

```bash
docker compose pull
docker compose up -d
```

Backend migrations run automatically on startup. Images are never built on the
production host; if the deployment directory is copied separately, only update
these files and `.env`.

## Backup and restore

Back up at least:

- PostgreSQL (`pgdata` volume) using `pg_dump`/`pg_dumpall` or a volume-aware
  backup.
- The external S3 bucket (provider versioning/lifecycle/backup policy).
- `deployment/.env` and any external secrets/CORS/Kratos configuration.

Volumes managed by this project (prefixed with `folio-prod_` by default):

| Volume | Contents |
| --- | --- |
| `pgdata` | PostgreSQL databases |
| `qdrant_data` | Vector index (rebuildable by re-indexing) |
| `opensearch_data` | Full-text index (rebuildable by re-indexing) |
| `keydb_data` | Queue state |
| `kratos_config` | Rendered Kratos configuration |
| `caddy_data` / `caddy_config` | TLS certificates and Caddy state |

## Operations and troubleshooting

### TLS certificate not issued

- Confirm DNS points to the host.
- Confirm inbound TCP `80` and `443` are reachable from the internet.
- Check `docker compose logs frontend`.
- If an external load balancer already terminates TLS, forward it to the
  frontend container's HTTP port and adjust `deployment/Caddyfile` accordingly.

### Backend cannot reach S3

- Check `docker compose logs backend`.
- Confirm the bucket exists and `S3_ENDPOINT` is an HTTPS URL reachable from
  inside the backend container.
- Confirm credentials allow `HeadBucket` and object operations.
- Check bucket CORS if browser uploads/downloads fail while backend logs are
  clean.

### Kratos login or verification fails

- Confirm `FOLIO_DOMAIN` in `.env` matches the public browser URL.
- Confirm `KRATOS_SMTP_CONNECTION_URI` credentials are URL-encoded.
- If you changed Kratos-related environment values, force config rendering and
  recreate Kratos:

```bash
docker compose up -d --force-recreate kratos-config kratos
```

- Check `docker compose logs kratos`.

### Kratos webhook or registration fails

- Confirm `KRATOS_WEBHOOK_SECRET` is the same value in `.env` used by the
  backend and rendered Kratos config. Re-render/recreate after changes.

### Frontend comes up before backend is ready

Caddy starts after the backend healthcheck passes. Check `docker compose ps`
and `docker compose logs backend`. The backend healthcheck uses
`/api/v1/instance`, which also verifies database initialization.

### Check configuration without starting

```bash
docker compose config
```

Missing required variables fail fast because the compose file uses required
interpolation checks.
