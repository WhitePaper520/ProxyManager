package core

import (
	_ "embed"
	"encoding/json"
	"errors"
	"path/filepath"
)

type Profile struct {
	Demo   bool
	Root   string
	LockID string
}

// Resolve names only. M1 must not open, create or migrate any catalogue.
func Resolve(base string, demo bool) (Profile, error) {
	if !filepath.IsAbs(base) {
		return Profile{}, errors.New("无法确定本机用户目录")
	}
	name, id := "desktop", "4a3d9b34-11cb-42bf-bdda-2bea78df0c51"
	if demo {
		name, id = "desktop-demo", "1504ee05-c318-4054-af58-f50af4b3e8a8"
	}
	return Profile{demo, filepath.Join(base, "ProxyManager", name), id}, nil
}

//go:embed sample.json
var sample json.RawMessage

func (p Profile) State() map[string]any {
	return map[string]any{
		"demo": p.Demo, "ready": true, "readOnly": true, "fresh": false,
		"root": p.Root, "core": map[string]any{"online": false},
		"history": []string{}, "presets": []string{},
		"reserved": map[string]any{"ports": []int{7897}, "targets": []string{}},
	}
}

func (p Profile) List() json.RawMessage {
	if p.Demo {
		return sample
	}
	return json.RawMessage(`{"demo":false,"revision":0,"feeds":[],"snapshots":[],"installed":false,"templates":[],"locals":{},"shared":null,"imported":null}`)
}
