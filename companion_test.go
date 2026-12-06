package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The MMS saved file as WoW writes it: the export is a JSON string inside a Lua table.
// "Zul\195\173n" is an escaped UTF-8 character (Zulín).
const mmsSaved = `
ActivePromoterDB = {
	["profile"] = {
		["json"] = "not this one",
	},
	["auditExport"] = {
		["json"] = "{\"installId\":\"inst-1\",\"guildKey\":\"Mogger-Stormrage\",\"events\":[{\"eventId\":\"e2\",\"eventType\":\"leave\",\"character\":\"Zul\195\173n\",\"actor\":null,\"oldRank\":\"Member\",\"newRank\":null,\"timestamp\":1700000100,\"timestampPrecision\":\"EXACT\",\"source\":\"eventlog\",\"recordedAt\":1700000200},{\"eventId\":\"e1\",\"eventType\":\"promote\",\"character\":\"Thrall\",\"actor\":\"Jaina\",\"oldRank\":\"Member\",\"newRank\":\"Officer\",\"timestamp\":1700000000,\"timestampPrecision\":\"exact\",\"source\":\"live\",\"recordedAt\":1700000005},{\"eventId\":\"e3\",\"eventType\":\"join\",\"character\":\"Rexxar\",\"timestamp\":null,\"timestampPrecision\":\"guess\",\"recordedAt\":1700000300}],\"rosterSnapshots\":[{\"snapshotId\":\"s1\",\"takenAt\":1700000000,\"memberCount\":42,\"onlineCount\":7,\"reason\":\"login\"},{\"snapshotId\":\"s2\",\"takenAt\":1700003600,\"memberCount\":43,\"reason\":\"weird\"},{\"snapshotId\":\"s3\",\"takenAt\":1700007200}],\"chatDays\":[{\"date\":\"2023-11-14\",\"messages\":120},{\"date\":\"2023-11-15\",\"messages\":3}]}",
		["at"] = 1700000400,
	},
}
`

const bankSaved = `
GBL_Data = {
	["Mogger-Stormrage"] = {
		["settings"] = {
			["minRank"] = 2,
		},
		["ledger"] = {
			{
				["lid"] = "L1",
				["ty"] = "d",
				["k"] = 0,
				["t"] = 1700000100,
				["n"] = "Thrall",
				["g"] = 50000,
			}, -- [1]
			{ lid = "L2", ty = "d", k = 1, t = 1700000050, n = "Jaina", c = 20, id = 2589, nm = "Linen \"Cloth\" {x}", },
			{ ["lid"] = "L3", ["ty"] = "m", ["k"] = 1, ["t"] = 1700000300, ["n"] = "Jaina", ["c"] = 1, ["id"] = 2, ["t2"] = 3, ["extra"] = { ["note"] = "a } b" }, },
			{ ["ty"] = "d", ["k"] = 0, ["t"] = 1, ["n"] = "NoLid", },
			{ ["lid"] = "L5", ["ty"] = "x", ["k"] = 0, ["t"] = 1, ["n"] = "Odd", },
		},
	},
}
GBL_InventoryExport = "$meta\\tSNAP1\\t1700000400\\tThrall\\t123456\\t1\\n$tab\\t1\\tMats\\n$tab\\t2\\tGear\\n$item\\t1\\t1\\t2589\\t20\\t|cffffffff|Hitem:2589::|h[Linen Cloth]|h|r\\tLinen Cloth\\n"
`

// fakeClavAI records every request and answers like ClavAI, or as told.
type fakeClavAI struct {
	mu      sync.Mutex
	bodies  map[string][]map[string]any
	raw     map[string][]string
	auth    []string
	answer  func(path string, body map[string]any) (int, any)
	srv     *httptest.Server
	stored  map[string]bool
	noSnaps bool // ClavAI before 1.12.3
	noChat  bool // before 1.12.16
}

func newFake(t *testing.T) *fakeClavAI {
	f := &fakeClavAI{bodies: map[string][]map[string]any{}, raw: map[string][]string{}, stored: map[string]bool{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = decodeJSON(data, &body)
		f.mu.Lock()
		f.bodies[r.URL.Path] = append(f.bodies[r.URL.Path], body)
		f.raw[r.URL.Path] = append(f.raw[r.URL.Path], string(data))
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		answer := f.answer
		f.mu.Unlock()
		status, resp := 200, any(nil)
		if answer != nil {
			status, resp = answer(r.URL.Path, body)
		}
		if resp == nil {
			resp = f.normal(r.URL.Path, body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeClavAI) normal(path string, body map[string]any) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	split := func(list []any, key string) (acc, dup []string) {
		for _, x := range list {
			id := asString(x.(map[string]any)[key])
			if f.stored[id] {
				dup = append(dup, id)
			} else {
				f.stored[id] = true
				acc = append(acc, id)
			}
		}
		return
	}
	switch path {
	case "/api/v1/guild-bank/inventory":
		return map[string]any{"ok": true, "acceptedSnapshotId": body["snapshotId"]}
	case "/api/v1/guild-bank/transactions":
		acc, dup := split(asList(body["transactions"]), "transactionId")
		return map[string]any{"ok": true, "acceptedTransactionIds": acc, "duplicateTransactionIds": dup}
	}
	out := map[string]any{"ok": true}
	acc, dup := split(asList(body["events"]), "eventId")
	out["acceptedEventIds"], out["duplicateEventIds"], out["totalStored"] = acc, dup, len(f.stored)
	if snaps := asList(body["rosterSnapshots"]); len(snaps) > 0 && !f.noSnaps {
		acc, dup := split(snaps, "snapshotId")
		out["acceptedSnapshotIds"], out["duplicateSnapshotIds"], out["totalSnapshots"] = acc, dup, len(acc)
	}
	if days := asList(body["chatDays"]); len(days) > 0 && !f.noChat {
		var dates []string
		for _, d := range days {
			dates = append(dates, asString(d.(map[string]any)["date"]))
		}
		out["acceptedChatDays"] = dates
	}
	return out
}

type fixture struct {
	app  *App
	wow  string
	mms  string
	bank string
	fake *fakeClavAI
	now  time.Time
}

func setup(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	wow := filepath.Join(root, "World of Warcraft", "_retail_")
	sv := filepath.Join(wow, "WTF", "Account", "ACCOUNT1", "SavedVariables")
	if err := os.MkdirAll(sv, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(mmsAddonDir(wow), 0o755); err != nil {
		t.Fatal(err)
	}
	fx := &fixture{wow: wow, mms: filepath.Join(sv, "MoggerManagementSystem.lua"), bank: filepath.Join(sv, "MoggerBankOS.lua"), fake: newFake(t)}
	write(t, fx.mms, mmsSaved)
	write(t, fx.bank, bankSaved)
	fx.now = time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	fx.app = NewApp(filepath.Join(root, "data"))
	fx.app.Now = func() time.Time { return fx.now }
	t.Setenv("MOGGER_AUDIT_TOKEN", "secret-token")
	if err := fx.app.SaveConfig(&Config{APIURL: fx.fake.srv.URL + "/", WowFolders: []string{wow}}); err != nil {
		t.Fatal(err)
	}
	return fx
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := toJSON(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ---------------------------------------------------------------------------

func TestReadLuaString(t *testing.T) {
	got, err := readLuaString([]byte(`a\"b\\c\nd\065\195\169\
e"rest`), 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := "a\"b\\c\ndAé\ne"; string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if _, err := readLuaString([]byte(`no end`), 0); err == nil {
		t.Fatal("unterminated string should fail")
	}
}

func TestReadMmsExport(t *testing.T) {
	fx := setup(t)
	p, err := readMmsExport(fx.mms)
	if err != nil || p == nil {
		t.Fatalf("export: %v %v", p, err)
	}
	if asString(p["installId"]) != "inst-1" {
		t.Fatalf("installId %v", p["installId"])
	}
	ev := asList(p["events"])[0].(map[string]any)
	if ev["character"] != "Zulín" {
		t.Fatalf("escaped UTF-8 lost: %q", ev["character"])
	}
	write(t, fx.mms, "ActivePromoterDB = {}\n")
	if p, err := readMmsExport(fx.mms); p != nil || err != nil {
		t.Fatalf("no export should read as nothing: %v %v", p, err)
	}
}

func TestApiEventMapping(t *testing.T) {
	fx := setup(t)
	p, _ := readMmsExport(fx.mms)
	var got []string
	for _, raw := range asList(p["events"]) {
		ev, err := toApiEvent(raw.(map[string]any))
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, mustJSON(t, ev))
	}
	want := []string{
		// Any spelling of exact is sent lowercase, which is all ClavAI accepts.
		`{"eventId":"e2","eventType":"leave","character":"Zulín","actor":null,"oldRank":"Member","newRank":null,"rank":null,"timestamp":"2023-11-14T22:15:00.000Z","timestampPrecision":"exact","source":"guild-event-log","recordedAt":"2023-11-14T22:16:40.000Z"}`,
		`{"eventId":"e1","eventType":"promote","character":"Thrall","actor":"Jaina","oldRank":"Member","newRank":"Officer","rank":"Officer","timestamp":"2023-11-14T22:13:20.000Z","timestampPrecision":"exact","source":"live","recordedAt":"2023-11-14T22:13:25.000Z"}`,
		`{"eventId":"e3","eventType":"join","character":"Rexxar","actor":null,"oldRank":null,"newRank":null,"rank":null,"timestamp":null,"timestampPrecision":"unknown","source":"manual","recordedAt":"2023-11-14T22:18:20.000Z"}`,
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("event %d\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}

func TestReadBank(t *testing.T) {
	fx := setup(t)
	p, err := readBankSavedVariables(fx.bank)
	if err != nil || p == nil {
		t.Fatalf("bank: %v %v", p, err)
	}
	if p.GuildKey != "Mogger-Stormrage" {
		t.Fatalf("guild %q", p.GuildKey)
	}
	got := mustJSON(t, p.Transactions)
	want := `[{"transactionId":"mbo:Mogger-Stormrage:L1","timestamp":1700000100,"type":"deposit","character":"Thrall","stream":0,"copper":50000},` +
		`{"transactionId":"mbo:Mogger-Stormrage:L2","timestamp":1700000050,"type":"deposit","character":"Jaina","stream":1,"quantity":20,"itemId":2589,"item":"Linen \"Cloth\" {x}"},` +
		`{"transactionId":"mbo:Mogger-Stormrage:L3","timestamp":1700000300,"type":"move","character":"Jaina","stream":1,"quantity":1,"itemId":2,"targetTab":3}]`
	if got != want {
		t.Fatalf("transactions\n got %s\nwant %s", got, want)
	}
	inv := mustJSON(t, p.Inventory)
	wantInv := `{"snapshotId":"SNAP1","scannedAt":1700000400,"scanner":"Thrall","gold":123456,"complete":true,` +
		`"tabs":[{"id":1,"name":"Mats"},{"id":2,"name":"Gear"}],` +
		`"items":[{"tab":1,"slot":1,"itemId":2589,"quantity":20,"link":"|cffffffff|Hitem:2589::|h[Linen Cloth]|h|r","name":"Linen Cloth"}]}`
	if inv != wantInv {
		t.Fatalf("inventory\n got %s\nwant %s", inv, wantInv)
	}
}

func TestIncompleteInventoryIsIgnored(t *testing.T) {
	inv, err := readInventoryExport([]byte(`GBL_InventoryExport = "$meta\\tS\\t1700000400\\tT\\t1\\t0\\n$tab\\t1\\tMats\\n"`))
	if err != nil || inv != nil {
		t.Fatalf("an incomplete scan must not upload: %v %v", inv, err)
	}
}

// The whole round: read both files, upload everything, confirm, write AuditAck.lua.
func TestFullPass(t *testing.T) {
	fx := setup(t)
	st, err := fx.app.Pass(false)
	if err != nil {
		t.Fatal(err)
	}
	if n := st.Waiting(); n != 0 {
		t.Fatalf("still waiting: %d (%s)", n, st.LastError)
	}
	f := fx.fake
	for _, a := range f.auth {
		if a != "Bearer secret-token" {
			t.Fatalf("auth header %q", a)
		}
	}
	// Events: one batch, oldest recordedAt first, with the script's envelope.
	ev := f.bodies[Route][0]
	if asString(ev["guildKey"]) != "Mogger-Stormrage" || asString(ev["sourceInstanceId"]) != "inst-1" || asString(ev["schemaVersion"]) != "1" {
		t.Fatalf("envelope %v", ev)
	}
	if !strings.HasPrefix(asString(ev["batchId"]), "inst-1-20261129200000000-") || len(asString(ev["batchId"])) != len("inst-1-20261129200000000-")+6 {
		t.Fatalf("batchId %v", ev["batchId"])
	}
	var order []string
	for _, e := range asList(ev["events"]) {
		order = append(order, asString(e.(map[string]any)["eventId"]))
	}
	if strings.Join(order, ",") != "e1,e2,e3" {
		t.Fatalf("event order %v", order)
	}
	if strings.Contains(f.raw[Route][0], `"rosterSnapshots"`) {
		t.Fatal("events batch must carry events only")
	}
	// Member counts then chat totals, each with an empty events list.
	snap, chat := f.raw[Route][1], f.raw[Route][2]
	if !strings.Contains(snap, `"events":[],"rosterSnapshots":[{"snapshotId":"s1","takenAt":"2023-11-14T22:13:20.000Z","memberCount":42,"onlineCount":7,"reason":"login"},{"snapshotId":"s2","takenAt":"2023-11-14T23:13:20.000Z","memberCount":43,"onlineCount":null,"reason":"manual"}]`) {
		t.Fatalf("snapshot batch %s", snap)
	}
	if !strings.Contains(chat, `"events":[],"chatDays":[{"date":"2023-11-14","messages":120},{"date":"2023-11-15","messages":3}]`) {
		t.Fatalf("chat batch %s", chat)
	}
	// Bank: its own route, oldest first, no events key.
	bank := f.raw[BankRoute][0]
	if strings.Contains(bank, `"events"`) || strings.Index(bank, "L2") > strings.Index(bank, "L1") || !strings.Contains(bank, `"sourceInstanceId":"bank-Mogger-Stormrage"`) {
		t.Fatalf("bank batch %s", bank)
	}
	if got := f.bodies[InventoryRoute][0]; asString(got["snapshotId"]) != "SNAP1" || len(asList(got["items"])) != 1 {
		t.Fatalf("inventory %v", got)
	}
	if _, ok := st.Acked["mbi:Mogger-Stormrage:SNAP1"]; !ok {
		t.Fatal("inventory not confirmed")
	}
	if m := st.Acked["inst-1-chat-2023-11-14"].Messages; m == nil || *m != 120 {
		t.Fatal("chat total not recorded")
	}

	ack, err := os.ReadFile(filepath.Join(mmsAddonDir(fx.wow), "AuditAck.lua"))
	if err != nil {
		t.Fatal(err)
	}
	want := "-- Written by the Mogger Audit Companion. Events and member counts ClavAI has confirmed.\n" +
		"-- MMS reads this at login and /reload. Safe to delete; it is rewritten.\n" +
		"MMS_AuditAck = { at = 1795982400,\n" +
		"  installs = {\n" +
		"    [\"inst-1\"] = { \"e1\", \"e2\", \"e3\" },\n" +
		"  },\n" +
		"  snapshots = {\n" +
		"    [\"inst-1\"] = { \"s1\", \"s2\" },\n" +
		"  },\n" +
		"}\n"
	if string(ack) != want {
		t.Fatalf("AuditAck.lua\n%s\nwant\n%s", ack, want)
	}

	// Nothing changed on disk: the next pass sends nothing.
	calls := len(f.auth)
	if _, err := fx.app.Pass(false); err != nil {
		t.Fatal(err)
	}
	if len(f.auth) != calls {
		t.Fatal("an unchanged file was uploaded again")
	}

	// A day's chat total grew: only that day goes again.
	write(t, fx.mms, strings.Replace(mmsSaved, `\"messages\":120`, `\"messages\":150`, 1))
	future := time.Now().Add(time.Minute)
	_ = os.Chtimes(fx.mms, future, future)
	if _, err := fx.app.Pass(false); err != nil {
		t.Fatal(err)
	}
	last := f.raw[Route][len(f.raw[Route])-1]
	if !strings.Contains(last, `"chatDays":[{"date":"2023-11-14","messages":150}]`) {
		t.Fatalf("grown chat day %s", last)
	}
}

// An MMS update replaces AuditAck.lua with an empty copy; the next pass writes it again.
func TestAckRewrittenAfterAddonUpdate(t *testing.T) {
	fx := setup(t)
	if _, err := fx.app.Pass(false); err != nil {
		t.Fatal(err)
	}
	ackPath := filepath.Join(mmsAddonDir(fx.wow), "AuditAck.lua")
	write(t, ackPath, "MMS_AuditAck = {}\n")
	if _, err := fx.app.Pass(false); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(ackPath); !strings.Contains(string(data), `["inst-1"] = { "e1", "e2", "e3" }`) {
		t.Fatalf("not rewritten: %s", data)
	}
}

// ClavAI before 1.12.3 and 1.12.16: member counts and chat totals are kept and held 6 hours.
func TestOldClavAIHoldsCountsAndChat(t *testing.T) {
	fx := setup(t)
	fx.fake.noSnaps, fx.fake.noChat = true, true
	st, err := fx.app.Pass(false)
	if err != nil {
		t.Fatal(err)
	}
	w := st.WaitingCounts()
	if w.Events != 0 || w.Snapshots != 2 || w.ChatDays != 2 {
		t.Fatalf("waiting %+v", w)
	}
	if st.LastSnapshotNote == "" || st.LastChatNote == "" || !fx.app.until(st.SnapshotsUnsupportedUntil) {
		t.Fatal("hold not recorded")
	}
	calls := len(fx.fake.auth)
	if _, err := fx.app.Pass(false); err != nil {
		t.Fatal(err)
	}
	if len(fx.fake.auth) != calls {
		t.Fatal("held records were sent again before 6 hours")
	}
	// "Upload now" ignores the hold.
	fx.fake.noSnaps, fx.fake.noChat = false, false
	st, _ = fx.app.Pass(true)
	if st.Waiting() != 0 || st.LastSnapshotNote != "" || st.LastChatNote != "" {
		t.Fatalf("after upgrade: waiting %d, notes %q %q", st.Waiting(), st.LastSnapshotNote, st.LastChatNote)
	}
}

// One bad event rejects the batch: it is set aside, the rest go again, and it can be retried.
func TestRejectedEventKeptAside(t *testing.T) {
	fx := setup(t)
	fx.fake.answer = func(path string, body map[string]any) (int, any) {
		if path == Route {
			for i, e := range asList(body["events"]) {
				if asString(e.(map[string]any)["eventId"]) == "e2" {
					return 400, map[string]any{"ok": false, "error": "events[" + string(rune('0'+i)) + "].character is invalid."}
				}
			}
		}
		return 200, nil
	}
	st, err := fx.app.Pass(false)
	if err != nil {
		t.Fatal(err)
	}
	rej, ok := st.Rejected["e2"]
	if !ok || rej.Error != "events[1].character is invalid" {
		t.Fatalf("rejected %v", st.Rejected)
	}
	if _, ok := st.Acked["e1"]; !ok {
		t.Fatal("the good events were not sent")
	}
	fx.fake.answer = nil
	if n, err := fx.app.RetryRejected(); err != nil || n != 1 {
		t.Fatalf("retry %d %v", n, err)
	}
	st, _ = fx.app.Pass(false)
	if _, ok := st.Acked["e2"]; !ok || len(st.Rejected) != 0 {
		t.Fatal("retried event not confirmed")
	}
}

// 413 halves the batch; one record still too large is set aside instead of looping forever.
func TestTooLarge(t *testing.T) {
	fx := setup(t)
	fx.fake.answer = func(path string, body map[string]any) (int, any) {
		if path == Route && len(asList(body["events"])) > 0 {
			for _, e := range asList(body["events"]) {
				if asString(e.(map[string]any)["eventId"]) == "e3" {
					return 413, map[string]any{"ok": false, "error": "too large"}
				}
			}
		}
		return 200, nil
	}
	st, err := fx.app.Pass(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Rejected["e3"]; !ok {
		t.Fatalf("e3 not set aside: %v", st.Rejected)
	}
	for _, id := range []string{"e1", "e2"} {
		if _, ok := st.Acked[id]; !ok {
			t.Fatalf("%s not sent", id)
		}
	}
	if len(fx.fake.auth) > 40 {
		t.Fatalf("too many requests: %d", len(fx.fake.auth))
	}
}

// 401 waits an hour and keeps everything; a later success clears the problem.
func TestBackoff(t *testing.T) {
	fx := setup(t)
	fx.fake.answer = func(string, map[string]any) (int, any) { return 401, map[string]any{"ok": false, "error": "bad token"} }
	st, _ := fx.app.Pass(false)
	if st.Failures != 1 || !strings.Contains(st.LastError, "refused this PC's key (401)") {
		t.Fatalf("failures %d, error %q", st.Failures, st.LastError)
	}
	retry, _ := parseTime(st.RetryAfter)
	if d := retry.Sub(fx.now); d != time.Hour {
		t.Fatalf("retry in %v", d)
	}
	if st.WaitingCounts().Events != 3 {
		t.Fatal("events lost on failure")
	}
	calls := len(fx.fake.auth)
	fx.app.Pass(false)
	if len(fx.fake.auth) != calls {
		t.Fatal("retried before the wait was over")
	}
	// Unreachable: 1 minute, then 2, 4 ... up to an hour.
	fx.fake.answer = nil
	fx.fake.srv.Close()
	st, _ = fx.app.Pass(true)
	retry, _ = parseTime(st.RetryAfter)
	if st.Failures != 2 || retry.Sub(fx.now) != 2*time.Minute || !strings.Contains(st.LastError, "can't reach ClavAI") {
		t.Fatalf("unreachable: failures %d, wait %v, %q", st.Failures, retry.Sub(fx.now), st.LastError)
	}
}

func TestHTTPRefused(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://clav.example/": true, "http://localhost:8080": true, "http://127.0.0.1": true,
		"http://clav.example": false, "clav.example": false, "ftp://x": false,
	} {
		if (testAPIURL(raw) == "") != ok {
			t.Errorf("%s: %q", raw, testAPIURL(raw))
		}
	}
}

func TestUploadFile(t *testing.T) {
	fx := setup(t)
	p, _ := readMmsExport(fx.mms)
	data, _ := json.Marshal(p)
	path := filepath.Join(t.TempDir(), "audit.json")
	write(t, path, "\xef\xbb\xbf"+string(data))
	n, st, err := fx.app.UploadFile(path)
	if err != nil || n != 7 || len(st.Outbox) != 0 {
		t.Fatalf("n %d, waiting %d, %v", n, len(st.Outbox), err)
	}
	write(t, path, `{"nope":1}`)
	if _, _, err := fx.app.UploadFile(path); err == nil {
		t.Fatal("a file that is no export should be refused")
	}
}

func TestStatusText(t *testing.T) {
	fx := setup(t)
	st, _ := fx.app.Pass(false)
	c, _ := fx.app.LoadConfig()
	s := fx.app.StatusText(c, st)
	for _, want := range []string{"Waiting to sync: 0 audit events", "Confirmed (kept 120 days): 3 events, 2 member counts, 2 days of chat totals, 3 bank transactions, 1 inventory snapshots", "Last sync: "} {
		if !strings.Contains(s, want) {
			t.Errorf("status lacks %q:\n%s", want, s)
		}
	}
}

func TestViewWordsForEachStage(t *testing.T) {
	fx := setup(t)
	c, _ := fx.app.LoadConfig()
	if v := fx.app.View(c, nil); v.Headline != "Syncing" && v.Headline != "All synced" {
		t.Fatalf("with a token: %+v", v)
	}
	st, _ := fx.app.Pass(false)
	if v := fx.app.View(c, st); v.Headline != "All synced" || v.Tone != "ok" {
		t.Fatalf("after upload: %+v", v)
	}
	t.Setenv("MOGGER_AUDIT_TOKEN", "")
	c.TokenProtected = ""
	e := &Enrollment{DeviceID: "x", Status: "pending"}
	fx.app.saveEnrollment(e)
	if v := fx.app.View(c, st); v.Headline != "Waiting for approval" || v.Tone != "wait" {
		t.Fatalf("pending: %+v", v)
	}
	e.Status, e.Blocked = "revoked", true
	fx.app.saveEnrollment(e)
	if v := fx.app.View(c, st); v.Headline != "Access removed" || v.Tone != "problem" || v.CanAskAgain {
		t.Fatalf("revoked and blocked: %+v", v)
	}
	e.Status, e.Blocked = "denied", false
	fx.app.saveEnrollment(e)
	if v := fx.app.View(c, st); !v.CanAskAgain {
		t.Fatalf("denied: %+v", v)
	}
	c.WowFolders = nil
	if v := fx.app.View(c, st); v.Headline != "Looking for World of Warcraft" {
		t.Fatalf("no folders: %+v", v)
	}
}

func TestResolveFolderFromAnyPick(t *testing.T) {
	root := filepath.Join(t.TempDir(), "World of Warcraft")
	forever := filepath.Join(root, "_forever_")
	if err := os.MkdirAll(bankAddonDir(forever), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "_retail_", "Interface", "AddOns", "Other"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, pick := range []string{
		root, forever, forever + string(filepath.Separator), `"` + forever + `"`,
		filepath.Join(forever, "Interface"), filepath.Join(forever, "Interface", "AddOns"),
		filepath.Join(forever, "Interface", "AddOns", "MoggerBankOS"), filepath.Join(forever, "WTF"),
	} {
		got := ResolveFolder(pick)
		if len(got) != 1 || got[0] != forever {
			t.Errorf("%s -> %v, want [%s]", pick, got, forever)
		}
	}
	if got := ResolveFolder(filepath.Join(root, "_retail_")); len(got) != 0 {
		t.Errorf("a game folder without a Mogger addon was accepted: %v", got)
	}
}

func TestViewRowsSayWhatSyncs(t *testing.T) {
	fx := setup(t)
	st, _ := fx.app.Pass(false)
	c, _ := fx.app.LoadConfig()
	v := fx.app.View(c, st)
	var names []string
	for _, r := range v.Rows {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "Guild calendar,Guild records,Guild bank" || !v.Officer || v.Subtitle != SubtitleOfficer {
		t.Fatalf("officer rows: %v %+v", names, v)
	}
	if v.Rows[1].Value[:10] != "All synced" || v.Footer[0][0] != "This PC" {
		t.Fatalf("records row: %+v footer %v", v.Rows[1], v.Footer)
	}
	// Chat totals this ClavAI doesn't take are kept, and don't keep the headline at "Syncing".
	st.Outbox["chatday|x"] = &OutboxItem{Kind: "chatday", ChatDay: &ChatDay{Date: "2026-12-01", Messages: 4}}
	st.LastChatNote = "ClavAI does not store daily chat totals yet."
	v = fx.app.View(c, st)
	last := v.Rows[len(v.Rows)-1]
	if v.Headline != "All synced" || last.Name != "Chat totals" || last.Value != "1 day kept on this PC" || last.Tone != "wait" {
		t.Fatalf("held chat: %s / %+v", v.Headline, last)
	}
}

func TestFriendlyTime(t *testing.T) {
	now := time.Date(2026, 12, 5, 20, 0, 0, 0, time.Local)
	for in, want := range map[string]string{
		now.Add(-time.Hour).UTC().Format(time.RFC3339):      "today 7:00 PM",
		now.Add(-24 * time.Hour).UTC().Format(time.RFC3339): "yesterday 8:00 PM",
		now.Add(-72 * time.Hour).UTC().Format(time.RFC3339): "Dec 2, 8:00 PM",
		"": "never",
	} {
		if got := friendlyTime(in, now); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
