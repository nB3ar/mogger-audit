package main

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"time"
)

// Mogger points (ClavAI 1.21.0). The app uploads the add-on users list for the
// one-time welcome bonus and copies points (and, for officers, pointRules) into the feed.

const (
	maxAddonUsers    = 3000
	maxTrackedAddons = 20
	addonUsersResend = 6 * time.Hour // resend an unchanged list now and then; ClavAI awards once
)

// cleanAddonUser keeps the fields ClavAI reads, with the types it expects.
func cleanAddonUser(raw any) map[string]any {
	row, _ := raw.(map[string]any)
	if row == nil {
		return nil
	}
	out := map[string]any{}
	if s, ok := row["name"].(string); ok && s != "" {
		out["name"] = s
	}
	if s, ok := row["version"].(string); ok && s != "" {
		out["version"] = s
	}
	if v, ok := row["app"].(bool); ok {
		out["app"] = v
	}
	if n, ok := luaInt(row["seenAt"]); ok {
		out["seenAt"] = n
	}
	// Officer add-on versions (add-on 2.9.4), and Mogvertise for recruiters (add-on 2.56.1).
	if m, ok := row["addons"].(map[string]any); ok {
		addons := cleanAddonVersions(m)
		if at, ok := luaInt(row["addonsAt"]); ok && len(addons) > 0 {
			out["addons"], out["addonsAt"] = addons, at
		}
	}
	return out
}

// cleanAddonVersions keeps every add-on a player's copy reports, so tracking another one
// needs no app update: a version, or false for not installed. An add-on that isn't in the
// report stays out, which means unknown. At most 20, by name, so a broken list stays small.
func cleanAddonVersions(m map[string]any) map[string]any {
	keys := make([]string, 0, len(m))
	for k, v := range m {
		s, isText := v.(string)
		_, isBool := v.(bool)
		if k != "" && len(k) <= 32 && (isBool || isText && len(s) <= 64) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := map[string]any{}
	for _, k := range keys[:min(len(keys), maxTrackedAddons)] {
		out[k] = m[k]
	}
	return out
}

func seenAtOf(u map[string]any) int64 {
	n, _ := u["seenAt"].(int64)
	return n
}

// mergeAddonUsers adds one account's list, keeping the newer seenAt for a shared key.
func mergeAddonUsers(into map[string]map[string]any, table any) {
	m, _ := table.(map[string]any)
	for key, raw := range m {
		u := cleanAddonUser(raw)
		if key == "" || u == nil {
			continue
		}
		if old, ok := into[key]; !ok || seenAtOf(u) > seenAtOf(old) {
			into[key] = u
		}
	}
}

// addonUsersToSend caps the list at the newest 3,000 by seenAt.
func addonUsersToSend(all map[string]map[string]any) map[string]any {
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if a, b := seenAtOf(all[keys[i]]), seenAtOf(all[keys[j]]); a != b {
			return a > b
		}
		return keys[i] < keys[j]
	})
	if len(keys) > maxAddonUsers {
		keys = keys[:maxAddonUsers]
	}
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		out[k] = all[k]
	}
	return out
}

func addonUsersHash(users map[string]any) string {
	data, _ := toJSON(users) // map keys are sorted, so the same list gives the same hash
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}
