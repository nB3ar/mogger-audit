package main

// What the app tells people about their data. PRIVACY.md has the full policy; when what the
// app sends changes, both must change with it.

const PrivacyURL = "https://github.com/nB3ar/mogger-audit/blob/main/PRIVACY.md"

// PrivacyNotice is shown before the app sets itself up. Nothing is sent before that.
const PrivacyNotice = "Welcome to " + AppName + ".\n\n" +
	"It syncs Mogger's guild calendar between WoW and Discord. It copies itself to your user folder and starts with Windows.\n\n" +
	"To do that, it sends these to Mogbot, the guild's server:\n" +
	"•  the names of the WoW characters on this PC, and this PC's name\n" +
	"•  events, RSVPs and other actions you make in the Mogger Companion add-on\n" +
	"•  the guild roster, group records and add-on versions that the add-on saves\n" +
	"•  on officers' PCs: guild records, guild bank activity and your Windows user name\n\n" +
	"It never sends your chat messages or passwords. You can pause syncing at any time from its icon by the clock.\n\n" +
	"Privacy policy: " + PrivacyURL
