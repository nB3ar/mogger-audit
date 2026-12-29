package main

import "testing"

// Officer add-on versions (add-on 2.9.4, ClavAI 1.26.0) reach ClavAI unchanged.
func TestAddonUsersCarryOfficerAddons(t *testing.T) {
	cs := newContestServer(t)
	game := contestFolder(t, map[string]string{
		"ACCT1": `MoggerCompanionDB = { ["addonUsers"] = {
			["dessa-thorn"] = { ["name"] = "Dessa Thorn", ["version"] = "2.9.4", ["app"] = true, ["seenAt"] = 1797616800,
				["addons"] = { ["mbos"] = "1.1.9", ["mms"] = false, ["mmsv"] = "2.6.2", ["mogvertise"] = "1.19.1", ["bad"] = 5, ["worse"] = { 1 } }, ["addonsAt"] = 1797616800 },
			["no-ads"] = { ["name"] = "No Ads", ["version"] = "2.56.1", ["seenAt"] = 1797616800,
				["addons"] = { ["mbos"] = "1.1.9", ["mogvertise"] = false }, ["addonsAt"] = 1797616800 },
			["pre-ads"] = { ["name"] = "Pre Ads", ["version"] = "2.56.0", ["seenAt"] = 1797616800,
				["addons"] = { ["mbos"] = "1.1.9" }, ["addonsAt"] = 1797616800 },
			["old-copy"] = { ["name"] = "Old Copy", ["version"] = "2.9.2", ["seenAt"] = 1797616800 },
			["bad-row"] = { ["name"] = "Bad Row", ["seenAt"] = 1797616800, ["addons"] = "nope", ["addonsAt"] = "nope" },
		} }`,
	})
	a, c := contestApp(t, cs, game)
	a.bridgeStep(c, true)
	u := sentUsers(cs.last())
	row := asMap(u["dessa-thorn"])
	ad := asMap(row["addons"])
	if ad["mbos"] != "1.1.9" || ad["mms"] != false || ad["mmsv"] != "2.6.2" || ad["mogvertise"] != "1.19.1" || len(ad) != 4 || row["addonsAt"] != 1797616800.0 {
		t.Fatalf("officer add-ons: %v", row)
	}
	// Mogvertise: false is "not installed" and goes up; a copy too old to look sends nothing.
	if v, has := asMap(asMap(u["no-ads"])["addons"])["mogvertise"]; !has || v != false {
		t.Fatalf("not installed must be sent as false: %v", u["no-ads"])
	}
	if ad := asMap(asMap(u["pre-ads"])["addons"]); len(ad) != 1 || ad["mbos"] != "1.1.9" {
		t.Fatalf("an unknown add-on must stay out: %v", ad)
	}
	for _, k := range []string{"old-copy", "bad-row"} {
		for _, f := range []string{"addons", "addonsAt"} {
			if _, has := asMap(u[k])[f]; has {
				t.Fatalf("%s must not send %s: %v", k, f, u[k])
			}
		}
	}
}
