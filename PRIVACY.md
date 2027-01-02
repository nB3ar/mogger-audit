# Mogger Companion privacy policy

Last updated January 1, 2027. Applies to Mogger Companion for Windows, version 2.7.9 and later.

Mogger Companion is a free app run by volunteers of Mogger, a World of Warcraft guild. This policy says what the app reads, what it sends, who sees it and how to stop it.

## In short

- The app sends game data to **Mogbot**, the guild's own server, so the guild's calendar and records work in WoW and Discord.
- It does not send your chat messages, passwords, Battle.net account name or email address.
- It has no advertising, analytics or tracking, and we don't sell the data.
- You can stop all syncing at any time: right-click the icon by the clock and tick **Pause syncing**.

## What the app sends to Mogbot

**From every PC**

- The names of the WoW characters on the PC. Characters the add-on has recorded as outside Mogger are left out.
- The PC's name, a random ID for the installation, and the app's version.
- What you do in the Mogger Companion add-on that needs Discord, such as creating events, RSVPs, dungeon signups, crafting and supply requests, commendations and the code that links your Discord account. This includes text you type into them, such as an event description.
- Data the add-on saves about the guild: the roster (names, ranks, levels, classes, online status and last seen), group records (host, members, dungeon and time) and which guildmates use the add-ons, with their versions. This covers guild members who don't use the app.

**From officers' PCs, also**

- Your Windows user name and guild name, in the request to join. An administrator uses them to recognise the PC.
- Guild records from Mogger Management System: joins, leaves, promotions and demotions with the characters involved, member counts, and the number of guild chat messages each day. The app sends the count only, never the messages.
- Guild bank records from Mogger Bank OS: deposits, withdrawals and other bank transactions with the character, item, amount and time, and what the bank holds.

As with any internet service, Mogbot and the companies that host and protect it receive your IP address when the app connects.

## What the app reads but doesn't send

To find WoW, the app looks at Battle.net's list of installed games, WoW's entries in the Windows registry and the usual game folders. It reads the files that Mogger add-ons save. It doesn't read other personal files.

## What stays on your PC

Setup installs the program in `%LOCALAPPDATA%\MoggerAudit` for your account and adds a Start menu shortcut and an entry in Windows Installed apps. The app keeps its settings, a log, records waiting to be sent and its access key in the same folder. Windows encrypts the key for your Windows account.

## How the data is used and who sees it

Mogbot uses the data to run the guild: the shared calendar, group sign-ups, ranks and points, recruiting credit, the guild bank and officer tools.

- **Guild members** can see events, sign-ups, points, contest results and donations in the add-on and in Discord.
- **Officers and administrators** can also see guild records, the characters on a PC, and PC names. Administrators see an officer's Windows user name on the join request.
- **The public** can see some guild information on [mogger.win](https://www.mogger.win), such as the calendar, guild totals, and character names with their donations and bank activity.

Data reaches these services as part of that: Discord, where Mogbot posts, and the providers that host and protect Mogbot and the website. We don't give it to anyone else unless the law requires it.

## Updates

The app asks GitHub whether a new version exists and downloads it from there. GitHub receives your IP address and the app's version, but no guild data. This carries on while syncing is paused. To stop the automatic check, quit the app.

## How long Mogbot keeps it

- Guild records, bank records, events and points are kept while the guild uses them. They have no fixed deletion date.
- The list of characters on an officer's PC is no longer used 60 days after the PC last sent it, or as soon as its access is revoked.
- Access ends when your characters leave the guild.

## Your choices

- **Choose whether to sync.** After installation, the app shows a summary of this policy before it configures syncing. Choosing No closes the app without sending data. The program stays installed.
- **Choose whether to start with Windows** in Setup or from the tray menu. This is off on a fresh install. If you enable startup and decline syncing, the app will ask again at next launch.
- **Pause syncing** from the tray menu. The app then sends nothing to Mogbot. It keeps new guild records on your PC and sends them if you resume.
- **Uninstall** from Windows Installed apps. You can keep or delete your settings, access keys, logs and pending records. Older copies updated without Setup have removal instructions under **Uninstall...** in the tray menu.
- **Ask for a copy, a correction or deletion** of data about you by contacting an officer in the [Mogger Discord](https://discord.com/invite/CQ5W3KWR). We may keep guild records that involve other members, such as bank history.

## Security

The app only sends data over encrypted HTTPS connections. Each PC has its own access key, which an administrator can revoke.

## Children

The app is meant for people old enough to have their own Discord and Battle.net accounts.

## Changes

We'll update this page when the app's data use changes. Its [history](https://github.com/nB3ar/mogger-audit/commits/main/PRIVACY.md) shows every version.
