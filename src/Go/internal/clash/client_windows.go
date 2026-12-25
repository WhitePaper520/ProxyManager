//go:build windows

package clash

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"gopkg.in/yaml.v3"
	"proxymanager/internal/core"
)

var (
	kernel32                     = windows.NewLazySystemDLL("kernel32.dll")
	procGetNamedPipeServerProcID = kernel32.NewProc("GetNamedPipeServerProcessId")
)

type pipeClient struct {
	cfg core.Config
}

// NewController returns a Windows named-pipe controller for Clash Verge / Mihomo.
func NewController(cfg core.Config) Controller {
	return &pipeClient{cfg: cfg}
}

func (c *pipeClient) runtimeMap() (map[string]any, error) {
	home := c.cfg.ResolvedClashHome()
	if home == "" {
		return nil, errors.New("无法确定 Clash 配置目录")
	}
	raw, err := os.ReadFile(filepath.Join(home, c.cfg.Clash.RuntimeConfig))
	if err != nil {
		return nil, errors.New("无法读取 Clash 运行时配置")
	}
	var m map[string]any
	if yaml.Unmarshal(raw, &m) != nil || m == nil {
		return nil, errors.New("Clash 运行时配置格式无效")
	}
	return m, nil
}

func pipeFromMap(m map[string]any) string {
	v, _ := m["external-controller-pipe"].(string)
	return strings.ReplaceAll(v, "sidecar-release-", "production-")
}

func pipeServerPID(h windows.Handle) (int, error) {
	var pid uint32
	r1, _, err := procGetNamedPipeServerProcID.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	if r1 == 0 || pid == 0 {
		return 0, fmt.Errorf("无法获取管道服务端 PID: %w", err)
	}
	return int(pid), nil
}

func processImageName(pid int) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:size]), nil
}

func (c *pipeClient) dialPipe(pipeName string) (windows.Handle, int, error) {
	prefix := c.cfg.Clash.Controller.PipePrefix
	if prefix == "" || !strings.HasPrefix(pipeName, prefix) {
		return windows.InvalidHandle, 0, errors.New("Clash 控制管道不可用")
	}
	p, err := windows.UTF16PtrFromString(pipeName)
	if err != nil {
		return windows.InvalidHandle, 0, err
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED,
		0,
	)
	if err != nil {
		return windows.InvalidHandle, 0, errors.New("请先启动 Clash Verge 并检查控制管道")
	}
	pid, err := pipeServerPID(h)
	if err != nil {
		windows.CloseHandle(h)
		return windows.InvalidHandle, 0, errors.New("Clash 进程不匹配")
	}
	exe, err := processImageName(pid)
	if err != nil {
		windows.CloseHandle(h)
		return windows.InvalidHandle, 0, errors.New("无法核验 Clash 进程身份")
	}
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(exe)), ".exe")
	if base != strings.ToLower(c.cfg.Clash.Controller.Process) {
		windows.CloseHandle(h)
		return windows.InvalidHandle, 0, errors.New("Clash 进程不匹配")
	}
	return h, pid, nil
}

type handleConn struct {
	h          windows.Handle
	closeEvent windows.Handle
	mu         sync.Mutex
	closed     bool
	ioWG       sync.WaitGroup
}

func newHandleConn(h windows.Handle) (*handleConn, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return &handleConn{h: h, closeEvent: ev}, nil
}

func (hc *handleConn) doOverlapped(fn func(*windows.Overlapped) error) (int, error) {
	hc.mu.Lock()
	if hc.closed {
		hc.mu.Unlock()
		return 0, net.ErrClosed
	}
	hc.ioWG.Add(1)
	hc.mu.Unlock()
	defer hc.ioWG.Done()

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	var ov windows.Overlapped
	ov.HEvent = ev
	var n uint32

	err = fn(&ov)
	if err == nil {
		if gErr := windows.GetOverlappedResult(hc.h, &ov, &n, false); gErr != nil {
			return int(n), gErr
		}
		return int(n), nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, err
	}

	wait, wErr := windows.WaitForMultipleObjects([]windows.Handle{ev, hc.closeEvent}, false, windows.INFINITE)
	if wErr != nil || wait != windows.WAIT_OBJECT_0 {
		_ = windows.CancelIoEx(hc.h, &ov)
		// Wait until kernel releases stack-allocated ov before returning.
		_ = windows.GetOverlappedResult(hc.h, &ov, &n, true)
		return 0, net.ErrClosed
	}
	if gErr := windows.GetOverlappedResult(hc.h, &ov, &n, true); gErr != nil {
		return int(n), gErr
	}
	return int(n), nil
}

func (hc *handleConn) Read(b []byte) (int, error) {
	n, err := hc.doOverlapped(func(ov *windows.Overlapped) error {
		return windows.ReadFile(hc.h, b, nil, ov)
	})
	if err != nil {
		if errors.Is(err, windows.ERROR_BROKEN_PIPE) ||
			errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) ||
			errors.Is(err, syscall.ERROR_HANDLE_EOF) ||
			errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
			return n, io.EOF
		}
		return n, err
	}
	return n, nil
}

func (hc *handleConn) Write(b []byte) (int, error) {
	return hc.doOverlapped(func(ov *windows.Overlapped) error {
		return windows.WriteFile(hc.h, b, nil, ov)
	})
}

func (hc *handleConn) Close() error {
	hc.mu.Lock()
	if hc.closed {
		hc.mu.Unlock()
		return nil
	}
	hc.closed = true
	hc.mu.Unlock()

	_ = windows.SetEvent(hc.closeEvent)
	_ = windows.CancelIoEx(hc.h, nil)
	hc.ioWG.Wait()
	err := windows.CloseHandle(hc.h)
	_ = windows.CloseHandle(hc.closeEvent)
	return err
}

func (hc *handleConn) LocalAddr() net.Addr              { return dummyAddr("pipe") }
func (hc *handleConn) RemoteAddr() net.Addr             { return dummyAddr("pipe") }
func (hc *handleConn) SetDeadline(time.Time) error      { return nil }
func (hc *handleConn) SetReadDeadline(time.Time) error  { return nil }
func (hc *handleConn) SetWriteDeadline(time.Time) error { return nil }

type dummyAddr string

func (d dummyAddr) Network() string { return string(d) }
func (d dummyAddr) String() string  { return string(d) }

func (c *pipeClient) httpClient(m map[string]any) (*http.Client, string) {
	pipeName := pipeFromMap(m)
	secret := c.cfg.Clash.Controller.Secret
	if secret == "" {
		secret, _ = m["secret"].(string)
	}
	tr := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
			h, _, err := c.dialPipe(pipeName)
			if err != nil {
				return nil, err
			}
			return newHandleConn(h)
		},
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client, secret
}

func (c *pipeClient) doJSON(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	m, err := c.runtimeMap()
	if err != nil {
		return nil, 0, err
	}
	client, secret := c.httpClient(m)
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, 0, e
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, reader)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return data, resp.StatusCode, err
}

func (c *pipeClient) MainPID() (int, error) {
	m, err := c.runtimeMap()
	if err != nil {
		return 0, err
	}
	h, pid, err := c.dialPipe(pipeFromMap(m))
	if err != nil {
		return 0, err
	}
	windows.CloseHandle(h)
	return pid, nil
}

func (c *pipeClient) CorePath() string {
	pid, err := c.MainPID()
	if err != nil {
		return ""
	}
	exe, _ := processImageName(pid)
	return exe
}

func (c *pipeClient) Inspect() Environment {
	home := c.cfg.ResolvedClashHome()
	if home == "" {
		return Environment{}
	}
	raw, err := os.ReadFile(filepath.Join(home, c.cfg.Clash.RuntimeConfig))
	if err != nil {
		return Environment{}
	}
	return InspectRuntimeYAML(string(raw), c.cfg)
}

func (c *pipeClient) Status() Status {
	pid, err := c.MainPID()
	if err != nil {
		return Status{Online: false}
	}
	m, err := c.runtimeMap()
	if err != nil {
		return Status{Online: false}
	}
	mode, _ := m["mode"].(string)
	tun := false
	if tm, ok := m["tun"].(map[string]any); ok {
		tun, _ = tm["enable"].(bool)
	}
	return Status{Online: true, PID: pid, Mode: mode, TUN: tun}
}

func (c *pipeClient) ActiveGroups(ctx context.Context) (map[string]string, error) {
	raw, code, err := c.doJSON(ctx, http.MethodGet, "/proxies", nil)
	if err != nil {
		return nil, fmt.Errorf("无法读取 Clash 策略组: %v", err)
	}
	if code >= 300 {
		return nil, fmt.Errorf("无法读取 Clash 策略组: HTTP %d", code)
	}
	var payload struct {
		Proxies map[string]struct {
			Now string `json:"now"`
		} `json:"proxies"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return nil, errors.New("Clash 策略组响应格式无效")
	}
	out := make(map[string]string, len(payload.Proxies))
	for k, v := range payload.Proxies {
		out[k] = v.Now
	}
	return out, nil
}

func (c *pipeClient) SelectGroup(ctx context.Context, target, alias string) error {
	_, code, err := c.doJSON(ctx, http.MethodPut, "/proxies/"+url.PathEscape(target), map[string]string{"name": alias})
	if err != nil || code >= 300 {
		return errors.New("策略组拒绝切换，请重新应用配置")
	}
	return nil
}

func (c *pipeClient) Reload(ctx context.Context, yamlText string) error {
	_, code, err := c.doJSON(ctx, http.MethodPut, "/configs?force=false", map[string]string{"payload": yamlText})
	if err != nil {
		return errors.New("热加载 Clash 配置失败")
	}
	if code >= 300 {
		return fmt.Errorf("Clash 拒绝加载配置，HTTP %d", code)
	}
	return nil
}

func (c *pipeClient) Delay(ctx context.Context, alias, testURL string) (int, error) {
	ep := "/proxies/" + url.PathEscape(alias) + "/delay?timeout=6000&url=" + url.QueryEscape(testURL)
	raw, code, err := c.doJSON(ctx, http.MethodGet, ep, nil)
	if err != nil || code >= 300 {
		return 0, errors.New("节点延迟检测失败")
	}
	var res struct {
		Delay int `json:"delay"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return 0, errors.New("延迟检测结果无效")
	}
	return res.Delay, nil
}

func (c *pipeClient) Connections(ctx context.Context) ([]ConnectionInfo, error) {
	raw, code, err := c.doJSON(ctx, http.MethodGet, "/connections", nil)
	if err != nil {
		return nil, fmt.Errorf("无法读取活跃连接: %v", err)
	}
	if code >= 300 {
		return nil, fmt.Errorf("无法读取活跃连接: HTTP %d", code)
	}
	return ParseConnectionsJSON(raw)
}

func (c *pipeClient) CloseConnection(ctx context.Context, id string) error {
	_, code, err := c.doJSON(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil)
	if err != nil || code >= 300 {
		return errors.New("断开连接失败")
	}
	return nil
}