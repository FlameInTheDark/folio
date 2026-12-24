# Admin Panel Reference

## Overview

Shows workspace health:
- Member count, admin count, pending invitations.
- Storage used and default quota per member.
- Files ready/waiting/failed in AI search.
- Issue alerts linking to the relevant section (AI provider unreachable, chat/embedding unavailable, failed indexing, members near quota, expiring invitations).
- Recent admin audit entries with a link to Activity.

## General

- **Workspace name** and **Contact email**: shown in workspace identity and used in admin communications. Contact email must be a valid email address.
- **Invitation only**: when on, new accounts require an administrator invitation from Members; when off, anyone reaching the sign-up page can register.
- **Calendar**: enables Folio Calendar and CalDAV sync. Turning it off hides calendars from members and stops CalDAV clients; existing events are kept. Members configure CalDAV devices under Settings → Devices.
- **Network drives**: enables WebDAV for files/folders. Turning it off stops WebDAV connections. Members create per-device passwords under Settings → Devices (with optional view-only mode).

Save changes with the admin panel save bar; confirmation describes disruptive effects.

## Members

- **Invite**: email, Role (**Member** or **Admin**), link expiry (1/7/14/30 days). The invitation works once and only for that email address.
  - If SMTP is configured, an email is sent and the invite link is also shown/copyable.
  - If email is not configured, use the copyable invitation link. Links can be resent (new link, old stops working) or cancelled.
- **Member actions** (`⋯` menu):
  - Copy email.
  - Make admin / Remove as admin (admins can change every setting, invite/block members, manage admins; the last active admin cannot be removed; removing your own admin role immediately leaves the admin panel).
  - Sign out everywhere (revokes browser sessions; connected WebDAV/CalDAV device passwords keep working).
  - Block / Unblock: blocking signs them out, prevents sign-in, keeps their files. Unblocking restores access.
- Member list shows storage usage, disabled state, admin badge, pending/past invitations.
- Search/filter appears when there are many members.

## Storage

- **Storage per member**: default quota applied to every member when changed (replaces existing quotas).
- **Largest file**: maximum upload size; folders may have lower limits.
- **Keep files in Trash for**: retention period before permanent deletion. Shortening can delete old trashed items after maintenance runs.
- **Keep older versions**: replacing a file keeps previous versions; versions count toward storage. Turning off affects future replacements.
- Review confirmation warnings before saving; quota/trash/versioning effects are global.

## AI

- **AI search and chat** master toggle. When off, members lose AI search and chat.
- **Providers**:
  - Add provider: **Type** (Ollama, OpenRouter, OpenAI-compatible API), name, address/base URL, API key where required (OpenRouter requires a key; Ollama key optional; local/custom APIs may not need one), optional enabled flag.
  - Test connection; edit existing providers (provider type cannot be changed after creation); delete providers not selected in settings.
  - OpenAI-compatible base URLs must implement OpenAI-style models/embeddings/chat endpoints; OpenRouter defaults to `https://openrouter.ai/api/v1`.
- **Models**:
  - Chat provider and model (also used for file descriptions).
  - File search/embedding provider (can be same as chat or separate) and embedding model.
  - Embedding dimensions must match the embedding model/vector index. Changing model/dimensions triggers a full workspace reindex.
- **Indexing / ingestion**:
  - Index new uploads by default, reingest on update (members can opt in if allowed), process media (images/audio/video), AI descriptions.
  - Ingestion profile limits: passage size/overlap, video frames/audio seconds, PDF pages, max media/text bytes.
  - Retrieval thresholds: minimum score and score ratio.
  - **Index all files again** queues a full reindex.
- **Status**: provider health, chat availability/tools/vision/audio, embedding availability, counts of pending/processing/indexed/failed/skipped files. Failed indexing can be retried by members from file menus or by full reindex.

## Security

- **Require two-step verification**: members must enroll TOTP (authenticator app) before normal use; members without it are sent to settings to set it up.
- **Sign in again after**: session lifetime in hours (4/8/12/24/72/168/720 choices). Shortening signs out older sessions.
- **Keep the activity log for**: admin audit retention days (default 90).
- **Keep notifications for**: notification retention days (default 90); older notifications are pruned by maintenance.
- Confirmation warns about disruptive effects before saving.

## Activity / Audit log

- Lists admin actions (settings changes, invitations, member role/disable/session actions, AI provider changes, reindex events) with actor and time.
- Filter/search by action/text/member; open entry details.
- Export CSV; retained for the configured activity retention period.
- Admin changes are also recorded with the acting admin and target.

## Admin safety checklist

- Keep at least one other active administrator when changing roles.
- Check **Overview** issues after changing AI provider/model/keys; run **Test connection** and verify indexing.
- Back up PostgreSQL and object storage before major changes, especially reindex, storage changes, or `.env` migrations.
- Prefer the Admin panel for runtime settings so changes persist in PostgreSQL and take effect without restart; use `.env` only for bootstrap defaults/infrastructure values.
- Warn members if you change session lifetime/MFA/feature toggles or storage/Trash/versioning behavior.
