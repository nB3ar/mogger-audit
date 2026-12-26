package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

const pcTriss = `["Triss-CAMWOWUS2Realm3PvE"] = { ["roster"] = "Triss-Merigould", ["key"] = "Triss-Merigould", ["display"] = "Triss Merigould", ["inMogger"] = true },`
const pcCirilla = `["Cirilla-CAMWOWUS2Realm3PvE"] = { ["roster"] = "Cirilla-The", ["display"] = "Cirilla The", ["inMogger"] = true },`
const pcOutsider = `["Yen-CAMWOWUS2Realm3PvE"] = { ["roster"] = "Yen-Vengerberg", ["guild"] = "Other", ["inMogger"] = false },`

func pcSaved(chars string) string {
	return `MoggerCompanionDB = { ["characters"] = { ` + chars + ` } }`
}

// pcSent is the pcCharacters of a sync body as JSON, or "" when it has none.
func pcSent(body map[string]any) string {
	v, has := body["pcCharacters"]
	if !has {
		return ""
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestPCCharactersFromOfficerKey(t *testing.T) {
	const triss = `["Triss-Merigould","Triss-CAMWOWUS2Realm3PvE"]`
	const cirilla = `["Cirilla-The","Cirilla-CAMWOWUS2Realm3PvE"]`
	cs := newContestServer(t)
	game := contestFolder(t, map[string]string{"ACCT1": pcSaved(pcTriss + pcOutsider)})
	a, c := contestApp(t, cs, game)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }

	// A key set up by hand, no join request: sent on the first sync, without the outsider.
	if a.LoadEnrollment().RequestID != "" {
		t.Fatal("the PC must have no join request")
	}
	a.bridgeStep(c, true)
	if got := pcSent(cs.last()); got != "["+triss+"]" {
		t.Fatalf("first sync: %s", got)
	}

	// The same list stays home until a day has passed.
	now = now.Add(23 * time.Hour)
	a.bridgeStep(c, true)
	if got := pcSent(cs.last()); got != "" {
		t.Fatalf("unchanged list resent: %s", got)
	}
	now = now.Add(time.Hour)
	a.bridgeStep(c, true)
	if got := pcSent(cs.last()); got != "["+triss+"]" {
		t.Fatalf("daily resend: %q", got)
	}

	// A new character sends the full list. ClavAI refuses it once, so it goes again.
	write(t, filepath.Join(game, "WTF", "Account", "ACCT1", "SavedVariables", "MoggerCompanion.lua"), pcSaved(pcTriss+pcCirilla+pcOutsider))
	both := "[" + cirilla + "," + triss + "]"
	cs.reply = func(map[string]any) map[string]any { return map[string]any{"ok": false} }
	now = now.Add(time.Minute)
	a.bridgeStep(c, true)
	if got := pcSent(cs.last()); got != both {
		t.Fatalf("new character: %s", got)
	}
	cs.reply = nil
	for i, want := range []string{both, ""} {
		now = now.Add(time.Minute)
		a.bridgeStep(c, true)
		if got := pcSent(cs.last()); got != want {
			t.Fatalf("sync %d after a failed one: %q, want %q", i+1, got, want)
		}
	}
}

func TestPCCharactersNotSent(t *testing.T) {
	// No characters found: no field, not an empty list.
	cs := newContestServer(t)
	a, c := contestApp(t, cs, contestFolder(t, map[string]string{"ACCT1": `MoggerCompanionDB = { ["outbox"] = {} }`}))
	a.bridgeStep(c, true)
	if _, has := cs.last()["pcCharacters"]; has {
		t.Fatal("no characters, no field")
	}

	// A member key never sends it.
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer member-key" {
			t.Errorf("key used: %q", r.Header.Get("Authorization"))
		}
		body = nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer srv.Close()
	t.Setenv("MOGGER_AUDIT_TOKEN", "")
	m := NewApp(filepath.Join(t.TempDir(), "data"))
	mc := &Config{APIURL: srv.URL + "/", WowFolders: []string{contestFolder(t, map[string]string{"ACCT1": pcSaved(pcTriss)})}}
	p, err := m.Protect("member-key")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.saveMembership(&Membership{Status: "active", TokenProtected: p}); err != nil {
		t.Fatal(err)
	}
	m.bridgeStep(mc, true)
	if body == nil {
		t.Fatal("the member PC didn't sync")
	}
	if _, has := body["pcCharacters"]; has {
		t.Fatal("a member key must not send pcCharacters")
	}
}
