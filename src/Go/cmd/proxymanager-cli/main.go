package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"proxymanager/internal/clash"
	"proxymanager/internal/core"
)

func runShared(c core.Config, rollback, force bool) error {
	profile, err := core.Resolve(os.Getenv("LOCALAPPDATA"), false)
	if err != nil {
		return err
	}
	mgr := core.Open(profile, c)
	defer mgr.Close()
	cat, cfg, ok := mgr.Snapshot()
	if !ok {
		return errors.New("本机数据库未就绪或存在异常")
	}
	ctrl := clash.NewController(cfg)
	env := ctrl.Inspect()
	mgr.SetDynamicEnv(env.ExternalPorts, env.Groups)
	cat, cfg, _ = mgr.Snapshot()
	var nextPlan *core.Plan
	var patch *core.PatchSet
	if !rollback {
		if cat.Shared == nil {
			return errors.New("当前尚未保存共享分流方案")
		}
		pv, err := cfg.Compile(cat, cat.Shared)
		if err != nil {
			return err
		}
		nextPlan = cat.Shared
		patch = pv.Patch
	}
	files, err := clash.LoadSharedFiles(cfg, ctrl)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	inst, err := clash.ApplyOrRevert(ctx, cfg, clash.ApplyDeps{
		Ctrl:      ctrl,
		Listeners: clash.Listeners,
		Lock:      clash.AcquireExclusive,
		BackupDir: filepath.Join(profile.Root, "script-backups"),
		Force:     force,
		SyntaxCheck: func(ctx context.Context, coreExe, profilesDir, yamlText string) error {
			return clash.CheckSyntax(ctx, coreExe, profilesDir, yamlText, cfg.Managed.Temp)
		},
	}, files, cat.Installed, cat.Shared, nextPlan, patch, rollback)
	if err != nil {
		return err
	}
	if err := mgr.CommitInstall(cat.Revision, nextPlan, inst); err != nil {
		return err
	}
	if rollback {
		fmt.Println("已成功还原 Clash 扩展脚本")
	} else {
		fmt.Println("已成功应用共享分流到 Clash")
	}
	return nil
}

func main() {
	version := flag.Bool("version", false, "显示版本")
	check := flag.Bool("check-config", false, "校验配置")
	printCfg := flag.Bool("print-config", false, "打印脱敏摘要")
	dst := flag.String("export-diagnostics", "", "写入新的诊断 ZIP")
	applyShared := flag.Bool("apply-shared", false, "将本机共享分流方案应用到 Clash")
	revertShared := flag.Bool("revert-shared", false, "将 Clash 扩展脚本还原到接管前状态")
	force := flag.Bool("force", false, "覆盖非空白或外部修改的扩展脚本（覆盖前自动备份）")
	file := flag.String("config", "", "配置文件")
	flag.Parse()
	if *version {
		fmt.Println("ProxyManager", core.Version)
		return
	}
	c, e := core.LoadConfig(*file)
	if e == nil {
		switch {
		case *applyShared:
			e = runShared(c, false, *force)
		case *revertShared:
			e = runShared(c, true, false)
		case *dst != "":
			e = c.Diagnostics(*dst)
		case *printCfg:
			fmt.Println(c.Report())
		case *check:
			fmt.Println("配置校验通过")
		default:
			flag.Usage()
			os.Exit(2)
		}
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e.Error())
		os.Exit(1)
	}
}