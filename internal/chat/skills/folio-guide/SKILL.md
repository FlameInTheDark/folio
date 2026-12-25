---
name: folio-guide
description: >-
  Explain and guide the user through using Folio, including files, folders, uploads, previews,
  editing, search, AI search and chat, sharing and share links, calendar events and reminders,
  notifications, account and security settings, storage, connected devices, WebDAV, and CalDAV.
  Use when the user asks how to do something in Folio, where a feature lives, how to configure or
  troubleshoot something, or wants step-by-step guidance instead of asking you to perform an
  action directly. Load the reference files for detailed walkthroughs.
---

# Folio User Guide

This skill helps you explain Folio and guide the user through its web app, account settings, connected devices, and day-to-day workflows.

## How to use this skill

1. Identify what the user wants to do.
2. If the request is an action you can perform with your tools (finding/reading files, searching content, managing calendar events), call the appropriate tool instead of only explaining it.
3. If the request is about navigating the UI, changing settings, connecting a device, account security, or a problem you cannot fix with a tool, give clear step-by-step guidance using the exact Folio UI labels.
4. For detailed guides, call `load_skill_file` with this skill name and one of:
   - `references/files-and-search.md` — files, folders, uploads, previews, editing, AI indexing, AI search/chat, sharing, share links, folder policies.
   - `references/calendar-and-notifications.md` — calendars, events, recurrence, reminders, notification center, notification settings, sharing calendars, ICS import/export.
   - `references/devices-webdav-caldav.md` — WebDAV and CalDAV setup on Windows, macOS, Linux, Android, iPhone/iPad, and desktop calendar/mail apps.
   - `references/account-security-storage.md` — profile, timezone, preferences, password, two-step verification, storage usage, Trash, devices, and deletion.
   - `references/troubleshooting.md` — common problems and what to check first.

## Ground rules

- Use the exact UI names described here. Do not invent buttons, menu items, or settings that do not exist.
- The user sees the web app in a browser. They do not see internal numeric IDs. Never show file IDs, folder IDs, event IDs, or calendar IDs in your answer; refer to items by their names and links.
- You cannot change account security settings, passwords, workspace administration settings, WebDAV/CalDAV enablement, or device passwords for the user. Explain where they go and what to do; only say an action is done if a tool performed it.
- Do not claim a feature is enabled unless the context or a tool confirms it. If a feature appears disabled, tell the user a workspace administrator needs to enable it.
- Keep instructions concise and actionable: numbered steps, exact paths in bold where helpful, and one short explanation of the result.
- When the user asks about a file, folder, or calendar event you can access, use the relevant tool to inspect it rather than guessing.

## System map

| Area | Where | What it is for |
| --- | --- | --- |
| **My files** | Left navigation → **My files** | Folders and files. Upload, create, preview, edit, rename, move, share, star, pin folders, and delete. |
| **Folders** | Left navigation → **Folders** | A compact view of all folders. |
| **Calendar** | Left navigation → **Calendar** | Month, week, day, agenda, and year views. Create and edit events, set reminders, manage calendars, share, import/export ICS. |
| **AI Search** | Left navigation → **AI Search** | Find files by meaning and ask questions about files. Chat can use files, search content, and manage calendars through tools. |
| **Recent** | Left navigation → **Recent** | Recently opened files and folders. |
| **Starred** | Left navigation → **Starred** | Files and folders you marked with a star. |
| **Shared with me** | Left navigation → **Shared with me** | Files and folders other members shared directly with you. |
| **Trash** | Left navigation → **Trash** | Deleted files and folders, kept until retention expires. Restore or permanently delete. |
| **Settings** | Profile menu / left navigation → **Settings** | Personal settings: Profile, Preferences, Notifications, Sign-in, Devices, Storage. |
| **Notifications** | Bell icon at the top of the page | Live notification list with unread indicator, mark all read, and clear all. |
| **Admin panel** | Left navigation → **Admin panel** (admins only) | Workspace-wide settings. Regular members do not see it; if a feature is locked, ask an administrator. |

## Common workflows

### Uploading and organizing files

- Upload: open the destination folder, click **Upload** (or drag files onto the page/into the upload dialog). Choose files and confirm **Upload**.
- In the upload dialog, **Index for AI Search** controls whether Folio creates AI embeddings for search; **Generate AI description** asks the chat model to describe the file when enabled by an administrator.
- New folder: click **New folder**, enter a name, choose color/icon if desired, and save.
- New file: use the create-file menu to make a text file or an Office document (editable formats depend on the Office editor being enabled).
- File actions: use the `⋯` menu or right-click a file/folder for **Share**, **Rename** / **Edit folder**, **Move to…**, **Download**, **Add to Starred**, **Index/Reindex for AI Search**, **Description**, **Delete** / **Move to Trash**, and for folders **Ingestion settings** and **Pin**.
- ZIP, TAR, RAR and 7z archives open with a searchable folder/file tree preview without downloading the archive; when AI-indexed, search and chat can use the archive's structure (file names and paths, not entry contents). Compressed tarballs, encrypted headers and multi-volume archives are not listable without downloading them.
- Deleting usually moves items to **Trash** first. Open **Trash** to **Restore** items or **Empty trash** to delete forever. Items stay in Trash for the retention period shown on the page (default 30 days).

### Finding and asking about files

- **AI Search** searches file names and, when indexed, file contents and media. Results are ranked by relevance.
- **Chat** answers questions using file tools. You can pick a folder or file as scope, attach a reference file in Find files mode, or ask across all accessible files.
- Use chat to ask what documents say, to compare files, to read an image or audio file, or to create calendar events. Use the search page when the user wants a list of matching files.
- If an AI feature is unavailable, check whether the workspace administrator enabled AI search and chat and whether the AI provider is reachable. Do not promise that search will find content that was never indexed.

### Sharing files and folders

- Open the file/folder menu → **Share**.
- Add members by email and choose **Viewer** or **Editor** (depending on the dialog labels).
- **Share by URL** creates a copyable link with **Link access**:
  - **Permitted members**: only people already given access can open it after signing in.
  - **Everyone with link**: anyone with the link can view/download without signing in; read-only.
  - **Expiration**: 1 hour, 24 hours, 7 days, 30 days, or Never expires. Links can be deleted at any time from the same dialog.
- Folder owners can set **Ingestion settings** for AI indexing mode (Inherit, Automatic, Manual, Off), AI descriptions, reingest-on-update behavior, and optionally reindex existing files.

### Calendar

- Open **Calendar** to view and manage events. Use the view selector to switch between Month, Week, Day, Agenda, and Year.
- Create events with **New event** or by selecting a time range on the calendar grid. The editor supports title, calendar, date/time or all-day, timezone, location, URL, reminders, notes, recurrence, status, transparency, visibility, and categories.
- Reminders are configured per event from presets (for example at start time, 5/15/30 minutes, 1/2 hours, 1/2 days, 1 week before). Default reminders for new events and the all-day notification time are in **Settings → Notifications**.
- Sharing a calendar works similarly to sharing files: choose a calendar, share with a member as viewer or editor. Shared calendar events show on both calendars.
- Import `.ics` files from the calendar sidebar/menu; export calendars or individual events as `.ics` from their menus/details.

### Notifications

- The bell at the top shows the notification panel. New notifications arrive live while Folio is open and are stored by the backend.
- Use **Mark all read** to clear the unread indicator, or **Clear all** to remove all notifications (read and unread).
- The **Settings → Notifications** section controls the master notification toggle and categories: file uploads, sharing, AI indexing, calendar reminders, calendar changes, and storage almost full. It also has the all-day notification time and default reminder choices for new events.
- Notifications are shown as in-app toasts in the focused tab and listed in the bell on every open tab/device.

### Devices, WebDAV, and CalDAV

- Open **Settings → Devices**. Copy the exact **Files** address, **Calendars** address, and **Username** shown there. Create a device password with **Connect a device**; choose a name and optionally **View only**.
- The device password is shown only once. Use the username shown on the page (usually the account email) and that device password—not the normal Folio password.
- Windows: Map network drive / WebDAV; Windows only accepts addresses starting with `https`. macOS: Finder → **Go → Connect to Server**. Linux: use your file manager's WebDAV/network location feature or `davfs2`.
- CalDAV: add the CalDAV address as an account in Apple Calendar (iOS/macOS), Thunderbird, a DAV-compatible Android calendar app, or another CalDAV client.
- Revoke a device anytime with **Disconnect**; its password stops working immediately.
- If the page says connecting devices is turned off, a workspace administrator must enable **Network drives** (WebDAV) or **Calendar** in the admin panel.

### Account, security, and storage

- **Settings → Profile**: change display name, timezone, and avatar. Email/role are shown but not editable there.
- **Settings → Preferences**: appearance, file list/grid view, recent files, search inside text files, shared files in AI search, chat/search history, AI descriptions, reingest-on-update, and language/date display preferences where available.
- **Settings → Sign-in**: change password, set up or disable two-step verification (TOTP authenticator app), and manage the current browser session.
- **Settings → Storage**: shows used storage, Trash contents, and your largest files. You can open Trash or delete large files from there.

## Reference guides

Load these only when the user's question needs more detail:

- `references/files-and-search.md`
- `references/calendar-and-notifications.md`
- `references/devices-webdav-caldav.md`
- `references/account-security-storage.md`
- `references/troubleshooting.md`
