package main

// Finding and checking World of Warcraft folders.
//
// A WoW install is a root folder (with .build.info) holding one folder per game version:
// _retail_, _classic_, _classic_era_, _forever_ and so on. Each game folder holds Interface
// (with the addons in Interface\AddOns) and WTF (with each account's SavedVariables).
// The companion reads SavedVariables, so it wants the game folders.

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// FolderCheck is what a folder holds, for the settings list and for automatic finding.
type FolderCheck struct {
	Path      string
	IsWoW     bool
	MMS       bool // Mogger Management System is installed
	Bank      bool // Mogger Bank OS is installed
	MMSData   bool // MMS has saved data (WoW was logged into with it)
	BankData  bool
	Companion bool     // Mogger Companion (the guild calendar add-on) is installed
	Misplaced []string // addons unzipped where WoW won't load them
}

// Ready means there is something for the companion to read now or after the next login.
func (f FolderCheck) Ready() bool { return f.MMS || f.Bank || f.MMSData || f.BankData || f.Companion }

// Status says in a line what was found: tone is ok, wait or problem.
func (f FolderCheck) Status() (tone, text string) {
	if !f.IsWoW {
		return "problem", "Not a World of Warcraft folder: there is no Interface or WTF folder here."
	}
	var have []string
	if f.MMS || f.MMSData {
		have = append(have, "Mogger Management System")
	}
	if f.Bank || f.BankData {
		have = append(have, "Mogger Bank OS")
	}
	if f.Companion {
		have = append(have, "Mogger Companion")
	}
	if len(have) == 0 {
		if len(f.Misplaced) > 0 {
			return "problem", f.Misplaced[0]
		}
		return "wait", "World of Warcraft found, but no Mogger addon yet. Syncing starts once one is installed."
	}
	if len(have) > 2 {
		have = []string{strings.Join(have[:len(have)-1], ", "), have[len(have)-1]}
	}
	text = strings.Join(have, " and ") + " found."
	if (f.MMS && !f.MMSData) || (f.Bank && !f.BankData) {
		text += " Their data appears after you log into WoW, then log out or /reload."
	}
	return "ok", text
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// isGameFolder recognises a WoW game folder (_retail_ and the like) by what the game keeps there.
func isGameFolder(p string) bool {
	if isDir(filepath.Join(p, "Interface")) || isDir(filepath.Join(p, "WTF")) || isFile(filepath.Join(p, ".flavor.info")) {
		return true
	}
	matches, _ := filepath.Glob(filepath.Join(p, "Wow*.exe"))
	return len(matches) > 0
}

var addonLabels = map[string]string{"MoggerManagementSystem": "Mogger Management System", "MoggerBankOS": "Mogger Bank OS", "MoggerCompanion": "Mogger Companion"}

func installed(f FolderCheck, name string) bool {
	switch name {
	case "MoggerBankOS":
		return f.Bank
	case "MoggerManagementSystem":
		return f.MMS
	}
	return f.Companion
}

// InspectFolder checks one game folder.
func InspectFolder(p string) FolderCheck {
	f := FolderCheck{Path: p, IsWoW: isGameFolder(p)}
	if !f.IsWoW {
		return f
	}
	addons := filepath.Join(p, "Interface", "AddOns")
	f.MMS = isFile(filepath.Join(addons, "MoggerManagementSystem", "MoggerManagementSystem.toc")) || isDir(filepath.Join(addons, "MoggerManagementSystem"))
	f.Bank = isFile(filepath.Join(addons, "MoggerBankOS", "MoggerBankOS.toc")) || isDir(filepath.Join(addons, "MoggerBankOS"))
	f.Companion = isDir(filepath.Join(addons, "MoggerCompanion"))
	accounts, _ := os.ReadDir(filepath.Join(p, "WTF", "Account"))
	for _, a := range accounts {
		sv := filepath.Join(p, "WTF", "Account", a.Name(), "SavedVariables")
		f.MMSData = f.MMSData || isFile(filepath.Join(sv, "MoggerManagementSystem.lua"))
		f.BankData = f.BankData || isFile(filepath.Join(sv, "MoggerBankOS.lua"))
	}
	// An addon zip unpacked as AddOns\MoggerBankOS-1.1.8\MoggerBankOS, or renamed: WoW won't load it.
	entries, _ := os.ReadDir(addons)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		for name, label := range addonLabels {
			if strings.EqualFold(e.Name(), name) {
				continue
			}
			inner := filepath.Join(addons, e.Name(), name)
			switch {
			case isFile(filepath.Join(inner, name+".toc")) && !installed(f, name):
				f.Misplaced = append(f.Misplaced, label+" is unzipped one folder too deep, so WoW won't load it. Move AddOns\\"+e.Name()+"\\"+name+" up into AddOns.")
			case isFile(filepath.Join(addons, e.Name(), name+".toc")) && !installed(f, name):
				f.Misplaced = append(f.Misplaced, label+" is in a folder named "+e.Name()+", so WoW won't load it. Rename it to "+name+".")
			}
		}
	}
	sort.Strings(f.Misplaced)
	return f
}

// gameFolder turns whatever folder someone picked into the game folder: WTF, Interface,
// Interface\AddOns or an addon folder inside it all lead back to the folder that holds them.
func gameFolder(p string) string {
	p = filepath.Clean(strings.Trim(strings.TrimSpace(p), `"`))
	base := func(x string) string { return strings.ToLower(filepath.Base(x)) }
	if parent := filepath.Dir(p); base(parent) == "addons" && base(filepath.Dir(parent)) == "interface" {
		p = parent // an addon folder
	}
	if base(p) == "addons" && base(filepath.Dir(p)) == "interface" {
		p = filepath.Dir(p)
	}
	if base(p) == "interface" || base(p) == "wtf" {
		p = filepath.Dir(p)
	}
	return p
}

// gameFoldersUnder finds game folders at p or up to two levels below it, so picking
// D:\Battle.net, D:\Battle.net\World of Warcraft or the game folder itself all work.
func gameFoldersUnder(p string, depth int) []string {
	if isGameFolder(p) {
		return []string{p}
	}
	if depth == 0 {
		return nil
	}
	var out []string
	entries, _ := os.ReadDir(p)
	for i, e := range entries {
		if i > 300 {
			break
		}
		if e.IsDir() && !strings.HasPrefix(e.Name(), "$") {
			out = append(out, gameFoldersUnder(filepath.Join(p, e.Name()), depth-1)...)
		}
	}
	return out
}

// ResolvePick checks whatever folder was picked. It returns the game folders found there,
// those with a Mogger addon or its data when there are any. With no WoW at all, it returns
// the picked folder, marked as not WoW.
func ResolvePick(p string) []FolderCheck {
	g := gameFolder(p)
	var all, ready []FolderCheck
	for _, folder := range gameFoldersUnder(g, 2) {
		c := InspectFolder(folder)
		all = append(all, c)
		if c.Ready() {
			ready = append(ready, c)
		}
	}
	switch {
	case len(ready) > 0:
		return ready
	case len(all) > 0:
		return all
	default:
		return []FolderCheck{InspectFolder(g)}
	}
}

// ResolveFolder returns the game folders with a Mogger addon at or under whatever was picked.
func ResolveFolder(p string) []string {
	var out []string
	for _, c := range ResolvePick(p) {
		if c.IsWoW && c.Ready() {
			out = append(out, c.Path)
		}
	}
	return out
}

// CandidateFolders turns WoW install locations into the game folders worth reading:
// those with a Mogger addon or its saved data.
func CandidateFolders(roots []string) []string {
	var out []string
	for _, root := range roots {
		for _, c := range ResolvePick(root) {
			if c.IsWoW && c.Ready() && !containsPath(out, c.Path) {
				out = append(out, c.Path)
			}
		}
	}
	return out
}

// Battle.net records every game it installed in %ProgramData%\Battle.net\Agent\product.db
// (protocol buffers). The install folders are plain text inside it, like D:/Battle.net/World of Warcraft.
var reProductPath = regexp.MustCompile(`(?i)[a-z]:[\\/][\x20-\x7e\x80-\xff]{0,240}?world of warcraft[^\x00-\x1f"]{0,40}`)

func InstallPathsFromProductDB(data []byte) []string {
	var out []string
	for _, m := range reProductPath.FindAll(data, -1) {
		p := strings.ReplaceAll(string(m), "/", `\`)
		// Keep the path up to the World of Warcraft folder or one game folder below it.
		lower := strings.ToLower(p)
		i := strings.Index(lower, "world of warcraft")
		end := i + len("world of warcraft")
		if rest := p[end:]; strings.HasPrefix(rest, `\_`) {
			if j := strings.Index(rest[2:], "_"); j >= 0 {
				end += j + 3
			}
		}
		p = filepath.Clean(strings.TrimRight(p[:end], `\ `))
		if !containsFold(out, p) {
			out = append(out, p)
		}
	}
	return out
}
