package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"gopkg.in/yaml.v3"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func id() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

var errFeed = errors.New("订阅无效，请核对 YAML、节点字段、重名和大小限制")
var fields = strings.Fields("name type server port password username uuid token protocol protocol-param obfs-param cipher alterId udp tls servername sni skip-cert-verify alpn client-fingerprint fingerprint network ws-opts grpc-opts reality-opts http-opts flow encryption tfo packet-encoding obfs obfs-password up down auth auth-str ports hop-interval congestion-controller udp-relay-mode reduce-rtt heartbeat idle-session-check-interval idle-session-timeout min-idle-session ech-opts plugin plugin-opts")

func parseNode(obj map[string]any) (Node, error) {
	name, _ := obj["name"].(string)
	typ, _ := obj["type"].(string)
	server, _ := obj["server"].(string)
	port, _ := strconv.Atoi(fmtString(obj["port"]))
	if strings.TrimSpace(name) == "" || len([]rune(name)) > 160 || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.TrimSpace(server) == "" || port < 1 || port > 65535 || !slices.Contains(strings.Fields("ss ssr vmess vless trojan hysteria2 hysteria tuic anytls http socks5"), typ) {
		return Node{}, errFeed
	}
	if plug, ok := obj["plugin"]; ok && plug != "" && plug != "obfs" && plug != "v2ray-plugin" {
		return Node{}, errFeed
	}
	for k := range obj {
		if !slices.Contains(fields, k) {
			delete(obj, k)
		}
	}
	obj["port"] = port
	b, e := json.Marshal(obj)
	return Node{name, typ, string(b)}, e
}
func fmtString(v any) string {
	switch n := v.(type) {
	case string:
		return n
	case float64:
		return strconv.FormatFloat(n, 'f', -1, 64)
	case int:
		return strconv.Itoa(n)
	}
	return ""
}

// Preserve string-valued credentials and headers even when YAML infers a number.
func scalarTypes(n *yaml.Node, key string) error {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(n.Content); i += 2 {
			k := n.Content[i]
			k.Tag = "!!str"
			if err := scalarTypes(n.Content[i+1], k.Value); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for _, v := range n.Content {
			if err := scalarTypes(v, key); err != nil {
				return err
			}
		}
	case yaml.ScalarNode:
		switch key {
		case "port", "alterId", "min-idle-session", "max-early-data":
			value, e := strconv.Atoi(n.Value)
			if e != nil {
				return errFeed
			}
			n.SetString(strconv.Itoa(value))
			n.Tag = "!!int"
		case "udp", "tls", "skip-cert-verify", "tfo", "reduce-rtt", "enable", "mux", "v2ray-http-upgrade":
			if !strings.EqualFold(n.Value, "true") && !strings.EqualFold(n.Value, "false") {
				return errFeed
			}
			n.Tag = "!!bool"
			n.Value = strings.ToLower(n.Value)
		default:
			n.Tag = "!!str"
		}
	default:
		return errFeed
	}
	return nil
}
func (c Config) Parse(raw string) ([]Node, error) {
	if len(raw) > c.Feed.MaxBytes {
		return nil, errFeed
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(raw), &doc) != nil || len(doc.Content) != 1 {
		return nil, errFeed
	}
	var walk func(*yaml.Node, int) bool
	walk = func(n *yaml.Node, d int) bool {
		if d > 30 || n.Kind == yaml.AliasNode {
			return false
		}
		for _, x := range n.Content {
			if !walk(x, d+1) {
				return false
			}
		}
		return true
	}
	var data struct{ Proxies []map[string]yaml.Node }
	if !walk(&doc, 0) || doc.Decode(&data) != nil || len(data.Proxies) > c.Feed.MaxNodes {
		return nil, errFeed
	}
	var out []Node
	seen := map[string]bool{}
	for _, row := range data.Proxies {
		obj := map[string]any{}
		for k, v := range row {
			if !slices.Contains(fields, k) {
				continue
			}
			var value any
			if scalarTypes(&v, k) != nil || v.Decode(&value) != nil {
				return nil, errFeed
			}
			obj[k] = value
		}
		n, e := parseNode(obj)
		if e != nil {
			continue
		}
		if seen[n.Name] {
			return nil, errFeed
		}
		seen[n.Name] = true
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, errFeed
	}
	return out, nil
}
func fetch(source string, limit int) (string, error) {
	bad := errors.New("无法读取 HTTPS 订阅，请检查地址、响应或网络")
	u, e := url.Parse(source)
	if len(source) >= 4096 || e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", bad
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		h, p, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, bad
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", h)
		if err != nil {
			return nil, bad
		}
		for _, ip := range ips {
			ip = ip.Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
				continue
			}
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip.String(), p))
		}
		return nil, bad
	}}
	client := http.Client{Timeout: 20 * time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return bad }}
	resp, e := client.Get(source)
	if e != nil {
		return "", bad
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", bad
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if e != nil || len(b) > limit {
		return "", bad
	}
	return string(b), nil
}
