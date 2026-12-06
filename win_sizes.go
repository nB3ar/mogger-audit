//go:build windows && amd64

package main

import "unsafe"

// Compile-time checks: each Win32 struct must have the size Windows expects on x64.
// A mismatch makes one of these array lengths negative and the build fails.
const (
	_ = uint(unsafe.Sizeof(NOTIFYICONDATAW{}) - 976)
	_ = uint(976 - unsafe.Sizeof(NOTIFYICONDATAW{}))
	_ = uint(unsafe.Sizeof(WNDCLASSEXW{}) - 80)
	_ = uint(80 - unsafe.Sizeof(WNDCLASSEXW{}))
	_ = uint(unsafe.Sizeof(MSG{}) - 48)
	_ = uint(48 - unsafe.Sizeof(MSG{}))
	_ = uint(unsafe.Sizeof(BROWSEINFOW{}) - 64)
	_ = uint(64 - unsafe.Sizeof(BROWSEINFOW{}))
	_ = uint(unsafe.Sizeof(OPENFILENAMEW{}) - 152)
	_ = uint(152 - unsafe.Sizeof(OPENFILENAMEW{}))
	_ = uint(unsafe.Sizeof(DATA_BLOB{}) - 16)
	_ = uint(16 - unsafe.Sizeof(DATA_BLOB{}))
	_ = uint(unsafe.Sizeof(PAINTSTRUCT{}) - 72)
	_ = uint(72 - unsafe.Sizeof(PAINTSTRUCT{}))
	_ = uint(unsafe.Sizeof(processEntry32{}) - 568)
	_ = uint(568 - unsafe.Sizeof(processEntry32{}))
	_ = uint(unsafe.Sizeof(MEASUREITEMSTRUCT{}) - 32)
	_ = uint(32 - unsafe.Sizeof(MEASUREITEMSTRUCT{}))
	_ = uint(unsafe.Sizeof(DRAWITEMSTRUCT{}) - 64)
	_ = uint(64 - unsafe.Sizeof(DRAWITEMSTRUCT{}))
	_ = uint(unsafe.Sizeof(BITMAP{}) - 32)
	_ = uint(32 - unsafe.Sizeof(BITMAP{}))
)
