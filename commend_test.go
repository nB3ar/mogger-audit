package main

import "testing"

// Commendations (add-on 2.6.0, ClavAI 1.22.0) keep tier and reason, and any other
// field the add-on adds later goes up as it is.
func TestCommendKeepsTierAndReason(t *testing.T) {
	cs := newContestServer(t)
	game := contestFolder(t, map[string]string{
		"ACCT1": `MoggerCompanionDB = { ["outbox"] = {
			["Psl-God-k3x9a1"] = { ["id"] = "Psl-God-k3x9a1", ["kind"] = "commend", ["at"] = 1797633000,
				["by"] = "Psl-Gød", ["byName"] = "Psl Gød", ["guild"] = "Mogger", ["rankIndex"] = 0, ["level"] = 27,
				["target"] = "Idrael-Ofsquirrel", ["tier"] = "bronze", ["reason"] = "tech support maxxing ✓",
				["future"] = true, ["weight"] = 1.5, ["nested"] = { 1, 2 } },
		} }`,
	})
	cs.reply = func(body map[string]any) map[string]any {
		res := map[string]any{}
		for _, a := range asList(body["actions"]) {
			res[asString(asMap(a)["id"])] = map[string]any{"status": "recorded"}
		}
		return map[string]any{"results": res}
	}
	a, c := contestApp(t, cs, game)
	a.bridgeStep(c, true)
	acts := asList(cs.last()["actions"])
	if len(acts) != 1 {
		t.Fatalf("actions: %v", acts)
	}
	act := asMap(acts[0])
	if act["kind"] != "commend" || act["tier"] != "bronze" || act["reason"] != "tech support maxxing ✓" || act["target"] != "Idrael-Ofsquirrel" {
		t.Fatalf("commend fields: %v", act)
	}
	if act["by"] != "Psl-Gød" || act["rankIndex"] != 0.0 || act["level"] != 27.0 || act["at"] != 1797633000.0 {
		t.Fatalf("common fields: %v", act)
	}
	if act["future"] != true || act["weight"] != 1.5 || len(asList(act["nested"])) != 2 {
		t.Fatalf("other fields pass through: %v", act)
	}
}
