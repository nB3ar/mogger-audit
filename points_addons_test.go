package main

import "testing"

// Officer add-on versions (add-on 2.9.4, ClavAI 1.26.0) reach ClavAI unchanged.
func TestAddonUsersCarryOfficerAddons(t *testing.T) {
	cs := newContestServer(t)
	game := contestFolder(t, map[string]string{
		"ACCT1": `MoggerCompanionDB = { ["addonUsers"] = {
			["dessa-thorn"] = { ["name"] = "Dessa Thorn", ["version"] = "2.9.4", ["app"] = true, ["seenAt"] = 1797616800,
				["addons"] = { ["mbos"] = "1.1.9", ["mms"] = false, ["mmsv"] = "2.6.2", ["other"] = "1.0" }, ["addonsAt"] = 1797616800 },
			["old-copy"] = { ["name"] = "Old Copy", ["version"] = "2.9.2", ["seenAt"] = 1797616800 },
			["bad-row"] = { ["name"] = "Bad Row", ["seenAt"] = 1797616800, ["addons"] = "nope", ["addonsAt"] = "nope" },
		} }`,
	})
	a, c := contestApp(t, cs, game)
	a.bridgeStep(c, true)
	u := sentUsers(cs.last())
	row := asMap(u["dessa-thorn"])
	ad := asMap(row["addons"])
	if ad["mbos"] != "1.1.9" || ad["mms"] != false || ad["mmsv"] != "2.6.2" || len(ad) != 3 || row["addonsAt"] != 1797616800.0 {
		t.Fatalf("officer add-ons: %v", row)
	}
	for _, k := range []string{"old-copy", "bad-row"} {
		for _, f := range []string{"addons", "addonsAt"} {
			if _, has := asMap(u[k])[f]; has {
				t.Fatalf("%s must not send %s: %v", k, f, u[k])
			}
		}
	}
}
