//go:build !windows

package clash

// Listeners returns an empty map on non-Windows platforms.
func Listeners() (map[int]int, error) { return map[int]int{}, nil }
