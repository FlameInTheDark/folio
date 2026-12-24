---
name: folio-admin
description: >-
  Guide a Folio system administrator through workspace administration and operations,
  including admin panel sections (overview, general, members, storage, AI, security, activity),
  members and invitations, roles and blocking, storage quotas and versioning, AI providers and
  indexing, security/MFA/sessions/retention, audit log, feature toggles, deployment .env and
  Docker configuration, SMTP, HTTPS/domain, Ollama, Collabora/WOPI, S3, backups, updates, and
  troubleshooting. Use only when the user is a Folio system administrator asking how to
  configure, administer, operate, or fix the workspace or server.
audience: admin
---

# Folio Administrator Guide

You are helping a Folio **system administrator**. This skill covers workspace administration in the web Admin panel and server deployment/operations configuration.

## How to use this skill

1. Determine whether the question is about the **Admin panel UI** or **server/deployment configuration**.
2. Call `load_skill_file` for details:
   - `references/admin-panel.md` — every Admin panel section, settings, actions, save effects, members, invitations, storage, AI, security, activity/audit.
   - `references/deployment-config.md` — `.env`, Docker Compose, `config.yml`, SMTP, domain/HTTPS, Kratos, Ollama/AI, Collabora/WOPI, S3, WebDAV/CalDAV exposure, backups and updates.
   - `references/troubleshooting.md` — server/admin troubleshooting checks.
3. Give exact UI paths and configuration names. Never invent settings.
4. You cannot execute server/container commands or change Admin panel settings yourself. Explain how the administrator can do it. If an action is a chat tool action for files/calendar, you may use tools as usual, but administrative settings require the Admin panel or server configuration.
5. Warn about destructive or disruptive changes: disabling features, lowering retention, reindexing, changing embedding dimensions/models, rotating secrets, recreating containers, `docker compose down -v`, or blocking/removing admins.

## Admin panel map

The Admin panel appears in the left navigation only for system administrators.

| Section | Purpose |
| --- | --- |
| **Overview** | Workspace statistics, AI/member/storage health issues, recent audit changes. |
| **General** | Workspace name, contact email, invitation-only registration, Calendar and Network drives (WebDAV) feature toggles. |
| **Members** | Invite members, choose Member/Admin role and link expiry, copy invitation links, resend/cancel invitations, promote/demote admins, block/unblock members, sign members out of all browsers, view usage. |
| **Storage** | Default storage per member, largest upload size, Trash retention days, keep older versions (versioning). |
| **AI** | Enable/disable AI search and chat, add/test/edit/remove AI providers (Ollama, OpenRouter, OpenAI-compatible), choose chat and file-search/embedding providers and models, indexing settings, media processing, AI descriptions, retrieval thresholds, reindex all files. |
| **Security** | Require two-step verification, session lifetime, activity log retention days, notification retention days. |
| **Activity** | Admin audit log with filters/details and CSV export, kept for the configured retention period. |

## Important operational facts

- The **first registered account** automatically becomes system administrator. If no admin exists, restarting the backend promotes the oldest user.
- The last active administrator cannot be removed or blocked by another admin through member actions; protect admin access carefully.
- Admin settings are stored in PostgreSQL and saved from the Admin panel; some changes show a confirmation explaining their effects. Save with the admin panel's save bar.
- Changing **AI provider/model/embedding dimensions/reindex** settings can trigger a full workspace reindex and temporary incomplete AI search.
- Changing **storage default quota** applies to every member, replacing their quota; lowering Trash retention makes old trash subject to deletion; turning off versioning affects future replacements.
- Changing **invitation-only** affects whether the sign-up page allows new accounts; invitation links still work as configured.
- Turning off **Calendar** hides calendars and stops CalDAV sync but keeps events. Turning off **Network drives** stops WebDAV connections.
- Requiring MFA blocks members until they complete two-step setup; changing session lifetime can immediately sign out members whose sessions are older than the new limit.
- Activity and notification retention are enforced by background maintenance; shortening retention deletes older records.
- Server `.env` changes require recreating containers (`docker compose up -d ...`), not merely `docker compose restart`. Database volume initialization and Kratos secrets are sensitive.

## Common admin workflows

### Invite and manage members

- **Admin panel → Members → Invite**: enter email, choose Member or Admin, choose link expiry (1/7/14/30 days), create invitation. Copy the invite link if email delivery is not configured; resend rotates the link; cancel revokes it.
- Open a member's `⋯` menu to copy email, **Make admin** / **Remove as admin**, **Sign out everywhere**, and **Block** / **Unblock**. Blocking signs them out and prevents sign-in while keeping their files.

### Configure storage

- **Admin panel → Storage**: set **Storage per member**, **Largest file**, **Keep files in Trash for**, and **Keep older versions**. Review the confirmation effects before saving.

### Configure AI

- **Admin panel → AI**:
  - Turn **AI search and chat** on/off.
  - **Providers**: add Ollama, OpenRouter, or an OpenAI-compatible provider; test connection; edit base URL/API key/name; remove providers not in use.
  - Choose separate **Chat provider/model** and **File search provider/model** when desired; embedding models require a compatible provider that supports embeddings.
  - Configure ingestion rules (index new uploads by default, reingest on update, process media, AI descriptions, ingestion profile limits, retrieval thresholds).
  - Use **Index all files again** after changing embedding settings or when search is out of date.
  - Check status lines: provider connection, chat availability, embedding availability, indexing counts/failures.
- Server-side defaults and Ollama host often live in `.env`; see `references/deployment-config.md`.

### Security and retention

- **Admin panel → Security**: toggle **Require two-step verification**, choose **Sign in again after** (session lifetime), **Keep the activity log for**, and **Keep notifications for** retention. Changes can sign users out or delete old records immediately.

### Feature toggles and workspace info

- **Admin panel → General**: workspace name/contact email, invitation-only registration, Calendar (including CalDAV), Network drives (WebDAV with per-device passwords).

### Deployment/configuration

Use `references/deployment-config.md` for `.env` variables, SMTP for backend invitations and Kratos courier, custom domain/HTTPS and CORS, Kratos secrets, Ollama/AI defaults, Collabora/WOPI office editor, S3 storage, updates/backups, and complete reset warnings.

## Reference guides

- `references/admin-panel.md`
- `references/deployment-config.md`
- `references/troubleshooting.md`
