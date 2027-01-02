//go:build windows

package main

import (
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// ---------------------------------------------------------------------------
// The token: encrypted with Windows' per-user protection (DPAPI). Only this
// Windows account on this PC can read it back.
// ---------------------------------------------------------------------------

const cryptprotectUIForbidden = 0x1

var tokenEntropy = []byte("MoggerAudit token v2")

func blob(b []byte) *DATA_BLOB {
	if len(b) == 0 {
		return &DATA_BLOB{}
	}
	return &DATA_BLOB{Size: uint32(len(b)), Data: &b[0]}
}

func protectToken(token string) (string, error) {
	in, ent := []byte(token), append([]byte{}, tokenEntropy...)
	var out DATA_BLOB
	r, _, err := pCryptProtectData.Call(uintptr(unsafe.Pointer(blob(in))), u16p("Mogger Audit API token"),
		uintptr(unsafe.Pointer(blob(ent))), 0, 0, cryptprotectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return "", err
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	return base64.StdEncoding.EncodeToString(unsafe.Slice(out.Data, out.Size)), nil
}

func unprotectToken(saved string) (string, error) {
	in, err := base64.StdEncoding.DecodeString(saved)
	if err != nil || len(in) == 0 {
		return "", errors.New("the saved token can't be read; open Settings and enter it again")
	}
	ent := append([]byte{}, tokenEntropy...)
	var out DATA_BLOB
	r, _, _ := pCryptUnprotectData.Call(uintptr(unsafe.Pointer(blob(in))), 0, uintptr(unsafe.Pointer(blob(ent))),
		0, 0, cryptprotectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return "", errors.New("the saved token belongs to another Windows account or PC; open Settings and enter it again")
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	return string(unsafe.Slice(out.Data, out.Size)), nil
}

// ---------------------------------------------------------------------------
// Where it lives, and starting with Windows
// ---------------------------------------------------------------------------

func dataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	return filepath.Join(base, AppID)
}

func installedExe() string { return filepath.Join(dataDir(), AppID+".exe") }

func currentExe() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\MoggerAudit`

func regOpen(root uintptr, path string, access uint32) (uintptr, error) {
	var h uintptr
	r, _, _ := pRegOpenKeyExW.Call(root, u16p(path), 0, uintptr(access), uintptr(unsafe.Pointer(&h)))
	if r != 0 {
		return 0, syscall.Errno(r)
	}
	return h, nil
}

func regString(root uintptr, path, name string, access uint32) string {
	h, err := regOpen(root, path, KEY_QUERY_VALUE|access)
	if err != nil {
		return ""
	}
	defer pRegCloseKey.Call(h)
	var typ, size uint32
	if r, _, _ := pRegQueryValueExW.Call(h, u16p(name), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size))); r != 0 || size == 0 {
		return ""
	}
	buf := make([]uint16, size/2+1)
	if r, _, _ := pRegQueryValueExW.Call(h, u16p(name), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func autostartOn() bool { return regString(HKEY_CURRENT_USER, runKey, AppID, 0) != "" }

func setAutostart(on bool) error {
	if !on {
		h, err := regOpen(HKEY_CURRENT_USER, runKey, KEY_SET_VALUE)
		if err == syscall.ERROR_FILE_NOT_FOUND {
			return nil
		}
		if err != nil {
			return err
		}
		defer pRegCloseKey.Call(h)
		r, _, _ := pRegDeleteValueW.Call(h, u16p(AppID))
		if r != 0 && syscall.Errno(r) != syscall.ERROR_FILE_NOT_FOUND {
			return syscall.Errno(r)
		}
		return nil
	}
	var h uintptr
	r, _, _ := pRegCreateKeyExW.Call(HKEY_CURRENT_USER, u16p(runKey), 0, 0, 0, KEY_SET_VALUE, 0, uintptr(unsafe.Pointer(&h)), 0)
	if r != 0 {
		return syscall.Errno(r)
	}
	defer pRegCloseKey.Call(h)
	return setRegString(h, AppID, `"`+installedExe()+`"`)
}

func setRegString(h uintptr, name, value string) error {
	val, err := syscall.UTF16FromString(value)
	if err != nil {
		return err
	}
	r, _, _ := pRegSetValueExW.Call(h, u16p(name), 0, REG_SZ, uintptr(unsafe.Pointer(&val[0])), uintptr(len(val)*2))
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func inInstallFolder() bool {
	return samePath(currentExe(), installedExe())
}

func registeredInstall() bool {
	return samePath(regString(HKEY_CURRENT_USER, uninstallKey, "InstallLocation", 0), dataDir())
}

// Only refresh an existing Setup registration. An automatic update must
// never register an uninstaller for a legacy installation.
func refreshInstalledVersion() error {
	if !registeredInstall() {
		return nil
	}
	h, err := regOpen(HKEY_CURRENT_USER, uninstallKey, KEY_SET_VALUE)
	if err != nil {
		return err
	}
	defer pRegCloseKey.Call(h)
	return setRegString(h, "DisplayVersion", Version)
}

func startDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008 | 0x00000200} // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	return cmd.Start()
}

// ---------------------------------------------------------------------------
// The script version, if it is still set to start with Windows
// ---------------------------------------------------------------------------

func oldScriptShortcut() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup`, "Mogger Audit Companion.lnk")
}

func oldScriptInstalled() bool {
	_, err := os.Stat(oldScriptShortcut())
	return err == nil
}

// stopOldScript removes the script's startup shortcut, so it doesn't start at the next
// sign-in. A copy running now runs until then; Mogbot ignores what it sends twice.
// Its own folder (%LOCALAPPDATA%\MoggerAuditCompanion) is left as it is.
func stopOldScript() { _ = os.Remove(oldScriptShortcut()) }

// ---------------------------------------------------------------------------
// Finding WoW
// ---------------------------------------------------------------------------

var (
	pGetLogicalDrives = kernel32.NewProc("GetLogicalDrives")
	pGetDriveTypeW    = kernel32.NewProc("GetDriveTypeW")
	pSetErrorMode     = kernel32.NewProc("SetErrorMode")
)

// fixedDrives lists local hard drives (C:\, D:\ ...), skipping network, CD and card drives,
// so the search never wakes an empty drive or asks for a disk.
func fixedDrives() []string {
	pSetErrorMode.Call(0x0001 | 0x8000) // SEM_FAILCRITICALERRORS | SEM_NOOPENFILEERRORBOX
	mask, _, _ := pGetLogicalDrives.Call()
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		if t, _, _ := pGetDriveTypeW.Call(u16p(root)); t == 3 { // DRIVE_FIXED
			out = append(out, root)
		}
	}
	return out
}

// wowRoots lists every place WoW may be installed: where Battle.net says it installed it,
// what Windows lists under installed programs, and the usual folders on every fixed drive.
func wowRoots() []string {
	var roots []string
	add := func(p string) {
		p = strings.TrimSpace(strings.Trim(p, `"`))
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if strings.HasPrefix(filepath.Base(p), "_") && strings.HasSuffix(filepath.Base(p), "_") {
			p = filepath.Dir(p) // a game folder (_retail_): look at all game folders beside it
		}
		for _, r := range roots {
			if samePath(r, p) {
				return
			}
		}
		if isDir(p) {
			roots = append(roots, p)
		}
	}
	// Battle.net's own record of what it installed, wherever that is.
	if pd := os.Getenv("ProgramData"); pd != "" {
		if data, err := os.ReadFile(filepath.Join(pd, "Battle.net", "Agent", "product.db")); err == nil {
			for _, p := range InstallPathsFromProductDB(data) {
				add(p)
			}
		}
	}
	// Blizzard's and Windows' registry entries.
	for _, view := range []uint32{KEY_WOW64_32KEY, KEY_WOW64_64KEY} {
		for _, game := range []string{"World of Warcraft", `World of Warcraft\Beta`, `World of Warcraft\PTR`} {
			add(regString(HKEY_LOCAL_MACHINE, `SOFTWARE\Blizzard Entertainment\`+game, "InstallPath", view))
			add(regString(HKEY_LOCAL_MACHINE, `SOFTWARE\Blizzard Entertainment\`+game, "GamePath", view))
		}
		for _, name := range []string{"World of Warcraft", "World of Warcraft Classic", "World of Warcraft Public Test", "Wow"} {
			add(regString(HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\`+name, "InstallLocation", view))
		}
	}
	// The usual places on every fixed drive.
	bases := []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")}
	for _, d := range fixedDrives() {
		bases = append(bases, d+`Program Files (x86)`, d+`Program Files`, d, d+`Games`, d+`Blizzard`, d+`Battle.net`,
			d+`Program Files (x86)\Battle.net`, d+`Games\Battle.net`, d+`Blizzard Games`, d+`Battle.net Games`)
	}
	for _, base := range bases {
		if base != "" {
			add(filepath.Join(base, "World of Warcraft"))
		}
	}
	return roots
}

// findWowFolders returns the game folders with a Mogger addon or its saved data.
func findWowFolders() []string { return CandidateFolders(wowRoots()) }

// ---------------------------------------------------------------------------
// Pickers
// ---------------------------------------------------------------------------

func pickFolder(owner uintptr, title string) string {
	name := make([]uint16, 260)
	bi := BROWSEINFOW{Owner: owner, DisplayName: &name[0], Title: u16(title), Flags: 0x0001 | 0x0040 | 0x0200} // RETURNONLYFSDIRS | NEWDIALOGSTYLE | NONEWFOLDERBUTTON
	pidl, _, _ := pSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer pCoTaskMemFree.Call(pidl)
	path := make([]uint16, 32768)
	if r, _, _ := pSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&path[0]))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(path)
}

func pickFile(owner uintptr, title string) string {
	file := make([]uint16, 32768)
	filter := utf16z("JSON files (*.json)", "*.json", "All files (*.*)", "*.*")
	ofn := OPENFILENAMEW{Owner: owner, Filter: &filter[0], File: &file[0], MaxFile: uint32(len(file)), Title: u16(title),
		Flags: 0x00001000 | 0x00000800 | 0x00000008} // FILEMUSTEXIST | PATHMUSTEXIST | NOCHANGEDIR
	ofn.StructSize = uint32(unsafe.Sizeof(ofn))
	if r, _, _ := pGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(file)
}

// utf16z joins strings as a double-zero-terminated list, as Win32 filters want.
func utf16z(parts ...string) []uint16 {
	var out []uint16
	for _, p := range parts {
		s, _ := syscall.UTF16FromString(p)
		out = append(out, s...)
	}
	return append(out, 0)
}

// ---------------------------------------------------------------------------
// One copy at a time
// ---------------------------------------------------------------------------

var instanceMutex uintptr

// claimSingleInstance holds a named mutex for the life of the process.
func claimSingleInstance() bool {
	h, _, err := pCreateMutexW.Call(0, 0, u16p(`Local\`+AppID))
	if h == 0 {
		return true // cannot tell; run anyway
	}
	if errno, ok := err.(syscall.Errno); ok && errno == ERROR_ALREADY_EXISTS {
		pCloseHandle.Call(h)
		return false
	}
	instanceMutex = h
	return true
}

func releaseSingleInstance() {
	if instanceMutex != 0 {
		pCloseHandle.Call(instanceMutex)
		instanceMutex = 0
	}
}

// ---------------------------------------------------------------------------
// Is World of Warcraft running?
// ---------------------------------------------------------------------------

var (
	pCreateToolhelp32Snapshot = kernel32.NewProc("CreateToolhelp32Snapshot")
	pProcess32FirstW          = kernel32.NewProc("Process32FirstW")
	pProcess32NextW           = kernel32.NewProc("Process32NextW")
)

type processEntry32 struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

// wowRunning reports whether a WoW game client (Wow.exe, WowClassic.exe and the like) runs.
func wowRunning() bool {
	const th32csSnapProcess = 0x2
	snap, _, _ := pCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return false
	}
	defer pCloseHandle.Call(snap)
	var e processEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for ok, _, _ := pProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&e))); ok != 0; ok, _, _ = pProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&e))) {
		name := strings.ToLower(syscall.UTF16ToString(e.ExeFile[:]))
		if strings.HasPrefix(name, "wow") && strings.HasSuffix(name, ".exe") {
			return true
		}
	}
	return false
}
