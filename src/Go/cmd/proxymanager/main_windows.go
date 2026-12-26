package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	win "golang.org/x/sys/windows"
	"proxymanager/internal/clash"
	"proxymanager/internal/core"
)

var (
	version = "0.1.0-beta.6"
	commit  = "dev"
)

//go:embed all:assets
var resources embed.FS

// Use a native Win32 comdlg32 dialog with hwndOwner=0 so the main window stays
// visible and WebView2 never hits the Wails v2 disabled-owner MoveFocus crash.
func (d *Desktop) chooseFile(title, pattern, initial string) (string, error) {
	return openNativeFileDialog(title, pattern, initial)
}

// Only these methods are exposed to the desktop UI.
type Desktop struct {
	manager     *core.Manager
	ctrl        clash.Controller
	tray        *Tray
	closeToTray atomic.Bool
	quitting    atomic.Bool
	dataDir     string
	backupDir   string
	dialog      sync.Mutex
	yamlLimit   int
	ctx         context.Context
	initialized chan struct{}
}

func (d *Desktop) controller() clash.Controller {
	if d.manager == nil {
		return d.ctrl
	}
	return clash.NewController(d.manager.EffectiveConfig())
}

func (d *Desktop) syncEnv() clash.Controller {
	ctrl := d.controller()
	if ctrl != nil {
		env := ctrl.Inspect()
		d.manager.SetDynamicEnv(env.ExternalPorts, env.Groups)
	}
	return ctrl
}

func (d *Desktop) State() map[string]any {
	<-d.initialized
	ctrl := d.syncEnv()
	s := d.manager.State()
	s["version"] = version
	s["commit"] = commit
	if ctrl != nil && s["demo"] != true {
		s["core"] = ctrl.Status()
	}
	return s
}

func (d *Desktop) SetTheme(mode string) {
	<-d.initialized
	switch mode {
	case "dark":
		runtime.WindowSetDarkTheme(d.ctx)
		runtime.WindowSetBackgroundColour(d.ctx, 17, 17, 19, 255)
	case "light":
		runtime.WindowSetLightTheme(d.ctx)
		runtime.WindowSetBackgroundColour(d.ctx, 243, 245, 248, 255)
	default:
		runtime.WindowSetSystemDefaultTheme(d.ctx)
	}
}

func (d *Desktop) SetCloseToTray(enabled bool) {
	<-d.initialized
	d.closeToTray.Store(enabled)
	if d.tray != nil {
		d.tray.SetEnabled(enabled)
	}
}

func (d *Desktop) List() json.RawMessage { <-d.initialized; return d.manager.List() }

func (d *Desktop) handleClashOp(q core.Request) (any, error) {
	d.ctrl = d.syncEnv()
	cat, cfg, ok := d.manager.Snapshot()
	if !ok {
		return nil, errors.New("演示或异常环境不允许操作 Clash")
	}
	if q.Op == "shared-preview" || q.Op == "shared-save" || q.Op == "set-clash-home" {
		d.syncEnv()
	}
	switch q.Op {
	case "shared-check-all":
		pid, err := d.ctrl.MainPID()
		if err != nil || pid <= 0 {
			return nil, errors.New("Clash 内核未在线")
		}
		ls, _ := clash.Listeners()
		seen := map[int]bool{}
		ports := []int{}
		regions := map[int]string{}
		owned := map[int]bool{}
		for _, p := range cfg.Desktop.External {
			if p > 0 && !seen[p] {
				seen[p] = true
				ports = append(ports, p)
				owned[p] = ls[p] == pid
			}
		}
		if cat.Shared != nil {
			for _, p := range cat.Shared.Ports {
				if p.Port > 0 && !seen[p.Port] {
					seen[p.Port] = true
					ports = append(ports, p.Port)
					regions[p.Port] = p.Region
					owned[p.Port] = ls[p.Port] == pid
				}
			}
		}
		return map[string]any{"items": clash.CheckAllPorts(d.ctx, ports, regions, owned, cfg)}, nil

	case "delay-batch":
		if cat.Shared == nil {
			return nil, errors.New("请先保存并应用共享策略组")
		}
		var target *core.Group
		for i := range cat.Shared.Groups {
			if cat.Shared.Groups[i].Name == q.Name {
				target = &cat.Shared.Groups[i]
				break
			}
		}
		if target == nil {
			return nil, errors.New("策略组不存在")
		}
		items := []clash.DelayItem{}
		for _, f := range cat.Feeds {
			if !f.Enabled || f.ID != target.Feed {
				continue
			}
			for _, n := range f.Nodes {
				if target.Filter != "" && !strings.Contains(strings.ToLower(n.Name), strings.ToLower(target.Filter)) {
					continue
				}
				items = append(items, clash.DelayItem{Alias: cfg.Alias(target.Name, n.Name), Node: n.Name})
			}
		}
		if len(items) == 0 {
			return map[string]any{"items": []clash.DelayItem{}}, nil
		}
		return map[string]any{"items": clash.BatchDelay(d.ctx, d.ctrl, items, cfg.Probes.DelayTestURL)}, nil

	case "connections":
		conns, err := d.ctrl.Connections(d.ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": conns}, nil

	case "connection-close":
		if q.ID == "" {
			return nil, errors.New("缺少连接 ID")
		}
		if err := d.ctrl.CloseConnection(d.ctx, q.ID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil

	case "shared-status":
		current := map[string]string{}
		ports := []map[string]any{}
		pid, err := d.ctrl.MainPID()
		online := err == nil && pid > 0
		ls, _ := clash.Listeners()
		if online && cat.Shared != nil {
			if groups, gErr := d.ctrl.ActiveGroups(d.ctx); gErr == nil {
				for _, g := range cat.Shared.Groups {
					now := groups[cfg.Target(g.Name)]
					prefix := cfg.Alias(g.Name, "")
					if strings.HasPrefix(now, prefix) {
						current[g.Name] = strings.TrimPrefix(now, prefix)
					}
				}
			}
			for _, p := range cat.Shared.Ports {
				ports = append(ports, map[string]any{"port": p.Port, "active": ls[p.Port] == pid})
			}
		}
		return map[string]any{"connected": online, "current": current, "ports": ports}, nil

	case "shared-check":
		port, err := strconv.Atoi(q.ID)
		if err != nil || cat.Shared == nil {
			return nil, errors.New("入口无效")
		}
		pid, err := d.ctrl.MainPID()
		ls, lErr := clash.Listeners()
		if err != nil || lErr != nil || ls[port] != pid {
			return nil, errors.New("该端口未被主内核接管")
		}
		region := ""
		for _, p := range cat.Shared.Ports {
			if p.Port == port {
				region = p.Region
			}
		}
		return clash.ProbePort(d.ctx, port, region, cfg)

	case "delay":
		if cat.Shared == nil {
			return nil, errors.New("测速仅适用于已应用的共享策略组节点")
		}
		for _, g := range cat.Shared.Groups {
			if g.Feed == q.ID {
				ms, err := d.ctrl.Delay(d.ctx, cfg.Alias(g.Name, q.Node), cfg.Probes.DelayTestURL)
				if err != nil {
					return nil, err
				}
				return map[string]any{"delay": ms}, nil
			}
		}
		return nil, errors.New("未找到已应用的候选节点")

	case "shared-select":
		if cat.Installed == nil || cat.Shared == nil {
			return nil, errors.New("请先应用共享配置")
		}
		g, err := clash.AcquireExclusive()
		if err != nil {
			return nil, err
		}
		defer g.Release()
		files, err := clash.LoadSharedFiles(cfg, d.ctrl)
		if err != nil {
			return nil, err
		}
		if !clash.Owned(cat.Installed, files.UID, files.ScriptPath, files.ScriptBytes) {
			return nil, errors.New("当前订阅或脚本已被外部修改")
		}
		target := cfg.Target(q.Name)
		want := cfg.Alias(q.Name, q.Node)
		if err := d.ctrl.SelectGroup(d.ctx, target, want); err != nil {
			return nil, err
		}
		if err := d.manager.CommitSelect(q.Revision, q.Name, q.Node); err != nil {
			_ = d.ctrl.SelectGroup(context.Background(), target, cfg.Alias(q.Name, q.Source))
			return nil, err
		}
		return map[string]any{"ok": true}, nil

	case "shared-apply", "shared-revert":
		rollback := q.Op == "shared-revert"
		var nextPlan *core.Plan
		var patch *core.PatchSet
		if !rollback {
			pv, _, err := d.manager.ValidateDraft(q)
			if err != nil {
				return nil, err
			}
			nextPlan = q.Plan
			patch = pv.Patch
		}
		files, err := clash.LoadSharedFiles(cfg, d.ctrl)
		if err != nil {
			return nil, err
		}
		inst, err := clash.ApplyOrRevert(d.ctx, cfg, clash.ApplyDeps{
			Ctrl:      d.ctrl,
			Listeners: clash.Listeners,
			Lock:      clash.AcquireExclusive,
			BackupDir: d.backupDir,
			Force:     q.Force,
			SyntaxCheck: func(ctx context.Context, coreExe, profilesDir, yamlText string) error {
				return clash.CheckSyntax(ctx, coreExe, profilesDir, yamlText, cfg.Managed.Temp)
			},
		}, files, cat.Installed, cat.Shared, nextPlan, patch, rollback)
		if err != nil {
			return nil, err
		}
		if err := d.manager.CommitInstall(q.Revision, nextPlan, inst); err != nil {
			return nil, errors.New("Clash 已重载，但本机方案保存失败，请核对运行状态。" + err.Error())
		}
		return map[string]any{"ok": true}, nil
	}
	return nil, errors.New("未知 Clash 操作")
}

func (d *Desktop) Command(raw string) (any, error) {
	<-d.initialized
	var q core.Request
	if len(raw) > 13<<20 || json.Unmarshal([]byte(raw), &q) != nil {
		return nil, errors.New("请求格式或大小无效")
	}
	if q.Op == "shared-preview" || q.Op == "shared-save" || q.Op == "set-clash-home" {
		d.syncEnv()
	}
	switch q.Op {
	case "list-processes":
		items, err := clash.ListRunningProcesses()
		if err != nil {
			return nil, errors.New("无法读取当前运行进程列表")
		}
		return map[string]any{"items": items}, nil
	case "shared-status", "shared-check", "shared-check-all", "shared-select", "shared-apply", "shared-revert", "delay", "delay-batch", "connections", "connection-close":
		return d.handleClashOp(q)
	}
	if q.Op == "pick-pack" || q.Op == "pick-yaml" || q.Op == "export" || q.Op == "shared-mobile" {
		if !d.dialog.TryLock() {
			return nil, errors.New("已有文件窗口打开")
		}
		defer d.dialog.Unlock()
	}
	if q.Op == "pick-pack" || q.Op == "pick-yaml" {
		state := d.manager.State()
		if state["ready"] != true || state["demo"] == true || state["readOnly"] == true {
			return nil, errors.New("当前资料库不允许导入")
		}
		pack := q.Op == "pick-pack"
		title, pattern := "选择本地 YAML", "*.yaml;*.yml"
		if pack {
			title, pattern = "选择备份文件", "*.pm.json;*.json"
		}
		path, err := d.chooseFile(title, pattern, "")
		if err != nil {
			return nil, errors.New("文件选择失败，请重试")
		}
		if path == "" {
			return nil, nil
		}
		return core.ReadSelection(path, pack, d.yamlLimit)
	}
	if q.Op != "shared-mobile" && q.Op != "export" {
		return d.manager.Command(q)
	}
	b, e := d.manager.Export(q)
	if e != nil {
		return nil, e
	}
	defer clear(b)
	ext, name := ".pm.json", "ProxyManager"
	if q.Op == "shared-mobile" {
		ext, name = ".yaml", "Mobile"
	}
	dest, e := d.chooseFile("保存到新文件", "*"+ext, name+ext)
	if e != nil || dest == "" {
		return nil, errors.New("未保存文件")
	}
	if filepath.Ext(dest) == "" {
		dest += ext
	}
	if !strings.EqualFold(filepath.Ext(dest), ext) {
		return nil, errors.New("文件扩展名应为 " + ext)
	}
	f, e := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return nil, errors.New("请选择新的文件名，已有文件不会被覆盖")
	}
	_, e = f.Write(b)
	if errors.Join(e, f.Sync(), f.Close()) != nil {
		os.Remove(dest)
		return nil, errors.New("文件写入失败")
	}
	return true, nil
}

func fail(message string) {
	title, _ := win.UTF16PtrFromString("ProxyManager")
	body, _ := win.UTF16PtrFromString(message)
	win.MessageBox(0, body, title, win.MB_ICONERROR|win.MB_OK)
	os.Exit(1)
}

var (
	kernel32Trim              = win.NewLazySystemDLL("kernel32.dll")
	procSetProcessWorkingSize = kernel32Trim.NewProc("SetProcessWorkingSetSize")
)

func trimWorkingSet() {
	goruntime.GC()
	debug.FreeOSMemory()
	_, _, _ = procSetProcessWorkingSize.Call(uintptr(win.CurrentProcess()), ^uintptr(0), ^uintptr(0))
}

func main() {
	debug.SetGCPercent(30)
	debug.SetMemoryLimit(48 << 20)
	_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--disable-extensions --disable-background-networking --js-flags=--max-old-space-size=96")
	demo := len(os.Args) == 2 && os.Args[1] == "--demo"
	if len(os.Args) > 1 && !demo {
		fail("桌面版仅支持 --demo 参数。")
	}
	profile, err := core.Resolve(os.Getenv("LOCALAPPDATA"), demo)
	if err != nil {
		fail(err.Error())
	}
	ui, _ := fs.Sub(resources, "assets")
	if _, err := fs.Stat(ui, "index.html"); err != nil {
		fail("缺少界面资源，请使用桌面构建脚本重新打包。")
	}
	cfg, err := core.LoadConfig("")
	if err != nil {
		fail(err.Error())
	}
	title := "ProxyManager"
	if demo {
		title = "ProxyManager（演示）"
	}
	messages := windows.DefaultMessages()
	messages.Error = "ProxyManager · 缺少运行环境"
	messages.ContactAdmin = "请安装或更新 Microsoft Edge WebView2 Runtime 后重新启动 ProxyManager。"
	messages.Webview2NotInstalled = messages.ContactAdmin
	ready := make(chan context.Context, 1)
	desktop := &Desktop{
		ctrl:        clash.NewController(cfg),
		dataDir:     profile.Root,
		backupDir:   filepath.Join(profile.Root, "script-backups"),
		yamlLimit:   cfg.Feed.MaxBytes,
		initialized: make(chan struct{}),
	}
	desktop.tray = NewTray(title, TrayCallbacks{
		OnShow: func() {
			if !desktop.dialog.TryLock() {
				return
			}
			defer desktop.dialog.Unlock()
			<-desktop.initialized
			runtime.WindowUnminimise(desktop.ctx)
			runtime.WindowShow(desktop.ctx)
		},
		OnOpenData: func() {
			_ = exec.Command("explorer.exe", desktop.dataDir).Start()
		},
		OnQuit: func() {
			<-desktop.initialized
			desktop.quitting.Store(true)
			runtime.Quit(desktop.ctx)
		},
	})
	err = wails.Run(&options.App{
		Title:            title,
		Width:            1160,
		Height:           780,
		MinWidth:         890,
		MinHeight:        600,
		BackgroundColour: &options.RGBA{R: 17, G: 17, B: 19, A: 255},
		AssetServer:      &assetserver.Options{Assets: ui},
		Windows: &windows.Options{
			Theme: windows.SystemDefault,
			CustomTheme: &windows.ThemeSettings{
				DarkModeTitleBar:           windows.RGB(17, 17, 19),
				DarkModeTitleBarInactive:   windows.RGB(24, 24, 27),
				DarkModeTitleText:          windows.RGB(244, 244, 245),
				DarkModeTitleTextInactive:  windows.RGB(161, 161, 170),
				DarkModeBorder:             windows.RGB(39, 39, 42),
				DarkModeBorderInactive:     windows.RGB(39, 39, 42),
				LightModeTitleBar:          windows.RGB(243, 245, 248),
				LightModeTitleBarInactive:  windows.RGB(235, 238, 243),
				LightModeTitleText:         windows.RGB(15, 23, 42),
				LightModeTitleTextInactive: windows.RGB(100, 116, 139),
				LightModeBorder:            windows.RGB(226, 230, 238),
				LightModeBorderInactive:    windows.RGB(226, 230, 238),
			},
			Messages:                   messages,
			WebviewUserDataPath:        filepath.Join(filepath.Dir(profile.Root), "webview", filepath.Base(profile.Root)),
			WebviewGpuIsDisabled:       true,
		},
		Bind: []any{desktop},
		OnStartup: func(ctx context.Context) {
			desktop.ctx = ctx
			desktop.manager = core.Open(profile, cfg)
			close(desktop.initialized)
			ready <- ctx
			time.AfterFunc(5*time.Second, trimWorkingSet)
		},
		OnBeforeClose: func(ctx context.Context) bool {
			if !desktop.quitting.Load() && desktop.closeToTray.Load() {
				runtime.WindowHide(ctx)
				go trimWorkingSet()
				return true
			}
			return false
		},
		OnShutdown: func(ctx context.Context) {
			<-desktop.initialized
			if desktop.tray != nil {
				desktop.tray.Close()
			}
			desktop.manager.Close()
		},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: profile.LockID,
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				if !desktop.dialog.TryLock() {
					return
				}
				defer desktop.dialog.Unlock()
				ctx := <-ready
				ready <- ctx
				runtime.WindowUnminimise(ctx)
				runtime.WindowShow(ctx)
			},
		},
	})
	if err != nil {
		fail("桌面窗口启动失败，请检查 WebView2 运行环境及用户缓存目录。")
	}
}