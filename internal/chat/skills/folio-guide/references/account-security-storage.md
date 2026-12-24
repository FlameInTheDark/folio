# Account, Security, Preferences, and Storage

## Profile

Open **Settings → Profile**:

- **Avatar**: click the photo/avatar control to upload a new image; crop it in the dialog. You can remove the avatar as well.
- **Full name**: editable and saved with the profile save bar.
- **Time zone**: searchable timezone selector; used for calendar defaults and chat date/time context.
- **Email address** and **Role** are shown for reference. Email cannot be changed there; role changes are done by an administrator.

## Preferences

Open **Settings → Preferences**. Changes save as you make them:

- **Appearance**: Light, Dark, or Match my device.
- **Show files as**: List or Grid.
- **Show recent files**: show/hide the Recent files section on My files.
- **Search inside text files**: adds words inside plain text documents to search. File names are always searchable.
- **Include files shared with me**: lets AI search and chat use shared files when searching all files.
- **Keep chat and search history**: turning it off deletes existing history and stops new history persistence.
- **Describe new files with AI**: when available, controls AI descriptions by default for new uploads.
- **Index files again when they change**: reindex changed files automatically when the administrator permits it.
- Calendar-specific display preferences (week start, time format, hours, dim past, etc.) live in the Calendar page's **View options** menu.

## Sign-in and two-step verification

Open **Settings → Sign-in**:

- **Change password**: opens a form for a new password; use at least 8 characters. This changes your Folio/Kratos sign-in password, not WebDAV/CalDAV device passwords.
- **Two-step verification (TOTP)**:
  - **Set up**: shows a QR code and setup key for an authenticator app, then asks for a 6-digit code to confirm. Once enabled, future sign-ins require the code.
  - **Turn off**: disables TOTP after confirmation; keep access to your authenticator until complete.
- **This device / sign out**: lets you sign out the current browser. For connected WebDAV/CalDAV devices use **Settings → Devices** to disconnect them.

If your workspace requires two-step verification and you have not set it up yet, Folio asks you to complete setup before using other areas.

Email verification and password recovery messages come from the configured account email service; check your email inbox/spam or ask the workspace administrator if mail delivery is not configured.

## Notifications

- **Settings → Notifications**: master toggle and per-category toggles (uploads, sharing, AI indexing, calendar reminders, calendar changes, storage alerts), all-day notification time, and default reminder choices.
- Bell panel: **Mark all read** and **Clear all** (removes read and unread notifications for your account across open instances).
- Notifications are in-app only; there are no operating-system push notifications while Folio is closed.

## Storage and Trash

Open **Settings → Storage**:

- The storage meter shows used and reserved space relative to your quota. Files you own count, including files in Trash; files shared with you by others do not count toward your quota.
- **Trash** shows how many of your files are in Trash and when they will be permanently deleted. Use **Open Trash** to restore or delete items.
- **Largest files** lists your biggest files with a file menu for opening, downloading, or managing them.
- Emptying Trash or permanently deleting a large file frees storage.
- Storage usage alerts notify you when you cross 90% of your quota (if enabled).

## Sharing and account roles

- Regular members can upload, own files/folders, share items they own, and set folder ingestion policies for folders they own.
- If a calendar or file is shared with you as **viewer**, you can read/download it but cannot change it. As **editor** you can modify allowed content.
- Workspace-wide settings, member roles, feature toggles, quotas, AI providers, and audit logs require an administrator; regular members cannot open the admin panel.
