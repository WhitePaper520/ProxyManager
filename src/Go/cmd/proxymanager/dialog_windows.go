//go:build windows

package main

import (
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	comdlg32             = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileNameW = comdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileNameW = comdlg32.NewProc("GetSaveFileNameW")
	procCommDlgExtended  = comdlg32.NewProc("CommDlgExtendedError")
)

const (
	ofnOverwritePrompt = 0x00000002
	ofnNoChangeDir     = 0x00000008
	ofnPathMustExist   = 0x00000800
	ofnFileMustExist   = 0x00001000
	ofnExplorer        = 0x00080000
)

type openFileNameW struct {
	lStructSize       uint32
	_                 uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	_                 uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	_                 uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

func buildFilterUTF16(title, pattern string) []uint16 {
	p := strings.TrimSpace(pattern)
	if p == "" {
		p = "*.*"
	}
	t := strings.TrimSpace(title)
	if t == "" {
		t = "选择文件"
	}
	raw := t + "\x00" + p + "\x00所有文件 (*.*)\x00*.*\x00\x00"
	return utf16.Encode([]rune(raw))
}

// openNativeFileDialog opens a standard Win32 common file dialog without
// binding the Wails main HWND as owner (hwndOwner = 0), preventing both
// hiding the main window and WebView2 MoveFocus issues on reactivation.
func openNativeFileDialog(title, pattern, initial string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	buf := make([]uint16, 4096)
	if initial != "" {
		initU16 := utf16.Encode([]rune(initial))
		if len(initU16) >= len(buf) {
			initU16 = initU16[:len(buf)-1]
		}
		copy(buf, initU16)
	}

	filter := buildFilterUTF16(title, pattern)
	titleU16, _ := syscall.UTF16PtrFromString(title)

	ofn := openFileNameW{
		lStructSize:  uint32(unsafe.Sizeof(openFileNameW{})),
		hwndOwner:    0,
		lpstrFilter:  &filter[0],
		nFilterIndex: 1,
		lpstrFile:    &buf[0],
		nMaxFile:     uint32(len(buf)),
		lpstrTitle:   titleU16,
		flags:        ofnExplorer | ofnNoChangeDir | ofnPathMustExist,
	}

	var r uintptr
	if initial == "" {
		ofn.flags |= ofnFileMustExist
		r, _, _ = procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	} else {
		ofn.flags |= ofnOverwritePrompt
		r, _, _ = procGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	}
	if r == 0 {
		if code, _, _ := procCommDlgExtended.Call(); code != 0 {
			return "", syscall.Errno(code)
		}
		return "", nil
	}
	return syscall.UTF16ToString(buf), nil
}