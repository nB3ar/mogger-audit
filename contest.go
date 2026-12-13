package main

// The weekly Group Finder contest (add-on 2.2.0, ClavAI 1.19.0).
//
// The add-on records each qualifying group in MoggerCompanionDB.contest.records,
// including groups it heard about from guildmates in game. The app uploads them with
// the calendar sync (contestRecords) and writes ClavAI's standings into the feed
// (contest), so the add-on can show them. Resending is safe: ClavAI keeps each id once.

import (
	"fmt"
	"sort"
	"strings"
)

const (
	maxContestRecords   = 300
	contestMaxAgeDays   = 14
	maxContestKnown     = 1200
	contestMaxMembers   = 4
	contestMaxTextBytes = 120
)

var contestKinds = map[string]bool{"dungeon": true, "level": true, "quest": true}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && s[len(s)-1]&0xC0 == 0x80 { // don't cut a UTF-8 letter in half
		s = s[:len(s)-1]
	}
	if len(s) > 0 && s[len(s)-1]&0xC0 == 0xC0 {
		s = s[:len(s)-1]
	}
	return s
}

// cleanContestRecord keeps the fields ClavAI takes, with the right types. heardAt and
// relayedAt are the add-on's own bookkeeping and stay on the PC. It returns nil for a
// record that can't be sent, or one older than 14 days.
func cleanContestRecord(v any, now int64) map[string]any {
	r, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	id := asString(r["id"])
	t, okT := luaInt(r["t"])
	host := asString(r["host"])
	if id == "" || len(id) > 80 || !okT || host == "" || t > now+3600 || now-t > contestMaxAgeDays*86400 {
		return nil
	}
	out := map[string]any{"id": id, "t": t, "host": clip(host, contestMaxTextBytes), "members": []any{}}
	if k := asString(r["kind"]); k != "" {
		out["kind"] = k // ClavAI judges unknown kinds and says why
	}
	if s := asString(r["title"]); s != "" {
		out["title"] = clip(s, contestMaxTextBytes)
	}
	if n, ok := luaInt(r["size"]); ok {
		out["size"] = n
	}
	if n, ok := luaInt(r["mins"]); ok {
		out["mins"] = n
	}
	if s := asString(r["v"]); s != "" {
		out["v"] = clip(s, 16)
	}
	members := []any{}
	for _, m := range luaArray(r["members"]) {
		if name, ok := m.(string); ok && name != "" && len(members) < contestMaxMembers {
			members = append(members, clip(name, contestMaxTextBytes))
		}
	}
	out["members"] = members // always a JSON array, even with one name
	return out
}

// contestToSend picks what to upload: newest first, at most 300, leaving out ids ClavAI
// already has or refused.
func contestToSend(records []map[string]any, known map[string]bool) []any {
	sort.SliceStable(records, func(i, j int) bool { return records[i]["t"].(int64) > records[j]["t"].(int64) })
	out := []any{}
	for _, r := range records {
		if known[r["id"].(string)] {
			continue
		}
		out = append(out, r)
		if len(out) == maxContestRecords {
			break
		}
	}
	return out
}

// noteContestAnswer remembers which ids ClavAI has (or refused, which is final), so
// later syncs skip them, and logs refusals once. Only ids still on this PC are kept.
func (a *App) noteContestAnswer(b *BridgeState, resp map[string]any, local []map[string]any) {
	have := map[string]bool{}
	for _, id := range b.ContestKnown {
		have[id] = true
	}
	for _, v := range asList(resp["contestReceived"]) {
		have[asString(v)] = true
	}
	for _, v := range asList(asMap(resp["contest"])["received"]) {
		have[asString(v)] = true
	}
	rejected := asMap(resp["contestRejected"])
	if len(rejected) > 0 {
		var parts []string
		for id, why := range rejected {
			have[id] = true
			if len(parts) < 3 {
				parts = append(parts, id+" ("+asString(why)+")")
			}
		}
		sort.Strings(parts)
		more := ""
		if len(rejected) > len(parts) {
			more = fmt.Sprintf(" and %d more", len(rejected)-len(parts))
		}
		a.Log("ClavAI didn't count %d contest group(s): %s%s.", len(rejected), strings.Join(parts, ", "), more)
	}
	b.ContestKnown = b.ContestKnown[:0]
	for _, r := range local {
		if id := r["id"].(string); have[id] && len(b.ContestKnown) < maxContestKnown {
			b.ContestKnown = append(b.ContestKnown, id)
		}
	}
	sort.Strings(b.ContestKnown)
}

// noNulls drops JSON nulls, so the feed has no holes (a null in a Lua list would end it).
func noNulls(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, item := range x {
			if item != nil {
				out[k] = noNulls(item)
			}
		}
		return out
	case []any:
		out := []any{}
		for _, item := range x {
			if item != nil {
				out = append(out, noNulls(item))
			}
		}
		return out
	}
	return v
}
