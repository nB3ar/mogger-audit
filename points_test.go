package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sentUsers(body map[string]any) map[string]any { return asMap(body["addonUsers"]) }

func TestPointsUploadAndFeed(t *testing.T) {
	cs := newContestServer(t)
	game := contestFolder(t, map[string]string{
		// Two accounts share psl-gød: the newer seenAt wins. noe-bee's add-on predates "app".
		"ACCT1": `MoggerCompanionDB = { ["addonUsers"] = {
			["psl-gød"] = { ["name"] = "Psl Gød", ["version"] = "2.4.0", ["app"] = false, ["seenAt"] = 1797200000 },
			["noe-bee"] = { ["name"] = "Noe-Bee", ["version"] = "1.1.16", ["seenAt"] = 1797290000 },
		} }`,
		"ACCT2": `MoggerCompanionDB = { ["addonUsers"] = {
			["psl-gød"] = { ["name"] = "Psl Gød", ["version"] = "2.5.0", ["app"] = true, ["seenAt"] = 1797300000 },
		} }`,
	})
	officer := true
	points := map[string]any{"asOf": 1797300000, "launchedAt": 1797228000,
		"goals":     map[string]any{"5": 1000, "6": 400, "7": 150, "8": 75, "9": 10},
		"rankNames": map[string]any{"4": "Ascended", "9": "Unproven"},
		"chars":     map[string]any{"psl-gød": map[string]any{"p": 218.5, "c": 82, "g": 62, "d": 60, "i": 10, "e": 3, "b": 1.5, "r": 6, "s": 1797250000}},
	}
	cs.reply = func(map[string]any) map[string]any {
		r := map[string]any{"points": points, "promotion": map[string]any{"asOf": 1}}
		if officer {
			r["pointRules"] = map[string]any{"rules": map[string]any{"chatPerMessage": 0.5, "appBonus": 5}, "goals": map[string]any{"9": 10}}
		}
		return r
	}
	a, c := contestApp(t, cs, game)

	// Checklist 1: the merged list goes up as an object with the right types.
	a.bridgeStep(c, true)
	u := sentUsers(cs.last())
	if len(u) != 2 {
		t.Fatalf("addonUsers: %v", u)
	}
	p := asMap(u["psl-gød"])
	if p["app"] != true || p["version"] != "2.5.0" || p["seenAt"] != 1797300000.0 || p["name"] != "Psl Gød" {
		t.Fatalf("newer account wins, types kept: %v", p)
	}
	if _, has := asMap(u["noe-bee"])["app"]; has {
		t.Fatal("no app flag invented for an old add-on")
	}

	// Checklist 2, 3, 5: points and pointRules in the feed, decimals as numbers, no promotion.
	text, feed := readFeed(t, game)
	pts := asMap(feed["points"])
	ch := asMap(asMap(pts["chars"])["psl-gød"])
	if ch["p"] != 218.5 || ch["b"] != 1.5 || ch["c"] != 82.0 {
		t.Fatalf("points chars: %v", ch)
	}
	if !strings.Contains(text, "p = 218.5") || !strings.Contains(text, `["5"] = 1000`) || !strings.Contains(text, `["4"] = "Ascended"`) {
		t.Fatalf("decimals as numbers, string keys:\n%s", text)
	}
	if asMap(asMap(feed["pointRules"])["rules"])["chatPerMessage"] != 0.5 {
		t.Fatalf("pointRules: %v", feed["pointRules"])
	}
	if feed["promotion"] != nil {
		t.Fatal("promotion must not be written")
	}

	// An unchanged list isn't sent again on the next sync.
	a.bridgeStep(c, true)
	if _, has := cs.last()["addonUsers"]; has {
		t.Fatal("unchanged list resent")
	}

	// Checklist 4: no longer an officer's PC, so pointRules disappears.
	officer = false
	a.bridgeStep(c, true)
	if _, feed = readFeed(t, game); feed["pointRules"] != nil || feed["points"] == nil {
		t.Fatalf("pointRules must go, points stay: %v", feed)
	}
	if strings.Contains(readLog(t, a), "chatPerMessage") {
		t.Fatal("pointRules logged")
	}

	// Checklist 6: feature off, no points.
	cs.reply = nil
	a.bridgeStep(c, true)
	if _, feed = readFeed(t, game); feed["points"] != nil {
		t.Fatal("points kept although ClavAI sent none")
	}
}

func TestAddonUsersMissingAndCap(t *testing.T) {
	cs := newContestServer(t)
	game := contestFolder(t, map[string]string{"ACCT1": `MoggerCompanionDB = { ["outbox"] = {} }`})
	a, c := contestApp(t, cs, game)
	a.bridgeStep(c, true)
	if _, has := cs.last()["addonUsers"]; has {
		t.Fatal("no table, no field")
	}

	var b strings.Builder
	b.WriteString(`MoggerCompanionDB = { ["addonUsers"] = {`)
	for i := 0; i < 3100; i++ {
		fmt.Fprintf(&b, `["c-%04d"] = { ["name"] = "C %04d", ["seenAt"] = %d },`, i, i, 1797000000+i)
	}
	b.WriteString(`} }`)
	game2 := contestFolder(t, map[string]string{"ACCT1": b.String()})
	a2, c2 := contestApp(t, cs, game2)
	a2.bridgeStep(c2, true)
	u := sentUsers(cs.last())
	if len(u) != 3000 || u["c-3099"] == nil || u["c-0099"] != nil || u["c-0100"] == nil {
		t.Fatalf("newest 3000 by seenAt: %d", len(u))
	}
}

func readFeed(t *testing.T, game string) (string, map[string]any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(game, "Interface", "AddOns", CompanionAddon, "ClavAIFeed.lua"))
	if err != nil {
		t.Fatal(err)
	}
	vars, err := ParseSavedVariables(string(data))
	if err != nil {
		t.Fatalf("feed isn't valid Lua: %v\n%s", err, data)
	}
	return string(data), asMap(vars["MoggerCompanion_ClavAIFeed"])
}

func readLog(t *testing.T, a *App) string {
	data, _ := os.ReadFile(a.LogPath)
	return string(data)
}
