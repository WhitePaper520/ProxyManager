package clash

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
	"proxymanager/internal/core"
)

var blankStubRX = regexp.MustCompile(`(?s)^\s*function\s+main\s*\(\s*config\s*(?:,\s*profileName)?\s*\)\s*\{\s*return\s+config\s*;?\s*\}\s*$`)

// SHA256Hex returns the uppercase hex-encoded SHA-256 digest of b.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// IsBlankStub reports whether script is an unmodified Clash Verge blank stub.
func IsBlankStub(script []byte) bool {
	return blankStubRX.Match(script)
}


// Owned checks whether the current disk script matches the recorded installation.
func Owned(inst *core.Installation, uid, path string, script []byte) bool {
	if inst == nil {
		return true
	}
	return inst.UID == uid && inst.Script == filepath.Base(path) && inst.Hash == SHA256Hex(script)
}

// RenderScript produces the managed Clash Verge extension script for patch.
func RenderScript(patch *core.PatchSet, cfg core.Config, legacy map[string]bool) ([]byte, error) {
	raw, err := json.Marshal(patch)
	if err != nil {
		return nil, err
	}
	old, _ := json.Marshal(legacy)
	gp, _ := json.Marshal(cfg.Managed.Group)
	lp, _ := json.Marshal(cfg.Managed.Listener)
	src := fmt.Sprintf(`// Managed by ProxyManager
function main(config) {
  const p = %s;
  const gp = %s;
  const lp = %s;
  const managed = (x) => x && typeof x.name === "string" && (x.name.startsWith(gp) || x.name.startsWith(lp));
  config.proxies = [...(config.proxies || []).filter((x) => !managed(x)), ...(p.nodes || [])];
  config["proxy-groups"] = [...(config["proxy-groups"] || []).filter((x) => !managed(x)), ...(p.groups || [])];
  config.listeners = [...(config.listeners || []).filter((x) => !managed(x)), ...(p.listeners || [])];
  const legacy = %s || {};
  const rules = (config.rules || []).filter((r) => typeof r === "string" && legacy[r] !== true && !r.includes(lp) && !r.includes("," + gp));
  config.rules = [...(p.rules || []), ...rules];
  return config;
}
`, string(raw), string(gp), string(lp), string(old))
	return []byte(src), nil
}

func mapGetString(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int:
		return fmt.Sprintf("%d", x)
	case float64:
		return fmt.Sprintf("%.0f", x)
	default:
		return fmt.Sprint(x)
	}
}

func sliceMaps(v any) []map[string]any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func filterOutManaged(items []map[string]any, cfg core.Config, prev *core.Plan) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(items))
	for _, row := range items {
		name := mapGetString(row, "name")
		if strings.HasPrefix(name, cfg.Managed.Group) || strings.HasPrefix(name, cfg.Managed.Listener) {
			if prev == nil {
				return nil, errors.New("运行中有其他共享配置，请先在 Clash 中刷新当前档案")
			}
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

// RenderYAML merges patch into runtimeYAML after validating core invariants.
func RenderYAML(runtimeYAML string, patch *core.PatchSet, prev *core.Plan, cfg core.Config) (string, error) {
	return renderYAML(runtimeYAML, patch, prev, cfg, core.LegacyGlobalRules(prev))
}

func renderYAML(runtimeYAML string, patch *core.PatchSet, prev *core.Plan, cfg core.Config, legacy map[string]bool) (string, error) {
	var root map[string]any
	if err := yaml.Unmarshal([]byte(runtimeYAML), &root); err != nil || root == nil {
		return "", errors.New("运行时配置 YAML 解析失败")
	}
	reqMode := cfg.Clash.Require.Mode
	reqAllowLan := "false"
	if cfg.Clash.Require.AllowLan {
		reqAllowLan = "true"
	}
	if mapGetString(root, "mode") != reqMode || mapGetString(root, "allow-lan") != reqAllowLan {
		return "", fmt.Errorf("仅适用于 mode=%s、allow-lan=%s 的配置", reqMode, reqAllowLan)
	}
	if cfg.Clash.Require.CheckProcessMode && patch != nil {
		hasProc := false
		for _, r := range patch.Rules {
			if strings.HasPrefix(r, "PROCESS-NAME,") {
				hasProc = true
				break
			}
		}
		if hasProc && mapGetString(root, "find-process-mode") == "off" {
			return "", errors.New("请先启用 Clash 进程匹配")
		}
	}
	nodes, err := filterOutManaged(sliceMaps(root["proxies"]), cfg, prev)
	if err != nil {
		return "", err
	}
	groups, err := filterOutManaged(sliceMaps(root["proxy-groups"]), cfg, prev)
	if err != nil {
		return "", err
	}
	listeners, err := filterOutManaged(sliceMaps(root["listeners"]), cfg, prev)
	if err != nil {
		return "", err
	}
	var rules []string
	if rArr, ok := root["rules"].([]any); ok {
		for _, item := range rArr {
			s, ok := item.(string)
			if !ok {
				continue
			}
			skip := legacy[s]
			if prev != nil {
				if strings.Contains(s, cfg.Managed.Listener) || strings.Contains(s, ","+cfg.Managed.Group) {
					skip = true
				}
				for _, pr := range prev.Rules {
					if pr.Port == 0 && pr.Enabled && s == fmt.Sprintf("AND,((IN-TYPE,TUN),(%s,%s)),%s", pr.Kind, pr.Value, cfg.Target(pr.Group)) {
						skip = true
						break
					}
				}
			}
			if !skip {
				rules = append(rules, s)
			}
		}
	}
	if patch != nil {
		for _, li := range patch.Listeners {
			port := fmt.Sprint(li["port"])
			for _, ex := range listeners {
				if mapGetString(ex, "port") == port {
					return "", errors.New("监听端口冲突 " + port)
				}
			}
			for _, k := range []string{"mixed-port", "port", "socks-port", "redir-port", "tproxy-port"} {
				if mapGetString(root, k) == port {
					return "", errors.New("监听端口冲突 " + port)
				}
			}
		}
		for _, gName := range cfg.Reserved.Groups {
			needed := false
			for _, r := range patch.Rules {
				if strings.HasSuffix(r, ","+gName) {
					needed = true
					break
				}
			}
			if !needed {
				for _, li := range patch.Listeners {
					if mapGetString(li, "proxy") == gName {
						needed = true
						break
					}
				}
			}
			if needed {
				found := false
				for _, ex := range groups {
					if mapGetString(ex, "name") == gName {
						found = true
						break
					}
				}
				if !found {
					return "", errors.New("主订阅中找不到 " + gName + " 组")
				}
			}
		}
		for _, n := range patch.Nodes {
			nodes = append(nodes, n)
		}
		for _, g := range patch.Groups {
			groups = append(groups, g)
		}
		for _, li := range patch.Listeners {
			listeners = append(listeners, li)
		}
		rules = append(slices.Clone(patch.Rules), rules...)
	}
	root["proxies"] = nodes
	root["proxy-groups"] = groups
	root["listeners"] = listeners
	root["rules"] = rules
	out, err := yaml.Marshal(root)
	if err != nil {
		return "", errors.New("生成候选配置 YAML 失败")
	}
	return string(out), nil
}

// InspectRuntimeYAML extracts external listening ports and non-managed proxy groups from runtime YAML.
func InspectRuntimeYAML(runtimeYAML string, cfg core.Config) Environment {
	var env Environment
	var root map[string]any
	if yaml.Unmarshal([]byte(runtimeYAML), &root) != nil || root == nil {
		return env
	}
	portSet := map[int]bool{}
	addPort := func(v any) {
		var p int
		switch x := v.(type) {
		case int:
			p = x
		case float64:
			p = int(x)
		case string:
			fmt.Sscanf(strings.TrimSpace(x), "%d", &p)
		}
		if p > 0 && p <= 65535 && !portSet[p] {
			portSet[p] = true
			env.ExternalPorts = append(env.ExternalPorts, p)
		}
	}
	for _, k := range []string{"mixed-port", "port", "socks-port", "redir-port", "tproxy-port"} {
		if v, ok := root[k]; ok {
			addPort(v)
		}
	}
	for _, li := range sliceMaps(root["listeners"]) {
		name := mapGetString(li, "name")
		if strings.HasPrefix(name, cfg.Managed.Listener) {
			continue
		}
		addPort(li["port"])
	}
	slices.Sort(env.ExternalPorts)
	seen := map[string]bool{}
	for _, g := range sliceMaps(root["proxy-groups"]) {
		name := mapGetString(g, "name")
		if name == "" || strings.HasPrefix(name, cfg.Managed.Group) || seen[name] {
			continue
		}
		seen[name] = true
		env.Groups = append(env.Groups, name)
	}
	return env
}