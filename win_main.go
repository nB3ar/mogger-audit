//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	wmTray          = WM_APP + 1
	wmRefresh       = WM_APP + 2
	wmNotify        = WM_APP + 3
	wmShowStatus    = WM_APP + 4
	wmQuitForUpdate = WM_APP + 5

	cmdStatus = 1 + iota
	cmdUploadNow
	cmdUploadFile
	cmdRetryRejected
	cmdOpenLog
	cmdSettings
	cmdAutostart
	cmdUninstall
	cmdQuit
	cmdCheckUpdate
	cmdAutoUpdate
	cmdAskAgain
	cmdOfficer
	cmdPause
	cmdPrivacy

	trayClass = "MoggerAuditTray"
)

// summary is what the tray shows, rebuilt by the worker after every pass.
type summary struct {
	configured bool
	waiting    int
	rejected   int
	problem    string // set while uploads are failing
	tip        string
	status     string
	view       StatusView
}

type trayApp struct {
	app      *App
	hwnd     uintptr
	iconOK   uintptr
	iconWarn uintptr
	taskbar  uint32

	jobs chan func()

	mu      sync.Mutex
	sum     summary
	note    *balloon
	lastBad string
	busy    bool // a modal window is open

	welcome bool        // first start: open the status window
	updated bool        // started by an update: say so once it runs
	exiting atomic.Bool // an update is taking over; do no more work
}

type balloon struct {
	title, text string
	warn        bool
}

var tray *trayApp

func init() { runtime.LockOSThread() } // every window call stays on the main thread

func main() {
	pSetProcessDPIAware.Call() // the manifest asks for per-monitor; this covers older Windows
	pCoInitializeEx.Call(0, 0x2)

	a := NewApp(dataDir())
	a.Protect, a.Unprotect, a.FindWowFolders = protectToken, unprotectToken, findWowFolders
	a.GameRunning = wowRunning

	if !claimSingleInstance() {
		// Already running: ask that copy to show its status, and leave.
		if h, _, _ := pFindWindowW.Call(u16p(trayClass), 0); h != 0 {
			pPostMessageW.Call(h, wmShowStatus, 0, 0)
		} else {
			messageBox(0, AppName+" is already running. Look for its icon by the clock.", AppName, MB_ICONINFORMATION)
		}
		return
	}

	cfg, err := a.LoadConfig()
	welcome := hasArg("--welcome")
	if errors.Is(err, ErrNotSetUp) {
		if DefaultAPIURL != "" {
			// Nothing is installed, saved or sent before the person agrees.
			if messageBox(0, PrivacyNotice+"\n\nSet it up now?", AppName, MB_YESNO|MB_ICONINFORMATION|MB_SETFOREGROUND) != IDYES {
				return
			}
			firstRunAuto(a)
		} else if !firstRun(a) {
			return
		}
		welcome = true
		// Hand over to the installed copy when this one is the download.
		if dst := installedExe(); !samePath(currentExe(), dst) {
			releaseSingleInstance()
			if err := startDetached(dst, "--welcome"); err == nil {
				return
			}
			claimSingleInstance()
		}
	} else if err != nil {
		messageBox(0, "Settings can't be read: "+err.Error()+"\n\nOpen Settings from the tray menu to set them again.", AppName, MB_ICONWARNING)
	} else if cfg != nil && !startedByUpdate() && !samePath(currentExe(), installedExe()) {
		// A newer download run by hand: update the installed copy, then run that.
		if _, err := install(); err == nil {
			_ = setAutostartIfOn(installedExe())
			releaseSingleInstance()
			if err := startDetached(installedExe()); err == nil {
				return
			}
			claimSingleInstance()
		}
	}

	a.Log("Started (version %s).", Version)
	tray = &trayApp{app: a, jobs: make(chan func(), 8)}
	tray.updated, tray.welcome = startedByUpdate(), welcome
	tray.run()
}

func hasArg(want string) bool {
	for _, arg := range os.Args[1:] {
		if arg == want {
			return true
		}
	}
	return false
}

func startedByUpdate() bool { return hasArg("--updated") }

// firstRunAuto sets everything up with nothing asked: the built-in ClavAI address, the WoW
// folders it finds, its own copy, and starting with Windows. The key comes by approval.
func firstRunAuto(a *App) {
	if _, _, err := a.EnsureConfig(); err != nil {
		a.Log("Couldn't save its settings: %v", err)
	}
	exe, err := install()
	if err != nil {
		exe = currentExe()
		a.Log("Couldn't copy the app to %s: %v", installedExe(), err)
	}
	if err := setAutostart(true, exe); err != nil {
		a.Log("Couldn't set it to start with Windows: %v", err)
	}
	if oldScriptInstalled() {
		stopOldScript() // this replaces it; running both would upload everything twice
		a.Log("Turned off the script version's startup shortcut.")
	}
}

func setAutostartIfOn(exe string) error {
	if autostartOn() {
		return setAutostart(true, exe)
	}
	return nil
}

// firstRun shows setup, installs, and turns on starting with Windows.
func firstRun(a *App) bool {
	if messageBox(0, PrivacyNotice+"\n\nYou need the Mogbot address from your Mogbot admin.\n\nSet it up now?", AppName, MB_YESNO|MB_ICONINFORMATION|MB_SETFOREGROUND) != IDYES {
		return false
	}
	return applySettings(a, 0, nil)
}

// applySettings runs the settings window and saves what it returns. On first run it also installs.
func applySettings(a *App, owner uintptr, old *Config) bool {
	f := runSetupForm(old)
	if !f.saved {
		return false
	}
	c := &Config{APIURL: f.apiURL, WowFolders: f.wowFolders}
	if old != nil {
		c.TokenProtected, c.AutoUpdate, c.AutoFolders = old.TokenProtected, old.AutoUpdate, old.AutoFolders
		c.IgnoredFolders = old.IgnoredFolders
		c.Paused = old.Paused
		if now, err := a.LoadConfig(); err == nil {
			c.Paused = now.Paused // it may have changed while the window was open
		}
	} else {
		c.AutoFolders = true
	}
	for _, p := range f.ignored {
		c.IgnoredFolders = appendUniqueFold(c.IgnoredFolders, p)
	}
	for _, p := range c.WowFolders {
		c.IgnoredFolders = removePath(c.IgnoredFolders, p)
	}
	if f.plainToken != "" {
		p, err := protectToken(f.plainToken)
		if err != nil {
			messageBox(owner, "Windows could not protect the token: "+err.Error(), AppName, MB_ICONERROR)
			return false
		}
		c.TokenProtected = p
	}
	if err := a.SaveConfig(c); err != nil {
		messageBox(owner, "Settings could not be saved: "+err.Error(), AppName, MB_ICONERROR)
		return false
	}
	a.Log("Settings saved: %s, %d WoW folder(s).", c.APIURL, len(c.WowFolders))
	if old != nil && !strings.EqualFold(strings.TrimRight(old.APIURL, "/"), c.APIURL) {
		_ = os.Remove(a.enrollPath()) // a join request belongs to one ClavAI; ask the new one afresh
	}

	msg := "Mogbot answered. The connection works."
	if err := a.Health(c.APIURL); err != nil {
		msg = "Mogbot didn't answer yet (" + err.Error() + "). Uploads will retry on their own."
	}
	if old == nil {
		exe, err := install()
		if err != nil {
			exe = currentExe()
			a.Log("Couldn't copy the app to %s: %v", installedExe(), err)
		}
		if err := setAutostart(true, exe); err != nil {
			a.Log("Couldn't set it to start with Windows: %v", err)
		}
		if oldScriptInstalled() && messageBox(owner, "The older script version of the Mogger Audit Companion also starts with Windows on this PC. "+
			"Running both sends everything twice. Mogbot ignores the copies, but it is noise.\n\nTurn the script version off?", AppName, MB_YESNO|MB_ICONQUESTION) == IDYES {
			stopOldScript()
			a.Log("Turned off the script version's startup shortcut.")
		}
		msg += "\n\n" + AppName + " now runs by the clock and starts with Windows. It syncs after you log out of WoW or type /reload."
	}
	messageBox(owner, msg, AppName, MB_ICONINFORMATION)
	return true
}

// ---------------------------------------------------------------------------
// The tray
// ---------------------------------------------------------------------------

func (t *trayApp) run() {
	cls := u16(trayClass)
	wc := WNDCLASSEXW{WndProc: syscall.NewCallback(trayWndProc), Instance: hInstance(), ClassName: cls}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	t.hwnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW, uintptr(unsafe.Pointer(cls)), u16p(AppName), WS_POPUP, 0, 0, 0, 0, 0, 0, hInstance(), 0)
	tb, _, _ := pRegisterWindowMessageW.Call(u16p("TaskbarCreated"))
	t.taskbar = uint32(tb)

	cx, cy := systemMetric(SM_CXSMICON), systemMetric(SM_CYSMICON)
	t.iconOK, t.iconWarn = loadIcon(1, cx, cy), loadIcon(2, cx, cy)
	t.sum = summary{tip: AppName + ": starting"}
	t.addIcon()

	go t.worker()
	if t.welcome {
		t.openStatus()
	}

	var m MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	t.removeIcon()
}

func (t *trayApp) iconData() NOTIFYICONDATAW {
	var nid NOTIFYICONDATAW
	nid.Size = uint32(unsafe.Sizeof(nid))
	nid.Wnd, nid.ID = t.hwnd, 1
	return nid
}

func (t *trayApp) addIcon() {
	nid := t.iconData()
	nid.Flags = NIF_MESSAGE | NIF_ICON | NIF_TIP
	nid.CallbackMessage = wmTray
	t.mu.Lock()
	nid.Icon = t.iconFor(t.sum)
	copyU16(nid.Tip[:], t.sum.tip)
	t.mu.Unlock()
	pShellNotifyIconW.Call(NIM_ADD, uintptr(unsafe.Pointer(&nid)))
}

func (t *trayApp) removeIcon() {
	nid := t.iconData()
	pShellNotifyIconW.Call(NIM_DELETE, uintptr(unsafe.Pointer(&nid)))
}

func (t *trayApp) iconFor(s summary) uintptr {
	if s.problem != "" || !s.configured {
		return t.iconWarn
	}
	return t.iconOK
}

func (t *trayApp) refreshIcon() {
	t.mu.Lock()
	s := t.sum
	note := t.note
	t.note = nil
	t.mu.Unlock()
	nid := t.iconData()
	nid.Flags = NIF_ICON | NIF_TIP
	nid.Icon = t.iconFor(s)
	copyU16(nid.Tip[:], s.tip)
	if note != nil {
		nid.Flags |= NIF_INFO
		copyU16(nid.InfoTitle[:], note.title)
		copyU16(nid.Info[:], note.text)
		nid.InfoFlags = NIIF_INFO
		if note.warn {
			nid.InfoFlags = NIIF_WARNING
		}
	}
	pShellNotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(&nid)))
}

func trayWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	t := tray
	if t != nil {
		switch {
		case msg == wmTray:
			switch lparam & 0xffff {
			case WM_LBUTTONUP, NIN_BALLOONUSERCLICK:
				t.showStatus()
			case WM_RBUTTONUP, WM_CONTEXTMENU:
				t.showMenu()
			}
			return 0
		case msg == wmRefresh, msg == wmNotify:
			t.refreshIcon()
			t.refreshStatus()
			return 0
		case msg == wmShowStatus:
			t.showStatus()
			return 0
		case msg == wmQuitForUpdate:
			t.removeIcon()
			pDestroyWindow.Call(hwnd)
			return 0
		case uint32(msg) == t.taskbar && t.taskbar != 0:
			t.addIcon() // Explorer restarted
			return 0
		case msg == WM_DESTROY:
			pPostQuitMessage.Call(0)
			return 0
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func (t *trayApp) showMenu() {
	if t.busy {
		return
	}
	t.mu.Lock()
	s := t.sum
	t.mu.Unlock()
	menu, _, _ := pCreatePopupMenu.Call()
	defer pDestroyMenu.Call(menu)
	item := func(id int, text string, flags uint32) {
		pAppendMenuW.Call(menu, uintptr(MF_STRING|flags), uintptr(id), u16p(text))
	}
	sep := func() { pAppendMenuW.Call(menu, MF_SEPARATOR, 0, 0) }

	item(0, AppName+" "+Version, MF_GRAYED)
	item(0, s.view.Headline, MF_GRAYED)
	sep()
	item(cmdStatus, "Status...", 0)
	pSetMenuDefaultItem.Call(menu, cmdStatus, 0)
	if s.view.CanAskAgain {
		item(cmdAskAgain, "Ask to join again", 0)
	}
	c, _ := t.app.LoadConfig()
	officer := c != nil && t.app.IsOfficerPC(c)
	paused := c != nil && c.Paused
	ready := uint32(MF_GRAYED)
	if s.configured && c != nil && !NeedsKey(c) && !paused {
		ready = 0
	}
	if officer {
		item(cmdUploadNow, "Sync now", ready)
		item(cmdUploadFile, "Sync an MMS export file...", ready)
	} else {
		sync := uint32(MF_GRAYED)
		if tok, _ := t.app.bridgeToken(c); tok != "" && !paused {
			sync = 0
		}
		item(cmdUploadNow, "Sync now", sync)
	}
	retry := fmt.Sprintf("Retry rejected (%d)", s.rejected)
	if s.rejected == 0 {
		item(cmdRetryRejected, "Retry rejected", MF_GRAYED)
	} else {
		item(cmdRetryRejected, retry, 0)
	}
	if c != nil {
		pause := uint32(0)
		if paused {
			pause = MF_CHECKED
		}
		item(cmdPause, "Pause syncing", pause)
	}
	item(cmdOpenLog, "Open log", 0)
	sep()
	item(cmdSettings, "Settings...", 0)
	if c != nil && !officer {
		item(cmdOfficer, "Request officer access...", 0)
	}
	auto := uint32(0)
	if autostartOn() {
		auto = MF_CHECKED
	}
	item(cmdAutostart, "Start with Windows", auto)
	if UpdatesConfigured() {
		item(cmdCheckUpdate, "Check for updates", 0)
		c, _ := t.app.LoadConfig()
		au := uint32(0)
		if c.AutoUpdateOn() {
			au = MF_CHECKED
		}
		item(cmdAutoUpdate, "Install updates automatically", au)
	} else {
		item(0, "Updates: off in this build", MF_GRAYED)
	}
	item(cmdPrivacy, "Privacy policy", 0)
	item(cmdUninstall, "Uninstall...", 0)
	sep()
	item(cmdQuit, "Quit", 0)

	var pt POINT
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(t.hwnd)
	cmd, _, _ := pTrackPopupMenu.Call(menu, TPM_RIGHTBUTTON|TPM_RETURNCMD|TPM_NONOTIFY, uintptr(pt.X), uintptr(pt.Y), 0, t.hwnd, 0)
	pPostMessageW.Call(t.hwnd, WM_NULL, 0, 0)
	t.command(int(cmd))
}

func (t *trayApp) modal(fn func()) {
	if t.busy {
		return
	}
	t.busy = true
	defer func() { t.busy = false }()
	fn()
}

func (t *trayApp) command(cmd int) {
	a := t.app
	switch cmd {
	case cmdStatus:
		t.showStatus()
	case cmdUploadNow:
		t.enqueue(func() {
			st, err := a.Pass(true)
			t.report(st, err)
			if c, _ := a.LoadConfig(); c != nil && !a.IsOfficerPC(c) {
				t.notify("Calendar", a.CalendarLine(c)+".", a.LoadBridge().LastError != "")
				return
			}
			t.notify("Sync now", resultLine(st, err), err != nil || (st != nil && st.Waiting() > 0 && st.Failures > 0))
		})
	case cmdUploadFile:
		t.modal(func() {
			path := pickFile(t.hwnd, "Choose the file you saved from /mms audit export")
			if path == "" {
				return
			}
			t.enqueue(func() {
				n, st, err := a.UploadFile(path)
				t.report(st, err)
				if err != nil && n == 0 {
					t.notify("Sync a file", err.Error(), true)
					return
				}
				t.notify("Sync a file", fmt.Sprintf("Queued %d records from %s. %s", n, filepath.Base(path), resultLine(st, err)), err != nil)
			})
		})
	case cmdRetryRejected:
		t.enqueue(func() {
			n, err := a.RetryRejected()
			if err != nil {
				t.notify("Retry rejected", err.Error(), true)
				return
			}
			st, err := a.Pass(true)
			t.report(st, err)
			t.notify("Retry rejected", fmt.Sprintf("%d back in the outbox. %s", n, resultLine(st, err)), err != nil)
		})
	case cmdOpenLog:
		if _, err := os.Stat(a.LogPath); err != nil {
			a.Log("Log opened.")
		}
		shellOpen(a.LogPath)
	case cmdSettings:
		t.modal(func() {
			old, _ := a.LoadConfig()
			if applySettings(a, t.hwnd, old) {
				t.enqueue(func() { st, err := a.Pass(true); t.report(st, err) })
			}
		})
	case cmdAutostart:
		on := !autostartOn()
		exe := installedExe()
		if _, err := os.Stat(exe); err != nil {
			exe = currentExe()
		}
		if err := setAutostart(on, exe); err != nil {
			messageBox(t.hwnd, "Windows did not accept the change: "+err.Error(), AppName, MB_ICONWARNING)
		}
	case cmdUninstall:
		t.modal(t.uninstall)
	case cmdCheckUpdate:
		t.enqueue(func() { t.checkForUpdate(true) })
	case cmdAutoUpdate:
		c, err := a.LoadConfig()
		if err != nil {
			messageBox(t.hwnd, "Set it up first: Settings...", AppName, MB_ICONINFORMATION)
			return
		}
		on := !c.AutoUpdateOn()
		c.AutoUpdate = &on
		if err := a.SaveConfig(c); err != nil {
			messageBox(t.hwnd, "Settings could not be saved: "+err.Error(), AppName, MB_ICONERROR)
		}
	case cmdPrivacy:
		shellOpen(PrivacyURL)
	case cmdPause:
		t.enqueue(func() {
			c, err := a.LoadConfig()
			if err != nil {
				return
			}
			on := !c.Paused
			if err := a.SetPaused(on); err != nil {
				t.notify("Pause syncing", "The change could not be saved: "+err.Error(), true)
				return
			}
			st, err := a.Pass(!on)
			t.report(st, err)
			if on {
				t.notify("Syncing paused", "Nothing is sent from this PC until you untick Pause syncing.", false)
			} else {
				t.notify("Syncing resumed", "This PC syncs on its own again.", false)
			}
		})
	case cmdAskAgain:
		t.enqueue(func() {
			if err := a.RequestAgain(); err != nil {
				t.notify("Ask to join again", err.Error(), true)
				return
			}
			st, err := a.Pass(true)
			t.report(st, err)
		})
	case cmdOfficer:
		if messageBox(t.hwnd, "Officers also sync guild records and bank data, which needs an administrator's approval in Discord.\n\n"+
			"Ask for officer access for this PC? Your calendar access keeps working while you wait.", AppName, MB_YESNO|MB_ICONQUESTION) != IDYES {
			return
		}
		t.enqueue(func() {
			if err := a.RequestOfficerAccess(); err != nil {
				t.notify("Request officer access", err.Error(), true)
				return
			}
			a.Log("Asked for officer access.")
			st, err := a.Pass(true)
			t.report(st, err)
		})
	case cmdQuit:
		a.Log("Stopped.")
		pDestroyWindow.Call(t.hwnd)
	}
}

func (t *trayApp) showStatus() {
	if t.busy {
		return
	}
	if c, _ := t.app.LoadConfig(); c == nil && DefaultAPIURL == "" {
		t.modal(func() {
			if messageBox(t.hwnd, AppName+" is not set up yet. Set it up now?", AppName, MB_YESNO|MB_ICONINFORMATION) == IDYES {
				if applySettings(t.app, t.hwnd, nil) {
					t.enqueue(func() { st, err := t.app.Pass(true); t.report(st, err) })
				}
			}
		})
		return
	}
	t.openStatus()
}

func (t *trayApp) uninstall() {
	a := t.app
	if messageBox(t.hwnd, "Stop "+AppName+" and remove it from Windows startup?\n\nEvents still waiting are kept unless you choose to delete them next.", AppName, MB_YESNO|MB_ICONQUESTION) != IDYES {
		return
	}
	_ = setAutostart(false, "")
	// Stop all background work first, and hold it stopped: a check running while files are
	// being deleted would set the app up again and send a new join request.
	t.exiting.Store(true)
	a.mu.Lock()
	st, _ := a.LoadState()
	waiting := 0
	if st != nil {
		waiting = st.Waiting()
	}
	purge := messageBox(t.hwnd, fmt.Sprintf("Also delete its settings, the saved token, the log and the %d records still waiting?\n\nChoose No to keep them in %s.", waiting, a.DataDir),
		AppName, MB_YESNO|MB_ICONWARNING|MB_DEFBUTTON2) == IDYES
	if purge {
		entries, _ := os.ReadDir(a.DataDir)
		for _, e := range entries {
			p := filepath.Join(a.DataDir, e.Name())
			if !samePath(p, currentExe()) {
				_ = os.RemoveAll(p)
			}
		}
		// This exe can't delete itself while it runs: cmd removes the folder a moment later.
		cmd := filepath.Join(os.Getenv("SystemRoot"), `System32\cmd.exe`)
		_ = startDetached(cmd, "/c", "ping -n 3 127.0.0.1 >nul & rmdir /s /q \""+a.DataDir+"\"")
	} else {
		a.Log("Uninstalled; %d records still waiting were kept.", waiting)
	}
	messageBox(t.hwnd, AppName+" has stopped and won't start with Windows again.", AppName, MB_ICONINFORMATION)
	pDestroyWindow.Call(t.hwnd)
}

// ---------------------------------------------------------------------------
// The background pass
// ---------------------------------------------------------------------------

func (t *trayApp) worker() {
	timer := time.NewTimer(2 * time.Second)
	nextUpdateCheck := time.Now().Add(2 * time.Minute)
	cleaned := false
	for !t.exiting.Load() {
		select {
		case job := <-t.jobs:
			t.safe(job)
		case <-timer.C:
			t.safe(func() {
				st, err := t.app.Pass(false)
				t.report(st, err)
				if err == nil && !cleaned {
					// This version works: drop what an update left, and say so if one just happened.
					cleaned = t.afterUpdate()
					if t.updated {
						t.updated = false
						t.announceUpdate()
					}
				}
			})
			if UpdatesConfigured() && !t.exiting.Load() && time.Now().After(nextUpdateCheck) {
				nextUpdateCheck = time.Now().Add(UpdateEvery)
				t.safe(func() { t.checkForUpdate(false) })
			}
			timer.Reset(PollSeconds * time.Second)
		}
	}
}

// enqueue hands work to the worker without ever blocking the window thread.
func (t *trayApp) enqueue(job func()) {
	select {
	case t.jobs <- job:
	default:
		t.notify(AppName, "Still busy with the last request. Try again in a moment.", false)
	}
}

func (t *trayApp) safe(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			t.app.Log("Error: %v", r)
		}
	}()
	fn()
}

func resultLine(st *State, err error) string {
	switch {
	case err != nil:
		return err.Error()
	case st == nil:
		return ""
	case st.Waiting() == 0:
		if st.LastResult != "" {
			return "Everything is synced. " + st.LastResult + "."
		}
		return "Nothing new to sync."
	case st.Failures > 0 && st.LastError != "":
		return fmt.Sprintf("%d still waiting. %s", st.Waiting(), st.LastError)
	default:
		return fmt.Sprintf("%d still waiting.", st.Waiting())
	}
}

// report rebuilds the tray's summary after a pass, and says so once when uploads start failing.
func (t *trayApp) report(st *State, err error) {
	a := t.app
	c, cerr := a.LoadConfig()
	s := summary{configured: cerr == nil && c != nil}
	if err != nil && !errors.Is(err, ErrNotSetUp) {
		a.Log("Error: %v", err)
	}
	switch {
	case !s.configured:
		s.tip = AppName + ": not set up. Right-click, then Settings."
	case err != nil:
		s.problem = err.Error()
		s.tip = AppName + ": " + s.problem
	case st != nil:
		s.waiting, s.rejected = st.Waiting(), len(st.Rejected)
		if s.waiting > 0 && st.Failures > 0 {
			s.problem = st.LastError
		}
		switch {
		case s.problem != "":
			s.tip = fmt.Sprintf("%s: %d waiting, can't sync right now", AppName, s.waiting)
		case s.waiting > 0:
			s.tip = fmt.Sprintf("%s: %d waiting", AppName, s.waiting)
		default:
			s.tip = AppName + ": all synced, last sync " + localTime(st.LastSuccess)
		}
	}
	if s.configured {
		s.status = a.StatusText(c, st)
		s.view = a.View(c, st)
		if NeedsKey(c) {
			s.tip = AppName + ": " + s.view.Headline
			if s.view.Tone == "problem" {
				s.problem = s.view.Message
			}
		}
		if c.Paused {
			s.tip, s.problem = AppName+": syncing paused", ""
		}
	} else {
		s.view = a.View(nil, nil)
	}
	t.tellAccess(c)
	t.mu.Lock()
	t.sum = s
	// Tell the person once when uploads begin failing for a reason other than the
	// internet or Mogbot being down for a moment. (ClavAI is Mogbot's old name: a problem
	// saved by 2.7.4 or earlier can still say it.)
	if s.problem != "" && s.problem != t.lastBad && !strings.Contains(s.problem, "can't reach Mogbot") &&
		!strings.Contains(s.problem, "can't reach ClavAI") {
		t.note = &balloon{title: AppName + " can't sync", text: problemText(s.problem), warn: true}
	}
	t.lastBad = s.problem
	t.mu.Unlock()
	pPostMessageW.Call(t.hwnd, wmRefresh, 0, 0)
}

// tellAccess says once when this PC starts waiting, is approved, declined or removed.
func (t *trayApp) tellAccess(c *Config) {
	if c == nil {
		return
	}
	a := t.app
	if !a.IsOfficerPC(c) {
		m := a.LoadMembership()
		if m.Status == "" || m.Status == m.Told || m.Status == "waiting" {
			return
		}
		switch m.Status {
		case "active":
			t.notify("Calendar connected", "Your guild calendar now syncs with Discord. /reload in WoW to see it.", false)
		case "left":
			t.notify("Calendar access stopped", "None of this PC's characters is in the guild any more.", true)
		case "revoked":
			t.notify("Calendar access removed", "An officer turned off this PC's calendar access.", true)
		}
		m.Told = m.Status
		_ = a.saveMembership(m)
		return
	}
	e := a.LoadEnrollment()
	now := e.Status
	if !NeedsKey(c) && e.ApprovedAt != "" {
		now = "approved"
	}
	if now == "" || now == e.Told || (now == "expired") {
		return
	}
	switch now {
	case "pending":
		t.notify("Waiting for approval", "Please DM PSL God on Discord for permission. Syncing starts on its own once approved.", false)
	case "approved":
		if e.Told == "" && e.ApprovedAt == "" {
			break
		}
		t.notify("Approved", "This PC syncs guild records to Mogbot from now on.", false)
	case "denied":
		t.notify("Request declined", "An administrator declined officer access for this PC.", true)
	case "revoked":
		t.notify("Access removed", "An administrator removed this PC's officer access.", true)
	}
	e.Told = now
	_ = a.saveEnrollment(e)
}

func (t *trayApp) notify(title, text string, warn bool) {
	t.mu.Lock()
	t.note = &balloon{title: title, text: text, warn: warn}
	t.mu.Unlock()
	pPostMessageW.Call(t.hwnd, wmNotify, 0, 0)
}
