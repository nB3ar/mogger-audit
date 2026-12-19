package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseSavedVariables(t *testing.T) {
	src := "\xef\xbb\xbf" + `
-- a comment
MoggerCompanionDB = {
	["outbox"] = {
		["a-1"] = { ["id"] = "a-1", ["title"] = "Say \"hi\"\n\226\128\148 ok\65", ["startsAt"] = 1.7e9, ["neg"] = -12, ["hex"] = 0x1F },
	},
	["list"] = { "x", "y", nil, [5] = "five", },
	["long"] = [==[
line]]one]==],
	["flag"] = false, --[[ block
	comment ]] ["on"] = true; [10] = 3.5,
}
Other = nil
`
	got, err := ParseSavedVariables(src)
	if err != nil {
		t.Fatal(err)
	}
	db := got["MoggerCompanionDB"].(map[string]any)
	a := db["outbox"].(map[string]any)["a-1"].(map[string]any)
	if a["title"] != "Say \"hi\"\n— okA" || a["startsAt"] != 1.7e9 || a["neg"] != -12.0 || a["hex"] != 31.0 {
		t.Fatalf("action: %#v", a)
	}
	if l := db["list"].(map[string]any); l["1"] != "x" || l["2"] != "y" || l["3"] != nil || l["5"] != "five" {
		t.Fatalf("list: %#v", l)
	}
	if db["long"] != "line]]one" || db["flag"] != false || db["on"] != true || db["10"] != 3.5 {
		t.Fatalf("db: %#v", db)
	}
	if _, has := got["Other"]; !has {
		t.Fatal("Other should be present (as nil)")
	}
	for _, bad := range []string{`X = {`, `X = "open`, `= 1`, `X = @`} {
		if _, err := ParseSavedVariables(bad); err == nil {
			t.Fatalf("%q should not parse", bad)
		}
	}
}

func TestToLuaRoundTrip(t *testing.T) {
	in := map[string]any{"title": "Quote \" back\\slash\nnew\x01", "n": 3.0, "f": 2.5, "list": []any{"a", map[string]any{"end": true}},
		"empty": []any{}, "and": "reserved key", "1bad": "odd key", "nested": map[string]any{"x": nil, "y": false}}
	got, err := ParseSavedVariables("V = " + ToLua(in))
	if err != nil {
		t.Fatalf("%v\n%s", err, ToLua(in))
	}
	want := map[string]any{"title": in["title"], "n": 3.0, "f": 2.5, "list": map[string]any{"1": "a", "2": map[string]any{"end": true}},
		"empty": map[string]any{}, "and": "reserved key", "1bad": "odd key", "nested": map[string]any{"y": false}}
	if !reflect.DeepEqual(got["V"], want) {
		t.Fatalf("got %#v\nwant %#v", got["V"], want)
	}
}

func TestCleanActionFields(t *testing.T) {
	// Known fields keep their types (a number title is dropped); other fields pass through.
	a := cleanAction(map[string]any{"id": "x-1", "kind": "policy", "by": "A-R", "target": 4.0, "rankIndex": 2.4, "extra": "kept", "title": 5.0,
		"list": map[string]any{"1": "a", "2": 2.0}, "obj": map[string]any{"x": 1.5}})
	want := map[string]any{"id": "x-1", "kind": "policy", "by": "A-R", "target": int64(4), "rankIndex": int64(2), "extra": "kept",
		"list": []any{"a", int64(2)}, "obj": map[string]any{"x": 1.5}}
	if !reflect.DeepEqual(a, want) {
		t.Fatalf("%#v", a)
	}
	if cleanAction(map[string]any{"kind": "rsvp"}) != nil || cleanAction("x") != nil {
		t.Fatal("an action needs an id")
	}
}

func TestCharacterGroupsFallBackToFolders(t *testing.T) {
	game := filepath.Join(t.TempDir(), "_forever_")
	for _, d := range []string{filepath.Join(game, "Interface", "AddOns", CompanionAddon), filepath.Join(game, "WTF", "Account", "A", "SavedVariables"), filepath.Join(game, "WTF", "Account", "A", "Forever", "Rhea")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c := &Config{WowFolders: []string{game}}
	if g := characterGroups(c); len(g) != 1 || g[0][0] != "Rhea-Forever" {
		t.Fatalf("no saved names yet: %v", g)
	}
	sv := filepath.Join(game, "WTF", "Account", "A", "SavedVariables", "MoggerCompanion.lua")
	if err := os.WriteFile(sv, []byte(`MoggerCompanionDB = { ["myRsvp"] = { ["Rhea-Forever"] = {}, ["Old-Forever"] = {} },
		["characters"] = { ["Rhea-Forever"] = { ["key"] = "Rhea-Forever", ["roster"] = "Rhea-Stonebrook", ["display"] = "Rhea Stonebrook" } } }`), 0o644); err != nil {
		t.Fatal(err)
	}
	g := characterGroups(c)
	if len(g) != 2 || strings.Join(g[0], ",") != "Rhea-Stonebrook,Rhea-Forever" || g[1][0] != "Old-Forever" {
		t.Fatalf("saved names: %v", g)
	}
	if strings.Join(characters(c), ",") != "Rhea-Stonebrook,Old-Forever" {
		t.Fatalf("characters: %v", characters(c))
	}
}

func TestLeftGuildStopsEverything(t *testing.T) {
	game := filepath.Join(t.TempDir(), "_forever_")
	sv := filepath.Join(game, "WTF", "Account", "A", "SavedVariables", "MoggerCompanion.lua")
	for _, d := range []string{filepath.Join(game, "Interface", "AddOns", CompanionAddon), filepath.Dir(sv)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	c := &Config{WowFolders: []string{game}}
	write := func(text string) {
		if err := os.WriteFile(sv, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		future := time.Now().Add(time.Duration(len(text)) * time.Second)
		_ = os.Chtimes(sv, future, future)
	}
	write(`MoggerCompanionDB = { ["characters"] = {
		["Rhea-Forever"] = { ["key"] = "Rhea-Forever", ["roster"] = "Rhea-Stonebrook", ["inMogger"] = true },
		["Alt-Forever"] = { ["key"] = "Alt-Forever", ["inMogger"] = false, ["leftConfirmed"] = true } } }`)
	if LeftGuild(c) || len(characterGroups(c)) != 1 || characterGroups(c)[0][0] != "Rhea-Stonebrook" {
		t.Fatalf("one left, one still in: left=%v groups=%v", LeftGuild(c), characterGroups(c))
	}
	write(`MoggerCompanionDB = { ["characters"] = {
		["Rhea-Forever"] = { ["key"] = "Rhea-Forever", ["roster"] = "Rhea-Stonebrook", ["inMogger"] = false, ["leftAt"] = 5 },
		["Alt-Forever"] = { ["key"] = "Alt-Forever", ["inMogger"] = false } } }`)
	if LeftGuild(c) || len(characterGroups(c)) != 2 {
		t.Fatal("add-on 1.1.3-1.1.8 wrote inMogger = false at every logout; without leftConfirmed it's ignored")
	}
	write(`MoggerCompanionDB = { ["characters"] = {
		["Rhea-Forever"] = { ["key"] = "Rhea-Forever", ["roster"] = "Rhea-Stonebrook", ["inMogger"] = false, ["leftAt"] = 5, ["leftConfirmed"] = true },
		["Alt-Forever"] = { ["key"] = "Alt-Forever", ["inMogger"] = false, ["leftConfirmed"] = true } } }`)
	if !LeftGuild(c) {
		t.Fatal("all left")
	}
	a := NewApp(t.TempDir())
	a.FindWowFolders = func() []string { return []string{game} }
	if err := a.SaveConfig(&Config{APIURL: "https://audit.example", WowFolders: []string{game}, Version: Version}); err != nil {
		t.Fatal(err)
	}
	st, err := a.Pass(true)
	if err != nil || !st.LeftGuild || a.LoadBridge().LastTryAt != "" || a.LoadMembership().DeviceID != "" {
		t.Fatalf("nothing should be sent: %v %+v %+v", err, st, a.LoadBridge())
	}
	if v := a.View(&Config{WowFolders: []string{game}}, st); v.Headline != "Not in the guild" {
		t.Fatalf("view: %+v", v)
	}
}

func TestMarkAppForTheAddon(t *testing.T) {
	game := filepath.Join(t.TempDir(), "_forever_")
	addon := filepath.Join(game, "Interface", "AddOns", CompanionAddon)
	if err := os.MkdirAll(addon, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(addon, "CompanionApp.lua")
	if err := os.WriteFile(file, []byte("MoggerCompanion_App = nil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp(t.TempDir())
	c := &Config{WowFolders: []string{game}}
	a.markApp(c, "member")
	vars, err := ParseSavedVariables(readFile(t, file))
	if err != nil {
		t.Fatal(err)
	}
	app := asMap(vars["MoggerCompanion_App"])
	if app["version"] != Version || app["access"] != "member" || app["seenAt"].(float64) < float64(time.Now().Unix()-5) {
		t.Fatalf("app sign: %v", app)
	}
	before, _ := os.Stat(file)
	time.Sleep(10 * time.Millisecond)
	a.markApp(c, "member")
	if after, _ := os.Stat(file); !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("rewritten although fresh")
	}
	a.markApp(c, "officer")
	if !strings.Contains(readFile(t, file), `access = "officer"`) {
		t.Fatal("access change not written")
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCharacterStatusesAndAlts(t *testing.T) {
	game := filepath.Join(t.TempDir(), "_forever_")
	sv := filepath.Join(game, "WTF", "Account", "A", "SavedVariables", "MoggerCompanion.lua")
	for _, d := range []string{filepath.Join(game, "Interface", "AddOns", CompanionAddon), filepath.Dir(sv)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(sv, []byte(`MoggerCompanionDB = { ["characters"] = {
		["Triss-Forever"] = { ["key"] = "Triss-Forever", ["roster"] = "Triss-Merigould", ["display"] = "Triss Merigould", ["guild"] = "Mogger", ["inMogger"] = true, ["at"] = 100 },
		["Zed-Forever"] = { ["key"] = "Zed-Forever", ["display"] = "Zed", ["inMogger"] = false, ["notMember"] = true, ["at"] = 300 },
		["Bob-Forever"] = { ["key"] = "Bob-Forever", ["display"] = "Bob", ["guild"] = "Other Guild", ["inMogger"] = false, ["at"] = 200 },
		["Old-Forever"] = { ["key"] = "Old-Forever", ["inMogger"] = false, ["at"] = 50 } } }`), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &Config{WowFolders: []string{game}}
	got := characterLines(c)
	want := "Zed · in no guild\nBob · in Other Guild\nTriss Merigould · in Mogger\nOld · not checked yet (log in on it once)"
	if got != want {
		t.Fatalf("lines:\n%s\nwant:\n%s", got, want)
	}
	if g := characterGroups(c); len(g) != 2 || g[1][0] != "Triss-Merigould" {
		t.Fatalf("alts outside Mogger are left out, an unchecked one stays: %v", g)
	}
	if LeftGuild(c) {
		t.Fatal("Triss is still in Mogger")
	}
	a := NewApp(t.TempDir())
	v := StatusView{Headline: "All synced", Tone: "ok"}
	a.noteLastPlayed(c, &v)
	if v.Headline != "Last played outside Mogger" || !strings.Contains(v.Message, "Zed, who is in no guild") {
		t.Fatalf("view: %+v", v)
	}
	// While WoW is open the saved data is from the last /reload or logout: say nothing.
	a.GameRunning = func() bool { return true }
	v = StatusView{Headline: "All synced", Tone: "ok"}
	a.noteLastPlayed(c, &v)
	if v.Headline != "All synced" {
		t.Fatalf("while playing: %+v", v)
	}
}

func TestCleanActionKeepsTheLinkCode(t *testing.T) {
	a := cleanAction(map[string]any{"id": "L-1", "kind": "link", "by": "A-R", "code": "7KQ2MX"})
	if a["code"] != "7KQ2MX" {
		t.Fatalf("the Discord link code must reach ClavAI: %#v", a)
	}
}
