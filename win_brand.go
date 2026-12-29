//go:build windows

// Mogger's look for the app's windows: the crest, black and gold, as on mogger.win.
// Plain GDI: the windows paint themselves and draw their own buttons.
package main

import (
	"strings"
	"syscall"
	"unsafe"
)

var (
	pBeginPaint         = user32.NewProc("BeginPaint")
	pEndPaint           = user32.NewProc("EndPaint")
	pFillRect           = user32.NewProc("FillRect")
	pFrameRect          = user32.NewProc("FrameRect")
	pDrawTextW          = user32.NewProc("DrawTextW")
	pInvalidateRect     = user32.NewProc("InvalidateRect")
	pGetClientRect      = user32.NewProc("GetClientRect")
	pMapWindowPoints    = user32.NewProc("MapWindowPoints")
	pIsWindow           = user32.NewProc("IsWindow")
	pCreateSolidBrush   = gdi32.NewProc("CreateSolidBrush")
	pCreatePen          = gdi32.NewProc("CreatePen")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pSetTextColor       = gdi32.NewProc("SetTextColor")
	pSetBkColor         = gdi32.NewProc("SetBkColor")
	pSetBkMode          = gdi32.NewProc("SetBkMode")
	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pBitBlt             = gdi32.NewProc("BitBlt")
	pStretchBlt         = gdi32.NewProc("StretchBlt")
	pSetStretchBltMode  = gdi32.NewProc("SetStretchBltMode")
	pSetBrushOrgEx      = gdi32.NewProc("SetBrushOrgEx")
	pGetObjectW         = gdi32.NewProc("GetObjectW")
	pEllipse            = gdi32.NewProc("Ellipse")
)

const (
	WM_PAINT          = 0x000F
	WM_ERASEBKGND     = 0x0014
	WM_DRAWITEM       = 0x002B
	WM_CTLCOLOREDIT   = 0x0133
	WM_CTLCOLORSTATIC = 0x0138
	BS_OWNERDRAW      = 0x000B
	ODS_SELECTED      = 0x0001
	ODS_DISABLED      = 0x0004
	ODS_FOCUS         = 0x0010
	DT_CENTER         = 0x0001
	DT_VCENTER        = 0x0004
	DT_WORDBREAK      = 0x0010
	DT_SINGLELINE     = 0x0020
	DT_NOPREFIX       = 0x0800
	DT_END_ELLIPSIS   = 0x8000
	DT_CALCRECT       = 0x0400
	TRANSPARENT       = 1
	HALFTONE          = 4
	SRCCOPY           = 0x00CC0020
	IMAGE_BITMAP      = 0
	LR_CREATEDIBSECTN = 0x2000
	SW_HIDE           = 0
)

type PAINTSTRUCT struct {
	Hdc         uintptr
	Erase       int32
	RcPaint     RECT
	Restore     int32
	IncUpdate   int32
	RgbReserved [32]byte
}

type DRAWITEMSTRUCT struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	Hdc        uintptr
	RcItem     RECT
	ItemData   uintptr
}

type BITMAP struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       uintptr
}

func rgb(r, g, b uint32) uint32 { return r | g<<8 | b<<16 }

// The palette. Background is mogger.win's #080808; gold is ClavAI's Mogger gold.
var (
	colBg         = rgb(8, 8, 8)
	colPanel      = rgb(22, 20, 17)
	colPanelHot   = rgb(42, 34, 20)
	colGold       = rgb(196, 154, 69)
	colGoldBright = rgb(232, 194, 106)
	colGoldDim    = rgb(92, 74, 38)
	colText       = rgb(237, 230, 214)
	colMuted      = rgb(154, 145, 127)
	colAmber      = rgb(227, 155, 58)
	colRed        = rgb(224, 90, 71)
	colInk        = rgb(12, 10, 6)
)

var brushes = map[uint32]uintptr{}

func brush(c uint32) uintptr {
	if b, ok := brushes[c]; ok {
		return b
	}
	b, _, _ := pCreateSolidBrush.Call(uintptr(c))
	brushes[c] = b
	return b
}

type fontKey struct {
	pt     int32
	weight int32
}

var fonts = map[fontKey]uintptr{}

func font(pt, weight int32) uintptr {
	k := fontKey{pt, weight}
	if f, ok := fonts[k]; ok {
		return f
	}
	h := -(pt * systemDPI() / 72)
	f, _, _ := pCreateFontW.Call(uintptr(int64(h)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, u16p("Segoe UI"))
	fonts[k] = f
	return f
}

func fontBody() uintptr   { return font(10, 400) }
func fontSmall() uintptr  { return font(9, 400) }
func fontButton() uintptr { return font(10, 600) }

func fill(hdc uintptr, r RECT, c uint32) {
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), brush(c))
}

func frame(hdc uintptr, r RECT, c uint32) {
	pFrameRect.Call(hdc, uintptr(unsafe.Pointer(&r)), brush(c))
}

// text draws s in r and returns the height it used.
func text(hdc uintptr, s string, r RECT, f uintptr, c uint32, flags uint32) int32 {
	if s == "" {
		return 0
	}
	pSelectObject.Call(hdc, f)
	pSetTextColor.Call(hdc, uintptr(c))
	pSetBkMode.Call(hdc, TRANSPARENT)
	p, _ := syscall.UTF16FromString(s)
	h, _, _ := pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)-1), uintptr(unsafe.Pointer(&r)), uintptr(flags|DT_NOPREFIX))
	return int32(h)
}

func dot(hdc uintptr, cx, cy, radius int32, c uint32) {
	pen, _, _ := pCreatePen.Call(0, 1, uintptr(c))
	oldPen, _, _ := pSelectObject.Call(hdc, pen)
	oldBrush, _, _ := pSelectObject.Call(hdc, brush(c))
	pEllipse.Call(hdc, uintptr(cx-radius), uintptr(cy-radius), uintptr(cx+radius+1), uintptr(cy+radius+1))
	pSelectObject.Call(hdc, oldPen)
	pSelectObject.Call(hdc, oldBrush)
	pDeleteObject.Call(pen)
}

var crestBitmap uintptr

// crest draws the Mogger crest, the crowned lion (resource 10), scaled to width w, top-left at x, y. It returns its height.
func crest(hdc uintptr, x, y, w int32) int32 {
	if crestBitmap == 0 {
		crestBitmap, _, _ = pLoadImageW.Call(hInstance(), 10, IMAGE_BITMAP, 0, 0, LR_CREATEDIBSECTN)
		if crestBitmap == 0 {
			return 0
		}
	}
	var bm BITMAP
	pGetObjectW.Call(crestBitmap, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if bm.Width == 0 {
		return 0
	}
	h := w * bm.Height / bm.Width
	mem, _, _ := pCreateCompatibleDC.Call(hdc)
	old, _, _ := pSelectObject.Call(mem, crestBitmap)
	pSetStretchBltMode.Call(hdc, HALFTONE)
	pSetBrushOrgEx.Call(hdc, 0, 0, 0)
	pStretchBlt.Call(hdc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), mem, 0, 0, uintptr(bm.Width), uintptr(bm.Height), SRCCOPY)
	pSelectObject.Call(mem, old)
	pDeleteDC.Call(mem)
	return h
}

// header paints the crest, MOGGER COMPANION and a subtitle, with a gold rule under them. It returns the y below it.
func header(hdc uintptr, width int32, subtitle string) int32 {
	m := scale(24)
	h := crest(hdc, m, scale(18), scale(48))
	if h == 0 {
		h = scale(70)
	}
	x := m + scale(48) + scale(18)
	text(hdc, "MOGGER COMPANION", RECT{x, scale(28), width - m, scale(60)}, font(18, 700), colGoldBright, DT_SINGLELINE)
	text(hdc, subtitle, RECT{x, scale(62), width - m, scale(84)}, fontSmall(), colMuted, DT_SINGLELINE|DT_END_ELLIPSIS)
	y := scale(18) + h + scale(14)
	fill(hdc, RECT{m, y, width - m, y + 1}, colGoldDim)
	return y + 1
}

// paintBuffered paints through an off-screen bitmap, so the window never flickers.
func paintBuffered(hwnd uintptr, draw func(hdc uintptr, r RECT)) {
	var ps PAINTSTRUCT
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var r RECT
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	mem, _, _ := pCreateCompatibleDC.Call(hdc)
	bmp, _, _ := pCreateCompatBitmap.Call(hdc, uintptr(r.Right), uintptr(r.Bottom))
	old, _, _ := pSelectObject.Call(mem, bmp)
	fill(mem, r, colBg)
	draw(mem, r)
	pBitBlt.Call(hdc, 0, 0, uintptr(r.Right), uintptr(r.Bottom), mem, 0, 0, SRCCOPY)
	pSelectObject.Call(mem, old)
	pDeleteObject.Call(bmp)
	pDeleteDC.Call(mem)
	pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

// drawButton paints an owner-drawn button: gold-filled when primary, gold-edged otherwise.
func drawButton(lparam uintptr, primary func(id uint32) bool) {
	di := (*DRAWITEMSTRUCT)(unsafe.Pointer(lparam))
	r := di.RcItem
	label := windowText(di.HwndItem)
	pressed, disabled := di.ItemState&ODS_SELECTED != 0, di.ItemState&ODS_DISABLED != 0
	bg, fg, edge := colPanel, colGold, colGold
	if primary(di.CtlID) {
		bg, fg, edge = colGold, colInk, colGold
		if pressed {
			bg = colGoldDim
			fg = colText
		}
	} else if pressed {
		bg = colPanelHot
	}
	if disabled {
		bg, fg, edge = colPanel, colGoldDim, colGoldDim
	}
	fill(di.Hdc, r, bg)
	frame(di.Hdc, r, edge)
	if di.ItemState&ODS_FOCUS != 0 && !primary(di.CtlID) {
		frame(di.Hdc, RECT{r.Left + 2, r.Top + 2, r.Right - 2, r.Bottom - 2}, colGoldDim)
	}
	text(di.Hdc, label, r, fontButton(), fg, DT_CENTER|DT_VCENTER|DT_SINGLELINE)
}

func ownerButton(parent uintptr, label string, id uintptr) uintptr {
	h, _, _ := pCreateWindowExW.Call(0, u16p("BUTTON"), u16p(label), WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_OWNERDRAW, 0, 0, 0, 0, parent, id, hInstance(), 0)
	pSendMessageW.Call(h, WM_SETFONT, fontButton(), 1)
	return h
}

func place(h uintptr, x, y, w, ht int32) {
	pMoveWindow.Call(h, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), 1)
}

var pMoveWindow = user32.NewProc("MoveWindow")

func registerClass(name string, proc uintptr) {
	wc := WNDCLASSEXW{WndProc: proc, Instance: hInstance(), ClassName: u16(name), Background: brush(colBg),
		Icon: loadIcon(1, systemMetric(SM_CXICON), systemMetric(SM_CYICON)), IconSm: loadIcon(1, systemMetric(SM_CXSMICON), systemMetric(SM_CYSMICON))}
	wc.Cursor, _, _ = pLoadCursorW.Call(0, IDC_ARROW)
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
}

func centeredWindow(class, title string, clientW, clientH int32) uintptr {
	style := uint32(WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX)
	r := RECT{0, 0, scale(clientW), scale(clientH)}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), uintptr(style), 0, 0)
	w, h := r.Right-r.Left, r.Bottom-r.Top
	x, y := (systemMetric(SM_CXSCREEN)-w)/2, (systemMetric(SM_CYSCREEN)-h)/2
	hwnd, _, _ := pCreateWindowExW.Call(0, u16p(class), u16p(title), uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, hInstance(), 0)
	darkTitleBar(hwnd)
	return hwnd
}

var pDwmSetWindowAttribute = sysDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

// darkTitleBar asks Windows for a black title bar with gold text and edge (Windows 11; dark only on
// Windows 10; older Windows keeps its own). Every call may fail harmlessly.
func darkTitleBar(hwnd uintptr) {
	if pDwmSetWindowAttribute.Find() != nil {
		return
	}
	set := func(attr uintptr, v uint32) {
		pDwmSetWindowAttribute.Call(hwnd, attr, uintptr(unsafe.Pointer(&v)), 4)
	}
	set(20, 1)             // DWMWA_USE_IMMERSIVE_DARK_MODE
	set(35, colBg)         // DWMWA_CAPTION_COLOR
	set(36, colGoldBright) // DWMWA_TEXT_COLOR
	set(34, colGoldDim)    // DWMWA_BORDER_COLOR
}

// ---------------------------------------------------------------------------
// The status window
// ---------------------------------------------------------------------------

const (
	idStatusUpload   = 201
	idStatusDetails  = 202
	idStatusClose    = 203
	idStatusAsk      = 204
	idStatusSettings = 205
	statusClass      = "MoggerAuditStatus"
	statusW          = 600
	statusH          = 470 // the smallest; it grows with the rows it shows
)

type statusWindow struct {
	hwnd                                  uintptr
	upload, details, close, ask, settings uintptr
	h                                     int32 // client height, unscaled
}

var pSetWindowPos = user32.NewProc("SetWindowPos")

// statusHeight fits the window to what it shows: the header and headline, a row per
// thing it syncs, the footer lines, and the buttons.
func statusHeight(v StatusView) int32 {
	lines := 0
	for _, f := range v.Footer {
		lines += min(3, len(strings.Split(f[1], "\n")))
	}
	h := int32(370 + len(v.Rows)*54 + lines*21) // 240 above the panel, 54 a row, 76 below it
	return max(statusH, min(h, 720))
}

// layout sizes the window to h and puts the buttons along its bottom.
func (w *statusWindow) layout(h int32) {
	w.h = h
	style := uint32(WS_OVERLAPPED | WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX)
	r := RECT{0, 0, scale(statusW), scale(h)}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), uintptr(style), 0, 0)
	pSetWindowPos.Call(w.hwnd, 0, 0, 0, uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x2|0x4|0x10) // NOMOVE, NOZORDER, NOACTIVATE
	bw, bh, by := scale(112), scale(34), scale(h-58)
	place(w.close, scale(statusW-24)-bw, by, bw, bh)
	place(w.details, scale(statusW-24)-2*bw-scale(10), by, bw, bh)
	place(w.upload, scale(statusW-24)-3*bw-scale(20), by, bw, bh)
	place(w.ask, scale(statusW-24)-3*bw-scale(20), by, bw, bh) // shares Sync now's place
	place(w.settings, scale(24), by, bw, bh)
}

var (
	statusWin       *statusWindow
	statusClassDone bool
)

func (t *trayApp) openStatus() {
	if statusWin != nil {
		if ok, _, _ := pIsWindow.Call(statusWin.hwnd); ok != 0 {
			pShowWindow.Call(statusWin.hwnd, 9) // SW_RESTORE
			pSetForegroundWindow.Call(statusWin.hwnd)
			t.refreshStatus()
			return
		}
	}
	if !statusClassDone {
		registerClass(statusClass, syscall.NewCallback(statusWndProc))
		statusClassDone = true
	}
	w := &statusWindow{}
	h := statusHeight(t.view())
	w.hwnd = centeredWindow(statusClass, AppName, statusW, h)
	statusWin = w
	w.upload = ownerButton(w.hwnd, "Sync now", idStatusUpload)
	w.details = ownerButton(w.hwnd, "Details", idStatusDetails)
	w.close = ownerButton(w.hwnd, "Close", idStatusClose)
	w.ask = ownerButton(w.hwnd, "Ask again", idStatusAsk)
	w.settings = ownerButton(w.hwnd, "Settings", idStatusSettings)
	w.layout(h)
	t.refreshStatus()
	pShowWindow.Call(w.hwnd, SW_SHOW)
	pSetForegroundWindow.Call(w.hwnd)
	pSetFocus.Call(w.close)
}

// refreshStatus redraws the status window, if it is open, with the latest view.
func (t *trayApp) refreshStatus() {
	if statusWin == nil {
		return
	}
	v := t.view()
	askShow, uploadShow := uintptr(SW_HIDE), uintptr(SW_SHOW)
	if v.CanAskAgain {
		askShow, uploadShow = SW_SHOW, SW_HIDE
	}
	pShowWindow.Call(statusWin.ask, askShow)
	pShowWindow.Call(statusWin.upload, uploadShow)
	enable := uintptr(1)
	if v.Headline == "Not set up" || v.Headline == "Waiting for approval" || v.Headline == "Access removed" || v.Headline == "Request declined" {
		enable = 0
	}
	pEnableWindow.Call(statusWin.upload, enable)
	if h := statusHeight(v); h != statusWin.h {
		statusWin.layout(h)
	}
	pInvalidateRect.Call(statusWin.hwnd, 0, 0)
}

func (t *trayApp) view() StatusView {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sum.view
}

func toneColor(tone string) uint32 {
	switch tone {
	case "problem":
		return colRed
	case "wait":
		return colAmber
	}
	return colGold
}

func paintStatus(hdc uintptr, r RECT) {
	v := tray.view()
	m := scale(24)
	sub := v.Subtitle
	if sub == "" {
		sub = SubtitleMember
	}
	y := header(hdc, r.Right, sub+"  ·  version "+Version)
	y += scale(22)

	// The headline with a status light, and what it means.
	dot(hdc, m+scale(6), y+scale(13), scale(6), toneColor(v.Tone))
	text(hdc, v.Headline, RECT{m + scale(22), y, r.Right - m, y + scale(30)}, font(15, 600), colText, DT_SINGLELINE|DT_END_ELLIPSIS)
	y += scale(36)
	text(hdc, v.Message, RECT{m, y, r.Right - m, y + scale(44)}, fontBody(), colMuted, DT_WORDBREAK|DT_END_ELLIPSIS)
	y = scale(240) // the message has two lines at most

	// What it syncs: a row each, with its own light.
	panel := RECT{m, y, r.Right - m, r.Bottom - scale(76)}
	fill(hdc, panel, colPanel)
	frame(hdc, panel, colGoldDim)
	text(hdc, "WHAT IT SYNCS", RECT{panel.Left + scale(16), panel.Top + scale(10), panel.Right - scale(16), panel.Top + scale(26)}, font(8, 700), colGold, DT_SINGLELINE)
	fy := panel.Top + scale(32)
	nameW := scale(160)
	for i, row := range v.Rows {
		if i > 0 {
			fill(hdc, RECT{panel.Left + scale(16), fy - scale(6), panel.Right - scale(16), fy - scale(5)}, colBg)
		}
		dot(hdc, panel.Left+scale(22), fy+scale(10), scale(4), toneColor(row.Tone))
		x := panel.Left + scale(36)
		text(hdc, row.Name, RECT{x, fy, x + nameW, fy + scale(20)}, font(10, 600), colText, DT_SINGLELINE|DT_END_ELLIPSIS)
		vx := x + nameW
		text(hdc, row.Value, RECT{vx, fy, panel.Right - scale(16), fy + scale(20)}, fontBody(), colText, DT_SINGLELINE|DT_END_ELLIPSIS)
		text(hdc, row.Detail, RECT{x, fy + scale(21), panel.Right - scale(16), fy + scale(40)}, fontSmall(), colMuted, DT_SINGLELINE|DT_END_ELLIPSIS)
		fy += scale(54)
	}

	// About this PC, under a rule.
	fill(hdc, RECT{panel.Left + scale(16), fy - scale(4), panel.Right - scale(16), fy - scale(3)}, colGoldDim)
	fy += scale(6)
	labelW := scale(120)
	for _, f := range v.Footer {
		text(hdc, strings.ToUpper(f[0]), RECT{panel.Left + scale(16), fy + scale(1), panel.Left + scale(16) + labelW, fy + scale(20)}, font(8, 700), colGold, DT_SINGLELINE)
		lines := strings.Split(f[1], "\n")
		for i, line := range lines {
			if i == 2 && len(lines) > 3 {
				line = "and " + plural(len(lines)-2, "more", "more")
			}
			text(hdc, line, RECT{panel.Left + scale(16) + labelW, fy, panel.Right - scale(16), fy + scale(20)}, fontBody(), colMuted, DT_SINGLELINE|DT_PATH_ELLIPSIS)
			fy += scale(21)
			if i == 2 {
				break
			}
		}
	}
}

func statusWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case WM_PAINT:
		if tray != nil {
			paintBuffered(hwnd, paintStatus)
		}
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_DRAWITEM:
		drawButton(lparam, func(id uint32) bool { return id == idStatusClose })
		return 1
	case WM_COMMAND:
		if tray == nil {
			break
		}
		switch wparam & 0xffff {
		case idStatusUpload:
			tray.command(cmdUploadNow)
		case idStatusDetails:
			c, _ := tray.app.LoadConfig()
			st, _ := tray.app.LoadState()
			messageBox(hwnd, tray.app.StatusText(c, st), AppName+" details", MB_ICONINFORMATION)
		case idStatusAsk:
			tray.command(cmdAskAgain)
		case idStatusSettings:
			tray.command(cmdSettings)
		case idStatusClose:
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case WM_CLOSE:
		pDestroyWindow.Call(hwnd)
		return 0
	case WM_DESTROY:
		if statusWin != nil && statusWin.hwnd == hwnd {
			statusWin = nil
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wparam, lparam)
	return r
}
