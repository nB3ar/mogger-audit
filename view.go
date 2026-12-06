package main

import (
	"fmt"
	"strings"
)

// StatusView is what the status window and the tray show, in plain words.
type StatusView struct {
	Headline    string
	Message     string
	Tone        string // ok, wait, problem
	Facts       [][2]string
	CanAskAgain bool
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// View sums up where things stand.
func (a *App) View(c *Config, st *State) StatusView {
	if c == nil {
		return StatusView{Headline: "Not set up", Tone: "problem", Message: "Right-click the Mogger Audit icon by the clock and choose Settings."}
	}
	if st == nil {
		st = &State{}
		st.fill()
	}
	e := a.LoadEnrollment()
	waiting := st.Waiting()
	v := StatusView{Tone: "ok"}

	switch {
	case len(c.WowFolders) == 0:
		v.Headline, v.Tone = "Looking for World of Warcraft", "wait"
		v.Message = "No WoW folder with a Mogger add-on (Mogger Companion, Mogger Management System or Mogger Bank OS) was found yet. It looks again every 10 minutes, or choose the folder in Settings."
	case !a.IsOfficerPC(c):
		return a.memberView(c)
	case NeedsKey(c):
		head, detail := a.AccessLine(c)
		v.Headline, v.Message = head, detail
		v.Tone = "wait"
		if head == "Request declined" || head == "Access removed" {
			v.Tone = "problem"
			v.CanAskAgain = !e.Blocked
		}
		if head == "Can't ask to join yet" {
			v.Tone = "problem"
		}
	case waiting > 0 && st.Failures > 0 && st.LastError != "":
		v.Headline, v.Tone = "Can't upload right now", "problem"
		v.Message = problemText(st.LastError)
	case waiting > 0:
		v.Headline = "Uploading"
		v.Message = plural(waiting, "record is", "records are") + " waiting. They go up on their own."
	default:
		v.Headline = "All uploaded"
		v.Message = "Everything from WoW has reached ClavAI. New records upload after you log out of WoW or type /reload."
	}

	access, _ := a.AccessLine(c)
	w := st.WaitingCounts()
	waitText := "Nothing"
	if waiting > 0 {
		var parts []string
		for _, p := range []struct {
			n         int
			one, many string
		}{{w.Events, "audit event", "audit events"}, {w.Snapshots, "member count", "member counts"}, {w.ChatDays, "chat day", "chat days"}, {w.Bank, "bank transaction", "bank transactions"}, {w.Inventory, "bank snapshot", "bank snapshots"}} {
			if p.n > 0 {
				parts = append(parts, plural(p.n, p.one, p.many))
			}
		}
		waitText = strings.Join(parts, ", ")
	}
	folders := "None found yet"
	if len(c.WowFolders) > 0 {
		folders = strings.Join(c.WowFolders, "\n")
	}
	v.Facts = [][2]string{
		{"Access", access},
		{"Waiting to upload", waitText},
		{"Last upload", localTime(st.LastSuccess)},
		{"Calendar", a.CalendarLine(c)},
		{"WoW folders", folders},
	}
	if len(st.Rejected) > 0 {
		v.Facts = append(v.Facts, [2]string{"Set aside", plural(len(st.Rejected), "record ClavAI refused (see Details)", "records ClavAI refused (see Details)")})
	}
	return v
}

func problemText(p string) string {
	if i := strings.Index(p, ": "); i > 0 && i < 20 {
		p = p[i+2:] // drop the time stamp
	}
	return strings.TrimRight(p, ".") + ". Nothing is lost; it keeps trying."
}

// memberView is the status for a member PC: it only syncs the guild calendar.
func (a *App) memberView(c *Config) StatusView {
	head, detail := a.MemberLine()
	v := StatusView{Headline: head, Message: detail, Tone: "wait"}
	m := a.LoadMembership()
	b := a.LoadBridge()
	switch {
	case m.Status == "revoked" || m.Status == "left":
		v.Tone = "problem"
	case m.Status == "active" && len(companionFolders(c)) == 0:
		v.Headline, v.Tone = "Mogger Companion not found", "problem"
		v.Message = "Install the Mogger Companion add-on, or choose its WoW folder in Settings."
	case m.Status == "active" && b.LastError != "":
		v.Headline, v.Tone = "Can't sync right now", "problem"
		v.Message = problemText(b.LastError)
	case m.Status == "active":
		v.Headline, v.Tone = "Calendar connected", "ok"
		v.Message = "Your guild calendar syncs with Discord. New events and RSVPs go up after you /reload or log out in WoW."
	}
	folders := "None found yet"
	if len(c.WowFolders) > 0 {
		folders = strings.Join(c.WowFolders, "\n")
	}
	access := "Member"
	if m.Status != "active" {
		access = head
	}
	v.Facts = [][2]string{
		{"Access", access + ". Officers: Request officer access in the tray menu."},
		{"Calendar", a.CalendarLine(c)},
		{"WoW folders", folders},
	}
	return v
}
