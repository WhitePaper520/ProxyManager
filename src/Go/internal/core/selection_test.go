package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadSelection(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name, body, want string
		pack             bool
	}{
		{"test.JSON", "sample", "sample", true},
		{"test.pm.json", "abc", "", false},
		{"test.YML", "\ufeffab", "ab", false},
		{"test.yaml", "12345", "12345", false},
		{"large.yaml", "123456", "", false},
		{"empty.yaml", " ", "", false},
		{"broken.yaml", "\xff", "", false},
		{"wrong.yaml", "abc", "", true},
	} {
		path := filepath.Join(dir, tc.name)
		if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := ReadSelection(path, tc.pack, 5)
		if tc.want == "" {
			if err == nil || strings.Contains(err.Error(), dir) {
				t.Fatal(tc.name)
			}
		} else if err != nil || got["name"] != tc.name || got["text"] != tc.want {
			t.Fatal(tc.name, err)
		}
	}
	if _, err := ReadSelection(dir+"/missing.pm.json", true, 5); err == nil {
		t.Fatal("missing file")
	}
}
