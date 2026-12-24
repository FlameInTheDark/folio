# Administrator Troubleshooting Reference

## Admin panel access and roles

- Admin panel is only visible to system administrators. First registered user is promoted automatically; if a database has users but no admin, restarting the backend promotes the oldest user.
- The last active administrator cannot be removed or blocked via member actions. Promote another member before demoting yourself.
- If an admin was disabled or lost role, another admin must restore access; use Kratos admin/database recovery only as a last resort with backup.

## AI unavailable or failing

- Admin panel → Overview shows AI issues; AI section shows provider health, chat/embedding availability, and indexing counts.
- Verify provider base URL/API key, **Test connection**, model names, and provider capabilities (chat vs embeddings). OpenRouter and custom OpenAI-compatible providers may not provide embeddings; select a separate embedding provider if needed.
- After changing embedding model/dimensions, run/expect full reindex; check backend logs/queue (KeyDB/Qdrant) and Qdrant collection dimension compatibility.
- If provider is in Docker, use container-reachable hostname (`host.docker.internal`, service name) rather than localhost of the host.
- Failed files: members can retry from file menu; admin can **Index all files again**; check unsupported/empty files.

## Invitations and email

- Check backend SMTP env/.env and Kratos courier settings; recreate containers after env changes.
- In Admin panel → Members → Invite, if email is not configured the dialog shows a copyable invite link; if email fails the error is shown.
- Resend rotates the token; old link stops working. Invitation expiry can be 1/7/14/30 days.
- Local Mailpit UI is `http://localhost:8025`.

## Account/session/TOTP issues

- Session lifetime/mfa changes in Admin panel → Security apply on save; shortening can sign members out and requiring MFA blocks members until enrollment.
- Another admin can **Sign out everywhere** or **Block/Unblock** a member; blocking suspends sign-in while preserving files.
- Password recovery/verification email depends on SMTP and Kratos configuration.
- Kratos admin API is internal (`KRATOS_ADMIN_URL`, usually `http://kratos:4434`); avoid manual DB edits.

## Storage and quotas

- Check Admin panel → Members usage and Storage settings. Changing default quota applies to every member immediately; max upload size affects future uploads.
- Trash retention/versioning changes can delete old versions/items; review confirmation warnings.
- Upload rejections may be quota, max upload, folder policy, or storage backend (RustFS/S3) failures—check backend logs and S3 connectivity/CORS.

## WebDAV / CalDAV

- Enable **Network drives** and/or **Calendar** in Admin panel → General. Calendar also controls CalDAV.
- Members create device passwords in Settings → Devices; verify public base URL so returned addresses are reachable from devices; Windows WebDAV needs HTTPS.
- If clients fail after public URL change, update `PUBLIC_BASE_URL` (and Kratos URLs), recreate backend/proxy/Kratos, and have clients update their configured address.

## Deployment and containers

- Migrations run on backend start; inspect logs for migration failure.
- If services fail after `.env` edits, recreate containers instead of restarting; check logs for DB auth, Kratos webhook mismatch, SMTP errors, S3 or Ollama connectivity.
- Changing `APP_ENCRYPTION_KEY` makes previously encrypted provider API keys unreadable; restore the old key from backup.
- Kratos secrets/cookie/cipher changes invalidate sessions/cookies; update webhook secret in both places if changed.
- Full reset with `docker compose down -v` permanently deletes data; never suggest casually.
- Back up PostgreSQL, object storage, `.env`, `kratos/kratos.yml`, and `APP_ENCRYPTION_KEY` before major changes.
