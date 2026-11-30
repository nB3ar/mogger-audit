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
	formFont       uintptr
	formProc       = syscall.NewCallback(formWndProc)
)

func scale(v int32) int32 { return v * systemDPI() / 96 }

func uiFont() uintptr {
	if formFont == 0 {
		formFont, _, _ = pCreateFontW.Call(uintptr(-int64(scale(9)*96/72)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, u16p("Segoe UI"))
	}
	return formFont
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
	found := mmsFoldersUnder(p)
	if len(found) == 0 {
		messageBox(f.hwnd, "Mogger Management System is not installed in:\n"+p, AppName, MB_ICONWARNING)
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
		found := mmsFoldersUnder(p)
		if len(found) == 0 {
			messageBox(f.hwnd, "Mogger Management System is not installed in:\n"+p, AppName, MB_ICONWARNING)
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

	cls := u16("MoggerAuditSetup")
	if !formClassReady {
		wc := WNDCLASSEXW{WndProc: formProc, Instance: hInstance(), ClassName: cls, Background: COLOR_BTNFACE + 1,
			Icon: loadIcon(1, systemMetric(SM_CXICON), systemMetric(SM_CYICON)), IconSm: loadIcon(1, systemMetric(SM_CXSMICON), systemMetric(SM_CYSMICON))}
		wc.Cursor, _, _ = pLoadCursorW.Call(0, IDC_ARROW)
		wc.Size = uint32(unsafe.Sizeof(wc))
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		formClassReady = true
	}

	const clientW, clientH = 480, 322
	style := uint32(WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX)
	r := RECT{0, 0, scale(clientW), scale(clientH)}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), uintptr(style), 0, 0)
	w, h := r.Right-r.Left, r.Bottom-r.Top
	x, y := (systemMetric(SM_CXSCREEN)-w)/2, (systemMetric(SM_CYSCREEN)-h)/2
	f.hwnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), u16p(AppName+" settings"), uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, hInstance(), 0)

	f.control("STATIC", "Uploads MMS audit events and the Bank OS ledger to ClavAI.\r\nGet the address and token from your ClavAI admin, privately.", 0, 0, 16, 12, 448, 40, 0)
	f.control("STATIC", "ClavAI audit address (starts with https://)", 0, 0, 16, 58, 448, 18, 0)
	f.url = f.control("EDIT", "", WS_TABSTOP|ES_AUTOHSCROLL, WS_EX_CLIENTEDGE, 16, 78, 448, 24, 0)
	tokenLabel := "API token"
	if f.hasSavedToken {
		tokenLabel = "API token (leave empty to keep the saved one)"
	}
	f.control("STATIC", tokenLabel, 0, 0, 16, 112, 448, 18, 0)
	f.token = f.control("EDIT", "", WS_TABSTOP|ES_AUTOHSCROLL|ES_PASSWORD, WS_EX_CLIENTEDGE, 16, 132, 448, 24, 0)
	f.control("STATIC", "WoW folders with Mogger Management System, one per line", 0, 0, 16, 166, 448, 18, 0)
	f.folders = f.control("EDIT", "", WS_TABSTOP|WS_VSCROLL|ES_MULTILINE|ES_AUTOVSCROLL|ES_AUTOHSCROLL|ES_WANTRETURN, WS_EX_CLIENTEDGE, 16, 186, 448, 80, 0)
	f.control("BUTTON", "Add folder...", WS_TABSTOP, 0, 16, 280, 116, 28, idAddFolder)
	f.control("BUTTON", "Save", WS_TABSTOP|BS_DEFPUSHBUTTON, 0, 276, 280, 90, 28, IDOK)
	f.control("BUTTON", "Cancel", WS_TABSTOP, 0, 374, 280, 90, 28, IDCANCEL)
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
