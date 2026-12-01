package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mk(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func touch(t *testing.T, parts ...string) {
	t.Helper()
	p := filepath.Join(parts...)
	mk(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The officer's install: D:\Battle.net\World of Warcraft\_forever_, as WoW lays it out.
func officerInstall(t *testing.T) (drive, root, forever string) {
	drive = t.TempDir()
	root = mk(t, drive, "Battle.net", "World of Warcraft")
	touch(t, root, ".build.info")
	forever = mk(t, root, "_forever_")
	touch(t, forever, ".flavor.info")
	mk(t, forever, "Cache")
	mk(t, forever, "WTF", "Account", "ACCT", "SavedVariables")
	touch(t, forever, "Interface", "AddOns", "MoggerManagementSystem", "MoggerManagementSystem.toc")
	touch(t, forever, "Interface", "AddOns", "MoggerBankOS", "MoggerBankOS.toc")
	retail := mk(t, root, "_retail_")
	touch(t, retail, ".flavor.info")
	mk(t, retail, "Interface", "AddOns", "SomethingElse")
	return
}

func TestOfficerFolderFromAnyPick(t *testing.T) {
	drive, root, forever := officerInstall(t)
	for _, pick := range []string{
		forever, root, filepath.Join(drive, "Battle.net"),
		filepath.Join(forever, "Interface"), filepath.Join(forever, "Interface", "AddOns"),
		filepath.Join(forever, "Interface", "AddOns", "MoggerBankOS"), filepath.Join(forever, "WTF"),
	} {
		got := ResolvePick(pick)
		if len(got) != 1 || got[0].Path != forever || !got[0].IsWoW || !got[0].MMS || !got[0].Bank {
			t.Errorf("%s -> %+v", pick, got)
		}
	}
	tone, text := InspectFolder(forever).Status()
	if tone != "ok" || !strings.Contains(text, "Mogger Management System and Mogger Bank OS found") || !strings.Contains(text, "log into WoW") {
		t.Errorf("status %s: %s", tone, text)
	}
}

func TestWoWWithoutAddonIsAcceptedWithAWarning(t *testing.T) {
	_, root, _ := officerInstall(t)
	retail := filepath.Join(root, "_retail_")
	got := ResolvePick(retail)
	if len(got) != 1 || !got[0].IsWoW || got[0].Ready() {
		t.Fatalf("%+v", got)
	}
	if tone, text := got[0].Status(); tone != "wait" || !strings.Contains(text, "no Mogger addon yet") {
		t.Errorf("%s: %s", tone, text)
	}
	if len(ResolveFolder(retail)) != 0 {
		t.Error("automatic finding must skip folders with nothing to read")
	}
}

func TestMisplacedAddonsAreExplained(t *testing.T) {
	_, root, _ := officerInstall(t)
	retail := filepath.Join(root, "_retail_")
	touch(t, retail, "Interface", "AddOns", "MoggerBankOS-1.1.8", "MoggerBankOS", "MoggerBankOS.toc")
	touch(t, retail, "Interface", "AddOns", "MoggerManagementSystem-main", "MoggerManagementSystem.toc")
	c := InspectFolder(retail)
	if len(c.Misplaced) != 2 {
		t.Fatalf("%+v", c.Misplaced)
	}
	joined := strings.Join(c.Misplaced, "\n")
	if !strings.Contains(joined, `Move AddOns\MoggerBankOS-1.1.8\MoggerBankOS up into AddOns`) || !strings.Contains(joined, "Rename it to MoggerManagementSystem") {
		t.Fatal(joined)
	}
	if tone, _ := c.Status(); tone != "problem" {
		t.Errorf("tone %s", tone)
	}
}

func TestSavedDataCountsWithoutTheAddonFolder(t *testing.T) {
	drive := t.TempDir()
	game := mk(t, drive, "Games", "WoW", "_classic_")
	touch(t, game, "WTF", "Account", "A", "SavedVariables", "MoggerBankOS.lua")
	c := InspectFolder(game)
	if !c.IsWoW || !c.BankData || !c.Ready() {
		t.Fatalf("%+v", c)
	}
}

func TestNotAWoWFolder(t *testing.T) {
	p := mk(t, t.TempDir(), "Documents")
	got := ResolvePick(p)
	if len(got) != 1 || got[0].IsWoW {
		t.Fatalf("%+v", got)
	}
	if tone, text := got[0].Status(); tone != "problem" || !strings.Contains(text, "Not a World of Warcraft folder") {
		t.Errorf("%s: %s", tone, text)
	}
}

func TestBattleNetProductDB(t *testing.T) {
	// Protocol-buffer bytes around plain-text paths, as in product.db.
	data := []byte("\x0a\x03wow\x12\x1eD:/Battle.net/World of Warcraft\x1a\x02\x08\x01" +
		"\x12\x2bC:\\Program Files (x86)\\World of Warcraft\\_retail_\\\x22\x00" +
		"\x12\x1eD:/Battle.net/World of Warcraft\x10\x01" + "\x12\x10E:/Games/Diablo\x00")
	got := InstallPathsFromProductDB(data)
	want := []string{`D:\Battle.net\World of Warcraft`, `C:\Program Files (x86)\World of Warcraft\_retail_`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}

func TestCandidateFoldersKeepOnlyReadyOnes(t *testing.T) {
	_, root, forever := officerInstall(t)
	got := CandidateFolders([]string{root, root, filepath.Join(root, "missing")})
	if len(got) != 1 || got[0] != forever {
		t.Fatalf("%v", got)
	}
}

func TestRescanSkipsFoldersRemovedInSettings(t *testing.T) {
	a := NewApp(t.TempDir())
	a.FindWowFolders = func() []string { return []string{`D:\WoW\_retail_`, `D:\WoW\_forever_`} }
	c := &Config{AutoFolders: true, WowFolders: []string{`D:\WoW\_forever_`}, IgnoredFolders: []string{`d:\wow\_retail_`}}
	if a.rescanFolders(c) {
		t.Fatalf("re-added a folder the officer removed: %v", c.WowFolders)
	}
	c.IgnoredFolders = nil
	a.lastScan = time.Time{}
	if !a.rescanFolders(c) || len(c.WowFolders) != 2 {
		t.Fatalf("new folder not added: %v", c.WowFolders)
	}
}
