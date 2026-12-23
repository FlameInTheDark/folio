# WebDAV access

Folio can expose each member's personal drive as a WebDAV share at:

```
https://<folio-host>/dav/
```

Shared-with-me items are not included in the WebDAV tree. WebDAV changes use the same files, versions, Trash, folder policies, quotas, search indexing, AI descriptions, and reingest-on-update behavior as the web app.

## Enable WebDAV

WebDAV is off by default.

1. Sign in as a system administrator.
2. Open **Admin → Security**.
3. Turn on **WebDAV access** and save.

The WebDAV listener runs on `WEBDAV_ADDRESS` (default `:8081`) inside the deployment. The bundled Caddy proxy forwards `/dav` and `/dav/*` to it. If you run Folio without the bundled proxy, route that path to the WebDAV listener separately.

## Connect a drive

1. Open **Settings → Security → WebDAV access**.
2. Click **Add password**, name the device, and optionally enable **Read-only access**.
3. Copy the password immediately. It is shown only once.
4. Use the connection URL and your Folio email as the username.

### Windows Explorer

1. Open **This PC → Map network drive**.
2. Enter `https://<folio-host>/dav/` and connect with your Folio email and WebDAV app password.
3. When prompted for credentials, enter the app password, not your Folio sign-in password.

Windows' WebDAV client (`WebClient`) refuses Basic authentication over plain HTTP by default, including on many local-network addresses. Use HTTPS. For development only, Windows can be configured with the `BasicAuthLevel` registry value, but that sends credentials in plaintext and is not recommended.

### macOS Finder

1. In Finder choose **Go → Connect to Server**.
2. Enter `https://<folio-host>/dav/`.
3. Choose **Registered User** and enter your Folio email and WebDAV app password.

Finder may create temporary files during saves and rename operations. These are handled by normal WebDAV `PUT` and `MOVE` requests and appear briefly in Folio.

### Linux (GVfs / davfs2 / rclone)

- GVfs / Nautilus / Dolphin: connect to `davs://<folio-host>/dav/`.
- davfs2: mount `https://<folio-host>/dav/` with your email and app password.
- rclone: configure a WebDAV remote with URL `https://<folio-host>/dav/` and your email and app password.

## Behavior

- **Uploads** stream directly to object storage. New files become version 1; overwriting a file creates a new version when versioning is enabled.
- **Downloads** support HTTP range requests for resume and media playback.
- **Deletes** move files and folders to Folio Trash. They remain restorable until Trash retention purges them.
- **Copies** duplicate current file contents only. Sharing permissions, share links, old versions, AI descriptions, and folder policy overrides are not copied.
- **Moves** update the whole folder subtree transactionally. Renaming or moving a folder cannot move it into itself.
- **Folder policies** apply on create and copy, and on overwrite for the file's parent folder.
- **AI indexing** follows the normal defaults and folder policies. When the admin allows reingestion on update, WebDAV overwrites follow folder overrides and member preferences; otherwise overwritten files show **Outdated** until manually reindexed.
- **Quotas** and **maximum upload size** are enforced. Folder MIME and size restrictions also apply.
- **Locks** are persisted in the database with RFC 4918 class-2 write locking. WebDAV and Collabora/WOPI share one lock service: an active office-editor lock blocks WebDAV writes, deletes, and moves, and an active WebDAV lock blocks the office editor from locking or saving that file.
- **Names** created or renamed over WebDAV must be valid on Windows, macOS, and Linux. Case-insensitive sibling collisions are rejected for WebDAV mutations. Existing files with other names remain visible to compatible clients.
- **Dead properties** (`PROPPATCH`) are not stored; attempts return `403`.
- **Shared items** are intentionally outside the personal WebDAV tree in this version.

## Security notes

- Use HTTPS. Basic authentication sends the app password with every request.
- App passwords are random 256-bit values stored only as SHA-256 hashes. They can be revoked individually in **Settings → Security**.
- A read-only app password can browse and download but cannot change anything.
- Disabled accounts and revoked app passwords are rejected immediately.
- Failed sign-in attempts are rate-limited. For deployments with several backend replicas, put WebDAV behind a shared rate limiter or reverse-proxy authentication limit if needed.

## Troubleshooting

- **Windows shows the local `C:` capacity for the drive** — this is a known limitation of Windows' built-in WebDAV client. Folio exposes RFC 4331 quota properties, but Windows WebClient ignores them and reports the local system drive's size and free space instead. Other WebDAV clients may display the Folio quota correctly.
- **Windows cannot connect over HTTP** — use HTTPS or the development-only Windows registry setting.
- **`423 Locked`** — another WebDAV client, the office editor, or a stale app session holds a lock. Wait for the lock timeout or close the editing client; locks expire automatically (up to one hour).
- **`507 Insufficient Storage`** — the storage quota is full or the account has too many active locks.
- **`413` on upload** — the file exceeds the global upload limit or a folder size policy.
- **`403` on upload** — the folder policy does not allow that MIME type, the credential is read-only, or WebDAV is disabled for the account.
