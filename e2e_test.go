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

// An officer whose WoW isn't anywhere the companion looks: it asks to join with nothing
// to show, the officer adds the folder in Settings, and the card in Discord fills in.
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
