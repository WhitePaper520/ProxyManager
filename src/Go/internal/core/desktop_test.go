package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestProfileIsolation(t *testing.T) {
	base := t.TempDir()
	seen := map[string]bool{}
	for demo, folder := range map[bool]string{true: "desktop-demo", false: "desktop"} {
		p, err := Resolve(base, demo)
		if err != nil || p.Root != filepath.Join(base, "ProxyManager", folder) || seen[p.LockID] || p.LockID == "" {
			t.Fatal("profile collision", p, err)
		}
		seen[p.LockID] = true
		for range 20 {
			state := p.State()
			if state["demo"] != demo || state["readOnly"] != true {
				t.Fatal("bad state")
			}
			var result struct {
				Demo, Installed bool
				Feeds           []struct {
					ID    string
					Nodes []struct{ Name string }
				}
				Shared *struct {
					Rules []struct {
						Enabled bool
						Port    int
					}
					Apps []struct{ Process string }
				}
			}
			if err := json.Unmarshal(p.List(), &result); err != nil || result.Demo != demo || result.Installed {
				t.Fatal("invalid list", err)
			}
			if !demo && (len(result.Feeds) != 0 || result.Shared != nil) {
				t.Fatal("demo data in live")
			}
			if demo && (len(result.Feeds) != 2 || result.Feeds[0].ID == result.Feeds[1].ID || result.Feeds[0].Nodes[0].Name != result.Feeds[1].Nodes[0].Name || result.Shared == nil || len(result.Shared.Apps) != 1 || len(result.Shared.Rules) != 3 || result.Shared.Rules[2].Enabled || result.Shared.Rules[1].Port != 0) {
				t.Fatal("incomplete sample")
			}
		}
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatal("unexpected disk access")
	}
	if _, err := Resolve("", false); err == nil {
		t.Fatal("missing local app data accepted")
	}
}
