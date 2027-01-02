//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"moggeraudit/updsig"
)

var pOpenMutexW = kernel32.NewProc("OpenMutexW")

// instanceRunning reports whether some copy holds the single-instance mutex.
func instanceRunning() bool {
	h, _, _ := pOpenMutexW.Call(0x00100000, 0, u16p(`Local\`+AppID)) // SYNCHRONIZE
	if h == 0 {
		return false
	}
	pCloseHandle.Call(h)
	return true
}

func oldExePath() string { return currentExe() + ".old" }

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// applyUpdate swaps the verified exe in and starts it. Windows won't overwrite a running
// program but will rename it, so the running copy steps aside as .old. If the new copy
// hasn't started within 30 seconds, everything is put back and that version is skipped.
func (t *trayApp) applyUpdate(newExe string, r *updsig.Release) error {
	a := t.app
	cur, old := currentExe(), oldExePath()
	if cur == "" {
		return errors.New("can't tell where this copy runs from")
	}
	_ = os.Remove(old)
	if err := os.Rename(cur, old); err != nil {
		return fmt.Errorf("can't move the running copy aside: %w", err)
	}
	if err := os.Rename(newExe, cur); err != nil {
		if err = copyFile(newExe, cur); err != nil {
			_ = os.Remove(cur)
			_ = os.Rename(old, cur)
			return fmt.Errorf("can't put the new version in place: %w", err)
		}
	}

	info := a.LoadUpdateInfo()
	info.From, info.UpdatedAt, info.Notes = Version, a.stamp(), r.Notes
	a.SaveUpdateInfo(info)

	releaseSingleInstance()
	started := startDetached(cur, "--updated") == nil
	if started {
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
			if instanceRunning() {
				a.Log("Updated from %s to %s. The new version has started.", Version, r.Version)
				return nil
			}
		}
	}
	// The new copy didn't start: roll back and keep running this one.
	_ = os.Remove(cur)
	_ = os.Rename(old, cur)
	claimSingleInstance()
	info = a.LoadUpdateInfo()
	info.From, info.UpdatedAt, info.Skip = "", "", r.Version
	a.SaveUpdateInfo(info)
	return fmt.Errorf("version %s didn't start, so %s was kept and %s will be skipped", r.Version, Version, r.Version)
}

// checkForUpdate runs on the worker. Manual checks always say what they found; the
// automatic one stays quiet unless there is something to install or to tell.
func (t *trayApp) checkForUpdate(manual bool) {
	a := t.app
	info := a.LoadUpdateInfo()
	r, err := a.CheckUpdate()
	info.LastCheck = a.stamp()
	if err != nil {
		info.LastError = err.Error()
		a.SaveUpdateInfo(info)
		a.Log("Update check: %v", err)
		if manual {
			t.notify("Check for updates", err.Error(), true)
		}
		return
	}
	info.LastError = ""
	if r == nil {
		info.Latest = Version
		a.SaveUpdateInfo(info)
		if manual {
			t.notify("Check for updates", "You have the newest version, "+Version+".", false)
		}
		return
	}
	info.Latest = r.Version
	a.SaveUpdateInfo(info)

	c, _ := a.LoadConfig()
	if !manual && (!c.AutoUpdateOn() || r.Version == info.Skip) {
		if info.Notified != r.Version {
			info.Notified = r.Version
			a.SaveUpdateInfo(info)
			t.notify(AppName+" "+r.Version+" is available", "Right-click the icon, then Check for updates to install it.", false)
		}
		return
	}

	a.Log("Downloading update %s.", r.Version)
	path, err := a.DownloadUpdate(r)
	if err != nil {
		info.LastError = err.Error()
		a.SaveUpdateInfo(info)
		a.Log("%v", err)
		if manual || info.Notified != r.Version {
			info.Notified = r.Version
			a.SaveUpdateInfo(info)
			t.notify("Update not installed", err.Error(), true)
		}
		return
	}
	a.Log("Installing update %s.", r.Version)
	if err := t.applyUpdate(path, r); err != nil {
		a.Log("Update failed: %v", err)
		t.notify("Update not installed", err.Error(), true)
		return
	}
	t.exiting.Store(true)
	pPostMessageW.Call(t.hwnd, wmQuitForUpdate, 0, 0)
}

// afterUpdate runs once the new version has done a pass: it says so, and clears what the update left.
// It reports false while the previous copy is still exiting, so the next pass tries again.
func (t *trayApp) afterUpdate() bool {
	a := t.app
	if _, err := os.Stat(oldExePath()); err == nil {
		if err := os.Remove(oldExePath()); err != nil {
			return false
		}
		a.Log("Removed the previous version.")
	}
	a.CleanUpdates()
	return true
}

func (t *trayApp) announceUpdate() {
	if err := refreshInstalledVersion(); err != nil {
		t.app.Log("Couldn't refresh the version in Windows Installed apps: %v", err)
	}
	info := t.app.LoadUpdateInfo()
	text := AppName + " updated itself"
	if info.From != "" {
		text += " from " + info.From
	}
	text += "."
	if info.Notes != "" {
		text += " " + info.Notes
	}
	t.notify("Updated to "+Version, text, false)
}
