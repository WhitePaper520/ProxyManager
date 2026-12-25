package clash

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"proxymanager/internal/core"
)

// ProbePort checks connectivity and exit IP/region via a local loopback port.
func ProbePort(ctx context.Context, port int, region string, cfg core.Config) (*ProbeResult, error) {
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))
	timeout := time.Duration(cfg.Probes.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.Probes.Connectivity.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("连通性检测失败，请检查节点状态")
	}
	resp.Body.Close()
	if !slices.Contains(cfg.Probes.Connectivity.OkStatus, resp.StatusCode) {
		return nil, fmt.Errorf("连通性检测未通过：HTTP %d", resp.StatusCode)
	}
	ms := time.Since(start).Milliseconds()

	infoReq, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.Probes.IpInfo.URL, nil)
	if err != nil {
		return nil, err
	}
	infoResp, err := client.Do(infoReq)
	if err != nil {
		return nil, errors.New("出口信息检测失败")
	}
	defer infoResp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(infoResp.Body, 65536))
	if err != nil {
		return nil, errors.New("读取出口信息失败")
	}
	var ip, reg string
	if cfg.Probes.IpInfo.Format == "json" {
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			ip, _ = m[cfg.Probes.IpInfo.IpKey].(string)
			reg, _ = m[cfg.Probes.IpInfo.RegionKey].(string)
		}
	} else {
		text := string(raw)
		ipRX := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(cfg.Probes.IpInfo.IpKey) + `=(\S+)`)
		regRX := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(cfg.Probes.IpInfo.RegionKey) + `=([A-Z]{2})(?:\s|$)`)
		if m := ipRX.FindStringSubmatch(text); len(m) == 2 {
			ip = m[1]
		}
		if m := regRX.FindStringSubmatch(text); len(m) == 2 {
			reg = m[1]
		}
	}
	if net.ParseIP(ip) == nil || reg == "" {
		return nil, errors.New("出口检测结果无效")
	}
	if region != "" && !strings.EqualFold(reg, region) {
		return nil, fmt.Errorf("出口地区不匹配：期望 %s，实际 %s", region, reg)
	}
	return &ProbeResult{MS: ms, IP: ip, Region: reg}, nil
}

// CheckAllPorts probes multiple local ports concurrently (max 4 in flight).
func CheckAllPorts(ctx context.Context, ports []int, regions map[int]string, owned map[int]bool, cfg core.Config) []PortProbeResult {
	results := make([]PortProbeResult, len(ports))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, port := range ports {
		results[i] = PortProbeResult{Port: port}
		if !owned[port] {
			results[i].Error = "内核未监听"
			continue
		}
		wg.Add(1)
		go func(idx, p int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res, err := ProbePort(ctx, p, regions[p], cfg)
			if err != nil {
				results[idx].Error = err.Error()
				return
			}
			results[idx].OK = true
			results[idx].MS = res.MS
			results[idx].IP = res.IP
			results[idx].Region = res.Region
		}(i, port)
	}
	wg.Wait()
	return results
}

// BatchDelay tests node latency concurrently (max 6 in flight).
func BatchDelay(ctx context.Context, ctrl Controller, items []DelayItem, testURL string) []DelayItem {
	results := make([]DelayItem, len(items))
	copy(results, items)
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			dCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
			defer cancel()
			ms, err := ctrl.Delay(dCtx, results[idx].Alias, testURL)
			if err != nil {
				results[idx].Delay = -1
				results[idx].OK = false
				results[idx].Error = err.Error()
				return
			}
			results[idx].Delay = ms
			results[idx].OK = true
		}(i)
	}
	wg.Wait()
	return results
}

// ParseConnectionsJSON parses Mihomo GET /connections JSON into at most 200 ConnectionInfo entries.
func ParseConnectionsJSON(raw []byte) ([]ConnectionInfo, error) {
	var payload struct {
		Connections []struct {
			ID       string   `json:"id"`
			Upload   int64    `json:"upload"`
			Download int64    `json:"download"`
			Start    string   `json:"start"`
			Chains   []string `json:"chains"`
			Rule     string   `json:"rule"`
			Payload  string   `json:"rulePayload"`
			Metadata struct {
				Host          string `json:"host"`
				DestinationIP string `json:"destinationIP"`
				Process       string `json:"process"`
				InboundName   string `json:"inboundName"`
				InboundPort   string `json:"inboundPort"`
				Type          string `json:"type"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, errors.New("连接列表响应格式无效")
	}
	limit := len(payload.Connections)
	if limit > 200 {
		limit = 200
	}
	out := make([]ConnectionInfo, 0, limit)
	for i := 0; i < limit; i++ {
		c := payload.Connections[i]
		host := c.Metadata.Host
		if host == "" {
			host = c.Metadata.DestinationIP
		}
		inbound := c.Metadata.InboundName
		if inbound == "" {
			inbound = c.Metadata.Type
		}
		portNum, _ := strconv.Atoi(c.Metadata.InboundPort)
		out = append(out, ConnectionInfo{
			ID:       c.ID,
			Host:     host,
			Process:  c.Metadata.Process,
			Inbound:  inbound,
			Port:     portNum,
			Rule:     c.Rule,
			Payload:  c.Payload,
			Chains:   c.Chains,
			Upload:   c.Upload,
			Download: c.Download,
			Start:    c.Start,
		})
	}
	return out, nil
}