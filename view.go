package main

import (
	"fmt"
	"strings"
	"time"
)

// SyncRow is one thing the companion keeps in sync, in plain words: what it is,
// where it stands, and a line explaining it.
type SyncRow struct {
	Name   string
	Value  string
	Detail string
	Tone   string // ok, wait, problem
}

// StatusView is what the status window and the tray show, in plain words.
type StatusView struct {
	Headline    string
	Message     string
	Tone        string // ok, wait, problem
	Subtitle    string
	Rows        []SyncRow
	Footer      [][2]string
	CanAskAgain bool
	Officer     bool
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// friendlyTime says when, the way people do: "today 7:23 PM", "yesterday 9:02 AM", "Dec 4, 7:23 PM".
func friendlyTime(s string, now time.Time) string {
	t, ok := parseTime(s)
	if !ok {
		return "never"
	}
	t, now = t.Local(), now.Local()
	day := func(x time.Time) time.Time { y, m, d := x.Date(); return time.Date(y, m, d, 0, 0, 0, 0, x.Location()) }
	switch diff := day(now).Sub(day(t)); {
	case diff == 0:
		return "today " + t.Format("3:04 PM")
	case diff == 24*time.Hour:
		return "yesterday " + t.Format("3:04 PM")
	case t.Year() == now.Year():
		return t.Format("Jan 2, 3:04 PM")
	}
	return t.Format("Jan 2 2006, 3:04 PM")
}

const (
	SubtitleMember  = "Keeps your guild calendar in sync with Discord"
	SubtitleOfficer = "Syncs the guild calendar, records and bank with Mogbot"
)

// View sums up where things stand.
func (a *App) View(c *Config, st *State) StatusView {
	if c == nil {
		return StatusView{Headline: "Not set up", Tone: "problem", Subtitle: SubtitleMember, Message: "Right-click the Mogger Companion icon by the clock and choose Settings."}
	}
	if st == nil {
		st = &State{}
		st.fill()
	}
	if LeftGuild(c) {
		v := StatusView{Headline: "Not in the guild", Tone: "problem", Subtitle: SubtitleMember,
			Message: "No character on this PC is in Mogger, so nothing is synced. If you rejoin, syncing starts again on its own."}
		v.Footer = [][2]string{{"This PC", "Not in the guild"}, {"Characters", characterLines(c)}, {"WoW folder", folderText(c)}}
		return v
	}
	if c.Paused {
		v := StatusView{Headline: "Syncing paused", Tone: "wait", Subtitle: SubtitleMember, Officer: a.IsOfficerPC(c),
			Message: "Nothing is sent from this PC. To start again, right-click the icon by the clock and untick Pause syncing."}
		if v.Officer {
			v.Subtitle = SubtitleOfficer
		}
		v.Footer = [][2]string{{"This PC", "Paused"}, {"WoW folder", folderText(c)}}
		return v
	}
	if !a.IsOfficerPC(c) {
		return a.memberView(c)
	}
	e := a.LoadEnrollment()
	v := StatusView{Tone: "ok", Subtitle: SubtitleOfficer, Officer: true}
	held := a.heldCounts(st)
	moving := st.Waiting() - held.ChatDays - held.Snapshots
	cal := a.calendarRow(c)

	switch {
	case len(c.WowFolders) == 0:
		v.Headline, v.Tone = "Looking for World of Warcraft", "wait"
		v.Message = "No WoW folder with a Mogger add-on was found yet. It looks again every 10 minutes, or choose the folder in Settings."
	case NeedsKey(c):
		head, detail := a.AccessLine(c)
		v.Headline, v.Message, v.Tone = head, detail, "wait"
		if head == "Request declined" || head == "Access removed" {
			v.Tone = "problem"
			v.CanAskAgain = !e.Blocked
		}
		if head == "Can't ask to join yet" {
			v.Tone = "problem"
		}
	case moving > 0 && st.Failures > 0 && st.LastError != "":
		v.Headline, v.Tone = "Can't sync right now", "problem"
		v.Message = problemText(st.LastError)
	case moving > 0:
		v.Headline = "Syncing"
		v.Message = plural(moving, "record is", "records are") + " on the way to Mogbot. Nothing to do: they go up on their own."
	case cal.Tone == "problem":
		v.Headline, v.Tone, v.Message = "Can't sync the calendar", "problem", cal.Detail
	default:
		v.Headline = "All synced"
		v.Message = "Everything from WoW has reached Mogbot and Discord. New activity syncs after you /reload or log out of WoW."
	}

	v.Rows = append(v.Rows, cal)
	if row, ok := a.actionsRow(c); ok {
		v.Rows = append(v.Rows, row)
	}
	w := st.WaitingCounts()
	mms, bank := false, false
	for _, f := range c.WowFolders {
		k := InspectFolder(f)
		mms = mms || k.MMS || k.MMSData
		bank = bank || k.Bank || k.BankData
	}
	if mms || w.Events+w.Snapshots > 0 {
		n := w.Events + w.Snapshots - held.Snapshots
		v.Rows = append(v.Rows, recordsRow("Guild records", n, st, "Joins, leaves, promotions and member counts from Mogger Management System."))
	}
	if bank || w.Bank+w.Inventory > 0 {
		v.Rows = append(v.Rows, recordsRow("Guild bank", w.Bank+w.Inventory, st, "Deposits, withdrawals and bank snapshots from Mogger Bank OS."))
	}
	if w.ChatDays > 0 {
		row := SyncRow{Name: "Chat totals", Value: plural(w.ChatDays, "day waiting", "days waiting"), Tone: "wait",
			Detail: "Daily guild chat counts from Mogger Management System."}
		if held.ChatDays > 0 {
			row.Value = plural(w.ChatDays, "day kept on this PC", "days kept on this PC")
			row.Detail = "Mogbot doesn't accept daily chat totals yet. They're kept, not lost, and sent once it does."
		}
		v.Rows = append(v.Rows, row)
	}
	if len(st.Rejected) > 0 {
		v.Rows = append(v.Rows, SyncRow{Name: "Set aside", Value: plural(len(st.Rejected), "record Mogbot refused", "records Mogbot refused"),
			Detail: "See Details, then Retry rejected after the cause is fixed.", Tone: "problem"})
	}

	access := "Officer"
	if !NeedsKey(c) && e.ApprovedAt != "" {
		access = "Officer · approved " + friendlyTime(e.ApprovedAt, a.Now())
	} else if NeedsKey(c) {
		head, _ := a.AccessLine(c)
		access = "Officer · " + strings.ToLower(head[:1]) + head[1:]
	}
	v.Footer = a.footer(c, access)
	a.noteLastPlayed(c, &v)
	return v
}

// heldCounts are records kept on purpose because this ClavAI doesn't take them yet.
func (a *App) heldCounts(st *State) Counts {
	var h Counts
	w := st.WaitingCounts()
	if st.LastChatNote != "" {
		h.ChatDays = w.ChatDays
	}
	if st.SnapshotsUnsupportedUntil != "" && st.LastSnapshotNote != "" {
		h.Snapshots = w.Snapshots
	}
	return h
}

func recordsRow(name string, waiting int, st *State, detail string) SyncRow {
	if waiting <= 0 {
		value := "All synced"
		if st.LastSuccess != "" {
			value += " · last " + friendlyTime(st.LastSuccess, time.Now())
		}
		return SyncRow{Name: name, Value: value, Detail: detail, Tone: "ok"}
	}
	tone := "wait"
	if st.Failures > 0 && st.LastError != "" {
		tone = "problem"
	}
	return SyncRow{Name: name, Value: plural(waiting, "waiting to sync", "waiting to sync"), Detail: detail, Tone: tone}
}

func folderText(c *Config) string {
	if len(c.WowFolders) == 0 {
		return "None found yet"
	}
	return strings.Join(c.WowFolders, "\n")
}

// calendarRow says how the Mogger Companion calendar stands.
func (a *App) calendarRow(c *Config) SyncRow {
	row := SyncRow{Name: "Guild calendar", Detail: "Discord events show in game after a /reload, and your RSVPs reach Discord."}
	b := a.LoadBridge()
	token, _ := a.bridgeToken(c)
	switch {
	case len(companionFolders(c)) == 0:
		row.Value, row.Tone = "Mogger Companion add-on not found", "wait"
		row.Detail = "Install the add-on to see Discord events in game and RSVP from WoW."
	case token == "":
		row.Value, row.Tone = "Starts once this PC has access", "wait"
	case b.LastError != "" && b.Failures > 1:
		row.Value, row.Tone = "Can't sync right now", "problem"
		row.Detail = problemText(b.LastError)
	case b.LastSyncAt == "":
		row.Value, row.Tone = "Syncing for the first time", "wait"
	default:
		row.Value, row.Tone = "Synced "+friendlyTime(b.LastSyncAt, a.Now())+" · "+plural(b.Events, "upcoming event", "upcoming events"), "ok"
	}
	return row
}

// actionsRow says where the events, RSVPs and signups made in WoW stand.
func (a *App) actionsRow(c *Config) (SyncRow, bool) {
	if len(companionFolders(c)) == 0 {
		return SyncRow{}, false
	}
	if token, _ := a.bridgeToken(c); token == "" {
		return SyncRow{}, false
	}
	b := a.LoadBridge()
	row := SyncRow{Name: "Your events & RSVPs", Tone: "ok",
		Detail: "Create events or RSVP in WoW, then Save & Sync (or /reload) in the add-on."}
	o := b.Outbox
	var parts []string
	if n := o["pending_approval"]; n > 0 {
		parts = append(parts, plural(n, "event waiting for an officer's approval", "events waiting for an officer's approval"))
	}
	if n := o["waiting"]; n > 0 {
		parts = append(parts, plural(n, "guildmate's action waiting for an officer's PC", "guildmates' actions waiting for an officer's PC"))
	}
	if n := o["retry"] + o["sent"]; n > 0 {
		parts = append(parts, plural(n, "being retried", "being retried"))
		row.Tone = "wait"
	}
	if n := o["rejected"] + o["denied"]; n > 0 {
		parts = append(parts, plural(n, "turned down (see the add-on for why)", "turned down (see the add-on for why)"))
	}
	done := o["created"] + o["recorded"]
	switch {
	case len(parts) > 0:
		row.Value = strings.Join(parts, ", ")
		if o["pending_approval"]+o["waiting"] > 0 && row.Tone == "ok" {
			row.Tone = "wait"
		}
	case done > 0:
		row.Value = plural(done, "sent to Discord", "sent to Discord") + ". /reload in WoW to see it"
	default:
		row.Value = "Nothing waiting"
	}
	return row, true
}

// memberView is the status for a member PC: it only syncs the guild calendar.
func (a *App) memberView(c *Config) StatusView {
	head, detail := a.MemberLine()
	v := StatusView{Headline: head, Message: detail, Tone: "wait", Subtitle: SubtitleMember}
	m := a.LoadMembership()
	cal := a.calendarRow(c)
	switch {
	case len(c.WowFolders) == 0:
		v.Headline = "Looking for World of Warcraft"
		v.Message = "No WoW folder with Mogger Companion was found yet. It looks again every 10 minutes, or choose the folder in Settings."
	case m.Status == "revoked" || m.Status == "left":
		v.Tone = "problem"
	case m.Status == "active" && len(companionFolders(c)) == 0:
		v.Headline, v.Tone = "Mogger Companion add-on not found", "problem"
		v.Message = "Install the Mogger Companion add-on, or choose its WoW folder in Settings."
	case m.Status == "active" && cal.Tone == "problem":
		v.Headline, v.Tone, v.Message = "Can't sync right now", "problem", cal.Detail
	case m.Status == "active":
		v.Headline, v.Tone = "All synced", "ok"
		v.Message = "Your guild calendar matches Discord. Anything you create or RSVP to in WoW syncs after a /reload."
	case m.Status == "waiting" || m.Status == "":
		v.Headline = "Getting access"
	}
	v.Rows = []SyncRow{cal}
	if row, ok := a.actionsRow(c); ok {
		v.Rows = append(v.Rows, row)
	}
	access := "Member"
	switch {
	case m.Status == "active" && len(m.Characters) > 0:
		access = "Member · " + strings.Join(displayNames(m.Characters), ", ")
	case m.Status != "active":
		access = "Member · " + strings.ToLower(head[:1]) + head[1:]
	}
	v.Footer = a.footer(c, access)
	a.noteLastPlayed(c, &v)
	return v
}

// displayNames turns "Triss-Merigould" into "Triss Merigould", as the add-on shows names.
func displayNames(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strings.ReplaceAll(n, "-", " ")
	}
	return out
}

func problemText(p string) string {
	if i := strings.Index(p, ": "); i > 0 && i < 20 {
		p = p[i+2:] // drop the time stamp
	}
	return strings.TrimRight(p, ".") + ". Nothing is lost; it keeps trying."
}

func (a *App) footer(c *Config, access string) [][2]string {
	f := [][2]string{{"This PC", access}}
	if lines := characterLines(c); lines != "" {
		f = append(f, [2]string{"Characters", lines})
	}
	return append(f, [2]string{"WoW folder", folderText(c)})
}

// noteLastPlayed says so when the character played last isn't in Mogger: nothing from it syncs.
// WoW only writes add-on data at /reload and logout, so while the game is open this would
// be about the character played before; it waits until WoW closes or saves.
func (a *App) noteLastPlayed(c *Config, v *StatusView) {
	s, ok := lastPlayedOutside(c)
	if !ok || v.Headline != "All synced" || (a.GameRunning != nil && a.GameRunning()) {
		return
	}
	v.Headline, v.Tone = "Last played outside Mogger", "wait"
	v.Message = "You last played " + s.Name + ", who is " + s.Describe() + ", so nothing from " + s.Name +
		" syncs. Your Mogger characters still sync as usual."
}
