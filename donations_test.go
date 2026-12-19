package main

import (
	"strings"
	"testing"
)

// Donors (add-on 2.10.0): donations, and any other new answer field, reach the feed as
// they are; bookkeeping fields don't; a field ClavAI stops sending disappears.
func TestDonationsAndNewFieldsReachTheFeed(t *testing.T) {
	cs := newContestServer(t)
	game := contestFolder(t, map[string]string{"ACCT1": `MoggerCompanionDB = { ["outbox"] = {} }`})
	send := true
	cs.reply = func(map[string]any) map[string]any {
		if !send {
			return nil
		}
		return map[string]any{
			"donations": map[string]any{
				"asOf":   1797700000,
				"gold":   []any{map[string]any{"name": "Psl Gød", "copper": 1250000, "share": 12.5}, map[string]any{"name": "Noe-Bee", "copper": 50000}},
				"items":  []any{map[string]any{"name": "Psl Gød", "stacks": 4}},
				"recent": []any{},
				"note":   nil,
			},
			"somethingNew":    map[string]any{"on": true},
			"contestReceived": []any{"x"},
			"promotion":       map[string]any{"asOf": 1},
		}
	}
	a, c := contestApp(t, cs, game)
	a.bridgeStep(c, true)
	text, feed := readFeed(t, game)
	d := asMap(feed["donations"])
	gold := luaArray(d["gold"])
	if len(gold) != 2 || asMap(gold[0])["name"] != "Psl Gød" || asMap(gold[0])["copper"] != 1250000.0 || asMap(gold[0])["share"] != 12.5 {
		t.Fatalf("donations.gold: %v", d["gold"])
	}
	if len(luaArray(d["items"])) != 1 || d["recent"] == nil {
		t.Fatalf("items and an empty recent list: %v", d)
	}
	if _, has := d["note"]; has {
		t.Fatal("nulls are left out")
	}
	if !strings.Contains(text, "share = 12.5") {
		t.Fatalf("decimals stay numbers:\n%s", text)
	}
	if asMap(feed["somethingNew"])["on"] != true {
		t.Fatal("a new field passes through")
	}
	for _, k := range []string{"contestReceived", "promotion", "ok", "calendar"} {
		if _, has := feed[k]; has {
			t.Fatalf("%s isn't for the game", k)
		}
	}

	send = false
	a.bridgeStep(c, true)
	if _, feed = readFeed(t, game); feed["donations"] != nil || feed["somethingNew"] != nil {
		t.Fatal("fields ClavAI no longer sends must go")
	}
}
