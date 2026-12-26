package core

import (
	"archive/zip"
	"encoding/json"
	"gopkg.in/yaml.v3"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const fixture = "proxies: [{name: 示例节点, type: http, server: host.invalid, port: 443, password: 00123}]"

func TestRuleParity(t *testing.T) {
	c := Defaults()
	var cat Catalog
	if json.Unmarshal(sample, &cat) != nil {
		t.Fatal("sample")
	}
	nodes, e := c.Parse(fixture)
	if e != nil || !strings.Contains(nodes[0].Data, `"password":"00123"`) {
		t.Fatal("parse")
	}
	for i := range cat.Feeds {
		cat.Feeds[i].Nodes = nodes
	}
	p := cat.Shared
	v, e := c.Compile(cat, p)
	if e != nil {
		t.Fatal(e)
	}
	want := []string{
		"AND,((IN-NAME,pm-in-17891),(IN-PORT,17891),(SRC-IP-CIDR,127.0.0.0/8),(DOMAIN-SUFFIX,example.org)),PM·测试",
		"IN-NAME,pm-in-17891,PM·工作",
		"PROCESS-NAME,Example.exe,PM·工作",
		"AND,((IN-TYPE,TUN),(DOMAIN-SUFFIX,example.org)),PM·工作"}
	if !slices.Equal(v.Rules, want) || len(v.Warnings) == 0 || len(v.Omitted) != 3 {
		t.Fatal(v.Rules)
	}
	b, e := v.Mobile(c)
	var m struct {
		Rules   []string
		Proxies []map[string]any
	}
	if e != nil || yaml.Unmarshal(b, &m) != nil || len(m.Proxies) != 2 || m.Proxies[0]["name"] == m.Proxies[1]["name"] || !slices.Equal(m.Rules, []string{"DOMAIN-SUFFIX,example.org,PM·工作"}) {
		t.Fatal("mobile")
	}
	for _, x := range []string{"listeners", "IN-NAME", "IN-TYPE", "PROCESS-NAME", ".exe", "disabled.example.org"} {
		if strings.Contains(string(b), x) {
			t.Fatal(x)
		}
	}
	for _, port := range []int{7897} {
		p.Ports[0].Port = port
		p.Rules[0].Port = port
		if _, e = c.Compile(cat, p); e == nil {
			t.Fatal(port)
		}
	}
}
func TestApplyCommitsOneRevision(t *testing.T) {
	p, _ := Resolve(t.TempDir(), false)
	s := Open(p, Defaults())
	defer s.Close()
	if _, err := s.Command(Request{Op: "initialize"}); err != nil {
		t.Fatal(err)
	}
	preview, err := s.Command(Request{Op: "preview", Kind: "file", Name: "test", Enabled: true, Source: fixture})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Command(Request{Op: "saveFeed", Node: preview.(Result)["hash"].(string)}); err != nil {
		t.Fatal(err)
	}
	q := Request{Op: "shared-apply", Revision: s.cat.Revision, Plan: &Plan{
		Groups: []Group{{Name: "组", Feed: s.cat.Feeds[0].ID, Node: "示例节点"}},
	}}
	if _, _, err = s.ValidateDraft(q); err != nil {
		t.Fatal(err)
	}
	if s.cat.Shared != nil || s.cat.Revision != q.Revision {
		t.Fatal("validation persisted a draft")
	}
	if err = s.CommitInstall(q.Revision, q.Plan, &Installation{}); err != nil {
		t.Fatal(err)
	}
	if s.cat.Revision != q.Revision+1 || s.cat.Shared != q.Plan {
		t.Fatal("expected one commit")
	}
	if _, _, err = s.ValidateDraft(q); err != stale {
		t.Fatal("old revision accepted")
	}
}

func TestCatalogLifecycle(t *testing.T) {
	c := Defaults()
	p, _ := Resolve(t.TempDir(), false)
	s := Open(p, c)
	defer s.Close()
	if s.State()["fresh"] != true {
		t.Fatal("not fresh")
	}
	do := func(q Request) any {
		t.Helper()
		r, e := s.Command(q)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	do(Request{Op: "initialize"})
	r := do(Request{Op: "preview", Kind: "file", Name: "test", Enabled: true, Source: fixture}).(Result)
	q := Request{Op: "saveFeed", Node: r["hash"].(string)}
	do(q)
	if _, e := s.Command(q); e == nil {
		t.Fatal("stale revision")
	}
	if strings.Contains(string(s.List()), "00123") {
		t.Fatal("UI received raw node")
	}
	f := s.cat.Feeds[0]
	plan := &Plan{Groups: []Group{{Name: "组", Feed: f.ID, Node: "示例节点"}}, Ports: []Port{}, Rules: []Rule{}, Apps: []App{}}
	v := do(Request{Op: "shared-preview", Plan: plan, Revision: 1}).(*Preview)
	do(Request{Op: "shared-save", Plan: plan, Source: v.Token, Revision: 1})
	if _, e := s.Command(Request{Op: "removeFeed", Revision: 2, ID: f.ID}); e == nil {
		t.Fatal("dangling reference")
	}
	s.Close()
	s = Open(p, c)
	defer s.Close()
	if s.cat.Revision != 2 || s.cat.Shared == nil {
		t.Fatal("restart")
	}
	b, e := s.Export(Request{Op: "export", Revision: 2})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Command(Request{Op: "restore", Revision: 2, Source: "not-json", Replace: false}); e == nil || s.cat.Revision != 2 {
		t.Fatal("invalid json accepted")
	}
	restore := Request{Op: "restore", Revision: 2, Source: string(b), Replace: false}
	do(restore)
	if len(s.cat.Feeds) != 2 || s.cat.Imported.Groups[0].Feed == f.ID || s.cat.Shared.Groups[0].Feed != f.ID {
		t.Fatal("remap")
	}
}
func TestGuardrails(t *testing.T) {
	c := Defaults()
	p := Profile{Root: t.TempDir()}
	if e := os.WriteFile(filepath.Join(p.Root, "existing"), []byte("test"), 0600); e != nil {
		t.Fatal(e)
	}
	s := Open(p, c)
	defer s.Close()
	if _, e := s.Command(Request{Op: "initialize"}); e == nil {
		t.Fatal("unknown directory")
	}
	if _, e := os.Stat(filepath.Join(p.Root, "catalog.json")); !os.IsNotExist(e) {
		t.Fatal("created db")
	}
	for _, raw := range []string{"proxies: [&x {}, *x]", "proxies: []", strings.Repeat("x", c.Feed.MaxBytes+1)} {
		if _, e := c.Parse(raw); e == nil {
			t.Fatal("invalid yaml accepted")
		}
	}
	file := filepath.Join(t.TempDir(), "config.yaml")
	if os.WriteFile(file, []byte("server: {port: 1234}\nstorage: {dataDir: private-marker}\nsecurity: {readOnly: true}"), 0600) != nil {
		t.Fatal("config")
	}
	x, e := LoadConfig(file)
	if e != nil || !x.Security.ReadOnly || len(x.Ignored) != 2 || strings.Contains(x.Report(), "private-marker") {
		t.Fatal("config isolation")
	}
}

// Plain JSON backup fixture with no password or encryption.
func TestPlainJSONTransfer(t *testing.T) {
	const pack = `{"feeds":[{"id":"a","name":"测试订阅","kind":"file","enabled":true,"nodes":[{"name":"N1","type":"http","json":"{\"name\":\"N1\",\"type\":\"http\",\"server\":\"host.invalid\",\"port\":443}"}]}],"shared":{"groups":[{"name":"工作","feed":"a","node":"N1"}],"ports":[],"rules":[],"apps":[]},"instances":[]}`
	cat, e := Defaults().restore(Catalog{}, "\ufeff"+pack, false)
	if e != nil || len(cat.Feeds) != 1 || cat.Shared != nil || cat.Imported == nil || cat.Imported.Groups[0].Feed != cat.Feeds[0].ID || cat.Feeds[0].ID == "a" {
		t.Fatal("plain json draft", e)
	}
}

func TestPreserveNestedFields(t *testing.T) {
	c := Defaults()
	nodes, e := c.Parse("proxies: [{name: test, type: http, port: '00443', server: example.invalid, tls: 'true', ws-opts: {headers: {X-Test: 00100}}}]")
	if e != nil || !strings.Contains(nodes[0].Data, `"X-Test":"00100"`) || !strings.Contains(nodes[0].Data, `"tls":true`) || !strings.Contains(nodes[0].Data, `"port":443`) {
		t.Fatal("unexpected field conversion", e)
	}
}
func TestNoMutationOnInvalidTransfer(t *testing.T) {
	c := Defaults()
	for _, cat := range []Catalog{
		{Feeds: []Feed{}, Instances: []json.RawMessage{}, Shared: &Plan{Groups: []Group{{Name: "test", Feed: "absent"}}, Ports: []Port{}, Rules: []Rule{}}},
	} {
		b, e := c.seal(cat, "")
		if e != nil {
			t.Fatal(e)
		}
		old := Catalog{Revision: 7, Feeds: []Feed{{ID: "original"}}}
		next, e := c.restore(old, string(b), false)
		if e == nil || next.Revision != 7 || len(next.Feeds) != 1 || next.Feeds[0].ID != "original" {
			t.Fatal("accepted invalid transfer")
		}
	}
}

func TestDiagnosticsSummary(t *testing.T) {
	c := Defaults()
	c.Rules.Protect = []string{"private-marker.invalid"}
	dst := filepath.Join(t.TempDir(), "report.zip")
	if c.Diagnostics(dst) != nil || c.Diagnostics(dst) == nil {
		t.Fatal("exclusive output")
	}
	r, e := zip.OpenReader(dst)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if len(r.File) != 3 {
		t.Fatal("unexpected archive contents")
	}
	for _, file := range r.File {
		f, e := file.Open()
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(f)
		f.Close()
		if e != nil || strings.Contains(string(data), "private-marker") {
			t.Fatal("sensitive diagnostic")
		}
	}
}

func TestReplaceSyncAndDynamicEnv(t *testing.T) {
	c := Defaults()
	const pack = `{"feeds":[{"id":"f1","name":"测试订阅","kind":"file","enabled":true,"nodes":[{"name":"N1","type":"http","json":"{\"name\":\"N1\",\"type\":\"http\",\"server\":\"host.invalid\",\"port\":443}"}]}],"shared":{"groups":[{"name":"工作","feed":"f1","node":"N1"}],"ports":[],"rules":[],"apps":[]}}`
	base := Catalog{ClashHome: `C:\CustomClash`, Installed: &Installation{UID: "u1", Script: "s.js", Hash: "H"}}
	first, err := c.restore(base, pack, true)
	if err != nil || len(first.Feeds) != 1 || first.Shared == nil || first.Imported != nil || first.ClashHome != base.ClashHome || first.Installed == nil {
		t.Fatalf("first replace sync failed: %v", err)
	}
	second, err := c.restore(first, pack, true)
	if err != nil || len(second.Feeds) != 1 || second.Feeds[0].ID != "f1" {
		t.Fatalf("second replace sync duplicated feeds: len=%d err=%v", len(second.Feeds), err)
	}
	dyn := c.WithClashEnv(`C:\Override`, []int{7890, 17899}, []string{"主选择"})
	if dyn.ResolvedClashHome() != `C:\Override` || len(dyn.Desktop.External) != 2 || dyn.Reserved.Groups[0] != "主选择" {
		t.Fatalf("WithClashEnv failed: %+v", dyn.Desktop.External)
	}
	plan := &Plan{Groups: []Group{{Name: "工作", Feed: "f1", Node: "N1"}}, Ports: []Port{{Name: "固定", Port: 17897, Group: "主选择", Split: false}}, Rules: []Rule{}, Apps: []App{}}
	if _, err := dyn.Compile(second, plan); err != nil {
		t.Fatalf("dynamic external group compile failed: %v", err)
	}
}

func TestCIDRAndGeositeRules(t *testing.T) {
	c := Defaults()
	nodes, err := c.Parse(fixture)
	if err != nil {
		t.Fatal(err)
	}
	cat := Catalog{Feeds: []Feed{{ID: "f1", Name: "test", Kind: "file", Enabled: true, Nodes: nodes}}}
	p := &Plan{
		Groups: []Group{{Name: "工作", Feed: "f1", Node: "示例节点"}},
		Ports:  []Port{{Name: "入口", Port: 17891, Group: "工作", Split: true}},
		Rules: []Rule{
			{Port: 0, Kind: "IP-CIDR", Value: "1.1.1.0/24", Group: "工作", Enabled: true},
			{Port: 0, Kind: "IP-CIDR6", Value: "2001:db8::/32", Group: "工作", Enabled: true},
			{Port: 0, Kind: "GEOSITE", Value: "openai", Group: "工作", Enabled: true},
			{Port: 17891, Kind: "GEOSITE", Value: "geolocation-!cn", Group: "工作", Enabled: true},
		},
		Apps: []App{},
	}
	v, err := c.Compile(cat, p)
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	wantSub := []string{
		"AND,((IN-TYPE,TUN),(IP-CIDR,1.1.1.0/24,no-resolve)),PM·工作",
		"AND,((IN-TYPE,TUN),(IP-CIDR6,2001:db8::/32,no-resolve)),PM·工作",
		"AND,((IN-TYPE,TUN),(GEOSITE,openai)),PM·工作",
		"AND,((IN-NAME,pm-in-17891),(IN-PORT,17891),(SRC-IP-CIDR,127.0.0.0/8),(GEOSITE,geolocation-!cn)),PM·工作",
	}
	for _, w := range wantSub {
		if !slices.Contains(v.Rules, w) {
			t.Fatalf("missing rule %q in %v", w, v.Rules)
		}
	}
	mb, err := v.Mobile(c)
	if err != nil {
		t.Fatalf("mobile export failed: %v", err)
	}
	ms := string(mb)
	for _, w := range []string{"IP-CIDR,1.1.1.0/24,PM·工作,no-resolve", "IP-CIDR6,2001:db8::/32,PM·工作,no-resolve", "GEOSITE,openai,PM·工作"} {
		if !strings.Contains(ms, w) {
			t.Fatalf("missing mobile rule %q in:\n%s", w, ms)
		}
	}
	// Reject invalid CIDR and IPv4 marked as IP-CIDR6 and bad GEOSITE.
	for _, bad := range []Rule{
		{Port: 0, Kind: "IP-CIDR", Value: "not-a-cidr", Group: "工作", Enabled: true},
		{Port: 0, Kind: "IP-CIDR6", Value: "1.1.1.0/24", Group: "工作", Enabled: true},
		{Port: 0, Kind: "GEOSITE", Value: "bad name", Group: "工作", Enabled: true},
	} {
		bp := *p
		bp.Rules = []Rule{bad}
		if _, err := c.Compile(cat, &bp); err == nil {
			t.Fatalf("expected error for invalid rule %+v", bad)
		}
	}
}