package main

// End to end with a real ClavAI: first start with nothing set up, a join request,
// approval, uploads, revocation, a blocked re-request, and unblocking.
// Runs only when CLAVAI_DIR points at a ClavAI folder (1.12.95 or later) with its
// packages installed, and node is on the PATH:
//   CLAVAI_DIR=/path/to/ClavAI go test -run EndToEnd -v

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type clavai struct {
	api, control string
	data         string
}

func startClavAI(t *testing.T) *clavai {
	dir := os.Getenv("CLAVAI_DIR")
	if dir == "" {
		t.Skip("set CLAVAI_DIR to run the end-to-end test against ClavAI")
	}
	data := t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	harness, _ := filepath.Abs("testdata/clavai-harness.js")
	cmd := exec.Command("node", harness)
	cmd.Env = append(os.Environ(),
		"CLAVAI_DIR="+dir, "GUILD_AUDIT_API_ENABLED=true", fmt.Sprintf("GUILD_AUDIT_PORT=%d", port),
		"GUILD_AUDIT_DATA_PATH="+filepath.Join(data, "guild-audit.json"),
		"GUILD_AUDIT_TOKENS_PATH="+filepath.Join(data, "guild-audit-tokens.json"),
		"GUILD_BANK_DATA_PATH="+filepath.Join(data, "guild-bank.json"),
		"GUILD_BANK_INVENTORY_DATA_PATH="+filepath.Join(data, "guild-bank-inventory.json"),
		"COMPANION_DEVICES_PATH="+filepath.Join(data, "companion-devices.json"),
		"ADDON_USERS_DATA_PATH="+filepath.Join(data, "addon-users.json"), "ADDON_POINTS_DATA_PATH="+filepath.Join(data, "addon-points.json"),
		"COMPANION_PCS_PATH="+filepath.Join(data, "companion-pcs.json"),
		"COMPANION_MEMBERS_PATH="+filepath.Join(data, "companion-members.json"), "GUILD_ROSTER_PATH="+filepath.Join(data, "guild-roster.json"),
		"ADDON_BRIDGE_ENABLED=true", "ADDON_BRIDGE_DATA_PATH="+filepath.Join(data, "addon-bridge.json"),
		"GUILD_EVENTS_DATA_PATH="+filepath.Join(data, "guild-events.json"), "DUNGEON_DATA_PATH="+filepath.Join(data, "dungeon.json"),
	)
	stdout, _ := cmd.StdoutPipe()
	logs, _ := os.Create(filepath.Join(data, "clavai.log"))
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		t.Fatalf("node: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait(); logs.Close() })
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "READY ") {
		b, _ := os.ReadFile(filepath.Join(data, "clavai.log"))
		t.Fatalf("ClavAI did not start: %q %v\n%s", line, err, b)
	}
	var apiPort, controlPort int
	fmt.Sscanf(line, "READY %d %d", &apiPort, &controlPort)
	return &clavai{api: fmt.Sprintf("http://127.0.0.1:%d", apiPort), control: fmt.Sprintf("http://127.0.0.1:%d", controlPort), data: data}
}

func (c *clavai) do(t *testing.T, action string) {
	t.Helper()
	resp, err := http.Get(c.control + "/" + action)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("%s: %s", action, body)
	}
}

type clavaiState struct {
	Devices []struct {
		Status     string   `json:"status"`
		Blocked    bool     `json:"blocked"`
		DeviceName string   `json:"deviceName"`
		Characters []string `json:"characters"`
		Guilds     []string `json:"guilds"`
		Label      string   `json:"label"`
	} `json:"devices"`
	Cards            int      `json:"cards"`
	Events           []string `json:"events"`
	Snapshots        int      `json:"snapshots"`
	BankTransactions int      `json:"bankTransactions"`
	Members          []struct {
		Status     string   `json:"status"`
		Characters []string `json:"characters"`
	} `json:"members"`
	Roster int `json:"roster"`
	Latest struct {
		From    string `json:"from"`
		Count   int    `json:"count"`
		Members map[string]struct {
			Level  int    `json:"level"`
			Class  string `json:"class"`
			Online bool   `json:"online"`
		} `json:"members"`
	} `json:"latest"`
	AddonActions map[string]struct {
		Status    string `json:"status"`
		RankIndex *int   `json:"rankIndex"`
	} `json:"addonActions"`
}

func (c *clavai) state(t *testing.T) clavaiState {
	t.Helper()
	resp, err := http.Get(c.control + "/state")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var s clavaiState
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEndToEndWithClavAI(t *testing.T) {
	cl := startClavAI(t)

	// A WoW install like the officers': Bank OS in _forever_, MMS in _retail_.
	root := filepath.Join(t.TempDir(), "World of Warcraft")
	forever, retail := filepath.Join(root, "_forever_"), filepath.Join(root, "_retail_")
	for _, d := range []string{
		bankAddonDir(forever), filepath.Join(forever, "WTF", "Account", "ACCT", "SavedVariables"),
		filepath.Join(forever, "WTF", "Account", "ACCT", "Stormrage", "Thrall"),
		mmsAddonDir(retail), filepath.Join(retail, "WTF", "Account", "ACCT", "SavedVariables"),
		filepath.Join(retail, "WTF", "Account", "ACCT", "Area 52", "Jaina"),
		filepath.Join(root, "_classic_", "Interface", "AddOns", "SomethingElse"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mmsFile := filepath.Join(retail, "WTF", "Account", "ACCT", "SavedVariables", "MoggerManagementSystem.lua")
	write(t, filepath.Join(forever, "WTF", "Account", "ACCT", "SavedVariables", "MoggerBankOS.lua"), bankSaved)
	write(t, mmsFile, mmsSaved)

	oldURL := DefaultAPIURL
	DefaultAPIURL = cl.api
	defer func() { DefaultAPIURL = oldURL }()
	t.Setenv("MOGGER_AUDIT_TOKEN", "")
	a := NewApp(filepath.Join(t.TempDir(), "data"))
	a.FindWowFolders = func() []string { return addonFoldersUnder(root) }

	// 1. First start, nothing set up: it sets itself up and asks to join.
	st, err := a.Pass(false)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := a.LoadConfig()
	if len(c.WowFolders) != 2 || !containsPath(c.WowFolders, forever) || !containsPath(c.WowFolders, retail) {
		t.Fatalf("folders: %v (want _forever_ with Bank OS only, and _retail_)", c.WowFolders)
	}
	s := cl.state(t)
	if len(s.Devices) != 1 || s.Devices[0].Status != "pending" || s.Cards != 1 {
		t.Fatalf("after first start: %+v", s)
	}
	if strings.Join(s.Devices[0].Characters, ",") != "Jaina-Area52,Thrall-Stormrage" || strings.Join(s.Devices[0].Guilds, ",") != "Mogger-Stormrage" {
		t.Fatalf("the card should show the PC's characters and guild: %+v", s.Devices[0])
	}
	if len(s.Events) != 0 || st.Waiting() == 0 {
		t.Fatal("nothing uploads before approval, but records are kept waiting")
	}
	if head, _ := a.AccessLine(c); head != "Waiting for approval" {
		t.Fatalf("access: %s", head)
	}

	// 2. Checking again before approval posts no second card.
	a.Pass(true)
	if s := cl.state(t); s.Cards != 1 || s.Devices[0].Status != "pending" {
		t.Fatalf("second check: %+v", s)
	}

	// 3. Approved in Discord: the next check collects the key and uploads everything waiting.
	cl.do(t, "approve")
	st, err = a.Pass(true)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = a.LoadConfig()
	if NeedsKey(c) || !strings.HasPrefix(c.TokenProtected, "plain:mga_") {
		t.Fatal("no key collected")
	}
	s = cl.state(t)
	// Daily chat totals wait: ClavAI 1.12.95 doesn't store them, so the companion holds them (as the script did).
	if w := st.WaitingCounts(); strings.Join(s.Events, ",") != "e1,e2,e3" || s.Snapshots != 2 || s.BankTransactions != 3 || st.Waiting() != w.ChatDays || len(st.Rejected) != 0 {
		t.Fatalf("after approval: events %v, snapshots %d, bank %d, waiting %d (%s)", s.Events, s.Snapshots, s.BankTransactions, st.Waiting(), st.LastError)
	}
	if head, _ := a.AccessLine(c); head != "Approved" {
		t.Fatalf("access: %s", head)
	}
	if _, err := os.Stat(filepath.Join(mmsAddonDir(retail), "AuditAck.lua")); err != nil {
		t.Fatal("AuditAck.lua not written")
	}

	// 4. The officer leaves: revoked. A new event is refused, the key is dropped, and uploads stop.
	cl.do(t, "revoke")
	write(t, mmsFile, strings.Replace(mmsSaved, `{\"eventId\":\"e1\"`, `{\"eventId\":\"e4\",\"eventType\":\"leave\",\"character\":\"Garrosh\",\"timestamp\":1700009000,\"recordedAt\":1700009000},{\"eventId\":\"e1\"`, 1))
	future := time.Now().Add(time.Minute)
	_ = os.Chtimes(mmsFile, future, future)
	st, _ = a.Pass(true)
	c, _ = a.LoadConfig()
	if s := cl.state(t); strings.Contains(strings.Join(s.Events, ","), "e4") {
		t.Fatal("a revoked PC's event reached ClavAI")
	}
	if !NeedsKey(c) || st.WaitingCounts().Events != 1 {
		t.Fatalf("after revoke: key kept %v, waiting %+v", !NeedsKey(c), st.WaitingCounts())
	}
	if head, _ := a.AccessLine(c); head != "Access removed" {
		t.Fatalf("access: %s", head)
	}

	// 5. Asking again while blocked posts nothing.
	if err := a.RequestAgain(); err != nil {
		t.Fatal(err)
	}
	a.Pass(true)
	if s := cl.state(t); s.Cards != 1 || s.Devices[0].Status != "revoked" {
		t.Fatalf("blocked re-request: %+v", s)
	}

	// 6. Unblocked: asking again posts a new card; approved again, the waiting event goes up.
	cl.do(t, "unblock")
	_ = a.RequestAgain()
	a.Pass(true)
	if s := cl.state(t); s.Cards != 2 || s.Devices[0].Status != "pending" {
		t.Fatalf("after unblock: %+v", s)
	}
	cl.do(t, "approve")
	st, _ = a.Pass(true)
	if s := cl.state(t); !strings.Contains(strings.Join(s.Events, ","), "e4") || st.WaitingCounts().Events != 0 {
		t.Fatalf("after re-approval: %v, waiting %d", s.Events, st.Waiting())
	}
}

// An officer whose WoW isn't anywhere the companion looks: they ask for officer access with
// nothing to show, add the folder in Settings, and the card in Discord fills in.
func TestEndToEndCardFillsInAfterFolderAdded(t *testing.T) {
	cl := startClavAI(t)
	forever := filepath.Join(t.TempDir(), "Battle.net", "World of Warcraft", "_forever_")
	for _, d := range []string{bankAddonDir(forever), filepath.Join(forever, "WTF", "Account", "ACCT", "SavedVariables"), filepath.Join(forever, "WTF", "Account", "ACCT", "Stormrage", "Thrall")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(forever, "WTF", "Account", "ACCT", "SavedVariables", "MoggerBankOS.lua"), bankSaved)

	oldURL := DefaultAPIURL
	DefaultAPIURL = cl.api
	defer func() { DefaultAPIURL = oldURL }()
	t.Setenv("MOGGER_AUDIT_TOKEN", "")
	a := NewApp(filepath.Join(t.TempDir(), "data"))
	a.FindWowFolders = func() []string { return nil }

	if _, err := a.Pass(false); err != nil {
		t.Fatal(err)
	}
	if s := cl.state(t); len(s.Devices) != 0 {
		t.Fatalf("with no officer add-on found, a PC doesn't ask for officer access: %+v", s)
	}
	// The officer asks for officer access from the tray menu before the folder is found.
	if err := a.RequestOfficerAccess(); err != nil {
		t.Fatal(err)
	}
	a.Pass(true)
	if s := cl.state(t); len(s.Devices) != 1 || len(s.Devices[0].Characters) != 0 {
		t.Fatalf("first ask should have nothing to show: %+v", s)
	}

	// The officer adds the folder in Settings.
	c, _ := a.LoadConfig()
	c.WowFolders = []string{forever}
	if err := a.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	a.Pass(true)
	s := cl.state(t)
	if s.Cards != 1 || strings.Join(s.Devices[0].Characters, ",") != "Thrall-Stormrage" || strings.Join(s.Devices[0].Guilds, ",") != "Mogger-Stormrage" {
		t.Fatalf("the card should fill in, with no second card: %+v", s)
	}

	// Approved: nothing new to say, so no more calls; a new character later is reported.
	cl.do(t, "approve")
	a.Pass(true)
	os.MkdirAll(filepath.Join(forever, "WTF", "Account", "ACCT", "Stormrage", "Varian"), 0o755)
	a.Pass(true)
	if s := cl.state(t); strings.Join(s.Devices[0].Characters, ",") != "Thrall-Stormrage,Varian-Stormrage" || s.Devices[0].Status != "approved" {
		t.Fatalf("after approval: %+v", s.Devices[0])
	}
}

const officerCompanionSaved = `
MoggerCompanionDB = {
	["outbox"] = {},
	["roster"] = {
		["takenAt"] = %d,
		["guild"] = "Mogger",
		["members"] = {
			{ ["name"] = "Thrall-Stormrage", ["rankIndex"] = 0, ["rankName"] = "Guild Master" },
			{ ["name"] = "Varian-Stormrage", ["rankIndex"] = 5, ["rankName"] = "Member" },
		},
	},
}
`

const memberCompanionSaved = `
MoggerCompanionDB = {
	["myRsvp"] = {},
	["outbox"] = {
		["Varian-1-aaaa"] = {
			["id"] = "Varian-1-aaaa", ["kind"] = "create", ["by"] = "Varian-Stormrage", ["byName"] = "Varian",
			["guild"] = "Mogger", ["rankIndex"] = 0, ["eventType"] = "guild", ["title"] = "Deadmines \"Fun\" Run",
			["startsAt"] = %d, ["duration"] = 90, ["location"] = "Westfall", ["at"] = 1,
		},
		["Thrall-2-bbbb"] = {
			["id"] = "Thrall-2-bbbb", ["kind"] = "create", ["by"] = "Thrall-Stormrage", ["guild"] = "Mogger",
			["rankIndex"] = 0, ["eventType"] = "guild", ["title"] = "Relayed Raid", ["startsAt"] = %d, ["duration"] = 60,
			["relayedBy"] = "Varian-Stormrage",
		},
	},
	["roster"] = {
		["takenAt"] = %d,
		["guild"] = "Mogger",
		["members"] = {
			{ ["name"] = "Thrall-Stormrage", ["rankIndex"] = 0, ["rankName"] = "Guild Master", ["level"] = 60, ["class"] = "SHAMAN", ["online"] = false, ["lastSeenAt"] = 1000 },
			{ ["name"] = "Varian-Stormrage", ["rankIndex"] = 5, ["rankName"] = "Member", ["level"] = 12, ["class"] = "WARRIOR", ["online"] = true },
			{ ["name"] = "Sneaky-Stormrage", ["rankIndex"] = 0, ["rankName"] = "Guild Master" },
		},
	},
}
`

func companionFolder(t *testing.T, chars ...string) string {
	t.Helper()
	game := filepath.Join(t.TempDir(), "World of Warcraft", "_forever_")
	dirs := []string{filepath.Join(game, "Interface", "AddOns", CompanionAddon), filepath.Join(game, "WTF", "Account", "ACCT", "SavedVariables")}
	for _, c := range chars {
		dirs = append(dirs, filepath.Join(game, "WTF", "Account", "ACCT", "Stormrage", c))
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(game, "Interface", "AddOns", CompanionAddon, "ClavAIFeed.lua"), "MoggerCompanion_ClavAIFeed = nil\n")
	return game
}

// Two PCs: an officer's (Mogger Bank OS and Mogger Companion), approved in Discord, which
// sends the roster; and a member's (Mogger Companion only), which gets its key with no
// approval and syncs the calendar with the limits of a member key.
func TestEndToEndOfficerAndMemberKeys(t *testing.T) {
	cl := startClavAI(t)
	oldURL := DefaultAPIURL
	DefaultAPIURL = cl.api
	defer func() { DefaultAPIURL = oldURL }()
	t.Setenv("MOGGER_AUDIT_TOKEN", "")
	now := time.Now().Unix()

	// The officer's PC.
	og := companionFolder(t, "Thrall")
	if err := os.MkdirAll(bankAddonDir(og), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(og, "WTF", "Account", "ACCT", "SavedVariables", "MoggerBankOS.lua"), bankSaved)
	write(t, filepath.Join(og, "WTF", "Account", "ACCT", "SavedVariables", "MoggerCompanion.lua"), fmt.Sprintf(officerCompanionSaved, now-60))
	officer := NewApp(filepath.Join(t.TempDir(), "officer"))
	officer.FindWowFolders = func() []string { return []string{og} }
	officer.Pass(false)
	if s := cl.state(t); len(s.Devices) != 1 || s.Devices[0].Status != "pending" || len(s.Members) != 1 {
		t.Fatalf("the officer's PC asks to join (and gets member access meanwhile): %+v", s)
	}
	if s := cl.state(t); s.Members[0].Status != "waiting" {
		t.Fatalf("no roster yet, so no member key: %+v", s.Members)
	}
	cl.do(t, "approve")
	officer.Pass(true)
	if s := cl.state(t); s.Roster != 2 {
		t.Fatalf("the approved officer's PC sends the roster: %+v", s)
	}
	if b := officer.LoadBridge(); b.LastSyncAt == "" || b.RosterSentAt != now-60 {
		t.Fatalf("officer bridge: %+v", b)
	}

	// The member's PC: no approval needed.
	mg := companionFolder(t, "Varian")
	write(t, filepath.Join(mg, "WTF", "Account", "ACCT", "SavedVariables", "MoggerCompanion.lua"), fmt.Sprintf(memberCompanionSaved, now+86400, now+90000, now))
	member := NewApp(filepath.Join(t.TempDir(), "member"))
	member.FindWowFolders = func() []string { return []string{mg} }
	c, _, err := member.EnsureConfig()
	if err != nil {
		t.Fatal(err)
	}
	if member.IsOfficerPC(c) {
		t.Fatal("a PC with only Mogger Companion is a member PC")
	}
	member.Pass(false)
	if m := member.LoadMembership(); m.Status != "active" || m.TokenProtected == "" || strings.Join(m.Characters, ",") != "Varian-Stormrage" {
		t.Fatalf("member access: %+v", m)
	}
	s := cl.state(t)
	if len(s.Devices) != 1 {
		t.Fatalf("no join card for a member PC: %+v", s.Devices)
	}
	own, other := s.AddonActions["Varian-1-aaaa"], s.AddonActions["Thrall-2-bbbb"]
	if own.Status != "pending_approval" || own.RankIndex == nil || *own.RankIndex != 5 {
		t.Fatalf("a member's event waits for approval, with the rank from the roster: %+v", own)
	}
	if other.Status != "" {
		t.Fatalf("someone else's relayed action is left for an officer's PC: %+v", other)
	}

	// The feed the game reads.
	data, err := os.ReadFile(filepath.Join(mg, "Interface", "AddOns", CompanionAddon, "ClavAIFeed.lua"))
	if err != nil {
		t.Fatal(err)
	}
	vars, err := ParseSavedVariables(string(data))
	if err != nil {
		t.Fatalf("feed isn't valid Lua: %v\n%s", err, data)
	}
	if out := os.Getenv("FEED_COPY"); out != "" {
		_ = os.WriteFile(out, data, 0o644)
	}
	feed := asMap(vars["MoggerCompanion_ClavAIFeed"])
	results := asMap(feed["results"])
	if asString(asMap(results["Varian-1-aaaa"])["status"]) != "pending_approval" || asString(asMap(results["Thrall-2-bbbb"])["status"]) != "waiting" {
		t.Fatalf("feed results: %v", results)
	}
	found := false
	for _, e := range luaArray(feed["events"]) {
		if asString(asMap(e)["title"]) == `Deadmines "Fun" Run` && asMap(e)["pendingApproval"] == true {
			found = true
		}
	}
	if !found || feed["fetchedAt"] == nil {
		t.Fatalf("feed events: %s", data)
	}
	if v := member.View(c, nil); v.Headline != "All synced" {
		t.Fatalf("member view: %+v", v)
	}

	// A member PC's roster is kept as data only: the newest view of the guild, never access.
	s = cl.state(t)
	if b := member.LoadBridge(); b.RosterSentAt != now || s.Latest.From != "member" || s.Latest.Count != 3 || s.Roster != 2 {
		t.Fatalf("member roster: sent %d, latest %+v, access roster %d", member.LoadBridge().RosterSentAt, s.Latest, s.Roster)
	}
	if v := s.Latest.Members["varian-stormrage"]; v.Level != 12 || v.Class != "WARRIOR" || !v.Online {
		t.Fatalf("roster details: %+v", v)
	}
}

// WoW Forever names: the game signs actions "Varian-Forever", the roster says
// "Varian-Wrynn". Mogger Companion 1.1.2 saves both, and the member key works.
func TestEndToEndForeverNames(t *testing.T) {
	cl := startClavAI(t)
	oldURL := DefaultAPIURL
	DefaultAPIURL = cl.api
	defer func() { DefaultAPIURL = oldURL }()
	t.Setenv("MOGGER_AUDIT_TOKEN", "")
	now := time.Now().Unix()

	og := companionFolder(t, "Thrall")
	if err := os.MkdirAll(bankAddonDir(og), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(og, "WTF", "Account", "ACCT", "SavedVariables", "MoggerBankOS.lua"), bankSaved)
	write(t, filepath.Join(og, "WTF", "Account", "ACCT", "SavedVariables", "MoggerCompanion.lua"),
		strings.Replace(fmt.Sprintf(officerCompanionSaved, now-60), "Varian-Stormrage", "Varian-Wrynn", 1))
	officer := NewApp(filepath.Join(t.TempDir(), "officer"))
	officer.FindWowFolders = func() []string { return []string{og} }
	officer.Pass(false)
	cl.do(t, "approve")
	officer.Pass(true)

	mg := companionFolder(t, "Varian")
	write(t, filepath.Join(mg, "WTF", "Account", "ACCT", "SavedVariables", "MoggerCompanion.lua"), fmt.Sprintf(`
MoggerCompanionDB = {
	["characters"] = {
		["Varian-Forever"] = { ["key"] = "Varian-Forever", ["roster"] = "Varian-Wrynn", ["display"] = "Varian Wrynn", ["at"] = 1 },
	},
	["outbox"] = {
		["Varian-1-aaaa"] = { ["id"] = "Varian-1-aaaa", ["kind"] = "create", ["by"] = "Varian-Forever", ["guild"] = "Mogger",
			["rankIndex"] = 0, ["eventType"] = "guild", ["title"] = "Forever Night", ["startsAt"] = %d, ["duration"] = 60 },
	},
}
`, now+86400))
	member := NewApp(filepath.Join(t.TempDir(), "member"))
	member.FindWowFolders = func() []string { return []string{mg} }
	c, _, _ := member.EnsureConfig()
	if g := characterGroups(c); len(g) != 1 || strings.Join(g[0], ",") != "Varian-Wrynn,Varian-Forever" {
		t.Fatalf("names from the add-on, not the folder: %v", g)
	}
	member.Pass(false)
	if m := member.LoadMembership(); m.Status != "active" || strings.Join(m.Characters, ",") != "Varian-Wrynn" {
		t.Fatalf("member access: %+v", m)
	}
	a := cl.state(t).AddonActions["Varian-1-aaaa"]
	if a.Status != "pending_approval" || a.RankIndex == nil || *a.RankIndex != 5 {
		t.Fatalf("action signed with the name-realm form: %+v", a)
	}
}

// Alts by PC (ClavAI 1.38.0): a PC with a key set up by hand, so with no join request,
// still tells ClavAI which characters are on it.
func TestEndToEndPCCharacters(t *testing.T) {
	cl := startClavAI(t)
	if _, err := os.Stat(filepath.Join(os.Getenv("CLAVAI_DIR"), "src", "companion-pcs.js")); err != nil {
		t.Skip("this ClavAI is older than 1.38.0")
	}
	oldURL := DefaultAPIURL
	DefaultAPIURL = cl.api
	defer func() { DefaultAPIURL = oldURL }()
	t.Setenv("MOGGER_AUDIT_TOKEN", "")

	// Get a real officer key, then use it by hand on another PC.
	og := companionFolder(t, "Thrall")
	if err := os.MkdirAll(bankAddonDir(og), 0o755); err != nil {
		t.Fatal(err)
	}
	first := NewApp(filepath.Join(t.TempDir(), "first"))
	first.FindWowFolders = func() []string { return []string{og} }
	first.Pass(false)
	cl.do(t, "approve")
	first.Pass(true)
	c, _ := first.LoadConfig()
	key, err := first.token(c)
	if err != nil || key == "" {
		t.Fatalf("no key: %v", err)
	}

	game := contestFolder(t, map[string]string{"ACCT1": strings.Replace(pcSaved(pcTriss+pcCirilla+pcOutsider), "MoggerCompanionDB = {", fmt.Sprintf(`MoggerCompanionDB = {
		["addonUsers"] = { ["triss-merigould"] = { ["name"] = "Triss Merigould", ["version"] = "2.56.1", ["app"] = true, ["seenAt"] = %d,
			["addons"] = { ["mbos"] = "1.3.1", ["mms"] = false, ["mmsv"] = false, ["mogvertise"] = "1.19.1" }, ["addonsAt"] = %d } },`,
		time.Now().Unix(), time.Now().Unix()), 1)})
	t.Setenv("MOGGER_AUDIT_TOKEN", key)
	hand := NewApp(filepath.Join(t.TempDir(), "hand"))
	hand.bridgeStep(&Config{APIURL: cl.api, WowFolders: []string{game}}, true)
	b := hand.LoadBridge()
	if hand.LoadEnrollment().RequestID != "" || b.LastError != "" || b.PCCharactersHash == "" {
		t.Fatalf("hand-keyed PC: %+v", b)
	}
	// Mogbot 1.39.0 keeps the recruiter add-on's version for the officer dashboard.
	if js, _ := os.ReadFile(filepath.Join(os.Getenv("CLAVAI_DIR"), "src", "officer-dashboard.js")); strings.Contains(string(js), "mogvertise") {
		users, _ := os.ReadFile(filepath.Join(cl.data, "addon-users.json"))
		if !strings.Contains(strings.Join(strings.Fields(string(users)), ""), `"mogvertise":{"v":"1.19.1"`) {
			t.Fatalf("Mogbot didn't keep Mogvertise: %s", users)
		}
	}
	data, err := os.ReadFile(filepath.Join(cl.data, "companion-pcs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var store struct {
		PCs map[string]struct {
			Characters [][]string `json:"characters"`
		} `json:"pcs"`
	}
	if err := json.Unmarshal(data, &store); err != nil {
		t.Fatal(err)
	}
	for id, pc := range store.PCs {
		if strings.HasSuffix(id, "|"+b.SourceInstanceID) {
			if got := fmt.Sprint(pc.Characters); got != "[[Cirilla-The Cirilla-CAMWOWUS2Realm3PvE] [Triss-Merigould Triss-CAMWOWUS2Realm3PvE]]" {
				t.Fatalf("stored: %s", got)
			}
			return
		}
	}
	t.Fatalf("ClavAI kept nothing for this PC: %s", data)
}
