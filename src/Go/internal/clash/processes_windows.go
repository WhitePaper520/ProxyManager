//go:build windows

package clash

import (
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProcessInfo represents a deduplicated running executable and its instance count.
type ProcessInfo struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

var ignoredProcesses = map[string]bool{
	"system idle process": true,
	"system":              true,
	"registry":            true,
	"memory compression":  true,
	"smss.exe":            true,
	"csrss.exe":           true,
	"wininit.exe":         true,
	"services.exe":        true,
	"lsass.exe":           true,
	"svchost.exe":         true,
	"dwm.exe":             true,
	"fontdrvhost.exe":     true,
	"winlogon.exe":        true,
	"conhost.exe":         true,
}

// ListRunningProcesses returns deduplicated running .exe processes excluding noisy system processes.
func ListRunningProcesses() ([]ProcessInfo, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil, err
	}

	counts := map[string]*ProcessInfo{}
	for {
		name := strings.TrimSpace(windows.UTF16ToString(entry.ExeFile[:]))
		low := strings.ToLower(name)
		if name != "" && strings.HasSuffix(low, ".exe") && !ignoredProcesses[low] {
			if info, ok := counts[low]; ok {
				info.Count++
			} else {
				counts[low] = &ProcessInfo{Name: name, Count: 1}
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	out := make([]ProcessInfo, 0, len(counts))
	for _, v := range counts {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}