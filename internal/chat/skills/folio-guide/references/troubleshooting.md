# Folio Troubleshooting Guide

Use these checks before telling the user something is broken.

## AI Search or Chat is unavailable

1. Ask the workspace administrator to check the admin panel's AI section: AI search and chat must be enabled, an AI provider must be connected/healthy, and a chat model and embedding model must be selected.
2. If AI is disabled for the workspace, the AI Search page and chat tools will not work. Regular members cannot turn this on.
3. If only some files cannot be found, check the file's index status (Indexed/Indexing/Outdated/Not indexed/Failed) and folder **Ingestion settings**. Use **Reindex for AI Search** from the file menu.
4. If AI was just configured, indexing may still be running; check back after the indexing queue finishes.
5. Changing the embedding model or dimensions triggers a full workspace reindex and AI search may be incomplete until it finishes.

## A file uploads but is not searchable

- Verify AI is enabled and the destination folder's ingestion mode is not Off.
- Check the **Index for AI Search** toggle in the upload dialog.
- Open the file menu → **Reindex for AI Search** if the file was uploaded before indexing was enabled or has changed.
- Unsupported file types and empty files may be marked Not indexed/skipped.

## Cannot share a file or folder

- Only the owner can manage member shares and share links for an item. Shared editors may edit content but cannot change sharing unless they own it.
- Add members by their workspace account email; if the member is not found or blocked, an administrator must check the account.
- For share links, copy the link when it is created; use **Permitted members** if only existing shared members should open it, or **Everyone with link** for public read-only access.

## WebDAV or CalDAV does not work

- Open **Settings → Devices**. If connecting devices is disabled, an administrator must enable **Network drives** (WebDAV) or **Calendar** (CalDAV).
- Copy the exact address and username from that page. Sign in with the generated device password, not the normal account password.
- The device password is shown only once. If it is lost, disconnect the device and create a new password.
- Windows WebDAV requires an address starting with `https`.
- Check that **View only** is off if the device should be able to modify files/events.
- For calendar sync, ensure the client is configured for CalDAV and the intended calendars are enabled in the client.
- See `references/devices-webdav-caldav.md` for platform-specific steps.

## Calendar reminders not appearing

- Every event needs its own reminders (or user default reminders enabled before creating the event). Open the event and check its reminder chips.
- Check **Settings → Notifications → Calendar reminders** and the master Notifications toggle.
- Check the bell's notification panel; existing notifications remain until cleared or retention expires.
- For all-day events, notifications use the **All-day event time** setting (default 9:00 AM).
- Reminders are delivered by the backend; notifications that occurred while Folio was closed appear when you next open the app. Only the focused tab shows a toast, but all open tabs update the bell.
- If a reminder was missed by more than a short grace window while the server was offline, it may be skipped.

## Notifications missing or duplicated

- Open the bell to see the latest stored notifications. Use **Mark all read** and **Clear all** as needed.
- Check **Settings → Notifications** category toggles and master switch.
- Notifications sync across all open browser tabs/devices over the live connection. If the connection drops, the list resyncs when it reconnects.
- Uploads and AI indexing notifications may take a moment to appear after the upload completes.

## Storage is full or upload rejected

- Open **Settings → Storage** to see your usage and largest files. Emptying Trash can free quota.
- The administrator's per-member quota and maximum upload size can reject large files; ask an admin if the limit is too low.
- A folder may have additional policy restrictions; check with the owner if it is a shared folder.

## Admin panel is not visible

- Admin panel is only shown to system administrators. The first registered account automatically becomes administrator. If you are an administrator but cannot see it, refresh the page or ask another administrator to verify your role.
- If you are not an admin, ask a workspace administrator to make the change for you.

## Password, two-step verification, or sign-in issues

- Use **Settings → Sign-in** to change password or set up/disable TOTP two-step verification.
- If you are locked out or verification/recovery emails do not arrive, contact a workspace administrator; they can check the invitation/password recovery setup and SMTP configuration.
- Disconnecting a WebDAV/CalDAV device does not sign out your browser, and changing your account password does not change device passwords.
