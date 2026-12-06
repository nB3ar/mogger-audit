package main

// Which characters are on this PC, by the names the game itself uses.
//
// WoW Forever characters have a first and last name, so one character can go by
// several names: "Triss-Realm" on actions, "Triss-Merigould" on the guild roster,
// "Triss Merigould" on screen. Mogger Companion 1.1.2 saves all of them for each
// character it sees log in (MoggerCompanionDB.characters). WoW's folders give only
// the first; they are the fallback for PCs without that data yet.

import (
	"os"
	"sort"
	"strings"
	"sync"
)

// nameKey matches ClavAI's charKey(): "Triss Merigould" and "Triss-Merigould" are the same.
func nameKey(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(strings.TrimSpace(name)), func(r rune) bool { return r == ' ' || r == '-' || r == '\t' }), "-")
}

type svCache struct {
	mu    sync.Mutex
	files map[string]svCached
}

type svCached struct {
	mod    int64
	size   int64
	groups [][]string
}

var companionNames = svCache{files: map[string]svCached{}}

// namesIn reads one Mogger Companion saved-data file, from cache while it is unchanged.
func namesIn(file string) [][]string {
	fi, err := os.Stat(file)
	if err != nil {
		return nil
	}
	companionNames.mu.Lock()
	hit, ok := companionNames.files[file]
	companionNames.mu.Unlock()
	if ok && hit.mod == fi.ModTime().UnixNano() && hit.size == fi.Size() {
		return hit.groups
	}
	var groups [][]string
	if data, err := os.ReadFile(file); err == nil {
		if vars, err := ParseSavedVariables(string(data)); err == nil {
			db := asMap(vars["MoggerCompanionDB"])
			chars := asMap(db["characters"])
			keys := make([]string, 0, len(chars))
			for k := range chars {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			covered := map[string]bool{}
			for _, k := range keys {
				e := asMap(chars[k])
				var g []string
				for _, n := range []string{asString(e["roster"]), asString(e["key"]), k, asString(e["display"])} {
					if n != "" && !containsKey(g, n) {
						g = append(g, n)
						covered[nameKey(n)] = true
					}
				}
				if len(g) > 0 {
					groups = append(groups, g)
				}
			}
			// Characters with RSVPs saved by Mogger Companion 1.1.1 or earlier.
			var rsvp []string
			for k := range asMap(db["myRsvp"]) {
				if !covered[nameKey(k)] {
					rsvp = append(rsvp, k)
				}
			}
			sort.Strings(rsvp)
			for _, k := range rsvp {
				groups = append(groups, []string{k})
			}
		}
	}
	companionNames.mu.Lock()
	companionNames.files[file] = svCached{mod: fi.ModTime().UnixNano(), size: fi.Size(), groups: groups}
	companionNames.mu.Unlock()
	return groups
}

func containsKey(list []string, name string) bool {
	for _, x := range list {
		if nameKey(x) == nameKey(name) {
			return true
		}
	}
	return false
}

// characterGroups lists each character on this PC with every name it goes by, first
// the one on the guild roster when known. At most 40.
func characterGroups(c *Config) [][]string {
	var out [][]string
	seen := map[string]bool{}
	add := func(g []string) {
		for _, n := range g {
			if seen[nameKey(n)] {
				return
			}
		}
		for _, n := range g {
			seen[nameKey(n)] = true
		}
		out = append(out, g)
	}
	for _, folder := range companionFolders(c) {
		for _, file := range companionSavedFiles(folder) {
			for _, g := range namesIn(file) {
				add(g)
			}
		}
	}
	if len(out) == 0 {
		for _, n := range folderCharacters(c) {
			add([]string{n})
		}
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// characters names each character once, by its best-known name (for join cards).
func characters(c *Config) []string {
	var out []string
	for _, g := range characterGroups(c) {
		out = append(out, g[0])
	}
	return out
}

// allNames is every name of every character, for ClavAI versions that take a flat list.
func allNames(groups [][]string) []string {
	var out []string
	for _, g := range groups {
		out = append(out, g...)
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}
