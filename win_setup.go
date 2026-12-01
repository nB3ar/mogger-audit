//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	idAddFolder    = 100
	idRemoveFolder = 101
	idFindFolders  = 102
	idFolderList   = 110

	WM_MEASUREITEM       = 0x002C
	WM_CTLCOLORLISTBOX   = 0x0134
	ODT_LISTBOX          = 2
	LBS_NOTIFY           = 0x0001
	LBS_OWNERDRAWFIXED   = 0x0010
	LBS_HASSTRINGS       = 0x0040
	LBS_NOINTEGRALHEIGHT = 0x0100
	LB_ADDSTRING         = 0x0180
	LB_DELETESTRING      = 0x0182
	LB_RESETCONTENT      = 0x0184
	LB_SETCURSEL         = 0x0186
	LB_GETCURSEL         = 0x0188
	LB_GETCOUNT          = 0x018B
	LBN_SELCHANGE        = 1
	LBN_DBLCLK           = 2
	DT_PATH_ELLIPSIS     = 0x4000
	EM_SETMARGINS        = 0x00D3
	IDC_WAIT             = 32514
)

var pSetCursor = user32.NewProc("SetCursor")

type MEASUREITEMSTRUCT struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemWidth  uint32
	ItemHeight uint32
	ItemData   uintptr
}

type setupForm struct {
	hwnd, url, token, folders uintptr
	intro, removeBtn          uintptr
	list                      []FolderCheck
	removed                   []string
	hasSavedToken             bool
	done, saved               bool

	// What Save leaves behind.
	apiURL     string
	plainToken string // empty: keep the saved one
	wowFolders []string
	ignored    []string // removed here, so automatic finding leaves them out
}

var (
	activeForm     *setupForm
	formClassReady bool
	formProc       = syscall.NewCallback(formWndProc)
)

const (
	formW = 540
	formH = 540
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

// drawFolder paints one row of the folder list: a status dot, the path, and what was found.
func (f *setupForm) drawFolder(di *DRAWITEMSTRUCT) {
	r := di.RcItem
	selected := di.ItemState&ODS_SELECTED != 0
	bg := colPanel
	if selected {
		bg = colPanelHot
	}
	fill(di.Hdc, r, bg)
	if int(di.ItemID) < 0 || int(di.ItemID) >= len(f.list) {
		if len(f.list) == 0 {
			text(di.Hdc, "No folders yet. Use Find automatically or Add folder.", RECT{r.Left + scale(12), r.Top, r.Right - scale(8), r.Bottom}, fontBody(), colMuted, DT_SINGLELINE|DT_VCENTER)
		}
		return
	}
	c := f.list[di.ItemID]
	tone, status := c.Status()
	col := toneColor(tone)
	if selected {
		fill(di.Hdc, RECT{r.Left, r.Top, r.Left + scale(3), r.Bottom}, colGold)
	}
	dot(di.Hdc, r.Left+scale(16), r.Top+scale(15), scale(4), col)
	x := r.Left + scale(30)
	text(di.Hdc, c.Path, RECT{x, r.Top + scale(5), r.Right - scale(10), r.Top + scale(24)}, fontBody(), colText, DT_SINGLELINE|DT_PATH_ELLIPSIS)
	text(di.Hdc, status, RECT{x, r.Top + scale(24), r.Right - scale(10), r.Bottom - scale(3)}, fontSmall(), col, DT_SINGLELINE|DT_END_ELLIPSIS)
	if r.Bottom > r.Top {
		fill(di.Hdc, RECT{r.Left, r.Bottom - 1, r.Right, r.Bottom}, colBg)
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
			case idRemoveFolder:
				f.removeFolder()
				return 0
			case idFindFolders:
				f.findFolders()
				return 0
			case idFolderList:
				switch wparam >> 16 {
				case LBN_SELCHANGE:
					f.updateButtons()
				case LBN_DBLCLK:
					f.showDetails()
				}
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
		case WM_MEASUREITEM:
			mi := (*MEASUREITEMSTRUCT)(unsafe.Pointer(lparam))
			if mi.CtlType == ODT_LISTBOX {
				mi.ItemHeight = uint32(scale(46))
				return 1
			}
		case WM_DRAWITEM:
			di := (*DRAWITEMSTRUCT)(unsafe.Pointer(lparam))
			if di.CtlType == ODT_LISTBOX {
				f.drawFolder(di)
				return 1
			}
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
		case WM_CTLCOLOREDIT, WM_CTLCOLORLISTBOX:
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

// --- The folder list ---

func (f *setupForm) selected() int {
	i, _, _ := pSendMessageW.Call(f.folders, LB_GETCURSEL, 0, 0)
	if int32(i) < 0 || int(int32(i)) >= len(f.list) {
		return -1
	}
	return int(int32(i))
}

func (f *setupForm) refreshList(sel int) {
	pSendMessageW.Call(f.folders, LB_RESETCONTENT, 0, 0)
	for _, c := range f.list {
		pSendMessageW.Call(f.folders, LB_ADDSTRING, 0, u16p(c.Path))
	}
	if sel >= len(f.list) {
		sel = len(f.list) - 1
	}
	if sel >= 0 {
		pSendMessageW.Call(f.folders, LB_SETCURSEL, uintptr(sel), 0)
	}
	pInvalidateRect.Call(f.folders, 0, 1)
	f.updateButtons()
}

func (f *setupForm) updateButtons() {
	on := uintptr(0)
	if f.selected() >= 0 {
		on = 1
	}
	pEnableWindow.Call(f.removeBtn, on)
}

func (f *setupForm) has(p string) int {
	for i, c := range f.list {
		if samePath(c.Path, p) {
			return i
		}
	}
	return -1
}

// add puts checked folders on the list, refreshing any already there. It returns how many were new.
func (f *setupForm) add(checks []FolderCheck) (added, last int) {
	last = -1
	for _, c := range checks {
		if i := f.has(c.Path); i >= 0 {
			f.list[i], last = c, i
			continue
		}
		f.list = append(f.list, c)
		f.removed = removePath(f.removed, c.Path)
		added, last = added+1, len(f.list)-1
	}
	return added, last
}

// pickStart opens the picker where a WoW folder most likely is.
func (f *setupForm) pickStart() string {
	if i := f.selected(); i >= 0 {
		return filepath.Dir(f.list[i].Path)
	}
	if len(f.list) > 0 {
		return filepath.Dir(f.list[0].Path)
	}
	for _, p := range []string{os.Getenv("ProgramFiles(x86)") + `\World of Warcraft`, os.Getenv("ProgramFiles(x86)"), `C:\`} {
		if isDir(p) {
			return p
		}
	}
	return ""
}

func (f *setupForm) addFolder() {
	p := chooseFolder(f.hwnd, "Choose your World of Warcraft folder", f.pickStart())
	if p == "" {
		return
	}
	checks := ResolvePick(p)
	if len(checks) == 1 && !checks[0].IsWoW {
		if messageBox(f.hwnd, "This doesn't look like a World of Warcraft folder:\n"+checks[0].Path+
			"\n\nThere is no Interface or WTF folder in it or the two levels below. Most installs look like\nC:\\Program Files (x86)\\World of Warcraft\\_retail_\n\nAdd it anyway?",
			AppName, MB_YESNO|MB_ICONWARNING|MB_DEFBUTTON2) != IDYES {
			return
		}
	}
	_, last := f.add(checks)
	f.refreshList(last)
}

func (f *setupForm) removeFolder() {
	i := f.selected()
	if i < 0 {
		return
	}
	f.removed = appendUniqueFold(f.removed, f.list[i].Path)
	f.list = append(f.list[:i], f.list[i+1:]...)
	f.refreshList(i)
	pSetFocus.Call(f.folders)
}

func (f *setupForm) findFolders() {
	cur, _, _ := pLoadCursorW.Call(0, IDC_WAIT)
	pSetCursor.Call(cur)
	var checks []FolderCheck
	for _, p := range findWowFolders() {
		checks = append(checks, InspectFolder(p))
	}
	added, last := f.add(checks)
	f.refreshList(last)
	switch {
	case len(checks) == 0:
		messageBox(f.hwnd, "No World of Warcraft folder with a Mogger addon turned up on this PC's drives.\n\nUse Add folder to choose it yourself. Any level works: the World of Warcraft folder, the game folder such as _retail_, or Interface\\AddOns.", AppName, MB_ICONINFORMATION)
	case added == 0:
		messageBox(f.hwnd, "Everything found is already on the list.", AppName, MB_ICONINFORMATION)
	default:
		messageBox(f.hwnd, "Added "+strconv.Itoa(added)+" folder(s).", AppName, MB_ICONINFORMATION)
	}
}

// showDetails explains a folder's status in full when it is double-clicked.
func (f *setupForm) showDetails() {
	i := f.selected()
	if i < 0 {
		return
	}
	c := InspectFolder(f.list[i].Path)
	f.list[i] = c
	pInvalidateRect.Call(f.folders, 0, 1)
	_, status := c.Status()
	lines := []string{c.Path, "", status}
	for _, m := range c.Misplaced {
		if m != status {
			lines = append(lines, m)
		}
	}
	messageBox(f.hwnd, strings.Join(lines, "\n"), AppName, MB_ICONINFORMATION)
}

func appendUniqueFold(list []string, s string) []string {
	for _, x := range list {
		if samePath(x, s) {
			return list
		}
	}
	return append(list, s)
}

func removePath(list []string, s string) []string {
	out := list[:0]
	for _, x := range list {
		if !samePath(x, s) {
			out = append(out, x)
		}
	}
	return out
}

func (f *setupForm) submit() {
	url := strings.TrimSpace(windowText(f.url))
	if p := testAPIURL(url); p != "" {
		messageBox(f.hwnd, "That ClavAI address "+p+".", AppName, MB_ICONWARNING)
		pSetFocus.Call(f.url)
		return
	}
	// No key is fine: without one, this PC asks ClavAI to join and an administrator approves it.
	token := strings.TrimSpace(windowText(f.token))

	// Warn, never block: the officer knows their PC better than any check does.
	var notWoW []string
	var paths []string
	for _, c := range f.list {
		paths = append(paths, c.Path)
		if !c.IsWoW {
			notWoW = append(notWoW, c.Path)
		}
	}
	switch {
	case len(paths) == 0:
		if messageBox(f.hwnd, "No WoW folders are listed, so nothing will be uploaded until one is found.\n\nSave anyway?", AppName, MB_YESNO|MB_ICONWARNING|MB_DEFBUTTON2) != IDYES {
			return
		}
	case len(notWoW) > 0:
		if messageBox(f.hwnd, "These don't look like World of Warcraft folders:\n"+strings.Join(notWoW, "\n")+"\n\nSave anyway?", AppName, MB_YESNO|MB_ICONWARNING|MB_DEFBUTTON2) != IDYES {
			return
		}
	}
	f.apiURL, f.plainToken, f.wowFolders, f.ignored, f.saved = strings.TrimRight(url, "/"), token, paths, f.removed, true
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
	f.control("STATIC", "WORLD OF WARCRAFT FOLDERS", 0, 0, left, 274, width, 18, 0)
	f.folders = f.control("LISTBOX", "", WS_TABSTOP|WS_VSCROLL|LBS_NOTIFY|LBS_OWNERDRAWFIXED|LBS_HASSTRINGS|LBS_NOINTEGRALHEIGHT, 0, left+1, 294, width-2, 140, idFolderList)
	f.control("BUTTON", "Add folder...", WS_TABSTOP|BS_OWNERDRAW, 0, left, 444, 128, 32, idAddFolder)
	f.removeBtn = f.control("BUTTON", "Remove", WS_TABSTOP|BS_OWNERDRAW, 0, left+138, 444, 96, 32, idRemoveFolder)
	f.control("BUTTON", "Find automatically", WS_TABSTOP|BS_OWNERDRAW, 0, formW-24-160, 444, 160, 32, idFindFolders)
	f.control("BUTTON", "Save", WS_TABSTOP|BS_OWNERDRAW, 0, formW-24-2*104-10, 492, 104, 34, IDOK)
	f.control("BUTTON", "Cancel", WS_TABSTOP|BS_OWNERDRAW, 0, formW-24-104, 492, 104, 34, IDCANCEL)
	for _, e := range []uintptr{f.url, f.token} {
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
	for _, p := range folders {
		f.add([]FolderCheck{InspectFolder(p)})
	}
	f.refreshList(-1)

	pShowWindow.Call(f.hwnd, SW_SHOW)
	pUpdateWindow.Call(f.hwnd)
	pSetForegroundWindow.Call(f.hwnd)
	if old == nil || old.APIURL == "" {
		pSetFocus.Call(f.url)
	} else {
		pSetFocus.Call(f.folders)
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
