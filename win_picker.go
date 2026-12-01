//go:build windows

// The standard Windows folder picker (IFileOpenDialog in folder mode): the dialog File
// Explorer and most apps use, with the address bar, Quick access and This PC. Called
// through its COM interface table with the standard library only.
package main

import (
	"syscall"
	"unsafe"
)

var (
	pCoCreateInstance            = ole32.NewProc("CoCreateInstance")
	pSHCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")

	clsidFileOpenDialog = GUID{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog  = GUID{0xD57C7288, 0xD4AD, 0x4768, [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidIShellItem       = GUID{0x43826D1E, 0xE718, 0x42EE, [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

// Slots in the interface tables (IUnknown, IModalWindow, IFileDialog, IShellItem).
const (
	vRelease          = 2
	vShow             = 3
	vSetOptions       = 9
	vGetOptions       = 10
	vSetFolder        = 12
	vSetTitle         = 17
	vSetOkButtonLabel = 18
	vGetResult        = 20
	vGetDisplayName   = 5 // IShellItem

	fosNoChangeDir     = 0x00000008
	fosPickFolders     = 0x00000020
	fosForceFileSystem = 0x00000040
	fosPathMustExist   = 0x00000800
	sigdnFileSysPath   = 0x80058000
	clsctxInprocServer = 0x1
)

func comCall(obj uintptr, slot int, args ...uintptr) uint32 {
	table := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(table + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return uint32(r)
}

func utf16At(p uintptr) string {
	if p == 0 {
		return ""
	}
	n := 0
	for *(*uint16)(unsafe.Pointer(p + uintptr(n)*2)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(p)), n))
}

// pickFolderModern shows the standard folder picker, opening at start. ok is false when
// Windows can't show it (very old systems), so the caller can fall back.
func pickFolderModern(owner uintptr, title, start string) (path string, ok bool) {
	var dlg uintptr
	if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)), uintptr(unsafe.Pointer(&dlg))); uint32(hr) != 0 || dlg == 0 {
		return "", false
	}
	defer comCall(dlg, vRelease)
	var opts uint32
	comCall(dlg, vGetOptions, uintptr(unsafe.Pointer(&opts)))
	comCall(dlg, vSetOptions, uintptr(opts|fosPickFolders|fosForceFileSystem|fosPathMustExist|fosNoChangeDir))
	comCall(dlg, vSetTitle, u16p(title))
	comCall(dlg, vSetOkButtonLabel, u16p("Use this folder"))
	if start != "" && pSHCreateItemFromParsingName.Find() == nil {
		var item uintptr
		if hr, _, _ := pSHCreateItemFromParsingName.Call(u16p(start), 0, uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&item))); uint32(hr) == 0 && item != 0 {
			comCall(dlg, vSetFolder, item)
			comCall(item, vRelease)
		}
	}
	if comCall(dlg, vShow, owner) != 0 {
		return "", true // cancelled
	}
	var result uintptr
	if comCall(dlg, vGetResult, uintptr(unsafe.Pointer(&result))) != 0 || result == 0 {
		return "", true
	}
	defer comCall(result, vRelease)
	var name uintptr
	if comCall(result, vGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))) != 0 || name == 0 {
		return "", true
	}
	defer pCoTaskMemFree.Call(name)
	return utf16At(name), true
}

// chooseFolder shows the standard picker, or the older one where it isn't available.
func chooseFolder(owner uintptr, title, start string) string {
	if p, ok := pickFolderModern(owner, title, start); ok {
		return p
	}
	return pickFolder(owner, title)
}
