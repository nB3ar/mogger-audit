//go:build windows

// Win32 bindings through the standard library only. Every DLL is loaded from
// System32 by full path, never from the exe's folder.
package main

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

func sysDLL(name string) *syscall.LazyDLL {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return syscall.NewLazyDLL(filepath.Join(root, "System32", name))
}

var (
	user32   = sysDLL("user32.dll")
	kernel32 = sysDLL("kernel32.dll")
	shell32  = sysDLL("shell32.dll")
	gdi32    = sysDLL("gdi32.dll")
	ole32    = sysDLL("ole32.dll")
	comdlg32 = sysDLL("comdlg32.dll")
	crypt32  = sysDLL("crypt32.dll")
	advapi32 = sysDLL("advapi32.dll")

	pRegisterClassExW       = user32.NewProc("RegisterClassExW")
	pCreateWindowExW        = user32.NewProc("CreateWindowExW")
	pDefWindowProcW         = user32.NewProc("DefWindowProcW")
	pDestroyWindow          = user32.NewProc("DestroyWindow")
	pShowWindow             = user32.NewProc("ShowWindow")
	pUpdateWindow           = user32.NewProc("UpdateWindow")
	pGetMessageW            = user32.NewProc("GetMessageW")
	pTranslateMessage       = user32.NewProc("TranslateMessage")
	pDispatchMessageW       = user32.NewProc("DispatchMessageW")
	pIsDialogMessageW       = user32.NewProc("IsDialogMessageW")
	pPostMessageW           = user32.NewProc("PostMessageW")
	pSendMessageW           = user32.NewProc("SendMessageW")
	pPostQuitMessage        = user32.NewProc("PostQuitMessage")
	pMessageBoxW            = user32.NewProc("MessageBoxW")
	pCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	pAppendMenuW            = user32.NewProc("AppendMenuW")
	pSetMenuDefaultItem     = user32.NewProc("SetMenuDefaultItem")
	pTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	pDestroyMenu            = user32.NewProc("DestroyMenu")
	pGetCursorPos           = user32.NewProc("GetCursorPos")
	pSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	pGetWindowTextW         = user32.NewProc("GetWindowTextW")
	pGetWindowTextLengthW   = user32.NewProc("GetWindowTextLengthW")
	pSetWindowTextW         = user32.NewProc("SetWindowTextW")
	pLoadCursorW            = user32.NewProc("LoadCursorW")
	pLoadImageW             = user32.NewProc("LoadImageW")
	pGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	pRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	pAdjustWindowRectEx     = user32.NewProc("AdjustWindowRectEx")
	pSetFocus               = user32.NewProc("SetFocus")
	pFindWindowW            = user32.NewProc("FindWindowW")
	pGetDpiForSystem        = user32.NewProc("GetDpiForSystem")
	pSetProcessDPIAware     = user32.NewProc("SetProcessDPIAware")
	pEnableWindow           = user32.NewProc("EnableWindow")

	pGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	pCreateMutexW     = kernel32.NewProc("CreateMutexW")
	pCloseHandle      = kernel32.NewProc("CloseHandle")
	pLocalFree        = kernel32.NewProc("LocalFree")

	pShellNotifyIconW     = shell32.NewProc("Shell_NotifyIconW")
	pSHBrowseForFolderW   = shell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromIDListW = shell32.NewProc("SHGetPathFromIDListW")
	pShellExecuteW        = shell32.NewProc("ShellExecuteW")

	pCreateFontW      = gdi32.NewProc("CreateFontW")
	pCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	pCoTaskMemFree    = ole32.NewProc("CoTaskMemFree")
	pGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")

	pCryptProtectData   = crypt32.NewProc("CryptProtectData")
	pCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")

	pRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	pRegCreateKeyExW  = advapi32.NewProc("RegCreateKeyExW")
	pRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	pRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	pRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	pRegCloseKey      = advapi32.NewProc("RegCloseKey")
)

const (
	WM_NULL              = 0x0000
	WM_DESTROY           = 0x0002
	WM_CLOSE             = 0x0010
	WM_SETFONT           = 0x0030
	WM_COMMAND           = 0x0111
	WM_LBUTTONUP         = 0x0202
	WM_LBUTTONDBLCLK     = 0x0203
	WM_RBUTTONUP         = 0x0205
	WM_CONTEXTMENU       = 0x007B
	WM_USER              = 0x0400
	WM_APP               = 0x8000
	NIN_BALLOONUSERCLICK = WM_USER + 5

	WS_OVERLAPPED    = 0x00000000
	WS_POPUP         = 0x80000000
	WS_CHILD         = 0x40000000
	WS_VISIBLE       = 0x10000000
	WS_CAPTION       = 0x00C00000
	WS_SYSMENU       = 0x00080000
	WS_MINIMIZEBOX   = 0x00020000
	WS_TABSTOP       = 0x00010000
	WS_VSCROLL       = 0x00200000
	WS_EX_CLIENTEDGE = 0x00000200
	WS_EX_TOOLWINDOW = 0x00000080

	ES_MULTILINE     = 0x0004
	ES_PASSWORD      = 0x0020
	ES_AUTOVSCROLL   = 0x0040
	ES_AUTOHSCROLL   = 0x0080
	ES_WANTRETURN    = 0x1000
	EM_SETCUEBANNER  = 0x1501
	EM_SETSEL        = 0x00B1
	EM_REPLACESEL    = 0x00C2
	BS_DEFPUSHBUTTON = 0x0001

	SW_SHOW       = 5
	SW_SHOWNORMAL = 1
	IDOK          = 1
	IDCANCEL      = 2
	IDYES         = 6

	MB_OK              = 0x00000000
	MB_YESNO           = 0x00000004
	MB_ICONERROR       = 0x00000010
	MB_ICONQUESTION    = 0x00000020
	MB_ICONWARNING     = 0x00000030
	MB_ICONINFORMATION = 0x00000040
	MB_DEFBUTTON2      = 0x00000100
	MB_SETFOREGROUND   = 0x00010000
	MB_TOPMOST         = 0x00040000

	MF_STRING       = 0x0000
	MF_GRAYED       = 0x0001
	MF_CHECKED      = 0x0008
	MF_SEPARATOR    = 0x0800
	TPM_RIGHTBUTTON = 0x0002
	TPM_RETURNCMD   = 0x0100
	TPM_NONOTIFY    = 0x0080

	NIM_ADD      = 0
	NIM_MODIFY   = 1
	NIM_DELETE   = 2
	NIF_MESSAGE  = 0x01
	NIF_ICON     = 0x02
	NIF_TIP      = 0x04
	NIF_INFO     = 0x10
	NIIF_INFO    = 0x01
	NIIF_WARNING = 0x02

	IMAGE_ICON    = 1
	SM_CXSCREEN   = 0
	SM_CYSCREEN   = 1
	SM_CXICON     = 11
	SM_CYICON     = 12
	SM_CXSMICON   = 49
	SM_CYSMICON   = 50
	COLOR_BTNFACE = 15
	IDC_ARROW     = 32512

	ERROR_ALREADY_EXISTS = 183
	HKEY_CURRENT_USER    = 0x80000001
	HKEY_LOCAL_MACHINE   = 0x80000002
	KEY_QUERY_VALUE      = 0x0001
	KEY_SET_VALUE        = 0x0002
	KEY_WOW64_32KEY      = 0x0200
	KEY_WOW64_64KEY      = 0x0100
	REG_SZ               = 1
)

type POINT struct{ X, Y int32 }
type RECT struct{ Left, Top, Right, Bottom int32 }

type MSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
	Private uint32
}

type WNDCLASSEXW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type GUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type NOTIFYICONDATAW struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GuidItem        GUID
	BalloonIcon     uintptr
}

type BROWSEINFOW struct {
	Owner       uintptr
	Root        uintptr
	DisplayName *uint16
	Title       *uint16
	Flags       uint32
	Fn          uintptr
	LParam      uintptr
	Image       int32
}

type OPENFILENAMEW struct {
	StructSize    uint32
	Owner         uintptr
	Instance      uintptr
	Filter        *uint16
	CustomFilter  *uint16
	MaxCustFilter uint32
	FilterIndex   uint32
	File          *uint16
	MaxFile       uint32
	FileTitle     *uint16
	MaxFileTitle  uint32
	InitialDir    *uint16
	Title         *uint16
	Flags         uint32
	FileOffset    uint16
	FileExtension uint16
	DefExt        *uint16
	CustData      uintptr
	Hook          uintptr
	TemplateName  *uint16
	Reserved      uintptr
	Reserved2     uint32
	FlagsEx       uint32
}

type DATA_BLOB struct {
	Size uint32
	Data *byte
}

func u16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

func u16p(s string) uintptr { return uintptr(unsafe.Pointer(u16(s))) }

// copyU16 fills a fixed buffer, cut to fit with its terminating zero.
func copyU16(dst []uint16, s string) {
	src, _ := syscall.UTF16FromString(s)
	if len(src) > len(dst) {
		src = src[:len(dst)]
		src[len(src)-1] = 0
	}
	copy(dst, src)
}

func makeIntResource(id uintptr) uintptr { return id }

func hInstance() uintptr {
	h, _, _ := pGetModuleHandleW.Call(0)
	return h
}

func messageBox(owner uintptr, text, title string, flags uint32) int {
	r, _, _ := pMessageBoxW.Call(owner, u16p(text), u16p(title), uintptr(flags|MB_SETFOREGROUND))
	return int(r)
}

func windowText(h uintptr) string {
	n, _, _ := pGetWindowTextLengthW.Call(h)
	buf := make([]uint16, n+1)
	pGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func setWindowText(h uintptr, s string) { pSetWindowTextW.Call(h, u16p(s)) }

func systemMetric(i int) int32 {
	r, _, _ := pGetSystemMetrics.Call(uintptr(i))
	return int32(r)
}

func loadIcon(id uintptr, cx, cy int32) uintptr {
	h, _, _ := pLoadImageW.Call(hInstance(), makeIntResource(id), IMAGE_ICON, uintptr(cx), uintptr(cy), 0)
	return h
}

func systemDPI() int32 {
	if pGetDpiForSystem.Find() == nil {
		if r, _, _ := pGetDpiForSystem.Call(); r != 0 {
			return int32(r)
		}
	}
	return 96
}

func shellOpen(target string) {
	pShellExecuteW.Call(0, u16p("open"), u16p(target), 0, 0, SW_SHOWNORMAL)
}
