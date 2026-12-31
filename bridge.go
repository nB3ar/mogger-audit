package main

// The Mogger Companion bridge, built in (it was a separate Node.js program, the
// Mogger Companion Bridge 1.2.0).
//
// World of Warcraft add-ons can't use the internet. So, for every WoW folder with
// the Mogger Companion add-on, this:
//   - reads the add-on's saved data (WTF\Account\*\SavedVariables\MoggerCompanion.lua,
//     written when you log out or /reload),
//   - sends the new events, RSVPs and signups waiting there to ClavAI,
//   - writes the guild calendar ClavAI returns into
//     Interface\AddOns\MoggerCompanion\ClavAIFeed.lua, which the game reads at the
//     next login or /reload.
// It syncs every minute, and soon after the game saves.
//
// Every PC also sends the guild roster the add-on saves at each /reload and logout
// (rank, level, class, online and last seen). ClavAI keeps the newest as data; only
// officers' rosters decide members' access (member.go).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	AddonSyncRoute     = "/api/v1/addon/sync"
	CompanionAddon     = "MoggerCompanion"
	BridgeEvery        = 60 * time.Second
	pcCharactersResend = 24 * time.Hour
	bridgeKeepResults  = 7 * 24 * time.Hour
	maxBridgeActions   = 200
)

type bridgeResult struct {
	Status  string `json:"status"`
	EventID string `json:"eventId,omitempty"`
	Message string `json:"message,omitempty"`
	At      int64  `json:"at"`
}

// BridgeState is the calendar sync's own record, kept in bridge.json.
type BridgeState struct {
	SourceInstanceID   string                  `json:"sourceInstanceId"`
	Results            map[string]bridgeResult `json:"results"`
	LastSyncAt         string                  `json:"lastSyncAt,omitempty"`
	LastTryAt          string                  `json:"lastTryAt,omitempty"`
	LastError          string                  `json:"lastError,omitempty"`
	Failures           int                     `json:"failures,omitempty"`
	NextTry            string                  `json:"nextTry,omitempty"`
	Events             int                     `json:"events"`
	LastSummary        string                  `json:"lastSummary,omitempty"`
	RosterSentAt       int64                   `json:"rosterSentAt,omitempty"`
	SavedAt            int64                   `json:"savedAt,omitempty"`            // newest saved-data time already synced
	Outbox             map[string]int          `json:"outbox,omitempty"`             // statuses of the actions waiting in the add-on, at the last sync
	ContestKnown       []string                `json:"contestKnown,omitempty"`       // contest group ids ClavAI has or refused
	ContestSent        int                     `json:"contestSent,omitempty"`        // contest groups sent at the last sync
	AddonUsersHash     string                  `json:"addonUsersHash,omitempty"`     // add-on users list ClavAI last took
	AddonUsersSentAt   string                  `json:"addonUsersSentAt,omitempty"`   // when it was sent
	PCCharactersHash   string                  `json:"pcCharactersHash,omitempty"`   // characters on this PC ClavAI last took (officer keys)
	PCCharactersSentAt string                  `json:"pcCharactersSentAt,omitempty"` // when they were sent
}

func (a *App) bridgePath() string { return filepath.Join(a.DataDir, "bridge.json") }

func (a *App) LoadBridge() *BridgeState {
	b := &BridgeState{}
	if data, err := os.ReadFile(a.bridgePath()); err == nil {
		_ = json.Unmarshal(data, b)
	}
	if b.SourceInstanceID == "" {
		b.SourceInstanceID = "mab-" + randomText(9)
	}
	if b.Results == nil {
		b.Results = map[string]bridgeResult{}
	}
	return b
}

func (a *App) saveBridge(b *BridgeState) error {
	data, _ := json.MarshalIndent(b, "", "  ")
	return saveAtomic(a.bridgePath(), data)
}

// companionFolders are the game folders with the Mogger Companion add-on.
func companionFolders(c *Config) []string {
	var out []string
	for _, f := range c.WowFolders {
		if isDir(filepath.Join(f, "Interface", "AddOns", CompanionAddon)) {
			out = append(out, f)
		}
	}
	return out
}

func companionSavedFiles(folder string) []string {
	var out []string
	accounts, _ := os.ReadDir(filepath.Join(folder, "WTF", "Account"))
	for _, acct := range accounts {
		p := filepath.Join(folder, "WTF", "Account", acct.Name(), "SavedVariables", CompanionAddon+".lua")
		if acct.IsDir() && isFile(p) {
			out = append(out, p)
		}
	}
	return out
}

var (
	bridgeIntFields = []string{"startsAt", "duration", "rankIndex", "minLevel", "maxLevel", "capacity", "level", "at", "groupNumber"}
	bridgeStrFields = []string{"id", "kind", "by", "byName", "guild", "rankName", "eventType", "title", "location", "description",
		"dungeon", "eventId", "status", "addonVersion", "relayedBy", "role", "op", "key", "code", "tier", "reason"}
)

func luaInt(v any) (int64, bool) {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int64(math.Round(f)), true
}

// cleanAction keeps the fields ClavAI knows, as the Bridge did.
func cleanAction(v any) map[string]any {
	t, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if id, ok := t["id"].(string); !ok || id == "" {
		return nil
	}
	out := map[string]any{}
	for _, k := range bridgeStrFields {
		if s, ok := t[k].(string); ok {
			out[k] = s
		}
	}
	for _, k := range bridgeIntFields {
		if n, ok := luaInt(t[k]); ok {
			out[k] = n
		}
	}
	switch target := t["target"].(type) {
	case string:
		out["target"] = target
	case float64:
		if n, ok := luaInt(target); ok {
			out["target"] = n
		}
	}
	// Every other field goes up as it is, so a new action field reaches ClavAI without
	// an app update. Known fields with the wrong type are still left out.
	for k, v := range t {
		if _, done := out[k]; done || k == "" || knownActionField[k] {
			continue
		}
		if j, ok := luaToJSON(v); ok {
			out[k] = j
		}
	}
	return out
}

var knownActionField = func() map[string]bool {
	m := map[string]bool{"target": true}
	for _, k := range bridgeStrFields {
		m[k] = true
	}
	for _, k := range bridgeIntFields {
		m[k] = true
	}
	return m
}()

// luaToJSON turns a saved Lua value into its JSON form: whole numbers as integers,
// tables with keys 1..n as lists, other tables as objects.
func luaToJSON(v any) (any, bool) {
	switch x := v.(type) {
	case string, bool:
		return x, true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, false
		}
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return int64(x), true
		}
		return x, true
	case map[string]any:
		if list := luaArray(x); len(list) > 0 && len(list) == len(x) {
			out := make([]any, 0, len(list))
			for _, item := range list {
				if j, ok := luaToJSON(item); ok {
					out = append(out, j)
				}
			}
			return out, true
		}
		out := map[string]any{}
		for k, item := range x {
			if j, ok := luaToJSON(item); ok {
				out[k] = j
			}
		}
		return out, true
	}
	return nil, false
}

type companionData struct {
	Actions    []map[string]any
	Contest    []map[string]any          // Group Finder contest records, every account, once per id
	AddonUsers map[string]map[string]any // add-on users lists of every account; nil when no add-on keeps one
	Roster     map[string]any            // newest saved roster, or nil
	Newest     int64                     // newest saved-data file time (Unix seconds)
	Files      int
}

func (a *App) readCompanion(folders []string) companionData {
	var d companionData
	seen := map[string]bool{}
	seenContest := map[string]bool{}
	nowUnix := a.nowUTC().Unix()
	rosterAt := int64(0)
	for _, folder := range folders {
		for _, file := range companionSavedFiles(folder) {
			if fi, err := os.Stat(file); err == nil && fi.ModTime().Unix() > d.Newest {
				d.Newest = fi.ModTime().Unix()
			}
			data, err := os.ReadFile(file)
			if err != nil {
				continue
			}
			vars, err := ParseSavedVariables(string(data))
			if err != nil {
				a.Log("Skipped %s: %v", file, err)
				continue
			}
			d.Files++
			db, _ := vars["MoggerCompanionDB"].(map[string]any)
			if db == nil {
				continue
			}
			for _, raw := range luaValues(db["outbox"]) {
				if act := cleanAction(raw); act != nil && !seen[act["id"].(string)] {
					seen[act["id"].(string)] = true
					d.Actions = append(d.Actions, act)
				}
			}
			if users, ok := db["addonUsers"].(map[string]any); ok {
				if d.AddonUsers == nil {
					d.AddonUsers = map[string]map[string]any{}
				}
				mergeAddonUsers(d.AddonUsers, users)
			}
			for _, raw := range luaValues(asMap(asMap(db["contest"])["records"])) {
				if rec := cleanContestRecord(raw, nowUnix); rec != nil && !seenContest[rec["id"].(string)] {
					seenContest[rec["id"].(string)] = true
					d.Contest = append(d.Contest, rec)
				}
			}
			if r, ok := db["roster"].(map[string]any); ok {
				if at, ok := luaInt(r["takenAt"]); ok && at > rosterAt {
					var members []any
					for _, m := range luaArray(r["members"]) {
						row, _ := m.(map[string]any)
						name, _ := row["name"].(string)
						if name == "" {
							continue
						}
						entry := map[string]any{"name": name}
						if n, ok := luaInt(row["rankIndex"]); ok {
							entry["rankIndex"] = n
						}
						if s, ok := row["rankName"].(string); ok {
							entry["rankName"] = s
						}
						if n, ok := luaInt(row["level"]); ok {
							entry["level"] = n
						}
						if s, ok := row["class"].(string); ok {
							entry["class"] = s
						}
						if b, ok := row["online"].(bool); ok {
							entry["online"] = b
						}
						if n, ok := luaInt(row["lastSeenAt"]); ok {
							entry["lastSeenAt"] = n
						}
						members = append(members, entry)
					}
					if len(members) > 0 {
						rosterAt = at
						guild, _ := r["guild"].(string)
						d.Roster = map[string]any{"takenAt": at, "guild": guild, "members": members}
					}
				}
			}
		}
	}
	sort.Slice(d.Actions, func(i, j int) bool { return d.Actions[i]["id"].(string) < d.Actions[j]["id"].(string) })
	if len(d.Actions) > maxBridgeActions {
		d.Actions = d.Actions[:maxBridgeActions]
	}
	return d
}

// bridgeToken is the key the calendar sync uses: the officer key, or else the member key.
func (a *App) bridgeToken(c *Config) (token string, officer bool) {
	if !NeedsKey(c) {
		if t, err := a.token(c); err == nil && t != "" {
			return t, true
		}
	}
	return a.memberToken(a.LoadMembership()), false
}

// bridgeStep syncs the calendar when it's due: every minute, or soon after the game saved.
func (a *App) bridgeStep(c *Config, force bool) {
	if testAPIURL(c.APIURL) != "" {
		return
	}
	folders := companionFolders(c)
	if len(folders) == 0 {
		return
	}
	b := a.LoadBridge()
	data := a.readCompanion(folders)
	token, officer := a.bridgeToken(c)
	if token == "" {
		return
	}
	now := a.nowUTC()
	last, _ := parseTime(b.LastTryAt)
	saved := data.Newest > b.SavedAt && now.Sub(last) > 5*time.Second
	if !force && !saved && (now.Sub(last) < BridgeEvery || a.until(b.NextTry)) {
		return
	}
	actions := make([]any, len(data.Actions))
	for i, act := range data.Actions {
		actions[i] = act
	}
	body := map[string]any{"schemaVersion": 1, "sourceInstanceId": b.SourceInstanceID, "bridgeName": AppName,
		"bridgeVersion": AppName + " " + Version, "actions": actions}
	// Every PC sends the guild list when the game saved a newer one. ClavAI lets only
	// officers' lists decide access; members' keep its view of the guild fresh.
	sendRoster := data.Roster != nil && data.Roster["takenAt"].(int64) > b.RosterSentAt
	if sendRoster {
		body["roster"] = data.Roster
	}
	known := map[string]bool{}
	for _, id := range b.ContestKnown {
		known[id] = true
	}
	contest := contestToSend(data.Contest, known)
	if len(contest) > 0 {
		body["contestRecords"] = contest
	}
	// The add-on users list, for the welcome bonus: when it changed, or every few hours.
	var usersHash string
	if data.AddonUsers != nil {
		users := addonUsersToSend(data.AddonUsers)
		usersHash = addonUsersHash(users)
		last, _ := time.Parse(time.RFC3339Nano, b.AddonUsersSentAt)
		if usersHash != b.AddonUsersHash || now.Sub(last) >= addonUsersResend {
			body["addonUsers"] = users
		}
	}
	// Every character on an officer's PC, so ClavAI can credit alts to whoever plays here:
	// when the list changed, and once a day to show the PC is still in use. Members' PCs
	// report theirs in memberStep.
	var pcHash string
	if officer {
		if groups := characterGroups(c); len(groups) > 0 {
			raw, _ := toJSON(groups)
			sum := sha256.Sum256(raw)
			pcHash = hex.EncodeToString(sum[:])
			last, _ := time.Parse(time.RFC3339Nano, b.PCCharactersSentAt)
			if pcHash != b.PCCharactersHash || now.Sub(last) >= pcCharactersResend {
				body["pcCharacters"] = groups
			}
		}
	}
	payload, _ := toJSON(body)
	b.LastTryAt = now.Format(time.RFC3339Nano)
	r := a.post(strings.TrimRight(c.APIURL, "/")+AddonSyncRoute, token, payload)
	if r.Status != 200 || r.Data == nil || !truthy(r.Data["ok"]) {
		b.Failures++
		wait := time.Duration(min(15, b.Failures)) * time.Minute
		switch r.Status {
		case 0:
			b.LastError = "can't reach Mogbot (" + r.Text + ")"
		case 401:
			b.LastError = "Mogbot refused this PC's key"
			if officer {
				a.authRefused = true
			} else {
				// Ask for member access again on the next pass.
				m := a.LoadMembership()
				m.TokenProtected, m.NextCheck = "", ""
				_ = a.saveMembership(m)
			}
		case 404:
			b.LastError = "calendar sync is switched off in Mogbot"
			wait = time.Hour
		default:
			b.LastError = fmt.Sprintf("Mogbot answered %d: %s", r.Status, errorText(r))
		}
		b.NextTry = now.Add(wait).Format(time.RFC3339Nano)
		_ = a.saveBridge(b)
		if b.Failures == 1 || b.Failures%10 == 0 {
			a.Log("Calendar sync failed: %s.", b.LastError)
		}
		return
	}
	b.Failures, b.LastError, b.NextTry = 0, "", ""
	b.LastSyncAt, b.SavedAt = b.LastTryAt, data.Newest
	if sendRoster {
		b.RosterSentAt = data.Roster["takenAt"].(int64)
	}
	if _, sent := body["addonUsers"]; sent {
		b.AddonUsersHash, b.AddonUsersSentAt = usersHash, b.LastTryAt
	}
	if _, sent := body["pcCharacters"]; sent {
		b.PCCharactersHash, b.PCCharactersSentAt = pcHash, b.LastTryAt
	}
	a.noteContestAnswer(b, r.Data, data.Contest)
	b.ContestSent = len(contest)
	feed := a.recordResults(b, r.Data)
	written := 0
	for _, folder := range folders {
		if err := writeFeed(folder, feed); err != nil {
			a.Log("Couldn't write the calendar into %s: %v", folder, err)
		} else {
			written++
		}
	}
	events := len(asList(r.Data["calendar"]))
	b.Outbox = map[string]int{}
	for _, act := range data.Actions {
		st := asString(asMap(asMap(r.Data["results"])[act["id"].(string)])["status"])
		if st == "" {
			st = "sent"
		}
		b.Outbox[st]++
	}
	counts := map[string]int{}
	for _, v := range asMap(r.Data["results"]) {
		counts[asString(asMap(v)["status"])]++
	}
	var parts []string
	for _, k := range []string{"created", "recorded", "pending_approval", "waiting", "rejected", "denied", "retry"} {
		if counts[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[k], strings.ReplaceAll(k, "_", " ")))
		}
	}
	summary := fmt.Sprintf("%d event(s) in the calendar", events)
	if len(data.Actions) > 0 {
		summary = fmt.Sprintf("%d action(s) sent (%s), ", len(data.Actions), strings.Join(parts, ", ")) + summary
	}
	if b.ContestSent > 0 {
		summary += fmt.Sprintf(", %d contest group(s) sent", b.ContestSent)
	}
	if len(data.Actions) > 0 || b.ContestSent > 0 || events != b.Events || b.LastSummary == "" {
		a.Log("Calendar synced: %s. /reload in WoW to see it.", summary)
	}
	if sendRoster {
		a.Log("Sent the guild roster (%d characters) to Mogbot.", len(asList(data.Roster["members"])))
	}
	b.Events, b.LastSummary = events, summary
	_ = a.saveBridge(b)
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// pick copies the keys that have a value, leaving out empty strings and lists (as the Bridge did).
func pick(src map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		switch v := src[k].(type) {
		case nil:
		case string:
			if v != "" {
				out[k] = v
			}
		case bool:
			if v {
				out[k] = v
			}
		case []any:
			if len(v) > 0 {
				out[k] = v
			}
		default:
			out[k] = v
		}
	}
	return out
}

// recordResults keeps ClavAI's answers for a week (the add-on clears its outbox from them)
// and builds the feed the add-on reads.
func (a *App) recordResults(b *BridgeState, resp map[string]any) map[string]any {
	now := a.nowUTC().Unix()
	for id, v := range asMap(resp["results"]) {
		r := asMap(v)
		b.Results[id] = bridgeResult{Status: asString(r["status"]), EventID: asString(r["eventId"]), Message: asString(r["message"]), At: now}
	}
	results := map[string]any{}
	for id, r := range b.Results {
		if now-r.At > int64(bridgeKeepResults.Seconds()) {
			delete(b.Results, id)
			continue
		}
		results[id] = pick(map[string]any{"status": r.Status, "eventId": r.EventID, "message": r.Message}, "status", "eventId", "message")
	}
	var events []any
	for _, v := range asList(resp["calendar"]) {
		events = append(events, pick(asMap(v), "id", "type", "title", "subtitle", "description", "location", "startsAt", "duration",
			"status", "creator", "going", "interested", "inGoing", "inInterested", "minLevel", "maxLevel", "groups", "capacity",
			"signups", "pendingApproval", "source", "creatorKey", "goingUids", "interestedUids", "groupList", "signupList"))
	}
	generated := resp["generatedAt"]
	if generated == nil {
		generated = now
	}
	timezone := asString(resp["timezone"])
	if timezone == "" {
		timezone = "America/Chicago"
	}
	// No PC name here: the add-on passes parts of the feed on to guildmates.
	feed := map[string]any{
		"generatedAt": generated, "fetchedAt": now, "bridgeVersion": AppName + " " + Version,
		"timezone": timezone, "events": events, "results": results,
	}
	if events == nil {
		feed["events"] = []any{}
	}
	for k, v := range pick(resp, "latestAddonVersion", "addonDownloadUrl", "officerMaxRank") {
		feed[k] = v
	}
	if p := asMap(resp["policy"]); p != nil {
		var blocked []any
		for _, c := range asList(p["blockedCharacters"]) {
			blocked = append(blocked, pick(asMap(c), "key", "name", "by"))
		}
		ranks := asList(p["blockedRanks"])
		if blocked == nil {
			blocked = []any{}
		}
		if ranks == nil {
			ranks = []any{}
		}
		feed["policy"] = map[string]any{"blockedCharacters": blocked, "blockedRanks": ranks}
	}
	if l := asMap(resp["links"]); l != nil {
		feed["links"] = l
	}
	// The weekly Group Finder contest standings. None in the answer means none in the feed.
	if c := asMap(resp["contest"]); c != nil {
		feed["contest"] = noNulls(c)
	}
	// Mogger points (ClavAI 1.21.0), and the point values ClavAI sends only to officers'
	// PCs. None in the answer means none in the feed, so a PC that stops being an
	// officer's loses pointRules at its next sync. pointRules is never shown or logged.
	if p := asMap(resp["points"]); p != nil {
		feed["points"] = noNulls(p)
	}
	if p := asMap(resp["pointRules"]); p != nil {
		feed["pointRules"] = noNulls(p)
	}
	// Any other field ClavAI adds (donations, and whatever comes next) is copied as it
	// is, so a new feature needs no app update. Absent in the answer means absent here.
	for k, v := range resp {
		if feedSkip[k] || v == nil {
			continue
		}
		if _, set := feed[k]; !set {
			feed[k] = noNulls(v)
		}
	}
	return feed
}

// feedSkip lists answer fields that aren't for the game: sync bookkeeping, fields the
// app rewrites above, and the retired gold promotion field.
var feedSkip = map[string]bool{
	"ok": true, "error": true, "message": true, "calendar": true, "results": true, "policy": true,
	"contestReceived": true, "contestRejected": true, "promotion": true,
}

func writeFeed(folder string, feed map[string]any) error {
	file := filepath.Join(folder, "Interface", "AddOns", CompanionAddon, "ClavAIFeed.lua")
	text := "-- Written by " + AppName + " " + Version + " at " + time.Now().UTC().Format(time.RFC3339) + ".\n" +
		"-- Do not edit; it is replaced on every sync.\nMoggerCompanion_ClavAIFeed = " + ToLua(feed) + "\n"
	return saveAtomic(file, []byte(text))
}

// CalendarLine says where the calendar sync stands, for the status window.
func (a *App) CalendarLine(c *Config) string {
	if c == nil || len(companionFolders(c)) == 0 {
		return "Mogger Companion isn't installed"
	}
	b := a.LoadBridge()
	if token, _ := a.bridgeToken(c); token == "" {
		return "Starts once this PC has access"
	}
	switch {
	case b.LastError != "" && b.LastSyncAt == "":
		return "Not synced yet: " + b.LastError
	case b.LastError != "":
		return "Last synced " + localTime(b.LastSyncAt) + ". Now: " + b.LastError
	case b.LastSyncAt != "":
		return "Synced " + localTime(b.LastSyncAt) + ", " + strconv.Itoa(b.Events) + " event(s)"
	}
	return "Syncing soon"
}

// markApp tells the Mogger Companion add-on that this app runs on the PC, so it doesn't
// ask the player to install it. The add-on reads CompanionApp.lua at login; this keeps
// it no more than an hour old, and puts it back after an add-on update resets it.
func (a *App) markApp(c *Config, access string) {
	now := a.nowUTC().Unix()
	for _, folder := range companionFolders(c) {
		file := filepath.Join(folder, "Interface", "AddOns", CompanionAddon, "CompanionApp.lua")
		if data, err := os.ReadFile(file); err == nil {
			if vars, err := ParseSavedVariables(string(data)); err == nil {
				old := asMap(vars["MoggerCompanion_App"])
				seen, _ := old["seenAt"].(float64)
				if now-int64(seen) < 3600 && asString(old["version"]) == Version && asString(old["access"]) == access {
					continue
				}
			}
		}
		text := "-- Written by " + AppName + " " + Version + ", which runs on this PC. Do not edit.\n" +
			"MoggerCompanion_App = " + ToLua(map[string]any{"version": Version, "seenAt": now, "access": access}) + "\n"
		if err := saveAtomic(file, []byte(text)); err != nil {
			a.Log("Couldn't tell Mogger Companion in %s that the app is installed: %v", folder, err)
		}
	}
}
