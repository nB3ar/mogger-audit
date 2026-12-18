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
	// Officer add-on versions (add-on 2.9.4). false means not installed, so it is kept.
	if m, ok := row["addons"].(map[string]any); ok {
		addons := map[string]any{}
		for _, k := range []string{"mbos", "mms", "mmsv"} {
			switch v := m[k].(type) {
			case string, bool:
				addons[k] = v
			}
		}
		if at, ok := luaInt(row["addonsAt"]); ok && len(addons) > 0 {
			out["addons"], out["addonsAt"] = addons, at
		}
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
