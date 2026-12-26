package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"gopkg.in/yaml.v3"
	"regexp"
	"slices"
	"strings"
)

type Node struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Data string `json:"json,omitempty"`
}
type Feed struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Source  string `json:"source,omitempty"`
	Nodes   []Node `json:"nodes"`
	Updated int64  `json:"updated"`
	Hours   int    `json:"hours"`
	Enabled bool   `json:"enabled"`
	Note    string `json:"note"`
	Status  string `json:"status"`
}
type Group struct {
	Name   string `json:"name"`
	Feed   string `json:"feed"`
	Filter string `json:"filter"`
	Node   string `json:"node"`
}
type Port struct {
	Name   string `json:"name"`
	Port   int    `json:"port"`
	Group  string `json:"group"`
	Split  bool   `json:"split"`
	Region string `json:"region"`
}
type Rule struct {
	Kind    string `json:"kind"`
	Port    int    `json:"port"`
	Group   string `json:"group"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}
type App struct {
	Process string `json:"process"`
	Group   string `json:"group"`
	Enabled bool   `json:"enabled"`
}
type Plan struct {
	Groups []Group `json:"groups"`
	Ports  []Port  `json:"ports"`
	Rules  []Rule  `json:"rules"`
	Apps   []App   `json:"apps"`
}
// LegacyGlobalRules matches only old managed targets and exact plan entries.
// Disabled entries must match too, so switching them off removes stale routes.
func LegacyGlobalRules(plans ...*Plan) map[string]bool {
	legacy := make(map[string]bool)
	for _, plan := range plans {
		if plan == nil {
			continue
		}
		local := make(map[string]bool)
		for _, group := range plan.Groups {
			local[group.Name] = true
		}
		for _, app := range plan.Apps {
			if local[app.Group] {
				legacy["PROCESS-NAME,"+app.Process+",SM·"+app.Group] = true
			}
		}
		for _, rule := range plan.Rules {
			if rule.Port == 0 && local[rule.Group] {
				legacy[fmt.Sprintf("AND,((IN-TYPE,TUN),(%s)),SM·%s", formatRuleCond(rule.Kind, rule.Value), rule.Group)] = true
			}
		}
	}
	return legacy
}

type Installation struct {
	UID      string `json:"uid"`
	Script   string `json:"script"`
	Hash     string `json:"hash"`
	Original []byte `json:"original"`
}
type PatchSet struct {
	Nodes     []map[string]any `json:"nodes"`
	Groups    []map[string]any `json:"groups"`
	Listeners []map[string]any `json:"listeners"`
	Rules     []string         `json:"rules"`
}
type Catalog struct {
	Feeds     []Feed            `json:"feeds"`
	Revision  int64             `json:"revision"`
	Shared    *Plan             `json:"shared"`
	Imported  *Plan             `json:"imported"`
	Installed *Installation     `json:"installation,omitempty"`
	ClashHome string            `json:"clashHome,omitempty"`
	Instances []json.RawMessage `json:"instances,omitempty"`
}
type Preview struct {
	Rules     []string         `json:"rules"`
	External  []int            `json:"external"`
	Warnings  []string         `json:"warnings"`
	Omitted   []string         `json:"omitted"`
	Count     int              `json:"count"`
	Token     string           `json:"token"`
	Listeners []map[string]any `json:"listeners"`
	Patch     *PatchSet        `json:"-"`
	mobile    map[string]any
}

var groupRX = regexp.MustCompile(`^[\pL\pN _-]{1,36}$`)
var domainRX = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,200}$`)
var appRX = regexp.MustCompile(`(?i)^[\pL\pN_][\pL\pN ._+-]{0,119}\.exe$`)
var geositeRX = regexp.MustCompile(`^[a-z0-9][a-z0-9!@._-]{0,63}$`)

func formatRuleCond(kind, value string) string {
	if kind == "IP-CIDR" || kind == "IP-CIDR6" {
		return fmt.Sprintf("%s,%s,no-resolve", kind, value)
	}
	return fmt.Sprintf("%s,%s", kind, value)
}
var regionRX = regexp.MustCompile(`^([A-Z]{2})?$`)

func matches(filter, name string) bool {
	if filter == "" {
		return true
	}
	for _, f := range strings.Split(filter, "|") {
		f = strings.TrimSpace(f)
		if strings.HasPrefix(f, "=") {
			if f[1:] == name {
				return true
			}
		} else if f != "" && strings.Contains(strings.ToLower(name), strings.ToLower(f)) {
			return true
		}
	}
	return false
}
func (c Config) Compile(cat Catalog, p *Plan) (*Preview, error) {
	if p == nil || len(p.Groups) < 1 || len(p.Groups) > 32 || len(p.Ports) > 32 || len(p.Rules) > 256 || len(p.Apps) > 128 {
		return nil, errors.New("请检查策略组、入口及规则数量")
	}
	v := &Preview{External: c.Desktop.External, Rules: []string{}, Omitted: []string{}, Warnings: []string{}}
	names := map[string]string{}
	for _, s := range append(slices.Clone(c.Reserved.Direct), c.Reserved.Groups...) {
		names[s] = s
	}
	var proxies, groups []map[string]any
	for _, g := range p.Groups {
		if !groupRX.MatchString(g.Name) || !safeName(g.Name) || names[g.Name] != "" || len([]rune(g.Filter)) > 240 {
			return nil, errors.New("策略组名称重复、保留或格式错误")
		}
		names[g.Name] = c.Managed.Group + g.Name
		var options []string
		for _, f := range cat.Feeds {
			if !f.Enabled || f.ID != g.Feed {
				continue
			}
			for _, n := range f.Nodes {
				if !matches(g.Filter, n.Name) {
					continue
				}
				if len(proxies) >= 500 {
					return nil, errors.New("候选节点超过 500 个，请缩小筛选范围")
				}
				var node map[string]any
				if json.Unmarshal([]byte(n.Data), &node) != nil || node == nil {
					return nil, errors.New("节点配置不完整")
				}
				alias := names[g.Name] + "·" + n.Name
				node["name"] = alias
				proxies = append(proxies, node)
				if n.Name == g.Node {
					options = append([]string{alias}, options...)
				} else {
					options = append(options, alias)
				}
			}
		}
		if len(options) == 0 || options[0] != names[g.Name]+"·"+g.Node {
			return nil, errors.New("策略组缺少可用订阅或选中节点")
		}
		groups = append(groups, map[string]any{"name": names[g.Name], "type": "select", "proxies": options})
	}
	v.Count = len(proxies)
	ports := map[int]bool{}
	for _, x := range p.Ports {
		_, exists := ports[x.Port]
		if exists || x.Port < 1024 || x.Port > 65535 || slices.Contains(c.Reserved.Ports, x.Port) || slices.Contains(v.External, x.Port) || !safeName(x.Name) || names[x.Group] == "" || !regionRX.MatchString(x.Region) {
			return nil, errors.New("入口无效、重复或属于保留 / 外部端口")
		}
		ports[x.Port] = x.Split
		item := map[string]any{"type": "mixed", "listen": "127.0.0.1", "port": x.Port, "name": fmt.Sprint(c.Managed.Listener, x.Port), "udp": true}
		if !x.Split {
			item["proxy"] = names[x.Group]
		}
		v.Listeners = append(v.Listeners, item)
		v.Omitted = append(v.Omitted, fmt.Sprintf("本机入口 %d", x.Port))
	}
	seen := map[string]bool{}
	for i := range p.Rules {
		r := &p.Rules[i]
		if (r.Port != 0 && !ports[r.Port]) || names[r.Group] == "" {
			return nil, errors.New("规则的入口或目标策略组无效")
		}
		switch r.Kind {
		case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD":
			if !domainRX.MatchString(r.Value) {
				return nil, errors.New("域名规则的值无效")
			}
			if r.Port == 0 {
				if r.Kind == "DOMAIN-KEYWORD" || !strings.Contains(r.Value, ".") {
					return nil, errors.New("TUN 需要完整域名")
				}
				for _, d := range c.Rules.Protect {
					if strings.HasSuffix("."+strings.ToLower(r.Value), "."+strings.ToLower(d)) {
						return nil, errors.New("命中受保护域名")
					}
				}
			}
		case "IP-CIDR":
			pfx, err := netip.ParsePrefix(r.Value)
			if err != nil || !pfx.Addr().Is4() {
				return nil, errors.New("IP-CIDR 必须是合法的 IPv4 网段")
			}
		case "IP-CIDR6":
			pfx, err := netip.ParsePrefix(r.Value)
			if err != nil || !pfx.Addr().Is6() {
				return nil, errors.New("IP-CIDR6 必须是合法的 IPv6 网段")
			}
		case "GEOSITE":
			if !geositeRX.MatchString(strings.ToLower(r.Value)) {
				return nil, errors.New("GEOSITE 名称格式无效")
			}
		default:
			return nil, errors.New("不支持的规则类型")
		}
		key := fmt.Sprintf("%d:%s:%s", r.Port, r.Kind, strings.ToLower(r.Value))
		if r.Enabled && seen[key] {
			return nil, errors.New("同一入口存在重复规则")
		}
		if r.Enabled {
			seen[key] = true
		}
	}
	for _, x := range p.Ports {
		if !x.Split {
			continue
		}
		in := fmt.Sprint(c.Managed.Listener, x.Port)
		for _, r := range p.Rules {
			if r.Enabled && r.Port == x.Port {
				v.Rules = append(v.Rules, fmt.Sprintf("AND,((IN-NAME,%s),(IN-PORT,%d),(SRC-IP-CIDR,127.0.0.0/8),(%s)),%s", in, x.Port, formatRuleCond(r.Kind, r.Value), names[r.Group]))
				v.Omitted = append(v.Omitted, fmt.Sprintf("入口规则 %d · %s", x.Port, r.Value))
			}
		}
		v.Rules = append(v.Rules, "IN-NAME,"+in+","+names[x.Group])
	}
	for _, a := range p.Apps {
		k := strings.ToLower(a.Process)
		if seen[k] || !appRX.MatchString(a.Process) || !strings.HasPrefix(names[a.Group], c.Managed.Group) || slices.Contains(c.Reserved.Groups, a.Group) || slices.Contains(c.Reserved.Direct, a.Group) {
			return nil, errors.New("应用进程重复、无效或缺少策略组")
		}
		seen[k] = true
		if a.Enabled {
			v.Rules = append(v.Rules, "PROCESS-NAME,"+a.Process+","+names[a.Group])
			v.Warnings = append(v.Warnings, a.Process+" 优先于主档案内网直连，可能影响共享盘和 Git")
			v.Omitted = append(v.Omitted, "应用 "+a.Process)
		}
	}
	mobileRules := []string{}
	for _, r := range p.Rules {
		if r.Enabled && r.Port == 0 {
			v.Rules = append(v.Rules, fmt.Sprintf("AND,((IN-TYPE,TUN),(%s)),%s", formatRuleCond(r.Kind, r.Value), names[r.Group]))
			if r.Kind == "IP-CIDR" || r.Kind == "IP-CIDR6" {
				mobileRules = append(mobileRules, r.Kind+","+r.Value+","+names[r.Group]+",no-resolve")
			} else {
				mobileRules = append(mobileRules, r.Kind+","+r.Value+","+names[r.Group])
			}
		}
	}
	if proxies == nil { proxies = []map[string]any{} }
	if groups == nil { groups = []map[string]any{} }
	listeners := v.Listeners
	if listeners == nil { listeners = []map[string]any{} }
	rules := v.Rules
	if rules == nil { rules = []string{} }
	v.Patch = &PatchSet{Nodes: proxies, Groups: groups, Listeners: listeners, Rules: rules}
	v.mobile = map[string]any{"mode": "rule", "proxies": proxies, "proxy-groups": groups, "rules": mobileRules}
	if b, _ := json.Marshal(v.mobile); len(b) > 1500000 {
		return nil, errors.New("共享策略过大")
	}
	return v, nil
}
func (v *Preview) Mobile(c Config) ([]byte, error) {
	for _, r := range v.mobile["rules"].([]string) {
		base := strings.TrimSuffix(r, ",no-resolve")
		target := base[strings.LastIndexByte(base, ',')+1:]
		if slices.Contains(c.Reserved.Groups, target) || (!strings.HasPrefix(target, c.Managed.Group) && target != "DIRECT" && target != "REJECT") {
			return nil, errors.New("移动端缺少主档案策略组，请改用本方案的组或 DIRECT / REJECT")
		}
	}
	return yaml.Marshal(v.mobile)
}
func (c Config) Target(group string) string {
	if slices.Contains(c.Reserved.Direct, group) || slices.Contains(c.Reserved.Groups, group) {
		return group
	}
	return c.Managed.Group + group
}
func (c Config) Alias(group, node string) string {
	return c.Target(group) + "·" + node
}
