//go:build windows

package main

import (
	"strings"
	"syscall"
	"unsafe"
)

const idAddFolder = 100

type setupForm struct {
	hwnd, url, token, folders uintptr
	intro                     uintptr
	hasSavedToken             bool
	done, saved               bool

	// What Save leaves behind.
	apiURL     string
	plainToken string // empty: keep the saved one
	wowFolders []string
}

var (
	activeForm     *setupForm
	formClassReady bool
	formProc       = syscall.NewCallback(formWndProc)
)

const (
	formW         = 500
	formH         = 448
	EM_SETMARGINS = 0x00D3
)

func scale(v int32) int32 { return v * systemDPI() / 96 }

func uiFont() uintptr { return fontBody() }

// paintForm draws the crest header and a thin gold edge around each input box.
func paintForm(hdc uintptr, r RECT) {
	header(hdc, r.Right, "Settings")
	f := activeForm
	if f == nil {
		return
	}
	for _, h := range []uintptr{f.url, f.token, f.folders} {
		var er RECT
		pGetClientRect.Call(h, uintptr(unsafe.Pointer(&er)))
		pMapWindowPoints.Call(h, f.hwnd, uintptr(unsafe.Pointer(&er)), 2)
		frame(hdc, RECT{er.Left - 1, er.Top - 1, er.Right + 1, er.Bottom + 1}, colGoldDim)
	}
}

func formWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	f := activeForm
	if f != nil {
		switch msg {
		case WM_COMMAND:
			switch wparam & 0xffff {
			case IDOK:
				f.submit()
				return 0
			case IDCANCEL:
				f.close()
				return 0
			case idAddFolder:
				f.addFolder()
				return 0
			}
		case WM_CLOSE:
			f.close()
			return 0
		case WM_PAINT:
			paintBuffered(hwnd, paintForm)
			return 0
		case WM_ERASEBKGND:
			return 1
		case WM_DRAWITEM:
			drawButton(lparam, func(id uint32) bool { return id == IDOK })
			return 1
		case WM_CTLCOLORSTATIC:
			c := colGold
			if lparam == f.intro {
				c = colMuted
			}
			pSetTextColor.Call(wparam, uintptr(c))
			pSetBkColor.Call(wparam, uintptr(colBg))
			return brush(colBg)
		case WM_CTLCOLOREDIT:
			pSetTextColor.Call(wparam, uintptr(colText))
			pSetBkColor.Call(wparam, uintptr(colPanel))
			return brush(colPanel)
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}

func (f *setupForm) control(class, text string, style, exStyle uint32, x, y, w, h int32, id uintptr) uintptr {
	hwnd, _, _ := pCreateWindowExW.Call(uintptr(exStyle), u16p(class), u16p(text), uintptr(WS_CHILD|WS_VISIBLE|style),
		uintptr(scale(x)), uintptr(scale(y)), uintptr(scale(w)), uintptr(scale(h)), f.hwnd, id, hInstance(), 0)
	pSendMessageW.Call(hwnd, WM_SETFONT, uiFont(), 1)
	return hwnd
}

func (f *setupForm) close() {
	if f.hwnd != 0 {
		pDestroyWindow.Call(f.hwnd)
		f.hwnd = 0
	}
	f.done = true
}

func (f *setupForm) addFolder() {
	p := pickFolder(f.hwnd, "Choose your WoW folder: the game folder (such as _retail_) that holds Interface and WTF, or the World of Warcraft folder above it.")
	if p == "" {
		return
	}
	found := addonFoldersUnder(p)
	if len(found) == 0 {
		messageBox(f.hwnd, "Neither Mogger Management System nor Mogger Bank OS is installed in:\n"+p, AppName, MB_ICONWARNING)
		return
	}
	lines := splitLines(windowText(f.folders))
	for _, x := range found {
		lines = appendUniqueFold(lines, x)
	}
	setWindowText(f.folders, strings.Join(lines, "\r\n"))
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }) {
		l = strings.Trim(l, "\" \t")
		if l != "" {
			out = appendUniqueFold(out, l)
		}
	}
	return out
}

func appendUniqueFold(list []string, s string) []string {
	for _, x := range list {
		if samePath(x, s) {
			return list
		}
	}
	return append(list, s)
}

func (f *setupForm) submit() {
	url := strings.TrimSpace(windowText(f.url))
	if p := testAPIURL(url); p != "" {
		messageBox(f.hwnd, "That ClavAI address "+p+".", AppName, MB_ICONWARNING)
		pSetFocus.Call(f.url)
		return
	}
	token := strings.TrimSpace(windowText(f.token))
	if token == "" && !f.hasSavedToken {
		messageBox(f.hwnd, "Enter the API token from your ClavAI admin.", AppName, MB_ICONWARNING)
		pSetFocus.Call(f.token)
		return
	}
	folders := splitLines(windowText(f.folders))
	if len(folders) == 0 {
		messageBox(f.hwnd, "Add your WoW folder: the one that holds Interface and WTF, with Mogger Management System installed.", AppName, MB_ICONWARNING)
		return
	}
	var resolved []string
	for _, p := range folders {
		found := addonFoldersUnder(p)
		if len(found) == 0 {
			messageBox(f.hwnd, "Neither Mogger Management System nor Mogger Bank OS is installed in:\n"+p, AppName, MB_ICONWARNING)
			pSetFocus.Call(f.folders)
			return
		}
		for _, x := range found {
			resolved = appendUniqueFold(resolved, x)
		}
	}
	f.apiURL, f.plainToken, f.wowFolders, f.saved = strings.TrimRight(url, "/"), token, resolved, true
	f.close()
}

// runSetupForm shows the settings window and waits for Save or Cancel.
func runSetupForm(old *Config) *setupForm {
	f := &setupForm{hasSavedToken: old != nil && old.TokenProtected != ""}
	activeForm = f
	defer func() { activeForm = nil }()

	if !formClassReady {
		registerClass("MoggerAuditSetup", formProc)
		formClassReady = true
	}
	f.hwnd = centeredWindow("MoggerAuditSetup", AppName+" settings", formW, formH)

	const left, width = 24, formW - 48
	f.intro = f.control("STATIC", "Normally nothing here needs changing: the address is built in, the WoW folders are found, and the key comes when an administrator approves this PC in Discord.", 0, 0, left, 108, width, 38, 0)
	f.control("STATIC", "CLAVAI AUDIT ADDRESS", 0, 0, left, 158, width, 18, 0)
	f.url = f.control("EDIT", "", WS_TABSTOP|ES_AUTOHSCROLL, 0, left+1, 178, width-2, 26, 0)
	tokenLabel := "API KEY (ONLY IF AN ADMINISTRATOR GAVE YOU ONE)"
	if f.hasSavedToken {
		tokenLabel = "API KEY (LEAVE EMPTY TO KEEP THE SAVED ONE)"
	}
	f.control("STATIC", tokenLabel, 0, 0, left, 216, width, 18, 0)
	f.token = f.control("EDIT", "", WS_TABSTOP|ES_AUTOHSCROLL|ES_PASSWORD, 0, left+1, 236, width-2, 26, 0)
	f.control("STATIC", "WOW FOLDERS WITH A MOGGER ADDON, ONE PER LINE", 0, 0, left, 274, width, 18, 0)
	f.folders = f.control("EDIT", "", WS_TABSTOP|WS_VSCROLL|ES_MULTILINE|ES_AUTOVSCROLL|ES_AUTOHSCROLL|ES_WANTRETURN, 0, left+1, 294, width-2, 80, 0)
	f.control("BUTTON", "Add folder...", WS_TABSTOP|BS_OWNERDRAW, 0, left, 394, 128, 34, idAddFolder)
	f.control("BUTTON", "Save", WS_TABSTOP|BS_OWNERDRAW, 0, formW-24-2*104-10, 394, 104, 34, IDOK)
	f.control("BUTTON", "Cancel", WS_TABSTOP|BS_OWNERDRAW, 0, formW-24-104, 394, 104, 34, IDCANCEL)
	for _, e := range []uintptr{f.url, f.token, f.folders} {
		pSendMessageW.Call(e, EM_SETMARGINS, 3, uintptr(scale(6))|uintptr(scale(6))<<16)
	}
	if f.hasSavedToken {
		pSendMessageW.Call(f.token, EM_SETCUEBANNER, 1, u16p("Saved token kept"))
	}

	var folders []string
	if old != nil {
		setWindowText(f.url, old.APIURL)
		folders = old.WowFolders
	}
	if len(folders) == 0 {
		folders = findWowFolders()
	}
	setWindowText(f.folders, strings.Join(folders, "\r\n"))

	pShowWindow.Call(f.hwnd, SW_SHOW)
	pUpdateWindow.Call(f.hwnd)
	pSetForegroundWindow.Call(f.hwnd)
	if old == nil || old.APIURL == "" {
		pSetFocus.Call(f.url)
	} else {
		pSetFocus.Call(f.token)
	}

	var m MSG
	for !f.done {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			if int32(r) == 0 {
				pPostQuitMessage.Call(m.WParam) // let the outer loop see it too
			}
			break
		}
		if f.hwnd != 0 {
			if ok, _, _ := pIsDialogMessageW.Call(f.hwnd, uintptr(unsafe.Pointer(&m))); ok != 0 {
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return f
}
