package core

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const Version = "0.1.0-beta.1"

type Preset struct {
	Name      string   `json:"name"`
	Processes []string `json:"processes"`
}
type Config struct {
	Version int
	Feed    struct {
		MaxBytes int `yaml:"maxBytes"`
		MaxNodes int `yaml:"maxNodes"`
	}
	Managed struct {
		Group    string `yaml:"groupPrefix"`
		Listener string `yaml:"listenerPrefix"`
		Temp     string `yaml:"tempPrefix"`
	}
	Clash struct {
		Home          string `yaml:"home"`
		RuntimeConfig string `yaml:"runtimeConfig"`
		ProfilesDir   string `yaml:"profilesDir"`
		Controller    struct {
			Process    string `yaml:"process"`
			PipePrefix string `yaml:"pipePrefix"`
			Secret     string `yaml:"secret"`
		} `yaml:"controller"`
		Require struct {
			Mode             string `yaml:"mode"`
			AllowLan         bool   `yaml:"allowLan"`
			CheckProcessMode bool   `yaml:"checkProcessMode"`
		} `yaml:"require"`
	} `yaml:"clash"`
	Probes struct {
		TimeoutSeconds int `yaml:"timeoutSeconds"`
		Connectivity   struct {
			URL      string `yaml:"url"`
			OkStatus []int  `yaml:"okStatus"`
		} `yaml:"connectivity"`
		IpInfo struct {
			URL       string `yaml:"url"`
			Format    string `yaml:"format"`
			IpKey     string `yaml:"ipKey"`
			RegionKey string `yaml:"regionKey"`
		} `yaml:"ipInfo"`
		DelayTestURL string `yaml:"delayTestUrl"`
	} `yaml:"probes"`
	Reserved struct {
		Ports     []int
		PortsFrom int `yaml:"portsFrom"`
		Groups    []string
		Direct    []string `yaml:"directTargets"`
	}
	Rules struct {
		Protect []string `yaml:"protectDomains"`
	}
	Security struct {
		ReadOnly   bool `yaml:"readOnly"`
		Iterations int  `yaml:"pbkdf2Iterations"`
	}
	Apps    struct{ Presets []Preset }
	Desktop struct {
		External []int `yaml:"externalPorts"`
	}
	Ignored []string `yaml:"-"`
}

func Defaults() Config {
	var c Config
	c.Version = 1
	c.Feed.MaxBytes = 2097152
	c.Feed.MaxNodes = 2000
	c.Managed.Group = "PM·"
	c.Managed.Listener = "pm-in-"
	c.Managed.Temp = "pm-check-"
	c.Clash.RuntimeConfig = "clash-verge.yaml"
	c.Clash.ProfilesDir = "profiles"
	c.Clash.Controller.Process = "verge-mihomo"
	c.Clash.Controller.PipePrefix = `\\.\pipe\verge-mihomo-`
	c.Clash.Require.Mode = "rule"
	c.Clash.Require.AllowLan = false
	c.Clash.Require.CheckProcessMode = true
	c.Probes.TimeoutSeconds = 8
	c.Probes.Connectivity.URL = "https://www.gstatic.com/generate_204"
	c.Probes.Connectivity.OkStatus = []int{204, 200}
	c.Probes.IpInfo.URL = "https://www.cloudflare.com/cdn-cgi/trace"
	c.Probes.IpInfo.Format = "trace"
	c.Probes.IpInfo.IpKey = "ip"
	c.Probes.IpInfo.RegionKey = "loc"
	c.Probes.DelayTestURL = "https://www.gstatic.com/generate_204"
	c.Reserved.Ports = []int{}
	c.Reserved.PortsFrom = 17892
	c.Reserved.Groups = []string{}
	c.Reserved.Direct = []string{"DIRECT", "REJECT"}
	c.Security.Iterations = 600000
	c.Desktop.External = []int{7897}
	return c
}
func safeName(s string) bool {
	return strings.TrimSpace(s) == s && s != "" && !strings.ContainsAny(s, ",()\r\n\t\x00")
}
func LoadConfig(file string) (Config, error) {
	c := Defaults()
	if file == "" {
		file = os.Getenv("PM_CONFIG")
	}
	implicit := file == ""
	if implicit {
		exe, e := os.Executable()
		if e != nil {
			return c, errors.New("程序目录不可用")
		}
		file = filepath.Join(filepath.Dir(exe), "proxymanager.yaml")
	}
	f, e := os.Open(file)
	if implicit && os.IsNotExist(e) {
		return c, nil
	}
	if e != nil {
		return c, errors.New("配置文件不可读")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 1048577))
	bad := errors.New("配置文件格式、字段或范围错误")
	var keys map[string]any
	if err != nil || len(raw) > 1048576 || yaml.Unmarshal(raw, &keys) != nil || len(keys) == 0 || yaml.Unmarshal(raw, &c) != nil || c.Version != 1 {
		return c, bad
	}
	allowed := map[string]string{"version": "", "feed": "maxBytes maxNodes allowedUpdateHours pollMinutes userAgent", "managed": "groupPrefix listenerPrefix tempPrefix", "reserved": "ports portsFrom groups directTargets", "apps": "presets", "rules": "protectDomains", "security": "readOnly pbkdf2Iterations", "desktop": "externalPorts", "clash": "home runtimeConfig profilesDir controller require", "probes": "timeoutSeconds connectivity ipInfo delayTestUrl extra"}
	for k, v := range keys {
		switch k {
		case "server", "storage", "templates":
			c.Ignored = append(c.Ignored, k)
			continue
		case "version":
			continue
		}
		fields, ok := allowed[k]
		obj, valid := v.(map[string]any)
		if !ok || !valid {
			return c, bad
		}
		if k == "clash" || k == "probes" {
			continue
		}
		for sub := range obj {
			if !slices.Contains(strings.Fields(fields), sub) {
				return c, bad
			}
			if sub == "allowedUpdateHours" || sub == "pollMinutes" || sub == "userAgent" {
				c.Ignored = append(c.Ignored, k+"."+sub)
			}
		}
	}
	if c.Feed.MaxBytes < 1024 || c.Feed.MaxBytes > 8<<20 || c.Feed.MaxNodes < 1 || c.Feed.MaxNodes > 10000 || !safeName(c.Managed.Group) || !safeName(c.Managed.Listener) {
		return c, bad
	}
	for _, p := range append(append([]int{c.Reserved.PortsFrom}, c.Desktop.External...), c.Reserved.Ports...) {
		if p < 1 || p > 65535 {
			return c, bad
		}
	}
	for _, s := range append(append([]string{}, c.Reserved.Groups...), c.Reserved.Direct...) {
		if !safeName(s) {
			return c, bad
		}
	}
	for _, preset := range c.Apps.Presets {
		if !safeName(preset.Name) || len(preset.Processes) == 0 || len(preset.Processes) > 128 {
			return c, bad
		}
		for _, process := range preset.Processes {
			if !appRX.MatchString(process) {
				return c, bad
			}
		}
	}
	for _, domain := range c.Rules.Protect {
		if !domainRX.MatchString(domain) {
			return c, bad
		}
	}
	slices.Sort(c.Ignored)
	return c, nil
}
func (c Config) Report() string {
	b, _ := json.MarshalIndent(map[string]any{"version": Version, "readOnly": c.Security.ReadOnly, "maxBytes": c.Feed.MaxBytes, "maxNodes": c.Feed.MaxNodes, "externalPortCount": len(c.Desktop.External), "ignored": c.Ignored}, "", "  ")
	return string(b)
}
func (c Config) Diagnostics(path string) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return errors.New("不能创建诊断文件，请使用新文件名")
	}
	z := zip.NewWriter(f)
	for name, value := range map[string]string{"summary.txt": fmt.Sprintf("ProxyManager %s\n内核状态: 未接管\n", Version), "config.masked.yaml": c.Report(), "events.json": "[]"} {
		var dst io.Writer
		dst, e = z.Create(name)
		if e == nil {
			_, e = io.WriteString(dst, value)
		}
		if e != nil {
			break
		}
	}
	return errors.Join(e, z.Close(), f.Close())
}
func (c Config) ResolvedClashHome() string {
	if strings.TrimSpace(c.Clash.Home) != "" {
		return c.Clash.Home
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, "io.github.clash-verge-rev.clash-verge-rev")
	}
	return ""
}
func (c Config) ProfilesPath() string {
	home := c.ResolvedClashHome()
	if home == "" {
		return ""
	}
	return filepath.Join(home, c.Clash.ProfilesDir)
}

// WithClashEnv returns a copy of c merged with per-machine Clash home override
// and dynamically discovered external ports and profile proxy groups.
func (c Config) WithClashEnv(clashHome string, externalPorts []int, externalGroups []string) Config {
	if strings.TrimSpace(c.Clash.Home) == "" && strings.TrimSpace(os.Getenv("PM_CLASH_HOME")) == "" && strings.TrimSpace(clashHome) != "" {
		c.Clash.Home = strings.TrimSpace(clashHome)
	}
	if len(externalPorts) > 0 {
		merged := make([]int, 0, len(externalPorts)+len(c.Desktop.External))
		for _, p := range externalPorts {
			if p > 0 && p <= 65535 && !slices.Contains(merged, p) {
				merged = append(merged, p)
			}
		}
		slices.Sort(merged)
		c.Desktop.External = merged
	}
	if len(externalGroups) > 0 {
		merged := slices.Clone(c.Reserved.Groups)
		for _, g := range externalGroups {
			if safeName(g) && !slices.Contains(merged, g) {
				merged = append(merged, g)
			}
		}
		c.Reserved.Groups = merged
	}
	return c
}