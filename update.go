package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"moggeraudit/updsig"
)

const (
	UpdateEvery     = 6 * time.Hour
	maxReleaseJSON  = 64 << 10
	maxUpdateBytes  = 64 << 20
	updateUserAgent = AppID + "-updater"
)

// UpdatesConfigured is false for local builds: they have no release source or key.
func UpdatesConfigured() bool { return UpdateRepo != "" && UpdatePublicKey != "" }

// latestURL is the latest.json of the newest published (non-draft, non-prerelease) release.
// GitHub redirects /releases/latest/download/ to it, with no API rate limit.
var latestURL = func() string {
	return "https://github.com/" + UpdateRepo + "/releases/latest/download/latest.json"
}

// UpdateInfo remembers the last check, in update.json beside the state.
type UpdateInfo struct {
	LastCheck string `json:"lastCheck,omitempty"`
	LastError string `json:"lastError,omitempty"`
	Latest    string `json:"latest,omitempty"`   // newest version seen
	Notified  string `json:"notified,omitempty"` // newest version the person was told about
	UpdatedAt string `json:"updatedAt,omitempty"`
	From      string `json:"from,omitempty"`  // the version before the last update
	Notes     string `json:"notes,omitempty"` // that update's one-line notes
	Skip      string `json:"skip,omitempty"`  // a version that failed to start; not installed automatically again
}

func (a *App) updatePath() string { return filepath.Join(a.DataDir, "update.json") }
func (a *App) updateDir() string  { return filepath.Join(a.DataDir, "update") }

func (a *App) LoadUpdateInfo() UpdateInfo {
	var u UpdateInfo
	if data, err := os.ReadFile(a.updatePath()); err == nil {
		_ = json.Unmarshal(data, &u)
	}
	return u
}

func (a *App) SaveUpdateInfo(u UpdateInfo) {
	data, _ := json.MarshalIndent(u, "", "  ")
	_ = saveAtomic(a.updatePath(), data)
}

func (a *App) updateClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if !secureURL(req.URL) {
			return errors.New("an update redirect left HTTPS")
		}
		return nil
	}}
}

// secureURL allows HTTPS, and plain HTTP only to this PC (for tests).
func secureURL(u *url.URL) bool {
	if strings.EqualFold(u.Scheme, "https") {
		return true
	}
	h := u.Hostname()
	return strings.EqualFold(u.Scheme, "http") && (h == "127.0.0.1" || h == "localhost" || h == "::1")
}

func get(c *http.Client, target string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", updateUserAgent+"/"+Version)
	resp, err := c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, errors.New("no published release yet")
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

// CheckUpdate returns the newer release, already signature-checked, or nil when this is the latest.
// The signature is checked before anything is downloaded, so a forged latest.json costs nothing.
func (a *App) CheckUpdate() (*updsig.Release, error) {
	if !UpdatesConfigured() {
		return nil, errors.New("this build has no update source")
	}
	resp, err := get(a.updateClient(30*time.Second), latestURL())
	if err != nil {
		return nil, fmt.Errorf("can't check for updates: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseJSON))
	if err != nil {
		return nil, fmt.Errorf("can't check for updates: %w", err)
	}
	var r updsig.Release
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, errors.New("the release's latest.json can't be read")
	}
	if err := updsig.Verify(UpdatePublicKey, r); err != nil {
		return nil, fmt.Errorf("refused an update: %w", err)
	}
	if !updsig.Newer(r.Version, Version) {
		return nil, nil
	}
	u, err := url.Parse(r.URL)
	if err != nil || !secureURL(u) {
		return nil, errors.New("refused an update: its download address is not HTTPS")
	}
	if r.Size <= 0 || r.Size > maxUpdateBytes {
		return nil, errors.New("refused an update: its size is missing or too large")
	}
	return &r, nil
}

// DownloadUpdate fetches the exe and keeps it only if its SHA-256 and size match the signed release.
func (a *App) DownloadUpdate(r *updsig.Release) (string, error) {
	if err := os.MkdirAll(a.updateDir(), 0o700); err != nil {
		return "", err
	}
	final := filepath.Join(a.updateDir(), fmt.Sprintf("%s-%s.exe", AppID, r.Version))
	if sum, size, err := updsig.FileSHA256(final); err == nil && strings.EqualFold(sum, r.SHA256) && size == r.Size {
		return final, nil // downloaded before
	}
	resp, err := get(a.updateClient(10*time.Minute), r.URL)
	if err != nil {
		return "", fmt.Errorf("can't download %s: %w", r.Version, err)
	}
	defer resp.Body.Close()
	part := final + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, r.Size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && (n != r.Size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), r.SHA256)) {
		err = errors.New("the download does not match the signed release; it was deleted")
	}
	if err != nil {
		os.Remove(part)
		return "", fmt.Errorf("update %s: %w", r.Version, err)
	}
	if err := os.Rename(part, final); err != nil {
		return "", err
	}
	return final, nil
}

// CleanUpdates removes downloads left from earlier updates.
func (a *App) CleanUpdates() {
	entries, _ := os.ReadDir(a.updateDir())
	for _, e := range entries {
		_ = os.Remove(filepath.Join(a.updateDir(), e.Name()))
	}
}

// UpdateStatusLine is the Updates line on the Status screen.
func (a *App) UpdateStatusLine(c *Config) string {
	if !UpdatesConfigured() {
		return "Updates: off in this build"
	}
	u := a.LoadUpdateInfo()
	mode := "installed automatically"
	if !c.AutoUpdateOn() {
		mode = "you install them (Check for updates)"
	}
	line := fmt.Sprintf("Updates: %s. Last check %s", mode, localTime(u.LastCheck))
	switch {
	case u.LastError != "":
		line += ", failed: " + u.LastError
	case u.Latest != "" && updsig.Newer(u.Latest, Version):
		line += ", version " + u.Latest + " is available"
	default:
		line += ", up to date"
	}
	return line
}
