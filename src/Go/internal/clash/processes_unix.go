//go:build !windows

package clash

// ProcessInfo represents a deduplicated running executable and its instance count.
type ProcessInfo struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ListRunningProcesses returns an empty list on non-Windows platforms.
func ListRunningProcesses() ([]ProcessInfo, error) {
	return []ProcessInfo{}, nil
}