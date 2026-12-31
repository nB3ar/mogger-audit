package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// testAPIURL allows only HTTPS, and plain HTTP only to this PC for testing.
func testAPIURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" {
		return "is not a valid web address"
	}
	if strings.EqualFold(u.Scheme, "https") {
		return ""
	}
	if strings.EqualFold(u.Scheme, "http") {
		switch u.Hostname() {
		case "localhost", "127.0.0.1", "::1":
			return ""
		}
	}
	return "must start with https:// (the token must never travel unencrypted)"
}

type httpResult struct {
	Status int
	Data   map[string]any
	Text   string
}

// stayOnHTTPS refuses a redirect to plain http://. Go repeats the key, and sometimes the
// data, on the redirected request, so following one would send both unencrypted.
func stayOnHTTPS(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if !secureURL(req.URL) {
		return errors.New("a redirect left HTTPS, so nothing was sent there")
	}
	return nil
}

func (a *App) post(target, token string, body []byte) httpResult {
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return httpResult{Text: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", AppID+"/"+Version)
	resp, err := a.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return httpResult{Text: err.Error()}
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	r := httpResult{Status: resp.StatusCode, Text: string(text)}
	var data any
	if decodeJSON(text, &data) == nil {
		r.Data, _ = data.(map[string]any)
	}
	return r
}

// Health asks ClavAI's /health whether it answers. Used by setup only.
func (a *App) Health(apiURL string) error {
	c := &http.Client{Timeout: 15 * time.Second, CheckRedirect: stayOnHTTPS}
	resp, err := c.Get(strings.TrimRight(apiURL, "/") + "/health")
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return err
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var data map[string]any
	if decodeJSON(text, &data) != nil || !truthy(data["ok"]) {
		return fmt.Errorf("it answered HTTP %d without ok", resp.StatusCode)
	}
	return nil
}

func newBatchID(install string, now time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	stamp := strings.Replace(now.UTC().Format("20060102150405.000"), ".", "", 1) // yyyyMMddHHmmssfff
	return fmt.Sprintf("%s-%s-%s", install, stamp, hex.EncodeToString(b))
}

func (a *App) setBackoff(st *State, reason string, minSeconds int) {
	st.Failures++
	wait := math.Min(3600, math.Max(float64(minSeconds), 60*math.Pow(2, math.Min(6, float64(st.Failures-1)))))
	st.RetryAfter = a.nowUTC().Add(time.Duration(wait) * time.Second).Format(time.RFC3339Nano)
	st.LastError = a.Now().Format("2006-01-02 15:04") + ": " + reason
	mins := int(math.RoundToEven(wait / 60))
	unit := "minutes"
	if mins == 1 {
		unit = "minute"
	}
	a.Log("Sync failed (%s). Retrying in %d %s. Nothing was lost.", reason, mins, unit)
}

func (a *App) until(s string) bool {
	t, ok := parseTime(s)
	return ok && t.After(a.nowUTC())
}

func errorText(r httpResult) string {
	if r.Data != nil && truthy(r.Data["error"]) {
		return asString(r.Data["error"])
	}
	return r.Text
}

func strList(v any) []string {
	var out []string
	for _, x := range asList(v) {
		if truthy(x) {
			out = append(out, asString(x))
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func isTrue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(x, "true")
	}
	return false
}

type eventsRequest struct {
	SchemaVersion    int    `json:"schemaVersion"`
	GuildKey         string `json:"guildKey"`
	SourceInstanceID string `json:"sourceInstanceId"`
	BatchID          string `json:"batchId"`
	Events           *[]any `json:"events,omitempty"`
	RosterSnapshots  []any  `json:"rosterSnapshots,omitempty"`
	ChatDays         []any  `json:"chatDays,omitempty"`
	Transactions     []any  `json:"transactions,omitempty"`
}

type inventoryRequest struct {
	SchemaVersion    int       `json:"schemaVersion"`
	GuildKey         string    `json:"guildKey"`
	SourceInstanceID string    `json:"sourceInstanceId"`
	SnapshotID       string    `json:"snapshotId"`
	ScannedAt        int64     `json:"scannedAt"`
	Scanner          string    `json:"scanner"`
	Complete         bool      `json:"complete"`
	Gold             int64     `json:"gold"`
	Tabs             []InvTab  `json:"tabs"`
	Items            []InvItem `json:"items"`
}

var reRejectedIndex = regexp.MustCompile(`(?:events|rosterSnapshots|chatDays)\[(\d+)\]`)

// sendOutbox sends the outbox in batches. It reports whether everything waiting was sent.
func (a *App) sendOutbox(c *Config, st *State, ignoreBackoff bool) (bool, error) {
	if !ignoreBackoff && a.until(st.RetryAfter) {
		return false, nil
	}
	base := strings.TrimRight(c.APIURL, "/")

	// Inventory snapshots use their own endpoint and queue. A snapshot leaves the
	// queue only once ClavAI acknowledges its ID.
	if len(st.InventoryOutbox) > 0 && testAPIURL(c.APIURL) == "" {
		token, err := a.token(c)
		if err != nil {
			return false, err
		}
		ids := make([]string, 0, len(st.InventoryOutbox))
		for id := range st.InventoryOutbox {
			ids = append(ids, id)
		}
		sort.SliceStable(ids, func(i, j int) bool {
			x, y := st.InventoryOutbox[ids[i]].Snapshot.ScannedAt, st.InventoryOutbox[ids[j]].Snapshot.ScannedAt
			if x != y {
				return x < y
			}
			return ids[i] < ids[j]
		})
		for _, id := range ids {
			entry, ok := st.InventoryOutbox[id]
			if !ok {
				continue
			}
			snap := entry.Snapshot
			body, err := toJSON(inventoryRequest{1, entry.GuildKey, entry.Install, snap.SnapshotID, snap.ScannedAt, snap.Scanner, snap.Complete, snap.Gold, nonNilTabs(snap.Tabs), nonNilItems(snap.Items)})
			if err != nil {
				return false, err
			}
			if len(body) > MaxBodyBytes {
				a.Log("Inventory snapshot %s exceeds the upload size limit; it remains queued.", id)
				continue
			}
			r := a.post(base+InventoryRoute, token, body)
			d := r.Data
			if r.Status == 200 && d != nil && truthy(d["ok"]) && (strings.EqualFold(asString(d["acceptedSnapshotId"]), snap.SnapshotID) ||
				strings.EqualFold(asString(d["duplicateSnapshotId"]), snap.SnapshotID) || isTrue(d["accepted"]) || isTrue(d["duplicate"])) {
				now := a.stamp()
				st.Acked[id] = &AckEntry{Kind: "bankinventory", Install: entry.Install, At: now, ScannedAt: snap.ScannedAt}
				delete(st.InventoryOutbox, id)
				st.LastSuccess = now
				st.LastResult = "Bank inventory snapshot uploaded: " + snap.SnapshotID
				a.Log("%s", st.LastResult)
				_ = a.saveState(st)
			} else {
				a.Log("Inventory upload pending for %s (HTTP %d): %s", id, r.Status, errorText(r))
				if r.Status == 401 || r.Status == 403 {
					a.authRefused = a.authRefused || r.Status == 401
					break
				}
			}
		}
	}

	if len(st.Outbox) == 0 {
		return len(st.InventoryOutbox) == 0, nil
	}
	if problem := testAPIURL(c.APIURL); problem != "" {
		a.Log("The Mogbot address %s. Open Settings to fix it.", problem)
		return false, nil
	}
	token, err := a.token(c)
	if err != nil {
		return false, err
	}

	// ClavAI before 1.12.3 ignores member counts, and before 1.12.16 daily chat totals.
	// Once found, they are held (never deleted) and retried every 6 hours or on "Upload now".
	holdSnapshots := !ignoreBackoff && a.until(st.SnapshotsUnsupportedUntil)
	holdChat := !ignoreBackoff && a.until(st.ChatUnsupportedUntil)

	// One batch per kind, guild and installation, oldest first. Events go first.
	groups := map[string][]string{}
	for id, item := range st.Outbox {
		if (item.Kind == "snapshot" && holdSnapshots) || (item.Kind == "chatday" && holdChat) {
			continue
		}
		key := item.Kind + "|" + item.GuildKey + "|" + item.Install
		groups[key] = append(groups[key], id)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		ci, cj := strings.HasPrefix(keys[i], "chatday|"), strings.HasPrefix(keys[j], "chatday|")
		if ci != cj {
			return !ci
		}
		si, sj := strings.HasPrefix(keys[i], "snapshot|"), strings.HasPrefix(keys[j], "snapshot|")
		if si != sj {
			return !si
		}
		return strings.ToLower(keys[i]) < strings.ToLower(keys[j])
	})

	size := MaxBatch
	for _, key := range keys {
		parts := strings.SplitN(key, "|", 3)
		kind, guildKey, install := parts[0], parts[1], parts[2]
		isSnap, isChat, isBank := kind == "snapshot", kind == "chatday", kind == "banktransaction"
		ids := groups[key]
		sortKey := func(id string) string {
			it := st.Outbox[id]
			switch {
			case isSnap:
				return deref(it.Snapshot.TakenAt)
			case isChat:
				return it.ChatDay.Date
			default:
				return deref(it.Event.RecordedAt)
			}
		}
		sort.SliceStable(ids, func(i, j int) bool {
			if isBank {
				x, y := st.Outbox[ids[i]].Transaction.Timestamp, st.Outbox[ids[j]].Transaction.Timestamp
				if x != y {
					return x < y
				}
				return ids[i] < ids[j]
			}
			x, y := sortKey(ids[i]), sortKey(ids[j])
			if x != y {
				return x < y
			}
			return ids[i] < ids[j]
		})

		for i := 0; i < len(ids); {
			end := i + size
			if end > len(ids) {
				end = len(ids)
			}
			var chunk []string
			for _, id := range ids[i:end] {
				if _, ok := st.Outbox[id]; ok {
					chunk = append(chunk, id)
				}
			}
			if len(chunk) == 0 {
				i += size
				continue
			}
			req := eventsRequest{SchemaVersion: 1, GuildKey: guildKey, SourceInstanceID: install, BatchID: newBatchID(install, a.Now())}
			empty := []any{}
			switch {
			case isBank:
				for _, id := range chunk {
					req.Transactions = append(req.Transactions, st.Outbox[id].Transaction)
				}
			case isSnap:
				req.Events = &empty
				for _, id := range chunk {
					req.RosterSnapshots = append(req.RosterSnapshots, st.Outbox[id].Snapshot)
				}
			case isChat:
				req.Events = &empty
				for _, id := range chunk {
					req.ChatDays = append(req.ChatDays, st.Outbox[id].ChatDay)
				}
			default:
				evs := make([]any, 0, len(chunk))
				for _, id := range chunk {
					evs = append(evs, st.Outbox[id].Event)
				}
				req.Events = &evs
			}
			body, err := toJSON(req)
			if err != nil {
				return false, err
			}
			if len(body) > MaxBodyBytes && size > 1 {
				size = max(1, size/2)
				continue
			}
			target := base + Route
			if isBank {
				target = base + BankRoute
			}
			r := a.post(target, token, body)

			if r.Status == 200 && r.Data != nil && truthy(r.Data["ok"]) {
				now := a.stamp()
				d := r.Data
				if _, has := d["acceptedSnapshotIds"]; isSnap && !has {
					// This ClavAI doesn't store member counts. Keep them; nothing is confirmed.
					st.SnapshotsUnsupportedUntil = a.nowUTC().Add(6 * time.Hour).Format(time.RFC3339Nano)
					st.LastSnapshotNote = "Mogbot does not store member counts yet (needs 1.12.3). They are kept and retried every 6 hours."
					a.Log("%s", st.LastSnapshotNote)
					_ = a.saveState(st)
					break
				}
				if _, has := d["acceptedChatDays"]; isChat && !has {
					st.ChatUnsupportedUntil = a.nowUTC().Add(6 * time.Hour).Format(time.RFC3339Nano)
					st.LastChatNote = "Mogbot does not store daily chat totals yet (needs 1.12.16). They are kept and retried every 6 hours."
					a.Log("%s", st.LastChatNote)
					_ = a.saveState(st)
					break
				}
				if isChat {
					// ClavAI confirms by date. Record the total it confirmed.
					dates := strList(d["acceptedChatDays"])
					st.ChatUnsupportedUntil, st.LastChatNote = "", ""
					for _, id := range chunk {
						day := st.Outbox[id].ChatDay
						if containsFold(dates, day.Date) {
							m := day.Messages
							st.Acked[id] = &AckEntry{Kind: "chatday", Install: st.Outbox[id].Install, At: now, Messages: &m}
							delete(st.Outbox, id)
						}
					}
					st.Failures, st.RetryAfter, st.LastSuccess = 0, "", now
					if len(dates) == 1 {
						st.LastResult = "Daily chat total sent for 1 day"
					} else {
						st.LastResult = fmt.Sprintf("Daily chat totals sent for %d days", len(dates))
					}
					a.Log("%s", st.LastResult)
					_ = a.saveState(st)
					i += size
					continue
				}
				var accepted, duplicates []string
				switch {
				case isBank:
					accepted, duplicates = strList(d["acceptedTransactionIds"]), strList(d["duplicateTransactionIds"])
				case isSnap:
					accepted, duplicates = strList(d["acceptedSnapshotIds"]), strList(d["duplicateSnapshotIds"])
					st.SnapshotsUnsupportedUntil, st.LastSnapshotNote = "", ""
				default:
					accepted, duplicates = strList(d["acceptedEventIds"]), strList(d["duplicateEventIds"])
				}
				for _, id := range append(append([]string{}, accepted...), duplicates...) {
					if it, ok := st.Outbox[id]; ok {
						st.Acked[id] = &AckEntry{Kind: kind, Install: it.Install, At: now}
						delete(st.Outbox, id)
					}
				}
				st.Failures, st.RetryAfter, st.LastSuccess = 0, "", now
				switch {
				case isBank:
					st.LastResult = fmt.Sprintf("Bank transactions sent: %d; %d new, %d already stored", len(chunk), len(accepted), len(duplicates))
				case isSnap:
					st.LastResult = fmt.Sprintf("Member counts sent: %d. %d new, %d already stored, %s stored in total", len(chunk), len(accepted), len(duplicates), asString(d["totalSnapshots"]))
				default:
					st.LastResult = fmt.Sprintf("Sent %d: %d new, %d already stored, %s stored in total", len(chunk), len(accepted), len(duplicates), asString(d["totalStored"]))
				}
				a.Log("%s", st.LastResult)
				_ = a.saveState(st)
				a.writeAckFiles(st)
				i += size
				continue
			}

			errText := strings.TrimRight(strings.TrimSpace(errorText(r)), ".")
			// One bad record rejects the whole batch. Set that record aside (kept, never
			// deleted) and send the rest again.
			if m := reRejectedIndex.FindStringSubmatch(errText); r.Status == 400 && m != nil {
				var idx int
				fmt.Sscanf(m[1], "%d", &idx)
				if idx < len(chunk) {
					a.reject(st, chunk[idx], errText, kindLabel(kind))
					continue
				}
			}
			if r.Status == 413 {
				if size > 1 {
					size = max(1, size/2)
					continue
				}
				// One record ClavAI still finds too large: set it aside instead of
				// sending it again forever.
				a.reject(st, chunk[0], "too large for Mogbot (HTTP 413)", kindLabel(kind))
				continue
			}
			switch r.Status {
			case 0:
				a.setBackoff(st, "can't reach Mogbot: "+errText, 60)
			case 401:
				a.authRefused = true
				a.setBackoff(st, "Mogbot refused this PC's key (401)", 3600)
			case 403:
				if strings.Contains(errText, "belongs to another officer token") {
					// ClavAI ties each MMS installation to the first key that uploaded from it.
					a.setBackoff(st, "this WoW is still tied to an older key. An administrator can free it by revoking that key with /companion-revoke (Mogbot says: "+errText+")", 3600)
				} else {
					a.setBackoff(st, "Mogbot refused this guild (403): "+errText, 3600)
				}
			case 503:
				a.setBackoff(st, "audit uploads are switched off in Mogbot (503)", 600)
			default:
				a.setBackoff(st, fmt.Sprintf("HTTP %d: %s", r.Status, errText), 60)
			}
			_ = a.saveState(st)
			return false, nil
		}
	}
	return len(st.Outbox) == 0, nil
}

func kindLabel(kind string) string {
	switch kind {
	case "snapshot":
		return "member count"
	case "chatday":
		return "daily chat total"
	case "banktransaction":
		return "bank transaction"
	}
	return "event"
}

func (a *App) reject(st *State, id, why, label string) {
	item := *st.Outbox[id]
	item.Error, item.At = why, a.stamp()
	st.Rejected[id] = &item
	delete(st.Outbox, id)
	a.Log("Mogbot rejected %s %s: %s. It's kept aside; see Status.", label, id, why)
	_ = a.saveState(st)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func nonNilTabs(t []InvTab) []InvTab {
	if t == nil {
		return []InvTab{}
	}
	return t
}

func nonNilItems(t []InvItem) []InvItem {
	if t == nil {
		return []InvItem{}
	}
	return t
}

// ---------------------------------------------------------------------------
// Confirmations back to MMS
// ---------------------------------------------------------------------------

func mmsAddonDir(wow string) string {
	return filepath.Join(wow, "Interface", "AddOns", "MoggerManagementSystem")
}

func luaSafe(s string) string { return strings.NewReplacer(`\`, "", `"`, "").Replace(s) }

// writeAckFiles writes AuditAck.lua into each MMS addon folder. MMS marks the
// listed events uploaded at the next login or /reload.
func (a *App) writeAckFiles(st *State) {
	cutoff := a.nowUTC().AddDate(0, 0, -KeepAckedDays)
	for id, e := range st.Acked {
		if t, ok := parseTime(e.At); ok && t.Before(cutoff) {
			delete(st.Acked, id)
		}
	}
	byWow := map[string]map[string]map[string][]string{}
	for id, e := range st.Acked {
		if e.Kind != "event" && e.Kind != "snapshot" {
			continue // chat totals and Bank OS records are not acknowledged by MMS
		}
		info, ok := st.Installs[e.Install]
		if !ok || info.Wow == "" {
			continue
		}
		if byWow[info.Wow] == nil {
			byWow[info.Wow] = map[string]map[string][]string{"event": {}, "snapshot": {}}
		}
		byWow[info.Wow][e.Kind][e.Install] = append(byWow[info.Wow][e.Kind][e.Install], id)
	}
	for wow, slots := range byWow {
		addon := mmsAddonDir(wow)
		if fi, err := os.Stat(addon); err != nil || !fi.IsDir() {
			continue
		}
		var b strings.Builder
		b.WriteString("-- Written by the Mogger Audit Companion. Events and member counts Mogbot has confirmed.\n")
		b.WriteString("-- MMS reads this at login and /reload. Safe to delete; it is rewritten.\n")
		fmt.Fprintf(&b, "MMS_AuditAck = { at = %d,\n", a.Now().Unix())
		for _, pair := range [][2]string{{"installs", "event"}, {"snapshots", "snapshot"}} {
			fmt.Fprintf(&b, "  %s = {\n", pair[0])
			slot := slots[pair[1]]
			installs := make([]string, 0, len(slot))
			for k := range slot {
				installs = append(installs, k)
			}
			sort.Strings(installs)
			for _, inst := range installs {
				ids := append([]string{}, slot[inst]...)
				sort.Strings(ids)
				quoted := make([]string, len(ids))
				for i, id := range ids {
					quoted[i] = `"` + luaSafe(id) + `"`
				}
				fmt.Fprintf(&b, "    [\"%s\"] = { %s },\n", luaSafe(inst), strings.Join(quoted, ", "))
			}
			b.WriteString("  },\n")
		}
		b.WriteString("}\n")
		if err := saveAtomic(filepath.Join(addon, "AuditAck.lua"), []byte(b.String())); err != nil {
			a.Log("Couldn't write AuditAck.lua in %s: %v", addon, err)
		}
	}
}

// ---------------------------------------------------------------------------
// One pass, and the other commands
// ---------------------------------------------------------------------------

// Pass reads new saved data and uploads. It returns the state as it left it.
func (a *App) Pass(ignoreBackoff bool) (*State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, _, err := a.EnsureConfig()
	if err != nil {
		return nil, err
	}
	st, err := a.LoadState()
	if err != nil {
		return nil, err
	}
	if a.rescanFolders(c) {
		_ = a.SaveConfig(c)
	}
	a.authRefused = false
	if a.importNew(c, st) > 0 {
		_ = a.saveState(st)
	}
	// An MMS update replaces AuditAck.lua with an empty copy. Write it again.
	if len(st.Acked) > 0 {
		for _, wow := range c.WowFolders {
			addon := mmsAddonDir(wow)
			if fi, err := os.Stat(addon); err != nil || !fi.IsDir() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(addon, "AuditAck.lua"))
			if err != nil || !bytes.Contains(data, []byte("installs = ")) {
				a.writeAckFiles(st)
				break
			}
		}
	}
	access := "member"
	switch {
	case LeftGuild(c):
		access = "left"
	case !NeedsKey(c):
		access = "officer"
	case a.IsOfficerPC(c):
		access = "officer-waiting"
	}
	a.markApp(c, access)
	// Paused from the tray menu: records are still collected on this PC, but nothing is sent.
	if c.Paused {
		st.LastCheck = a.stamp()
		return st, a.saveState(st)
	}
	// Left the guild (Mogger Companion saw every character on this PC leave): sync nothing.
	if LeftGuild(c) {
		if !st.LeftGuild {
			a.Log("Every character on this PC has left Mogger, so nothing is synced any more. If one rejoins, syncing starts again.")
			st.LeftGuild = true
		}
		st.LastCheck = a.stamp()
		return st, a.saveState(st)
	}
	if st.LeftGuild {
		a.Log("A character on this PC is back in Mogger; syncing again.")
		st.LeftGuild = false
	}
	// Officers' PCs ask to join and wait for approval in Discord; records keep being collected,
	// so nothing is lost while waiting. Every other PC gets a member key on its own.
	officer := a.IsOfficerPC(c)
	if officer && NeedsKey(c) {
		if _, err := a.enrollStep(c, st, ignoreBackoff); err != nil {
			a.Log("Asking to join failed: %v", err)
		}
	}
	if officer {
		a.reportInfo(c, st)
	}
	// Officers waiting for approval get member access meanwhile, so their calendar works.
	if !officer || NeedsKey(c) {
		a.memberStep(c, ignoreBackoff)
	}
	a.bridgeStep(c, ignoreBackoff)
	if NeedsKey(c) {
		st.LastCheck = a.stamp()
		return st, a.saveState(st)
	}
	_, sendErr := a.sendOutbox(c, st, ignoreBackoff)
	// A key that came from a join request and is now refused: ask ClavAI whether it was revoked.
	if a.authRefused && a.LoadEnrollment().DeviceID != "" {
		if _, err := a.enrollStep(c, st, true); err != nil {
			a.Log("Checking this PC's access failed: %v", err)
		}
	}
	st.LastCheck = a.stamp()
	if err := a.saveState(st); err != nil {
		return st, err
	}
	return st, sendErr
}

// SetPaused pauses or resumes syncing. It waits for a running pass to finish, so once it
// returns, nothing more is sent until syncing resumes.
func (a *App) SetPaused(on bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.LoadConfig()
	if err != nil {
		return err
	}
	c.Paused = on
	if err := a.SaveConfig(c); err != nil {
		return err
	}
	if on {
		a.Log("Syncing paused. Nothing is sent from this PC until it is resumed.")
	} else {
		a.Log("Syncing resumed.")
	}
	return nil
}

// UploadFile is the manual fallback: queue a JSON file from /mms audit export, then upload.
func (a *App) UploadFile(path string) (int, *State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	c, err := a.LoadConfig()
	if err != nil {
		return 0, nil, err
	}
	if c.Paused {
		return 0, nil, errors.New("syncing is paused; untick Pause syncing first")
	}
	st, err := a.LoadState()
	if err != nil {
		return 0, nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, st, err
	}
	var raw any
	_ = decodeJSON(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &raw)
	p, ok := raw.(map[string]any)
	if _, hasEvents := p["events"]; !ok || !hasEvents {
		return 0, st, errors.New("that file isn't an MMS audit export (from /mms audit export)")
	}
	wow := ""
	if info, ok := st.Installs[asString(p["installId"])]; ok {
		wow = info.Wow
	} else if len(c.WowFolders) == 1 {
		wow = c.WowFolders[0]
	}
	n, err := a.addExport(st, p, wow)
	_ = a.saveState(st)
	if err != nil {
		return n, st, err
	}
	a.Log("Queued %d records from %s", n, path)
	done, sendErr := a.sendOutbox(c, st, true)
	if done {
		a.Log("Everything waiting has been synced.")
	}
	_ = a.saveState(st)
	return n, st, sendErr
}

// RetryRejected moves records ClavAI rejected back into the outbox.
func (a *App) RetryRejected() (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.LoadState()
	if err != nil {
		return 0, err
	}
	n := len(st.Rejected)
	for id, item := range st.Rejected {
		back := *item
		back.QueuedAt, back.Error, back.At = item.At, "", ""
		st.Outbox[id] = &back
		delete(st.Rejected, id)
	}
	st.SnapshotsUnsupportedUntil, st.ChatUnsupportedUntil, st.RetryAfter = "", "", ""
	if err := a.saveState(st); err != nil {
		return 0, err
	}
	a.Log("Moved %d rejected records back into the outbox.", n)
	return n, nil
}

// ---------------------------------------------------------------------------
// Status
// ---------------------------------------------------------------------------

type Counts struct{ Events, Snapshots, ChatDays, Bank, Inventory int }

func countKinds(kinds func(yield func(string))) Counts {
	var c Counts
	kinds(func(k string) {
		switch k {
		case "snapshot":
			c.Snapshots++
		case "chatday":
			c.ChatDays++
		case "banktransaction":
			c.Bank++
		case "bankinventory":
			c.Inventory++
		default:
			c.Events++
		}
	})
	return c
}

func (s *State) WaitingCounts() Counts {
	c := countKinds(func(y func(string)) {
		for _, it := range s.Outbox {
			y(it.Kind)
		}
	})
	c.Inventory = len(s.InventoryOutbox)
	return c
}

func (s *State) Waiting() int { return len(s.Outbox) + len(s.InventoryOutbox) }

func localTime(s string) string {
	t, ok := parseTime(s)
	if !ok {
		return "never"
	}
	return t.Local().Format("2006-01-02 15:04")
}

// StatusText is what Status shows: what's waiting, the last upload and any problem.
func (a *App) StatusText(c *Config, st *State) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n\n", AppName, Version)
	if c == nil {
		b.WriteString("Not set up yet. Open Settings from the tray menu.\n")
		return b.String()
	}
	if st == nil {
		st = &State{}
		st.fill()
	}
	w := st.WaitingCounts()
	k := countKinds(func(y func(string)) {
		for _, e := range st.Acked {
			y(e.Kind)
		}
	})
	head, detail := a.AccessLine(c)
	fmt.Fprintf(&b, "Access: %s. %s\n", head, detail)
	if c.Paused {
		b.WriteString("Syncing: paused\n")
	}
	fmt.Fprintf(&b, "Calendar: %s\n", a.CalendarLine(c))
	fmt.Fprintf(&b, "Mogbot address: %s\n", c.APIURL)
	fmt.Fprintf(&b, "WoW folders: %s\n\n", strings.Join(c.WowFolders, "; "))
	fmt.Fprintf(&b, "Waiting to sync: %d audit events, %d member counts, %d chat days, %d bank transactions, %d bank inventory snapshots\n", w.Events, w.Snapshots, w.ChatDays, w.Bank, w.Inventory)
	fmt.Fprintf(&b, "Confirmed (kept %d days): %d events, %d member counts, %d days of chat totals, %d bank transactions, %d inventory snapshots\n", KeepAckedDays, k.Events, k.Snapshots, k.ChatDays, k.Bank, k.Inventory)
	fmt.Fprintf(&b, "Rejected by Mogbot: %d\n\n", len(st.Rejected))
	if st.LastSnapshotNote != "" {
		fmt.Fprintf(&b, "Member counts: %s\n", st.LastSnapshotNote)
	}
	if st.LastChatNote != "" {
		fmt.Fprintf(&b, "Chat totals: %s\n", st.LastChatNote)
	}
	fmt.Fprintf(&b, "Last check: %s\n", localTime(st.LastCheck))
	fmt.Fprintf(&b, "Last sync: %s\n", localTime(st.LastSuccess))
	if st.LastResult != "" {
		fmt.Fprintf(&b, "Last result: %s\n", st.LastResult)
	}
	if st.Waiting() > 0 && st.LastError != "" {
		fmt.Fprintf(&b, "Last problem: %s\n", st.LastError)
	}
	if st.Waiting() > 0 && st.RetryAfter != "" {
		fmt.Fprintf(&b, "Next retry: %s\n", localTime(st.RetryAfter))
	}
	ids := make([]string, 0, len(st.Rejected))
	for id := range st.Rejected {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i, id := range ids {
		if i == 10 {
			fmt.Fprintf(&b, "...and %d more rejected (see the log)\n", len(ids)-10)
			break
		}
		fmt.Fprintf(&b, "Rejected %s: %s\n", id, st.Rejected[id].Error)
	}
	fmt.Fprintf(&b, "\n%s\nLog: %s\n", a.UpdateStatusLine(c), a.LogPath)
	return b.String()
}
