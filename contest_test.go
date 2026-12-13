package main

import (
	"encoding/json"
	"fmt"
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

// A ClavAI 1.19.0 stand-in: records each sync body and answers like the handoff says.
type contestServer struct {
	mu     sync.Mutex
	bodies []map[string]any
	reply  func(body map[string]any) map[string]any
	srv    *httptest.Server
}

func newContestServer(t *testing.T) *contestServer {
	cs := &contestServer{}
	cs.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != AddonSyncRoute {
			w.WriteHeader(404)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("sync body isn't JSON: %v", err)
		}
		cs.mu.Lock()
		cs.bodies = append(cs.bodies, body)
		reply := cs.reply
		cs.mu.Unlock()
		resp := map[string]any{"ok": true, "generatedAt": 1796767200, "calendar": []any{}, "results": map[string]any{}}
		if reply != nil {
			for k, v := range reply(body) {
				resp[k] = v
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(cs.srv.Close)
	return cs
}

func (cs *contestServer) last() map[string]any {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.bodies[len(cs.bodies)-1]
}

func contestRecordLua(id string, t int64, members ...string) string {
	var m []string
	for _, n := range members {
		m = append(m, fmt.Sprintf("%q", n))
	}
	return fmt.Sprintf(`["%s"] = { ["id"] = "%s", ["t"] = %d, ["host"] = "Triss Merigould", ["kind"] = "dungeon",
		["title"] = "Shadowfang Keep", ["size"] = 5, ["members"] = { %s }, ["mins"] = 20, ["v"] = "2.2.0",
		["heardAt"] = %d, ["relayedAt"] = %d },`, id, id, t, strings.Join(m, ", "), t+1, t+2)
}

func contestFolder(t *testing.T, accounts map[string]string) string {
	t.Helper()
	game := filepath.Join(t.TempDir(), "World of Warcraft", "_forever_")
	if err := os.MkdirAll(filepath.Join(game, "Interface", "AddOns", CompanionAddon), 0o755); err != nil {
		t.Fatal(err)
	}
	for acct, text := range accounts {
		dir := filepath.Join(game, "WTF", "Account", acct, "SavedVariables")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "MoggerCompanion.lua"), text)
	}
	return game
}

func contestApp(t *testing.T, cs *contestServer, game string) (*App, *Config) {
	t.Helper()
	t.Setenv("MOGGER_AUDIT_TOKEN", "secret-token")
	a := NewApp(filepath.Join(t.TempDir(), "data"))
	c := &Config{APIURL: cs.srv.URL + "/", WowFolders: []string{game}}
	if err := a.SaveConfig(c); err != nil {
		t.Fatal(err)
	}
	return a, c
}

func sentRecords(body map[string]any) []map[string]any {
	var out []map[string]any
	for _, r := range asList(body["contestRecords"]) {
		out = append(out, asMap(r))
	}
	return out
}

func TestContestUploadAndFeed(t *testing.T) {
	now := time.Now().Unix()
	cs := newContestServer(t)
	game := contestFolder(t, map[string]string{
		// Two accounts, one shared id (checklist 6), one member only (5), UTF-8 (8), one too old.
		"ACCT1": `MoggerCompanionDB = { ["contest"] = { ["records"] = {
			` + contestRecordLua("triss-merigould-kqzmfa", now-3600, "Necro Feelsya", "Old Timer", "Rukis Swiftmend") + `
			` + contestRecordLua("triss-merigould-solo01", now-7200, "Rukis Swiftmend") + `
			` + contestRecordLua("triss-merigould-old001", now-15*86400, "Psl Gød") + `
		} } }`,
		"ACCT2": `MoggerCompanionDB = { ["contest"] = { ["records"] = {
			` + contestRecordLua("triss-merigould-kqzmfa", now-3600, "Necro Feelsya", "Old Timer", "Rukis Swiftmend") + `
			` + contestRecordLua("moo-cow-gd0001", now-60, "Psl Gød") + `
		} } }`,
	})
	cs.reply = func(body map[string]any) map[string]any {
		var got []any
		rejected := map[string]any{}
		for _, r := range sentRecords(body) {
			if r["id"] == "triss-merigould-solo01" {
				rejected["triss-merigould-solo01"] = "under 20 minutes"
				continue
			}
			got = append(got, r["id"])
		}
		resp := map[string]any{"contestReceived": got, "contest": map[string]any{
			"active": true, "weekStart": 1796623200, "weekEnd": 1797228000, "asOf": 1796767200,
			"rules":     map[string]any{"hostPoints": 3, "joinPoints": 1, "dailyCap": 3, "pairLimit": 2, "raffleMin": 3, "qualifyMinutes": 20, "presenceMinutes": 10},
			"prizes":    map[string]any{"top": 500, "raffle": 100},
			"players":   9,
			"standings": []any{map[string]any{"name": "Psl Gød", "points": 15, "hosted": 4, "joined": 3, "chars": []any{"psl-gød"}}},
			"received":  got,
			"lastWeek":  nil,
		}}
		if len(rejected) > 0 {
			resp["contestRejected"] = rejected
		}
		return resp
	}
	a, c := contestApp(t, cs, game)
	a.bridgeStep(c, true)

	recs := sentRecords(cs.last())
	var ids []string
	for _, r := range recs {
		ids = append(ids, r["id"].(string))
	}
	if strings.Join(ids, ",") != "moo-cow-gd0001,triss-merigould-kqzmfa,triss-merigould-solo01" {
		t.Fatalf("newest first, each id once, the old one left out: %v", ids)
	}
	first := recs[1]
	if _, has := first["heardAt"]; has {
		t.Fatal("heardAt is local only")
	}
	if _, has := first["relayedAt"]; has {
		t.Fatal("relayedAt is local only")
	}
	if first["t"] != float64(now-3600) || first["size"] != float64(5) || first["mins"] != float64(20) || first["v"] != "2.2.0" || first["kind"] != "dungeon" {
		t.Fatalf("fields: %v", first)
	}
	if m, ok := recs[2]["members"].([]any); !ok || len(m) != 1 || m[0] != "Rukis Swiftmend" {
		t.Fatalf("one member is still an array: %#v", recs[2]["members"])
	}
	if m := recs[0]["members"].([]any); m[0] != "Psl Gød" {
		t.Fatalf("UTF-8 name changed: %q", m[0])
	}

	// The feed carries the standings and loads as Lua.
	data, err := os.ReadFile(filepath.Join(game, "Interface", "AddOns", CompanionAddon, "ClavAIFeed.lua"))
	if err != nil {
		t.Fatal(err)
	}
	vars, err := ParseSavedVariables(string(data))
	if err != nil {
		t.Fatalf("feed isn't valid Lua: %v\n%s", err, data)
	}
	contest := asMap(asMap(vars["MoggerCompanion_ClavAIFeed"])["contest"])
	if contest["players"] != 9.0 || contest["active"] != true || asMap(asMap(contest["rules"]))["hostPoints"] != 3.0 {
		t.Fatalf("contest in feed: %v", contest)
	}
	if _, has := contest["lastWeek"]; has {
		t.Fatal("a null lastWeek is left out")
	}
	st := asMap(luaArray(contest["standings"])[0])
	if st["name"] != "Psl Gød" || luaArray(st["chars"])[0] != "psl-gød" {
		t.Fatalf("UTF-8 round trip: %v", st)
	}
	if got := len(luaArray(contest["received"])); got != 2 {
		t.Fatalf("received: %d", got)
	}

	// Next sync: what ClavAI has, and what it refused, isn't sent again (checklist 3, 4).
	a.bridgeStep(c, true)
	if _, has := cs.last()["contestRecords"]; has {
		t.Fatalf("nothing new to send, so no field: %v", cs.last()["contestRecords"])
	}

	// No contest in the answer: none in the feed (not an old copy).
	cs.reply = nil
	a.bridgeStep(c, true)
	data, _ = os.ReadFile(filepath.Join(game, "Interface", "AddOns", CompanionAddon, "ClavAIFeed.lua"))
	vars, _ = ParseSavedVariables(string(data))
	if _, has := asMap(vars["MoggerCompanion_ClavAIFeed"])["contest"]; has {
		t.Fatal("contest kept although ClavAI sent none")
	}
}

func TestContestNoRecordsAndVolume(t *testing.T) {
	now := time.Now().Unix()
	cs := newContestServer(t)
	// Checklist 1: an add-on without contest (2.1.x): no field.
	game := contestFolder(t, map[string]string{"ACCT1": `MoggerCompanionDB = { ["outbox"] = {} }`})
	a, c := contestApp(t, cs, game)
	a.bridgeStep(c, true)
	if _, has := cs.last()["contestRecords"]; has {
		t.Fatal("no records, no field")
	}

	// Checklist 9: 350 records upload only the newest 300.
	var b strings.Builder
	b.WriteString(`MoggerCompanionDB = { ["contest"] = { ["records"] = {`)
	for i := 0; i < 350; i++ {
		b.WriteString(contestRecordLua(fmt.Sprintf("host-%03d", i), now-int64(i)*60, "A B"))
	}
	b.WriteString(`} } }`)
	game2 := contestFolder(t, map[string]string{"ACCT1": b.String()})
	a2, c2 := contestApp(t, cs, game2)
	a2.bridgeStep(c2, true)
	recs := sentRecords(cs.last())
	if len(recs) != 300 || recs[0]["id"] != "host-000" || recs[299]["id"] != "host-299" {
		t.Fatalf("newest 300: %d, %v ... %v", len(recs), recs[0]["id"], recs[len(recs)-1]["id"])
	}
}
