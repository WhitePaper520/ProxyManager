package clash

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"proxymanager/internal/core"
)

type fakeCtrl struct {
	pid        int
	reloadErr  error
	reloaded   []string
	groups     map[string]string
	selectErr  error
	selected   map[string]string
}

func (f *fakeCtrl) Connections(context.Context) ([]ConnectionInfo, error) { return nil, nil }
func (f *fakeCtrl) CloseConnection(context.Context, string) error         { return nil }
func (f *fakeCtrl) Inspect() Environment                               { return Environment{} }
func (f *fakeCtrl) MainPID() (int, error)                              { return f.pid, nil }
func (f *fakeCtrl) Status() Status                                     { return Status{Online: f.pid > 0, PID: f.pid, Mode: "rule"} }
func (f *fakeCtrl) ActiveGroups(context.Context) (map[string]string, error) { return f.groups, nil }
func (f *fakeCtrl) SelectGroup(_ context.Context, t, a string) error {
	if f.selectErr != nil {
		return f.selectErr
	}
	if f.selected == nil {
		f.selected = map[string]string{}
	}
	f.selected[t] = a
	f.groups[t] = a
	return nil
}
func (f *fakeCtrl) Reload(_ context.Context, y string) error {
	f.reloaded = append(f.reloaded, y)
	return f.reloadErr
}
func (f *fakeCtrl) Delay(context.Context, string, string) (int, error) { return 42, nil }
func (f *fakeCtrl) CorePath() string                                   { return "mock-mihomo" }

const baseYAML = `
mode: rule
allow-lan: false
find-process-mode: strict
mixed-port: 7897
proxies: []
proxy-groups:
  - name: 自动故障转移
    type: select
    proxies: [DIRECT]
rules:
  - MATCH,DIRECT
`

func TestIsBlankStubAndCustomReject(t *testing.T) {
	stub := []byte("function main(config) { return config; }\n")
	if !IsBlankStub(stub) {
		t.Fatal("expected blank stub")
	}
	custom := []byte("function main(config) { config.mode = 'global'; return config; }")
	if IsBlankStub(custom) {
		t.Fatal("custom script must not be treated as blank stub")
	}
}

func TestRenderYAMLAndConflicts(t *testing.T) {
	cfg := core.Defaults()
	patch := &core.PatchSet{
		Nodes:     []map[string]any{{"name": "PM·工作·N1", "type": "http", "server": "example.invalid", "port": 8080}},
		Groups:    []map[string]any{{"name": "PM·工作", "type": "select", "proxies": []string{"PM·工作·N1"}}},
		Listeners: []map[string]any{{"name": "pm-in-17891", "type": "mixed", "listen": "127.0.0.1", "port": 17891}},
		Rules:     []string{"PROCESS-NAME,App.exe,PM·工作", "IN-NAME,pm-in-17891,PM·工作"},
	}
	out, err := RenderYAML(baseYAML, patch, nil, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "pm-in-17891") || !strings.Contains(out, "PROCESS-NAME,App.exe,PM·工作") {
		t.Fatalf("missing managed rules: %s", out)
	}
	// Port conflict with mixed-port 7897
	badPatch := *patch
	badPatch.Listeners = []map[string]any{{"name": "pm-in-7897", "type": "mixed", "listen": "127.0.0.1", "port": 7897}}
	if _, err := RenderYAML(baseYAML, &badPatch, nil, cfg); err == nil {
		t.Fatal("expected port conflict error")
	}
}

func TestApplyRollbackAndRevert(t *testing.T) {
	tmp := t.TempDir()
	scriptPath := filepath.Join(tmp, "s1.js")
	stub := []byte("function main(config) { return config; }\n")
	if err := os.WriteFile(scriptPath, stub, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := core.Defaults()
	plan := &core.Plan{
		Groups: []core.Group{{Name: "工作", Feed: "f1", Node: "N1"}},
		Ports:  []core.Port{{Name: "入口", Port: 17891, Group: "工作", Split: true}},
	}
	patch := &core.PatchSet{
		Nodes:     []map[string]any{{"name": "PM·工作·N1", "type": "http"}},
		Groups:    []map[string]any{{"name": "PM·工作", "type": "select", "proxies": []string{"PM·工作·N1"}}},
		Listeners: []map[string]any{{"name": "pm-in-17891", "type": "mixed", "listen": "127.0.0.1", "port": 17891}},
		Rules:     []string{"IN-NAME,pm-in-17891,PM·工作"},
	}
	files := &SharedFiles{UID: "u1", ScriptPath: scriptPath, ScriptBytes: stub, RuntimeYAML: baseYAML, CorePath: "mock"}

	// 1. Reload failure triggers automatic script rollback
	failCtrl := &fakeCtrl{pid: 100, reloadErr: errors.New("reload boom"), groups: map[string]string{}}
	_, err := ApplyOrRevert(context.Background(), cfg, ApplyDeps{
		Ctrl:      failCtrl,
		Listeners: func() (map[int]int, error) { return map[int]int{}, nil },
		BackupDir: filepath.Join(tmp, "bak"),
	}, files, nil, nil, plan, patch, false)
	if err == nil || !strings.Contains(err.Error(), "已同步回滚原脚本") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	got, _ := os.ReadFile(scriptPath)
	if string(got) != string(stub) {
		t.Fatalf("script was not rolled back: %s", got)
	}

	// 2. Successful apply
	okCtrl := &fakeCtrl{pid: 100, groups: map[string]string{"PM·工作": "PM·工作·N1"}}
	inst, err := ApplyOrRevert(context.Background(), cfg, ApplyDeps{
		Ctrl:      okCtrl,
		Listeners: func() (map[int]int, error) { return map[int]int{17891: 100}, nil },
		BackupDir: filepath.Join(tmp, "bak"),
	}, files, nil, nil, plan, patch, false)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	applied, _ := os.ReadFile(scriptPath)
	if !strings.Contains(string(applied), "Managed by ProxyManager") {
		t.Fatal("expected managed script written")
	}

	// 3. Revert restores original stub
	files.ScriptBytes = applied
	if _, err := ApplyOrRevert(context.Background(), cfg, ApplyDeps{
		Ctrl:      okCtrl,
		BackupDir: filepath.Join(tmp, "bak"),
	}, files, inst, plan, nil, nil, true); err != nil {
		t.Fatalf("revert failed: %v", err)
	}
	restored, _ := os.ReadFile(scriptPath)
	if string(restored) != string(stub) {
		t.Fatalf("expected original stub restored, got %s", restored)
	}
}

func TestWriteScriptRejectsExternalModification(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "s.js")
	_ = os.WriteFile(p, []byte("external"), 0600)
	if _, err := WriteScriptVerified(p, []byte("before"), []byte("after"), filepath.Join(tmp, "bak")); err == nil {
		t.Fatal("expected external modification error")
	}
}

func TestApplyForceOverwriteAndRollback(t *testing.T) {
	tmp := t.TempDir()
	scriptPath := filepath.Join(tmp, "custom.js")
	origScript := []byte("function main(config) { config.mode = 'rule'; return config; }\n")
	if err := os.WriteFile(scriptPath, origScript, 0600); err != nil {
		t.Fatal(err)
	}
	existingYAML := `
mode: rule
allow-lan: false
find-process-mode: strict
mixed-port: 7897
proxies:
  - name: PM·旧组·OldNode
    type: http
proxy-groups:
  - name: 自动故障转移
    type: select
    proxies: [DIRECT]
  - name: PM·旧组
    type: select
    proxies: [PM·旧组·OldNode]
listeners:
  - name: pm-in-17891
    type: mixed
    listen: 127.0.0.1
    port: 17891
rules:
  - IN-NAME,pm-in-17891,PM·旧组
  - MATCH,DIRECT
`
	cfg := core.Defaults()
	plan := &core.Plan{
		Groups: []core.Group{{Name: "工作", Feed: "f1", Node: "N1"}},
		Ports:  []core.Port{{Name: "入口", Port: 17891, Group: "工作", Split: true}},
	}
	patch := &core.PatchSet{
		Nodes:     []map[string]any{{"name": "PM·工作·N1", "type": "http"}},
		Groups:    []map[string]any{{"name": "PM·工作", "type": "select", "proxies": []string{"PM·工作·N1"}}},
		Listeners: []map[string]any{{"name": "pm-in-17891", "type": "mixed", "listen": "127.0.0.1", "port": 17891}},
		Rules:     []string{"IN-NAME,pm-in-17891,PM·工作"},
	}
	files := &SharedFiles{UID: "u1", ScriptPath: scriptPath, ScriptBytes: origScript, RuntimeYAML: existingYAML, CorePath: "mock"}
	ctrl := &fakeCtrl{pid: 100, groups: map[string]string{"PM·工作": "PM·工作·N1"}}

	// Default (Force=false) must refuse non-blank script.
	if _, err := ApplyOrRevert(context.Background(), cfg, ApplyDeps{
		Ctrl:      ctrl,
		Listeners: func() (map[int]int, error) { return map[int]int{17891: 100}, nil },
		BackupDir: filepath.Join(tmp, "bak"),
	}, files, nil, nil, plan, patch, false); err == nil || !strings.Contains(err.Error(), "检测到非空白扩展脚本") {
		t.Fatalf("expected non-blank reject, got %v", err)
	}

	// Explicit Force=true backs up original script, strips old managed entries, and applies.
	inst, err := ApplyOrRevert(context.Background(), cfg, ApplyDeps{
		Ctrl:      ctrl,
		Listeners: func() (map[int]int, error) { return map[int]int{17891: 100}, nil },
		BackupDir: filepath.Join(tmp, "bak"),
		Force:     true,
	}, files, nil, nil, plan, patch, false)
	if err != nil {
		t.Fatalf("force apply failed: %v", err)
	}
	if string(inst.Original) != string(origScript) {
		t.Fatal("expected original script saved for rollback")
	}
	if len(ctrl.reloaded) != 1 || strings.Contains(ctrl.reloaded[0], "PM·旧组") {
		t.Fatalf("expected old managed entries stripped during force apply, got: %v", ctrl.reloaded)
	}
	applied, _ := os.ReadFile(scriptPath)
	if !strings.Contains(string(applied), "Managed by ProxyManager") {
		t.Fatal("expected managed script written")
	}

	files.ScriptBytes = applied
	if _, err := ApplyOrRevert(context.Background(), cfg, ApplyDeps{
		Ctrl:      ctrl,
		BackupDir: filepath.Join(tmp, "bak"),
	}, files, inst, plan, nil, nil, true); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	restored, _ := os.ReadFile(scriptPath)
	if string(restored) != string(origScript) {
		t.Fatalf("expected original script restored, got %s", restored)
	}
}

func TestInspectRuntimeYAML(t *testing.T) {
	cfg := core.Defaults()
	src := `
mixed-port: 7890
listeners:
  - name: pm-in-17891
    port: 17891
  - name: custom-in
    port: 7895
proxy-groups:
  - name: 主选择
    type: select
  - name: PM·工作
    type: select
`
	env := InspectRuntimeYAML(src, cfg)
	if len(env.ExternalPorts) != 2 || env.ExternalPorts[0] != 7890 || env.ExternalPorts[1] != 7895 {
		t.Fatalf("unexpected external ports: %v", env.ExternalPorts)
	}
	if len(env.Groups) != 1 || env.Groups[0] != "主选择" {
		t.Fatalf("unexpected external groups: %v", env.Groups)
	}
}

func TestParseConnectionsAndBatchDelay(t *testing.T) {
	raw := []byte(`{"connections":[{"id":"c1","upload":100,"download":200,"start":"2026-12-25T00:00:00Z","chains":["N1","PM·工作"],"rule":"DOMAIN-SUFFIX","rulePayload":"example.com","metadata":{"host":"api.example.com","destinationIP":"1.2.3.4","process":"Code.exe","inboundName":"pm-in-17891","inboundPort":"17891","type":"mixed"}}]}`)
	conns, err := ParseConnectionsJSON(raw)
	if err != nil || len(conns) != 1 || conns[0].Host != "api.example.com" || conns[0].Port != 17891 || conns[0].Process != "Code.exe" {
		t.Fatalf("unexpected connections: %+v err=%v", conns, err)
	}
	ctrl := &fakeCtrl{pid: 100}
	items := BatchDelay(context.Background(), ctrl, []DelayItem{{Alias: "a1", Node: "N1"}, {Alias: "a2", Node: "N2"}}, "https://www.gstatic.com/generate_204")
	if len(items) != 2 || !items[0].OK || items[0].Delay != 42 || !items[1].OK {
		t.Fatalf("unexpected batch delay results: %+v", items)
	}
}

func TestLegacyGlobalRules(t *testing.T) {
	plan := &core.Plan{
		Groups: []core.Group{{Name: "工作"}},
		Apps:   []core.App{{Group: "工作", Process: "app.exe"}},
		Rules: []core.Rule{
			{Group: "工作", Kind: "DOMAIN", Value: "off.example"},
			{Group: "工作", Kind: "DOMAIN", Value: "port.example", Port: 17891},
		},
	}
	old := []string{"PROCESS-NAME,app.exe,SM·工作", "AND,((IN-TYPE,TUN),(DOMAIN,off.example)),SM·工作"}
	keep := []string{"PROCESS-NAME,other.exe,SM·工作", "PROCESS-NAME,app.exe,SM·其他", "AND,((IN-TYPE,TUN),(DOMAIN,port.example)),SM·工作", "IN-NAME,custom,SM·工作"}
	input := strings.Replace(baseYAML, "  - MATCH", "  - "+strings.Join(append(old, keep...), "\n  - ")+"\n  - MATCH", 1)
	out, err := RenderYAML(input, &core.PatchSet{}, plan, core.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range old {
		if strings.Contains(out, rule) {
			t.Fatalf("disabled rule survived: %s", rule)
		}
	}
	for _, rule := range keep {
		if !strings.Contains(out, rule) {
			t.Fatalf("unrelated rule removed: %s", rule)
		}
	}
}
