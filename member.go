package main

// Two kinds of access.
//
// Officers' PCs ask to join and wait for approval in Discord (enroll.go). Their key
// uploads audit and bank data and syncs the calendar. Every other PC is a member PC:
// it gets a member key from ClavAI on its own, as long as one of its characters is
// on the guild roster, and that key only syncs the Mogger Companion calendar.
//
// A PC counts as an officer's when Mogger Management System or Mogger Bank OS is
// installed (officer add-ons), when it already holds an officer key or a join
// request, or when someone chose "Request officer access" in the tray menu. An
// officer's PC without a working officer key (waiting, declined or revoked) still
// gets member access, so its calendar keeps working.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const MemberRoute = "/api/v1/companion/member"

// Membership is this PC's member key, kept in member.json.
type Membership struct {
	DeviceID        string   `json:"deviceId,omitempty"`
	SecretProtected string   `json:"secretProtected,omitempty"`
	TokenProtected  string   `json:"tokenProtected,omitempty"`
	Status          string   `json:"status,omitempty"` // active, waiting, left, revoked
	Message         string   `json:"message,omitempty"`
	Characters      []string `json:"characters,omitempty"` // the characters ClavAI lets this PC speak for
	Sent            string   `json:"sent,omitempty"`       // the characters last sent
	NextCheck       string   `json:"nextCheck,omitempty"`
	LastError       string   `json:"lastError,omitempty"`
	Failures        int      `json:"failures,omitempty"`
	Told            string   `json:"told,omitempty"` // the status the person was last told about
}

func (a *App) memberPath() string { return filepath.Join(a.DataDir, "member.json") }

func (a *App) LoadMembership() *Membership {
	m := &Membership{}
	if data, err := os.ReadFile(a.memberPath()); err == nil {
		_ = json.Unmarshal(data, m)
	}
	return m
}

func (a *App) saveMembership(m *Membership) error {
	data, _ := json.MarshalIndent(m, "", "  ")
	return saveAtomic(a.memberPath(), data)
}

// officerAddons reports whether any WoW folder has Mogger Management System or Mogger Bank OS.
func officerAddons(c *Config) bool {
	for _, f := range c.WowFolders {
		k := InspectFolder(f)
		if k.MMS || k.Bank || k.MMSData || k.BankData {
			return true
		}
	}
	return false
}

// IsOfficerPC decides which kind of access this PC asks for.
func (a *App) IsOfficerPC(c *Config) bool {
	if c == nil {
		return false
	}
	if !NeedsKey(c) || c.OfficerAccess || officerAddons(c) {
		return true
	}
	return a.LoadEnrollment().RequestID != ""
}

// RequestOfficerAccess switches a member PC to asking for an officer key in Discord.
func (a *App) RequestOfficerAccess() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.LoadConfig()
	if err != nil {
		return err
	}
	c.OfficerAccess = true
	if err := a.SaveConfig(c); err != nil {
		return err
	}
	e := a.LoadEnrollment()
	if e.Status == "denied" || e.Status == "revoked" {
		e.AskAgain = true
	}
	e.NextCheck = ""
	return a.saveEnrollment(e)
}

func (a *App) memberToken(m *Membership) string {
	if m.TokenProtected == "" {
		return ""
	}
	t, err := a.Unprotect(m.TokenProtected)
	if err != nil {
		return ""
	}
	return t
}

type memberAnswer struct {
	OK               bool     `json:"ok"`
	Error            string   `json:"error"`
	Status           string   `json:"status"`
	Message          string   `json:"message"`
	Characters       []string `json:"characters"`
	ClaimedElsewhere []string `json:"claimedElsewhere"`
	Token            string   `json:"token"`
	PollAfterSeconds int      `json:"pollAfterSeconds"`
}

// memberStep gets or checks this PC's member key when it's time: on first run,
// every few hours, whenever its characters change, and when ClavAI refused the key.
func (a *App) memberStep(c *Config, force bool) {
	if testAPIURL(c.APIURL) != "" {
		return
	}
	m := a.LoadMembership()
	groups := characterGroups(c)
	chars := allNames(groups)
	if len(chars) == 0 {
		if m.Status == "" {
			m.Status, m.Message = "waiting", "No World of Warcraft characters found yet. Log in once, or choose the WoW folder in Settings."
			_ = a.saveMembership(m)
		}
		return
	}
	sent := strings.Join(chars, ",")
	haveToken := a.memberToken(m) != ""
	if !force && sent == m.Sent && a.until(m.NextCheck) {
		return
	}
	if m.DeviceID == "" || m.SecretProtected == "" {
		p, err := a.Protect(randomText(32))
		if err != nil {
			a.Log("Windows could not protect this PC's member secret: %v", err)
			return
		}
		id := make([]byte, 16)
		_, _ = rand.Read(id)
		*m = Membership{DeviceID: hex.EncodeToString(id), SecretProtected: p}
		if err := a.saveMembership(m); err != nil {
			return
		}
	}
	secret, err := a.Unprotect(m.SecretProtected)
	if err != nil {
		a.Log("This PC's member secret can't be read any more; starting over.")
		_ = os.Remove(a.memberPath())
		return
	}
	host, _ := os.Hostname()
	payload, _ := toJSON(map[string]any{"deviceId": m.DeviceID, "secret": secret, "characters": chars, "characterGroups": groups, "deviceName": host,
		"windowsUser": os.Getenv("USERNAME"), "appVersion": Version, "haveToken": haveToken})
	r := a.post(strings.TrimRight(c.APIURL, "/")+MemberRoute, "", payload)
	var ans memberAnswer
	if r.Data != nil {
		raw, _ := json.Marshal(r.Data)
		_ = json.Unmarshal(raw, &ans)
	}
	if r.Status != 200 || !ans.OK {
		m.Failures++
		m.LastError = errorText(r)
		if r.Status == 0 {
			m.LastError = "can't reach ClavAI (" + m.LastError + ")"
		} else if r.Status == 404 && ans.Error == "" {
			m.LastError = "this ClavAI doesn't give member keys yet"
		}
		wait := time.Duration(min(60, 5*m.Failures)) * time.Minute
		if r.Status == 404 && ans.Error == "Unknown PC." {
			// ClavAI no longer knows this PC (its data was reset): start over.
			_ = os.Remove(a.memberPath())
			a.Log("ClavAI didn't recognise this PC's member identity; making a new one.")
			return
		}
		m.NextCheck = a.nowUTC().Add(wait).Format(time.RFC3339Nano)
		_ = a.saveMembership(m)
		a.Log("Member access check failed: %s.", m.LastError)
		return
	}
	before := m.Status
	m.Failures, m.LastError, m.Sent = 0, "", sent
	m.Status, m.Message, m.Characters = ans.Status, ans.Message, ans.Characters
	if ans.Token != "" {
		if p, err := a.Protect(ans.Token); err == nil {
			m.TokenProtected = p
		}
	}
	if ans.Status != "active" && ans.Status != "" {
		m.TokenProtected = "" // ClavAI refuses it anyway
	}
	poll := ans.PollAfterSeconds
	if poll < 300 {
		poll = 3600
	}
	m.NextCheck = a.nowUTC().Add(time.Duration(poll) * time.Second).Format(time.RFC3339Nano)
	_ = a.saveMembership(m)
	if before != m.Status {
		switch m.Status {
		case "active":
			a.Log("Member access on for %s. The guild calendar syncs on its own.", strings.Join(m.Characters, ", "))
		default:
			a.Log("Member access: %s", m.Message)
		}
	}
}

// MemberLine says where member access stands, for the status window.
func (a *App) MemberLine() (headline, detail string) {
	m := a.LoadMembership()
	switch {
	case m.Status == "active":
		return "Member", fmt.Sprintf("Calendar access for %s.", strings.Join(m.Characters, ", "))
	case m.Status == "revoked":
		return "Access removed", "An officer turned off this PC's calendar access. Ask an officer in Discord."
	case m.Status == "left":
		return "Not in the guild", "None of this PC's characters is in the guild any more, so calendar access stopped."
	case m.LastError != "":
		return "Can't get access yet", m.LastError + ". It keeps trying."
	case m.Message != "":
		return "Waiting", m.Message
	default:
		return "Getting access", "Asking ClavAI for this PC's calendar access."
	}
}
