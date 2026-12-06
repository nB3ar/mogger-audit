package main

// Zero-setup start: the ClavAI address is built in, the WoW folders are found and
// re-checked, and with no key the PC asks ClavAI to join. An administrator approves
// it in Discord, and the PC collects its own key on its next check.

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultAPIURL is set at build time by the release workflow (MOGGER_CLAVAI_URL).
var DefaultAPIURL = ""

const (
	EnrollRoute       = "/api/v1/companion/enroll"
	EnrollStatusRoute = "/api/v1/companion/enroll/status"
	EnrollInfoRoute   = "/api/v1/companion/enroll/info"
	FolderRescanEvery = 10 * time.Minute
)

// Enrollment is this PC's join request, kept in enroll.json. The secret proves the
// PC to ClavAI and is kept protected the same way as the key.
type Enrollment struct {
	DeviceID        string `json:"deviceId"`
	SecretProtected string `json:"secretProtected"`
	RequestID       string `json:"requestId,omitempty"`
	Status          string `json:"status,omitempty"` // pending, approved, denied, revoked, expired
	Blocked         bool   `json:"blocked,omitempty"`
	AskAgain        bool   `json:"askAgain,omitempty"`
	RequestedAt     string `json:"requestedAt,omitempty"`
	ApprovedAt      string `json:"approvedAt,omitempty"`
	DecidedAt       string `json:"decidedAt,omitempty"`
	LastCheck       string `json:"lastCheck,omitempty"`
	NextCheck       string `json:"nextCheck,omitempty"`
	LastError       string `json:"lastError,omitempty"`
	Failures        int    `json:"failures,omitempty"`
	Told            string `json:"told,omitempty"`     // the status the person was last told about
	InfoSent        string `json:"infoSent,omitempty"` // the characters and guilds ClavAI's card shows
	InfoNext        string `json:"infoNext,omitempty"`
}

func (a *App) enrollPath() string { return filepath.Join(a.DataDir, "enroll.json") }

func (a *App) LoadEnrollment() *Enrollment {
	e := &Enrollment{}
	if data, err := os.ReadFile(a.enrollPath()); err == nil {
		_ = json.Unmarshal(data, e)
	}
	return e
}

func (a *App) saveEnrollment(e *Enrollment) error {
	data, _ := json.MarshalIndent(e, "", "  ")
	return saveAtomic(a.enrollPath(), data)
}

// ---------------------------------------------------------------------------
// Folders
// ---------------------------------------------------------------------------

var addonNames = []string{"MoggerManagementSystem", "MoggerBankOS", "MoggerCompanion"}

func bankAddonDir(wow string) string {
	return filepath.Join(wow, "Interface", "AddOns", "MoggerBankOS")
}

// hasMoggerAddon reports whether a game folder has MMS or Bank OS installed.
func hasMoggerAddon(folder string) bool {
	for _, name := range addonNames {
		if fi, err := os.Stat(filepath.Join(folder, "Interface", "AddOns", name)); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

// addonFoldersUnder returns folder itself when a Mogger addon is installed there, or else
// its game folders (_retail_, _classic_, _forever_ ...) that have one.
func addonFoldersUnder(folder string) []string {
	if hasMoggerAddon(folder) {
		return []string{folder}
	}
	var out []string
	entries, _ := os.ReadDir(folder)
	for _, e := range entries {
		if e.IsDir() && hasMoggerAddon(filepath.Join(folder, e.Name())) {
			out = append(out, filepath.Join(folder, e.Name()))
		}
	}
	return out
}

func containsPath(list []string, p string) bool {
	for _, x := range list {
		if strings.EqualFold(filepath.Clean(x), filepath.Clean(p)) {
			return true
		}
	}
	return false
}

// rescanFolders adds game folders that gained a Mogger addon since the last look.
func (a *App) rescanFolders(c *Config) bool {
	if !c.AutoFolders || a.FindWowFolders == nil {
		return false
	}
	if time.Since(a.lastScan) < FolderRescanEvery {
		return false
	}
	a.lastScan = time.Now()
	added := false
	for _, f := range a.FindWowFolders() {
		if !containsPath(c.WowFolders, f) && !containsPath(c.IgnoredFolders, f) {
			c.WowFolders = append(c.WowFolders, f)
			a.Log("Found a new WoW folder with a Mogger addon: %s", f)
			added = true
		}
	}
	return added
}

// EnsureConfig makes the first settings by itself when this build has a ClavAI address.
func (a *App) EnsureConfig() (*Config, bool, error) {
	c, err := a.LoadConfig()
	if err == nil || !errors.Is(err, ErrNotSetUp) || DefaultAPIURL == "" {
		return c, false, err
	}
	c = &Config{APIURL: DefaultAPIURL, AutoFolders: true}
	if a.FindWowFolders != nil {
		c.WowFolders = a.FindWowFolders()
		a.lastScan = time.Now()
	}
	if err := a.SaveConfig(c); err != nil {
		return nil, false, err
	}
	a.Log("Set itself up: %s, %d WoW folder(s): %s", c.APIURL, len(c.WowFolders), strings.Join(c.WowFolders, "; "))
	return c, true, nil
}

// characters lists the WoW characters on this PC (WTF/Account/*/Realm/Character), so the
// administrator can tell whose PC is asking.
// folderCharacters lists characters from WoW's folders (WTF\Account\<account>\<realm>\<character>).
// On WoW Forever these can differ from the names in game, so the names Mogger Companion
// saves come first (see characterGroups).
func folderCharacters(c *Config) []string {
	var out []string
	for _, wow := range c.WowFolders {
		accounts, _ := os.ReadDir(filepath.Join(wow, "WTF", "Account"))
		for _, acct := range accounts {
			if !acct.IsDir() {
				continue
			}
			realms, _ := os.ReadDir(filepath.Join(wow, "WTF", "Account", acct.Name()))
			for _, realm := range realms {
				if !realm.IsDir() || strings.EqualFold(realm.Name(), "SavedVariables") {
					continue
				}
				chars, _ := os.ReadDir(filepath.Join(wow, "WTF", "Account", acct.Name(), realm.Name()))
				for _, ch := range chars {
					name := ch.Name() + "-" + strings.ReplaceAll(realm.Name(), " ", "")
					if ch.IsDir() && !containsFold(out, name) {
						out = append(out, name)
					}
				}
			}
		}
	}
	sort.Strings(out)
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func guildsOf(st *State) []string {
	var out []string
	for _, info := range st.Installs {
		if info.GuildKey != "" && !containsFold(out, info.GuildKey) {
			out = append(out, info.GuildKey)
		}
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------
// Asking to join
// ---------------------------------------------------------------------------

func randomText(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// NeedsKey is true when this PC has no key: it should ask to join instead of uploading.
func NeedsKey(c *Config) bool {
	return c != nil && c.TokenProtected == "" && os.Getenv("MOGGER_AUDIT_TOKEN") == ""
}

func (a *App) enrollSecret(e *Enrollment) (string, error) {
	if e.SecretProtected == "" {
		return "", errors.New("no secret")
	}
	return a.Unprotect(e.SecretProtected)
}

func (a *App) newIdentity(e *Enrollment) error {
	secret := randomText(32)
	p, err := a.Protect(secret)
	if err != nil {
		return fmt.Errorf("Windows could not protect this PC's secret: %w", err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	*e = Enrollment{DeviceID: hex.EncodeToString(id), SecretProtected: p}
	// Saved before anything is sent, so a crash never leaves a request this PC can't follow.
	return a.saveEnrollment(e)
}

func (a *App) enrollWait(e *Enrollment, d time.Duration) {
	e.NextCheck = a.nowUTC().Add(d).Format(time.RFC3339Nano)
}

// RequestAgain asks ClavAI again after a denial or a revocation.
func (a *App) RequestAgain() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	e := a.LoadEnrollment()
	e.AskAgain, e.NextCheck = true, ""
	return a.saveEnrollment(e)
}

type enrollAnswer struct {
	OK              bool   `json:"ok"`
	Error           string `json:"error"`
	RequestID       string `json:"requestId"`
	Status          string `json:"status"`
	Blocked         bool   `json:"blocked"`
	Token           string `json:"token"`
	Delivered       bool   `json:"delivered"`
	PollAfterSecond int    `json:"pollAfterSeconds"`
}

// enrollStep asks or checks, when it's time. It returns true when the PC just got its key.
func (a *App) enrollStep(c *Config, st *State, force bool) (bool, error) {
	if testAPIURL(c.APIURL) != "" {
		return false, nil
	}
	e := a.LoadEnrollment()
	if e.DeviceID == "" || e.SecretProtected == "" {
		if err := a.newIdentity(e); err != nil {
			return false, err
		}
	}
	if !force && a.until(e.NextCheck) {
		return false, nil
	}
	secret, err := a.enrollSecret(e)
	if err != nil {
		// The secret can't be read (another Windows account, say): start over with a new one.
		a.Log("This PC's join request can't be read any more; asking again with a new one.")
		if err := a.newIdentity(e); err != nil {
			return false, err
		}
		if secret, err = a.enrollSecret(e); err != nil {
			return false, err
		}
	}

	host, _ := os.Hostname()
	route := EnrollStatusRoute
	body := map[string]any{"deviceId": e.DeviceID, "secret": secret}
	ask := e.RequestID == "" || e.Status == "expired" || e.AskAgain
	if ask {
		route = EnrollRoute
		body = map[string]any{
			"schemaVersion": 1, "deviceId": e.DeviceID, "secret": secret, "deviceName": host,
			"windowsUser": os.Getenv("USERNAME"), "characters": characters(c), "guilds": guildsOf(st),
			"appVersion": Version, "again": e.AskAgain,
		}
	}
	payload, _ := toJSON(body)
	r := a.post(strings.TrimRight(c.APIURL, "/")+route, "", payload)
	e.LastCheck = a.stamp()

	var ans enrollAnswer
	if r.Data != nil {
		raw, _ := json.Marshal(r.Data)
		_ = json.Unmarshal(raw, &ans)
	}
	if r.Status != 200 || !ans.OK {
		reason := strings.TrimRight(strings.TrimSpace(errorText(r)), ".")
		switch {
		case r.Status == 404 || r.Status == 403:
			// ClavAI doesn't know this PC (its records were reset) or the id is taken: start a fresh request.
			a.Log("ClavAI doesn't recognise this PC's join request (%d: %s); asking again.", r.Status, reason)
			if err := a.newIdentity(e); err != nil {
				return false, err
			}
			a.enrollWait(e, time.Minute)
		case r.Status == 503:
			e.LastError = "join requests are switched off in ClavAI"
			a.enrollWait(e, time.Hour)
		case r.Status == 0:
			e.Failures++
			e.LastError = "can't reach ClavAI: " + reason
			a.enrollWait(e, time.Duration(math.Min(600, 60*math.Pow(2, float64(min(e.Failures, 6)-1))))*time.Second)
		default:
			e.Failures++
			e.LastError = fmt.Sprintf("HTTP %d: %s", r.Status, reason)
			a.enrollWait(e, time.Duration(math.Min(3600, 60*math.Pow(2, float64(min(e.Failures, 6)-1))))*time.Second)
		}
		_ = a.saveEnrollment(e)
		return false, nil
	}

	e.Failures, e.LastError, e.RequestID, e.Blocked = 0, "", ans.RequestID, ans.Blocked
	if ask {
		e.AskAgain = false
		e.InfoSent = infoPrint(body["characters"].([]string), body["guilds"].([]string))
		if ans.Status == "pending" && e.Status != "pending" {
			e.RequestedAt = a.stamp()
			a.Log("Asked ClavAI to join (request %s). An administrator approves it in Discord.", ans.RequestID)
		}
	}
	prev := e.Status
	e.Status = ans.Status
	poll := time.Duration(max(ans.PollAfterSecond, 30)) * time.Second
	got := false
	switch ans.Status {
	case "pending":
		a.enrollWait(e, poll)
	case "expired":
		a.enrollWait(e, poll) // the next step asks again
	case "approved":
		switch {
		case ans.Token != "":
			p, err := a.Protect(ans.Token)
			if err != nil {
				e.LastError = "Windows could not protect the key: " + err.Error()
				a.enrollWait(e, poll)
				break
			}
			c.TokenProtected = p
			if err := a.SaveConfig(c); err != nil {
				e.LastError = "the key could not be saved: " + err.Error()
				a.enrollWait(e, poll)
				break
			}
			e.ApprovedAt = a.stamp()
			got = true
			a.Log("Approved: this PC has its own key and syncs from now on (request %s).", ans.RequestID)
			a.enrollWait(e, 24*time.Hour)
		case NeedsKey(c):
			e.LastError = "ClavAI already gave this PC its key, and it was lost. Ask an administrator to revoke and unblock this PC, then ask again."
			a.enrollWait(e, 6*time.Hour)
		default:
			a.enrollWait(e, 24*time.Hour)
		}
	case "denied", "revoked":
		if prev != ans.Status {
			a.Log("ClavAI says this PC is %s%s.", ans.Status, map[bool]string{true: " and blocked", false: ""}[ans.Blocked])
		}
		if ans.Status == "revoked" && c.TokenProtected != "" {
			c.TokenProtected = "" // stop uploading; the data stays on this PC
			_ = a.SaveConfig(c)
		}
		a.enrollWait(e, 24*time.Hour)
	default:
		a.enrollWait(e, poll)
	}
	return got, a.saveEnrollment(e)
}

func infoPrint(chars, guilds []string) string {
	return Version + "|" + strings.Join(chars, ",") + "|" + strings.Join(guilds, ",")
}

// reportInfo keeps the card in Discord up to date. A PC often asks to join before its
// WoW folder is added or before anyone logs in, so the request goes out with no
// characters or guild. When they turn up, the PC tells ClavAI, and the card fills in.
func (a *App) reportInfo(c *Config, st *State) {
	if testAPIURL(c.APIURL) != "" {
		return
	}
	e := a.LoadEnrollment()
	if e.DeviceID == "" || e.SecretProtected == "" || e.RequestID == "" || e.Blocked || e.Status == "denied" || e.Status == "revoked" {
		return
	}
	chars, guilds := characters(c), guildsOf(st)
	if len(chars) == 0 && len(guilds) == 0 {
		return
	}
	now := infoPrint(chars, guilds)
	if now == e.InfoSent || a.until(e.InfoNext) {
		return
	}
	secret, err := a.enrollSecret(e)
	if err != nil {
		return
	}
	payload, _ := toJSON(map[string]any{"deviceId": e.DeviceID, "secret": secret, "characters": chars, "guilds": guilds, "appVersion": Version})
	r := a.post(strings.TrimRight(c.APIURL, "/")+EnrollInfoRoute, "", payload)
	switch {
	case r.Status == 200:
		e.InfoSent, e.InfoNext = now, ""
		a.Log("Told ClavAI this PC's characters (%d) and guild(s): %s.", len(chars), strings.Join(guilds, ", "))
	case r.Status == 404:
		e.InfoNext = a.nowUTC().Add(6 * time.Hour).Format(time.RFC3339Nano) // an older ClavAI without this route
	default:
		e.InfoNext = a.nowUTC().Add(time.Hour).Format(time.RFC3339Nano)
	}
	_ = a.saveEnrollment(e)
}

// AccessLine says where this PC stands with ClavAI, for Status and the tray.
func (a *App) AccessLine(c *Config) (headline, detail string) {
	if c != nil && NeedsKey(c) && !a.IsOfficerPC(c) {
		return a.MemberLine()
	}
	e := a.LoadEnrollment()
	switch {
	case c == nil:
		return "Not set up", "Open Settings from the tray menu."
	case !NeedsKey(c):
		if e.ApprovedAt != "" {
			return "Approved", "Approved " + localTime(e.ApprovedAt) + ". This PC syncs on its own."
		}
		return "Has a key", "This PC syncs on its own."
	case e.Status == "denied" && e.Blocked:
		return "Request declined", "An administrator declined this PC and blocked new requests. Ask in Discord if that's a mistake."
	case e.Status == "denied":
		return "Request declined", "An administrator declined this PC. Use \"Ask to join again\" if that was a mistake."
	case e.Status == "revoked" && e.Blocked:
		return "Access removed", "An administrator removed this PC's officer access. It no longer syncs guild records."
	case e.Status == "revoked":
		return "Access removed", "This PC can ask again with \"Ask to join again\"."
	case e.LastError != "" && e.Status != "pending":
		return "Can't ask to join yet", e.LastError + ". It keeps trying."
	case e.Status == "pending":
		return "Waiting for approval", "Please DM PSL God on Discord for permission. Syncing starts on its own once approved."
	default:
		return "Asking to join", "Contacting ClavAI to ask for this PC's key."
	}
}
