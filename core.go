// Mogger Audit companion: uploads Mogger Management System (MMS) audit data and
// Mogger Bank OS transactions and inventory snapshots to ClavAI.
//
// This is a port of MoggerAuditCompanion.ps1 1.4.2. The wire format, the outbox
// rules and the confirmations written back to MMS are the script's, unchanged.
// Only the shell differs: one exe with a tray icon instead of PowerShell and .cmd files.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	AppName        = "Mogger Companion" // shown to people; AppID and the file names stay MoggerAudit so installs and updates carry on
	AppID          = "MoggerAudit"
	Route          = "/api/v1/guild-audit/events"
	BankRoute      = "/api/v1/guild-bank/transactions"
	InventoryRoute = "/api/v1/guild-bank/inventory"
	MaxBatch       = 500        // ClavAI's limit per request
	MaxBodyBytes   = 900 * 1024 // under ClavAI's 1 MiB limit
	PollSeconds    = 30
	KeepAckedDays  = 120 // longer than MMS keeps confirmed events (90 days)
	isoMillis      = "2006-01-02T15:04:05.000Z"
)

// Set at build time by the release workflow (-ldflags -X). A local build keeps the
// version below and has no update source, so it never updates itself.
var (
	Version         = "2.7.8"
	UpdateRepo      = "" // "owner/repo" on GitHub
	UpdatePublicKey = "" // the release signing key's public half
)

// App holds everything one companion needs. All work on the outbox goes through mu,
// so "Upload now" never races the background pass.
type App struct {
	DataDir    string
	ConfigPath string
	StatePath  string
	LogPath    string
	Echo       bool // also print log lines (the command-line build)

	// Protect and Unprotect keep the key and the join secret (Windows DPAPI on Windows).
	Protect   func(string) (string, error)
	Unprotect func(string) (string, error)
	// FindWowFolders finds game folders with a Mogger addon (Windows only).
	FindWowFolders func() []string
	// GameRunning reports whether WoW is open (Windows only). While it is, the add-on's
	// saved data is from the last /reload or logout, not the character being played.
	GameRunning func() bool

	lastScan    time.Time
	authRefused bool // ClavAI refused the key during this pass
	Now         func() time.Time

	mu    sync.Mutex
	logMu sync.Mutex
	http  *http.Client
}

func NewApp(dataDir string) *App {
	return &App{
		DataDir:    dataDir,
		ConfigPath: filepath.Join(dataDir, "config.json"),
		StatePath:  filepath.Join(dataDir, "state.json"),
		LogPath:    filepath.Join(dataDir, "companion.log"),
		Now:        time.Now,
		Protect:    func(s string) (string, error) { return "plain:" + s, nil }, // test builds only; Windows uses DPAPI
		Unprotect: func(s string) (string, error) {
			if strings.HasPrefix(s, "plain:") {
				return strings.TrimPrefix(s, "plain:"), nil
			}
			return "", errors.New("token protection needs Windows; set MOGGER_AUDIT_TOKEN instead")
		},
		http: &http.Client{Timeout: 60 * time.Second, CheckRedirect: stayOnHTTPS},
	}
}

func (a *App) nowUTC() time.Time { return a.Now().UTC() }
func (a *App) stamp() string     { return a.nowUTC().Format(time.RFC3339Nano) }

// ---------------------------------------------------------------------------
// Log
// ---------------------------------------------------------------------------

func (a *App) Log(format string, args ...any) {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	line := a.Now().Format("2006-01-02 15:04:05") + "  " + fmt.Sprintf(format, args...)
	_ = os.MkdirAll(a.DataDir, 0o700)
	if fi, err := os.Stat(a.LogPath); err == nil && fi.Size() > 1<<20 {
		_ = os.Rename(a.LogPath, a.LogPath+".old")
	}
	nl := "\n"
	if runtime.GOOS == "windows" {
		nl = "\r\n"
	}
	if f, err := os.OpenFile(a.LogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.WriteString(line + nl)
		_ = f.Close()
	}
	if a.Echo {
		fmt.Println(line)
	}
}

// saveAtomic writes to a temp file, then swaps it in, so a crash never leaves half a file.
func saveAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// toJSON encodes compactly, without escaping <, > and & (ClavAI reads plain JSON).
func toJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func decodeJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(v)
}

// ---------------------------------------------------------------------------
// Config and state
// ---------------------------------------------------------------------------

type Config struct {
	APIURL         string   `json:"apiUrl"`
	TokenProtected string   `json:"tokenProtected"`
	WowFolders     []string `json:"wowFolders"`
	Version        string   `json:"version"`
	AutoUpdate     *bool    `json:"autoUpdate,omitempty"`     // missing means on
	AutoFolders    bool     `json:"autoFolders,omitempty"`    // look for new WoW folders now and then
	IgnoredFolders []string `json:"ignoredFolders,omitempty"` // removed in settings: automatic finding skips them
	Paused         bool     `json:"paused,omitempty"`         // syncing paused from the tray menu: nothing is sent
	OfficerAccess  bool     `json:"officerAccess,omitempty"`  // asked for officer access from the tray menu
}

func (c *Config) AutoUpdateOn() bool { return c == nil || c.AutoUpdate == nil || *c.AutoUpdate }

var ErrNotSetUp = errors.New("not set up yet")

func (a *App) LoadConfig() (*Config, error) {
	data, err := os.ReadFile(a.ConfigPath)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(bytes.TrimSpace(data)) == 0) {
		return nil, ErrNotSetUp
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := decodeJSON(data, &c); err != nil {
		return nil, fmt.Errorf("config.json can't be read: %w", err)
	}
	return &c, nil
}

func (a *App) SaveConfig(c *Config) error {
	c.Version = Version
	c.APIURL = strings.TrimRight(c.APIURL, "/")
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return saveAtomic(a.ConfigPath, data)
}

// The token is kept encrypted with Windows' own per-user protection (DPAPI).
// MOGGER_AUDIT_TOKEN overrides it, as in the script.
func (a *App) token(c *Config) (string, error) {
	if t := os.Getenv("MOGGER_AUDIT_TOKEN"); t != "" {
		return t, nil
	}
	if c.TokenProtected == "" {
		return "", errors.New("no API token saved; open Settings and enter it")
	}
	return a.Unprotect(c.TokenProtected)
}

type InstallInfo struct {
	Wow      string `json:"wow"`
	GuildKey string `json:"guildKey"`
}

type OutboxItem struct {
	Kind        string       `json:"kind"` // event, snapshot, chatday, banktransaction
	Install     string       `json:"install"`
	GuildKey    string       `json:"guildKey"`
	Event       *ApiEvent    `json:"event,omitempty"`
	Snapshot    *ApiSnapshot `json:"snapshot,omitempty"`
	ChatDay     *ChatDay     `json:"chatDay,omitempty"`
	Transaction *BankTx      `json:"transaction,omitempty"`
	QueuedAt    string       `json:"queuedAt"`
	Error       string       `json:"error,omitempty"` // set when ClavAI rejected it
	At          string       `json:"at,omitempty"`
}

type AckEntry struct {
	Kind      string `json:"kind"`
	Install   string `json:"install"`
	At        string `json:"at"`
	Messages  *int64 `json:"messages,omitempty"`  // chat days: the total ClavAI confirmed
	ScannedAt int64  `json:"scannedAt,omitempty"` // bank inventory
}

type InventoryEntry struct {
	Install  string    `json:"install"`
	GuildKey string    `json:"guildKey"`
	Snapshot Inventory `json:"snapshot"`
	QueuedAt string    `json:"queuedAt"`
}

type State struct {
	Files           map[string]int64           `json:"files"`
	BankFiles       map[string]int64           `json:"bankFiles"`
	Outbox          map[string]*OutboxItem     `json:"outbox"`
	Acked           map[string]*AckEntry       `json:"acked"`
	Rejected        map[string]*OutboxItem     `json:"rejected"`
	Installs        map[string]InstallInfo     `json:"installs"`
	InventoryOutbox map[string]*InventoryEntry `json:"inventoryOutbox"`

	Failures                  int    `json:"failures"`
	RetryAfter                string `json:"retryAfter,omitempty"`
	LastError                 string `json:"lastError,omitempty"`
	LastSuccess               string `json:"lastSuccess,omitempty"`
	LastResult                string `json:"lastResult,omitempty"`
	LastCheck                 string `json:"lastCheck,omitempty"`
	SnapshotsUnsupportedUntil string `json:"snapshotsUnsupportedUntil,omitempty"`
	LastSnapshotNote          string `json:"lastSnapshotNote,omitempty"`
	ChatUnsupportedUntil      string `json:"chatUnsupportedUntil,omitempty"`
	LeftGuild                 bool   `json:"leftGuild,omitempty"` // every character on this PC left Mogger: nothing syncs
	LastChatNote              string `json:"lastChatNote,omitempty"`
}

func (s *State) fill() {
	if s.Files == nil {
		s.Files = map[string]int64{}
	}
	if s.BankFiles == nil {
		s.BankFiles = map[string]int64{}
	}
	if s.Outbox == nil {
		s.Outbox = map[string]*OutboxItem{}
	}
	if s.Acked == nil {
		s.Acked = map[string]*AckEntry{}
	}
	if s.Rejected == nil {
		s.Rejected = map[string]*OutboxItem{}
	}
	if s.Installs == nil {
		s.Installs = map[string]InstallInfo{}
	}
	if s.InventoryOutbox == nil {
		s.InventoryOutbox = map[string]*InventoryEntry{}
	}
}

func (a *App) LoadState() (*State, error) {
	s := &State{}
	data, err := os.ReadFile(a.StatePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := decodeJSON(data, s); err != nil {
			// Never overwrite a state file we can't read: it holds the outbox.
			return nil, fmt.Errorf("state.json can't be read (%v); it was left as is", err)
		}
	}
	s.fill()
	return s, nil
}

func (a *App) saveState(s *State) error {
	data, err := toJSON(s)
	if err != nil {
		return err
	}
	return saveAtomic(a.StatePath, data)
}

// ---------------------------------------------------------------------------
// Values as PowerShell casts them
// ---------------------------------------------------------------------------

// asString is PowerShell's [string]: null becomes "".
func asString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "True"
		}
		return "False"
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// truthy is PowerShell's test in "if ($x)" and "-not $x".
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case json.Number:
		f, err := x.Float64()
		return err != nil || f != 0
	case []any:
		return len(x) > 0
	default:
		return true
	}
}

// asInt64 is PowerShell's [long] and [int]: null is 0, a number rounds half to even,
// and text that is no number is an error.
func asInt64(v any) (int64, error) {
	var f float64
	switch x := v.(type) {
	case nil:
		return 0, nil
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, nil
		}
		var err error
		if f, err = x.Float64(); err != nil {
			return 0, fmt.Errorf("%q is not a number", x.String())
		}
	case string:
		s := strings.TrimSpace(x)
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, nil
		}
		var err error
		if f, err = strconv.ParseFloat(s, 64); err != nil {
			return 0, fmt.Errorf("%q is not a number", x)
		}
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case float64:
		f = x
	case int64:
		return x, nil
	default:
		return 0, fmt.Errorf("%v is not a number", v)
	}
	return int64(math.RoundToEven(f)), nil
}

// isoTime turns game seconds into ClavAI's ISO time; null stays null.
func isoTime(v any) (*string, error) {
	if v == nil {
		return nil, nil
	}
	s, err := asInt64(v)
	if err != nil {
		return nil, err
	}
	t := time.Unix(s, 0).UTC().Format(isoMillis)
	return &t, nil
}

func asList(v any) []any {
	switch x := v.(type) {
	case nil:
		return nil
	case []any:
		return x
	default:
		return []any{x}
	}
}

func parseTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}
