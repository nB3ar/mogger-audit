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
	known  int // characters the add-on has recorded
	left   int // of those, ones not in Mogger: left it, in no guild, or in another guild
	chars  []CharStatus
}

// CharStatus is where one character on this PC stands with Mogger, as the add-on last saw it.
type CharStatus struct {
	Name  string
	State string // mogger, left, none (in no guild), other (another guild), unknown
	Guild string // for other
	At    int64  // when the add-on last saw it log in
}

// charState reads the add-on's record of one character. Only add-on 1.1.9 and later
// mark a real departure (leftConfirmed), and 1.1.10 an alt in no guild (notMember).
// Earlier versions wrote inMogger = false at every logout, because the game drops
// guild info while logging out; that alone means nothing.
func charState(e map[string]any) (state, guild string) {
	in, has := e["inMogger"].(bool)
	guild = asString(e["guild"])
	switch {
	case has && in:
		return "mogger", guild
	case e["leftConfirmed"] == true:
		return "left", ""
	case e["notMember"] == true:
		return "none", ""
	case has && !in && guild != "":
		return "other", guild
	}
	return "unknown", ""
}

var companionNames = svCache{files: map[string]svCached{}}

// namesIn reads one Mogger Companion saved-data file, from cache while it is unchanged.
// Characters the add-on saw leave Mogger (1.1.3) are left out.
func namesIn(file string) [][]string { return readNames(file).groups }

func readNames(file string) svCached {
	fi, err := os.Stat(file)
	if err != nil {
		return svCached{}
	}
	companionNames.mu.Lock()
	hit, ok := companionNames.files[file]
	companionNames.mu.Unlock()
	if ok && hit.mod == fi.ModTime().UnixNano() && hit.size == fi.Size() {
		return hit
	}
	var groups [][]string
	var statuses []CharStatus
	known, left := 0, 0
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
				known++
				state, guild := charState(e)
				name := asString(e["display"])
				if r := asString(e["roster"]); name == "" && r != "" {
					name = strings.ReplaceAll(r, "-", " ")
				} else if name == "" {
					name, _, _ = strings.Cut(k, "-") // Name-Realm
				}
				at, _ := e["at"].(float64)
				statuses = append(statuses, CharStatus{Name: name, State: state, Guild: guild, At: int64(at)})
				if state == "left" || state == "none" || state == "other" {
					left++
					covered[nameKey(k)] = true
					continue
				}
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
	out := svCached{mod: fi.ModTime().UnixNano(), size: fi.Size(), groups: groups, known: known, left: left, chars: statuses}
	companionNames.mu.Lock()
	companionNames.files[file] = out
	companionNames.mu.Unlock()
	return out
}

// LeftGuild is true when no character on this PC is in Mogger: each left it, or is in no
// guild or another guild (add-on 1.1.9 and later).
// Then nothing is synced, not even what was collected before: ClavAI also ends the
// access, but this stops it on the PC at once.
func LeftGuild(c *Config) bool {
	known, left := 0, 0
	for _, folder := range companionFolders(c) {
		for _, file := range companionSavedFiles(folder) {
			n := readNames(file)
			known, left = known+n.known, left+n.left
		}
	}
	return known > 0 && left == known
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

// CharacterStatuses lists the characters on this PC, last played first.
func CharacterStatuses(c *Config) []CharStatus {
	var out []CharStatus
	for _, folder := range companionFolders(c) {
		for _, file := range companionSavedFiles(folder) {
			out = append(out, readNames(file).chars...)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

// Describe says it the way people do: "in Mogger", "in no guild", "in Other Guild".
func (s CharStatus) Describe() string {
	switch s.State {
	case "mogger":
		return "in Mogger"
	case "left":
		return "left Mogger"
	case "none":
		return "in no guild"
	case "other":
		return "in " + s.Guild
	}
	return "not checked yet (log in on it once)"
}

// lastPlayedOutside names the character played most recently, when it isn't in Mogger.
func lastPlayedOutside(c *Config) (CharStatus, bool) {
	list := CharacterStatuses(c)
	if len(list) == 0 || list[0].State == "mogger" || list[0].State == "unknown" {
		return CharStatus{}, false
	}
	return list[0], true
}

func characterLines(c *Config) string {
	var lines []string
	for _, s := range CharacterStatuses(c) {
		lines = append(lines, s.Name+" · "+s.Describe())
	}
	return strings.Join(lines, "\n")
}
