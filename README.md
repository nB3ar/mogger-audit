# Mogger Audit Companion 2.1.0

Uploads guild audit events, member counts and daily chat totals from Mogger Management System (MMS 4.2.1 or later), plus the Mogger Bank OS transaction ledger and inventory snapshots, to ClavAI. You are the only required uploader. Other officers do not need it.

Version 2 is one program, `MoggerAudit.exe`, with an icon by the clock. It does what the 1.4.2 PowerShell script did, with the same uploads, retries and confirmations. It needs nothing else installed.

## What you need

- Windows 10 or 11.
- The ClavAI audit address, starting with `https://`, and an API token. Get both from your ClavAI admin privately. Never post the token in Discord.

## Install

1. Double-click `MoggerAudit.exe`.
2. Enter the address and token. It finds your WoW folder with MMS installed, or click **Add folder...** to choose it.
3. Click **Save**.

It copies itself to `%LOCALAPPDATA%\MoggerAudit`, starts with Windows, and checks every 30 seconds. If the script version is set to start with Windows, it offers to turn that off so the two don't both upload.

Windows may say "Windows protected your PC" the first time, because the exe is not code-signed. Click **More info**, then **Run anyway**.

## The tray icon

Click the icon for status. Right-click it for:

- **Status...**: what's waiting, the last upload, and any problem.
- **Upload now**: upload right away, ignoring any wait.
- **Upload an export file...**: the manual fallback. Type `/mms audit export` in game, save the text as a `.json` file, and choose it.
- **Retry rejected**: send records ClavAI refused again, after your admin fixes the cause.
- **Check for updates**: look for a new version now and install it.
- **Install updates automatically**: on by default.
- **Open log**, **Settings...**, **Start with Windows**, **Uninstall...**, **Quit**.

The icon shows an orange mark when it is not set up or uploads are failing. It tells you once when uploads start failing for a reason you need to act on, such as a refused token.

## How it works

1. MMS and Bank OS save their data when you log out or type `/reload`. WoW writes addon data only at those moments.
2. The companion sees the saved files change, copies new records into its outbox on disk, and uploads them.
3. ClavAI answers with the records it stored and the ones it already had. Only those count as confirmed.
4. It writes MMS confirmations to `AuditAck.lua` in the MMS addon folder. MMS reads it at the next login or `/reload`.

Nothing is lost if ClavAI is down, your internet drops or the PC restarts. Waiting records stay in the outbox and retry on their own: after 1 minute, then longer, up to 1 hour between tries.

## Updates

It checks for a new version every 6 hours and installs it by itself. Before installing, it checks the release's digital signature and the download's fingerprint, so a tampered or fake download is refused. Waiting records, settings and the token are kept. A notification says when it has updated.

To install updates yourself instead, untick **Install updates automatically**. It then tells you once when a version is available, and **Check for updates** installs it.

## If something goes wrong

| Status says | Meaning | Fix |
|---|---|---|
| can't reach ClavAI | ClavAI or your internet is down | Nothing. It retries. |
| refused the API token (401) | Token wrong or changed | Get the current token, then **Settings...** |
| refused this guild (403) | ClavAI accepts another guild key | Tell your ClavAI admin. |
| switched off (503) | Audit uploads are off in ClavAI | Tell your ClavAI admin. |
| Rejected by ClavAI | ClavAI refused one record as invalid | It's kept aside. Send the Status text to your ClavAI admin, then **Retry rejected** after the fix. |

The log is at `%LOCALAPPDATA%\MoggerAudit\companion.log`.

## Security

- The token is encrypted with Windows' own per-user protection (DPAPI). Only your Windows account on this PC can read it.
- It refuses to send the token over plain `http://`, except to this PC for testing.
- It holds no Discord token, no ClavAI admin login and no Discord permissions. It can only add audit records.
- It connects only to your ClavAI address, and to GitHub to check for and download updates.
- It reads the MMS and Bank OS SavedVariables files. It writes only `AuditAck.lua` for MMS, its own folder, and one value under the current user's Windows startup key.

## Changes from the 1.4.2 script

- One exe with a tray icon and a settings window replaces PowerShell and the `.cmd` files.
- It also finds WoW where Battle.net installed it, not only in the usual folders.
- A single record ClavAI still refuses as too large (HTTP 413) is set aside, as other rejected records are. The script sent it again without pause.
- It keeps its own folder, `%LOCALAPPDATA%\MoggerAudit`. The script's folder is left as it was. Records the script already uploaded may go once more. ClavAI recognizes them as already stored.

## Building from source

Releases are built, signed and published by the GitHub workflow when you push a version tag. See `RELEASING.md`.

For a local test build: Go 1.22 or later, no other libraries. A local build never updates itself.

```
go test ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o MoggerAudit.exe .
```

The icon, manifest and version info are compiled into `rsrc_windows_amd64.syso`. `bash res/set-version.sh 2.1.0` updates and rebuilds it (needs `windres`).
