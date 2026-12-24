# Connecting Devices: WebDAV and CalDAV

## Before you start

Both features may be enabled or disabled by a workspace administrator:

- **WebDAV** is called **Network drives** in the admin panel and is used for files/folders.
- **CalDAV** is part of **Calendar** and is used for calendars/events.

In the web app open **Settings → Devices**. If you see *"Connecting devices is turned off for this workspace"*, ask an administrator to enable the relevant feature. If you are an administrator, enable **Network drives** and/or **Calendar** in the admin panel's General section.

## Create a device password

1. Go to **Settings → Devices**.
2. Copy the **Files** address (WebDAV) and/or **Calendars** address (CalDAV) and the **Username** shown on the page. Addresses come from the configured public base URL; always use the addresses shown there instead of guessing.
3. Click **Connect a device**.
4. Enter a device name (for example "Work laptop" or "Phone").
5. Optionally enable **View only** to prevent the device from adding, changing, or deleting anything.
6. Click **Create password**.
7. Copy the generated password immediately; it is shown only once. Use the **Username** and this device password to sign in. Do not use the normal Folio account password.
8. The device appears under **Connected devices**. Use **Disconnect** to revoke its password immediately.

A separate password can be created for each device so one device can be revoked without affecting the others.

## WebDAV setup

The Files address is typically the public Folio URL followed by `/dav/` (for example `http://localhost:3000/dav/` or `https://folio.example.com/dav/`). Use the exact **Files** address from Settings → Devices.

### Windows

- Windows File Explorer's WebDAV client only connects to addresses starting with **https**. Use HTTPS in production (or a trusted HTTPS reverse proxy); plain HTTP will be refused by Windows.
- Open **This PC** → **Map network drive** (or right-click **This PC → Map network drive**).
- Choose a drive letter and enter the Files address, for example `https://folio.example.com/dav/`.
- When prompted, sign in with the **Username** shown in Settings → Devices and the device password (not your account password).
- If Windows cannot map it, use a WebDAV client or run `net use Z: https://folio.example.com/dav/ /user:<username> <device-password>`.

### macOS

- In Finder choose **Go → Connect to Server** (⌘K).
- Enter the Files address (`https://.../dav/` or `http://localhost:3000/dav/`).
- Sign in with the username and device password. The mounted drive appears in Finder and the sidebar.

### Linux and other WebDAV clients

- In GNOME Files/Nautilus/KDE Dolphin choose **Other Locations / Network → Connect to Server**, use the WebDAV/HTTPS scheme and the Files address.
- With `davfs2`: `mount -t davfs https://folio.example.com/dav/ /mnt/folio` and enter username + device password.
- Third-party WebDAV clients can use the same Files address and credentials.

## CalDAV setup

The Calendars address is typically the public Folio URL followed by `/caldav/` (for example `http://localhost:3000/caldav/` or `https://folio.example.com/caldav/`). Some clients ask for the base URL and discover calendars automatically. Use the exact **Calendars** address from Settings → Devices.

### Apple Calendar (iPhone/iPad/macOS)

1. Open **Settings → Calendar → Accounts → Add Account → Other** (iOS/iPadOS) or **Calendar → Settings → Accounts → Add Account → Other** (macOS).
2. Choose **Add CalDAV Account**.
3. Enter the server address, username, and device password. Use **Advanced** if the client does not discover the path automatically, and enter the exact Calendars address.
4. Save and enable the calendars you want to sync.

### Thunderbird

1. Open **Calendar** view → **New Calendar → On the Network**.
2. Choose **CalDAV**, enter the Calendars address, and follow the prompts.
3. Enter the device username/password when asked.

### Android

- Use a CalDAV-capable calendar app such as **DAVx⁵** (with a calendar app such as Etar/Calendar) and choose **CalDAV**.
- Enter the exact Calendars address, username, and device password. Grant calendar permissions when prompted.

## Troubleshooting

- **"Connecting devices is turned off"**: ask a workspace administrator to enable Network drives/WebDAV or Calendar in the admin panel.
- **Cannot sign in**: use the **Username** shown in Settings → Devices (typically your account email) and the generated device password, not your Folio sign-in password. Create a new device password if it was lost; the old password cannot be viewed again.
- **Windows rejects the address**: Windows requires HTTPS for WebDAV; use an HTTPS address or another WebDAV client.
- **Address is wrong**: always copy the exact address from Settings → Devices; the public URL depends on the deployment configuration.
- **Changes not appearing**: check that the device is not using **View only**, confirm the correct calendar folder is enabled in the client, and allow the client to refresh/sync.
- **Revoking access**: click **Disconnect** in Settings → Devices; the password stops working immediately. Client apps may need to be removed from the device separately.
