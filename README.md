# Mogger Companion 2.7.9

(Formerly Mogger Audit. The program file is still `MoggerAudit.exe` and the repository `mogger-audit`, so existing installs and automatic updates carry on.)

Connects the Mogger add-ons to Mogbot and Discord:

- **For every member:** syncs the Mogger Companion guild calendar. New events, RSVPs and dungeon signups made in game go to Discord, and the Discord calendar comes back into the game. This replaces the separate Mogger Companion Bridge (Node.js).
- **For officers:** also uploads guild audit events, member counts and daily chat totals from Mogger Management System (MMS 4.2.1 or later), plus the Mogger Bank OS ledger and inventory snapshots.

Run `MoggerCompanion-Setup.exe` to install the app. Once running, it shows the Mogger crest by the clock.

## Two kinds of access

| | Members | Officers |
|---|---|---|
| Who | Any PC without Mogger Management System or Mogger Bank OS | PCs with MMS or Bank OS, or after **Request officer access...** |
| How access starts | On its own, once one of the PC's characters is on the guild roster | An administrator approves the PC in Discord |
| What it does | Calendar sync only | Calendar sync, audit and bank uploads, and sends the guild roster |
| When it ends | On its own as soon as they leave the guild (an MMS leave or kick, or gone from two officers' rosters ten minutes apart), or `/companion-members revoke` | On its own when all their characters have left, `/companion-revoke`, or the card's **Revoke access** button |

A member key can't upload audit or bank data, can only act for its own characters (one PC per character), takes ranks from the officers' roster instead of trusting the PC, and its new events always wait for an officer's **Approve & Post**.

Every PC also sends the guild list the add-on saves at each /reload and logout (rank, level, class, online and last seen). Mogbot keeps the newest as data; only officers' lists decide access.

**Group Finder contest (2.7.0):** with add-on 2.2.0 and Mogbot 1.19.0, the app also uploads the contest groups the add-on records (`MoggerCompanionDB.contest.records`, every account, each id once, the newest 300 from the last 14 days) with each sync, and writes Mogbot's weekly standings into `ClavAIFeed.lua` as `contest`. Groups Mogbot already has or refused aren't sent again.

**Mogger points (2.8.0):** with Mogbot 1.21.0 and add-on 2.5.0, the app uploads the add-on users list (`MoggerCompanionDB.addonUsers`, every account merged by character with the newer `seenAt` kept, at most the newest 3,000) as `addonUsers` when it changes, and at least every 6 hours, for the one-time welcome bonus. It copies `points` from each sync answer into `ClavAIFeed.lua` for the Promotion tab. Officers' PCs also get `pointRules`, which the app writes into the feed only and never shows or logs. When Mogbot sends either field no longer, the feed drops it. The earlier gold `promotion` field is no longer written.

**Officer add-on versions (2.8.1):** with add-on 2.9.4 and Mogbot 1.26.0, each add-on users entry also carries `addons` (the `mbos`, `mms` and `mmsv` versions, where `false` means not installed) and `addonsAt`, for the website's officer dashboard. Entries from older add-ons have neither field, and nothing is added for them.

**Commendations (2.8.2):** the app now sends the `tier` and `reason` fields of the add-on's `commend` actions (add-on 2.6.0, Mogbot 1.22.0). Before this, Mogbot refused every in-game commendation because `tier` was missing.

**Fields pass through (2.7.3):** every field of an outbox action now goes to Mogbot as it is, and every field of the sync answer goes into `ClavAIFeed.lua` as it is, except sync bookkeeping (`ok`, `results`, `calendar` and the contest receipts) and the retired `promotion`. This brings in `donations` for the add-on's Donors tab (2.10.0), and later fields need no app update. A field Mogbot stops sending disappears from the feed at the next sync. (Release tags now set the version: 2.8.0 to 2.8.2 above shipped as tags v2.7.1 and v2.7.2.)

**Alts by PC (2.7.4):** with Mogbot 1.38.0, a PC with an officer key sends the characters on it as `pcCharacters`, one list per character with every name it goes by (at most 40 characters). Mogbot uses it to count an officer's alts toward their weekly targets. It goes up when the list changes, and once a day. Before this, PCs set up with a key by hand never reported their characters. Members' PCs already report theirs when they get calendar access, and don't send this field.

**Mogbot (2.7.5):** ClavAI is now called Mogbot, and the app says so everywhere. Only the wording changed. The add-on's `ClavAIFeed.lua` file and the `MOGGER_CLAVAI_URL` build setting keep their names, and so do keys and settings on every PC. "Mogbot" versions in this file that predate the rename are ClavAI versions.

**New logo (2.7.6):** the program file, tray, window and taskbar icons and the windows' headers show the crowned lion. Icons of 40 pixels and smaller show only its crown and head, so they stay clear.

**Mogvertise and later add-ons (2.7.7):** `addons` now carries every add-on the player's copy reports, not only `mbos`, `mms` and `mmsv`. With add-on 2.56.1 and Mogbot 1.39.0, this brings recruiters' Mogvertise version to the officer dashboard. `false` still means not installed, and an add-on missing from the report stays missing, which means unknown.

**Privacy (2.7.8):** first setup now says what the app sends and asks before it installs or sends anything, **Pause syncing** in the tray menu stops all syncing, and [PRIVACY.md](PRIVACY.md) has the full policy. The app also sends less: members' PCs no longer send the Windows user name, and the calendar sync no longer sends the PC's name, which guildmates could see in the add-on. It refuses a redirect to an unencrypted address, and it no longer runs PowerShell.

While it runs, the app also writes `CompanionApp.lua` into the add-on's folder. The add-on 1.1.4 uses it to know the app is installed; without it, the add-on asks the player once per login to install the app (from https://tinyurl.com/moggercompanion), and that reminder can be turned off in its settings.

When a character leaves the guild, access ends at once. If the add-on saw every character on the PC leave, the app stops syncing anything straight away, including records it had collected; it starts again if one rejoins.

It knows a PC's characters by the names the game uses, which Mogger Companion saves at each login. On WoW Forever one character goes by several names ("Triss-Realm" in game actions, "Triss-Merigould" on the roster), and all of them count. Until a character has logged in with Mogger Companion 1.1.2, it falls back to WoW's folder names. If a member's PC says **Waiting** with "None of this PC's characters is on the guild roster yet", they log in on a guild character and type `/reload`.

## Install on Windows

1. Install the Mogger Companion WoW add-on (1.1.4 or later).
2. Download **[MoggerCompanion-Setup.exe](https://github.com/nB3ar/mogger-audit/releases/latest/download/MoggerCompanion-Setup.exe)** from the [latest release](https://github.com/nB3ar/mogger-audit/releases/latest). The ZIP includes the same installer. If Windows or your antivirus blocks the file, stop and check with a guild administrator.
3. Run Setup. It installs for your Windows account in `%LOCALAPPDATA%\MoggerAudit` and adds a Start menu shortcut. **Start with Windows** is optional and off on a new install.
4. Launch Mogger Companion from Setup or the Start menu. Read the data notice and choose **Yes** to enable syncing. Choosing **No** closes the app without configuring sync or sending data. You can open it later to decide.

**Members** get calendar access once a character is on the roster. After creating an event or sending an RSVP in game, use **Save & Sync (Reload)** in the add-on.

**Officers** see **Waiting for approval** while a Discord administrator approves the PC. The app finds WoW folders with Mogger Management System or Mogger Bank OS, including `_retail_`, `_classic_` and `_forever_`, and checks again every 10 minutes. Records queue locally until approval.

**Upgrading from an older installation** — Automatic updates keep working. To add the Start menu shortcut and Windows uninstaller, quit the tray app and run Setup once. Your settings, access key, pending records and startup preference carry over. If you still use the old script, the app asks before removing its startup shortcut.

## Uninstall

Quit the app from its tray icon. Open **Settings > Apps > Installed apps > Mogger Companion > Uninstall**. The uninstaller keeps settings, access keys, logs and pending records unless you explicitly choose to delete them. It leaves WoW and your add-ons alone.

If you installed before Setup was available and have only used automatic updates, choose **Uninstall...** from the tray. It can turn off startup, quit and open the folder so you can delete `MoggerAudit.exe` yourself.

## The tray icon

Click the crest by the clock for the status window. It says in plain words what it syncs (the guild calendar, your events and RSVPs, and for officers the guild records and bank), where each stands, and what to do if anything needs you. Right-click it for:

- **Status...**, **Sync now**
- **Request officer access...**: members' PCs only. Asks an administrator in Discord; calendar access keeps working meanwhile.
- **Ask to join again**: only shown after a request was declined or access removed
- **Sync an MMS export file...** (officers): the manual fallback. Type `/mms audit export` in game, save the text as a `.json` file, and choose it.
- **Pause syncing**: stop sending anything from this PC until you untick it. New records are kept on the PC meanwhile.
- **Retry rejected**: send records Mogbot refused again, after your admin fixes the cause.
- **Check for updates**, **Install updates automatically** (on by default)
- **Open log**, **Settings...**, **Start with Windows**, **Privacy policy**, **Uninstall...**, **Quit**

The icon gets a red dot when something needs attention. Windows notifications say once when your PC is waiting, approved, declined or removed.

## For administrators

Approval cards appear in channel 1577064742068027392 with **Approve**, **Deny** and **Deny and block**. Approve only PCs whose officer and characters you recognise.

- `/companion-list`: every PC, waiting, approved (with its last upload) or revoked.
- `/companion-revoke`: when an officer leaves. Their PC's uploads are refused from its next request, and it can't ask again. The **Revoke access** button on their card does the same.
- `/companion-unblock`: let a revoked or blocked PC ask again.
- `/companion-test`: check the setup and post a test card.
- `/companion-members list`: members' PCs (active, waiting, left the guild, revoked), the roster they're checked against, and any character claimed by two PCs.
- `/companion-members revoke` / `unblock`: turn a member PC's calendar access off or back on.

- `/companion-members departures`: who left the guild, when, and whose access ended.

Member keys need a roster: until an officer's Mogger Audit 2.4.1 with Mogger Companion 1.1.2 has synced once, members' PCs wait.

## How it works

1. MMS and Bank OS save their data when you log out or type `/reload`. WoW writes addon data only at those moments.
2. The companion sees the saved files change, copies new records into its outbox on disk, and uploads them.
3. Mogbot answers with the records it stored and the ones it already had. Only those count as confirmed.
4. It writes MMS confirmations to `AuditAck.lua` in the MMS addon folder. MMS reads it at the next login or `/reload`.

Nothing is lost if Mogbot is down, your internet drops or the PC restarts. Waiting records stay in the outbox and retry on their own: after 1 minute, then longer, up to 1 hour between tries.

## Updates

It checks for a new version every 6 hours and installs it by itself. Before installing, it checks the release's digital signature and the download's fingerprint, so a tampered or fake download is refused. Waiting records, settings and the token are kept. A notification says when it has updated.

To install updates yourself instead, untick **Install updates automatically**. It then tells you once when a version is available, and **Check for updates** installs it.

## If something goes wrong

| Status says | Meaning | Fix |
|---|---|---|
| can't reach Mogbot | Mogbot or your internet is down | Nothing. It retries. |
| Access removed | An administrator revoked this PC | Ask in Discord. Once unblocked, use **Ask to join again**. |
| refused this guild (403) | Mogbot accepts another guild key | Tell your Mogbot admin. |
| switched off (503) | Audit uploads are off in Mogbot | Tell your Mogbot admin. |
| Rejected by Mogbot | Mogbot refused one record as invalid | It's kept aside. Send the Status text to your Mogbot admin, then **Retry rejected** after the fix. |

The log is at `%LOCALAPPDATA%\MoggerAudit\companion.log`.

## Security and privacy

See [PRIVACY.md](PRIVACY.md) for what the app sends, who sees it and how to stop it.

- Each PC gets its own key, issued by Mogbot only after an administrator approves it, and revocable at any time. No key is built into the app.
- The key, and the secret the PC proves itself with, are encrypted with Windows' own per-user protection (DPAPI). Only your Windows account on this PC can read them.
- It refuses to send them over plain `http://`, except to this PC for testing, and refuses to follow a redirect there.
- It holds no Discord token, no Mogbot admin login and no Discord permissions. An officer key can only add audit records and sync the calendar; a member key can only sync the calendar.
- It connects only to your Mogbot address, and to GitHub to check for and download updates.
- It tells Mogbot which characters share this PC, on officers' and members' PCs. Characters the add-on has recorded as outside Mogger are left out. For an officer's PC, Mogbot drops the list 60 days after the PC last sent it, or as soon as its key is revoked.
- The app reads the MMS, Bank OS and Mogger Companion SavedVariables files and writes `AuditAck.lua`, `ClavAIFeed.lua` and `CompanionApp.lua` in the add-ons. Setup manages the shortcut and Windows uninstall entry. The app updates the displayed version after an update and changes startup when you ask.

## Changes from the 1.4.2 script

- One exe with a tray icon and a settings window replaces PowerShell and the `.cmd` files.
- It also finds WoW where Battle.net installed it, not only in the usual folders.
- A single record Mogbot still refuses as too large (HTTP 413) is set aside, as other rejected records are. The script sent it again without pause.
- It keeps its own folder, `%LOCALAPPDATA%\MoggerAudit`. The script's folder is left as it was. Records the script already uploaded may go once more. Mogbot recognizes them as already stored.

## Building from source

The GitHub workflow builds the installer and signs the update manifest on each version tag. See [RELEASING.md](RELEASING.md).

For a local test build use Go 1.24.7 or later. A local build runs in place and never updates itself.

```
go test ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o MoggerAudit.exe .
```

Go embeds the Windows icon, manifest and version from `rsrc_windows_amd64.syso`. When changing `Version` in `core.go`, run `bash res/set-version.sh 2.7.9` with the new version before building. This requires MinGW `windres` and `cpp`. Commit the regenerated object alongside `res/app.rc` and `res/app.manifest`. Use the same version when packaging Setup.
