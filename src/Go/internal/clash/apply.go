package clash

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"proxymanager/internal/core"
)

var safeIDRX = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,90}$`)

// LoadSharedFiles reads the active Clash Verge profile metadata and extension script.
func LoadSharedFiles(cfg core.Config, ctrl Controller) (*SharedFiles, error) {
	home := cfg.ResolvedClashHome()
	if home == "" {
		return nil, errors.New("无法确定 Clash 配置目录")
	}
	profilesRaw, err := os.ReadFile(filepath.Join(home, "profiles.yaml"))
	if err != nil {
		return nil, errors.New("无法读取 Clash profiles.yaml")
	}
	var pm struct {
		Current string           `yaml:"current"`
		Items   []map[string]any `yaml:"items"`
	}
	if yaml.Unmarshal(profilesRaw, &pm) != nil || !safeIDRX.MatchString(pm.Current) {
		return nil, errors.New("Clash 当前档案标识无效")
	}
	var item map[string]any
	for _, it := range pm.Items {
		if mapGetString(it, "uid") == pm.Current {
			item = it
			break
		}
	}
	if item == nil {
		return nil, errors.New("未找到当前 Clash 档案")
	}
	opt, _ := item["option"].(map[string]any)
	scriptID := mapGetString(opt, "script")
	if !safeIDRX.MatchString(scriptID) {
		return nil, errors.New("当前档案未绑定有效扩展脚本")
	}
	scriptPath := filepath.Join(cfg.ProfilesPath(), scriptID+".js")
	info, err := os.Lstat(scriptPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("档案脚本不存在或不能是链接")
	}
	scriptBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		return nil, errors.New("无法读取档案脚本")
	}
	rtBytes, err := os.ReadFile(filepath.Join(home, cfg.Clash.RuntimeConfig))
	if err != nil {
		return nil, errors.New("无法读取 Clash 运行时配置")
	}
	corePath := ""
	if ctrl != nil {
		corePath = ctrl.CorePath()
	}
	return &SharedFiles{
		UID:         pm.Current,
		ScriptPath:  scriptPath,
		ScriptBytes: scriptBytes,
		RuntimeYAML: string(rtBytes),
		CorePath:    corePath,
	}, nil
}

// VerifyTakeover checks that the current disk script matches expectedHash before adopting ownership.
func VerifyTakeover(expectedHash, diskPath string) ([]byte, error) {
	info, err := os.Lstat(diskPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("档案脚本不存在或不能是链接")
	}
	data, err := os.ReadFile(diskPath)
	if err != nil {
		return nil, errors.New("无法读取档案脚本")
	}
	if !strings.EqualFold(SHA256Hex(data), expectedHash) {
		return nil, errors.New("当前脚本哈希与原还原点不一致，已拒绝接管")
	}
	return data, nil
}

// WriteScriptVerified writes a timestamped backup, checks before bytes under exclusive open,
// writes after, verifies readback, and restores before on failure.
func WriteScriptVerified(path string, before, after []byte, backupDir string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("档案脚本不能是链接")
	}
	backupPath := ""
	if backupDir != "" {
		if err := os.MkdirAll(backupDir, 0700); err != nil {
			return "", errors.New("无法创建脚本备份目录")
		}
		stamp := time.Now().Format("20060102-150405.000")
		backupPath = filepath.Join(backupDir, fmt.Sprintf("%s.%s.bak", filepath.Base(path), stamp))
		if err := os.WriteFile(backupPath, before, 0600); err != nil {
			return "", errors.New("无法写入脚本备份文件")
		}
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, before) {
		return backupPath, errors.New("脚本已被外部修改，已取消")
	}
	if err := os.WriteFile(path, after, 0600); err != nil {
		_ = os.WriteFile(path, before, 0600)
		return backupPath, fmt.Errorf("脚本写入失败，已尝试恢复原件（备份：%s）", backupPath)
	}
	afterRead, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(afterRead, after) {
		if recErr := os.WriteFile(path, before, 0600); recErr != nil {
			return backupPath, fmt.Errorf("脚本回读不一致且自动恢复失败，请立即从备份恢复：%s", backupPath)
		}
		return backupPath, fmt.Errorf("脚本回读不一致，已恢复原件（备份：%s）", backupPath)
	}
	return backupPath, nil
}

// CheckSyntax validates yamlText using the running Mihomo binary (-t).
func CheckSyntax(ctx context.Context, coreExe, profilesDir, yamlText, tempPrefix string) error {
	if coreExe == "" {
		return errors.New("无法定位 Mihomo 内核程序")
	}
	folder, err := os.MkdirTemp("", tempPrefix+"*")
	if err != nil {
		return errors.New("无法创建临时校验目录")
	}
	defer os.RemoveAll(folder)
	input := filepath.Join(folder, "check.yaml")
	if err := os.WriteFile(input, []byte(yamlText), 0600); err != nil {
		return errors.New("无法写入临时校验文件")
	}
	tCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tCtx, coreExe, "-t", "-d", profilesDir, "-f", input)
	cmd.Env = append(os.Environ(), "SAFE_PATHS="+folder)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err == nil {
		return nil
	}
	last := func(s string) string {
		lines := strings.Split(strings.TrimSpace(s), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			t := strings.TrimSpace(lines[i])
			if t != "" {
				return t
			}
		}
		return ""
	}
	parts := []string{}
	if d := last(stderr.String()); d != "" {
		parts = append(parts, d)
	}
	if d := last(stdout.String()); d != "" {
		parts = append(parts, d)
	}
	detail := strings.Join(parts, " | ")
	if len(detail) > 400 {
		detail = detail[len(detail)-400:]
	}
	if detail != "" {
		return errors.New("Mihomo 校验未通过：" + detail)
	}
	return fmt.Errorf("Mihomo 校验未通过（%v），请检查分组、规则集及监听配置", err)
}

// ApplyDeps bundles injectable side effects for deterministic unit testing.
type ApplyDeps struct {
	Ctrl        Controller
	SyntaxCheck func(ctx context.Context, coreExe, profilesDir, yamlText string) error
	Listeners   func() (map[int]int, error)
	Lock        func() (Guard, error)
	BackupDir   string
	Force       bool
}

// ApplyOrRevert safely applies plan/patch (or reverts when rollback=true) with
// exclusive lock, hash verification, syntax check, timestamped backup, and rollback.
func ApplyOrRevert(
	ctx context.Context,
	cfg core.Config,
	deps ApplyDeps,
	files *SharedFiles,
	installed *core.Installation,
	prevPlan *core.Plan,
	nextPlan *core.Plan,
	patch *core.PatchSet,
	rollback bool,
) (*core.Installation, error) {
	if deps.Lock != nil {
		g, err := deps.Lock()
		if err != nil {
			return nil, err
		}
		defer g.Release()
	}
	if !rollback && nextPlan == nil {
		return nil, errors.New("共享配置为空")
	}
	if rollback && installed == nil {
		return nil, errors.New("当前尚未接管 Clash，无需还原")
	}
	owned := Owned(installed, files.UID, files.ScriptPath, files.ScriptBytes)
	if rollback && !owned {
		return nil, errors.New("当前订阅或脚本已被外部修改，已取消操作")
	}
	if !rollback {
		if installed != nil && !owned && !deps.Force {
			return nil, errors.New("当前订阅或脚本已被外部修改，已取消操作")
		}
		if installed == nil && !IsBlankStub(files.ScriptBytes) && !deps.Force {
			return nil, errors.New("检测到非空白扩展脚本，如需备份原脚本并强制接管请确认覆盖")
		}
	}
	pid, err := deps.Ctrl.MainPID()
	if err != nil || pid <= 0 {
		return nil, errors.New("请先启动 Clash Verge 并检查控制管道")
	}
	if deps.Listeners != nil && !rollback {
		ls, err := deps.Listeners()
		if err != nil {
			return nil, err
		}
		for _, p := range nextPlan.Ports {
			if owner, exists := ls[p.Port]; exists && owner != pid {
				return nil, fmt.Errorf("端口 %d 已被其他进程占用", p.Port)
			}
		}
	}
	candidatePatch := patch
	if rollback {
		candidatePatch = nil
	}
	stripPrev := prevPlan
	if stripPrev == nil && deps.Force {
		stripPrev = &core.Plan{}
	}
	var legacy map[string]bool
	if !rollback {
		legacy = core.LegacyGlobalRules(prevPlan, nextPlan)
	}
	candidateYAML, err := renderYAML(files.RuntimeYAML, candidatePatch, stripPrev, cfg, legacy)
	if err != nil {
		return nil, err
	}
	if deps.SyntaxCheck != nil {
		if err := deps.SyntaxCheck(ctx, files.CorePath, cfg.ProfilesPath(), candidateYAML); err != nil {
			return nil, err
		}
	}
	var afterScript []byte
	if rollback {
		afterScript = installed.Original
	} else {
		afterScript, err = RenderScript(patch, cfg, legacy)
		if err != nil {
			return nil, err
		}
	}
	backupPath, err := WriteScriptVerified(files.ScriptPath, files.ScriptBytes, afterScript, deps.BackupDir)
	if err != nil {
		return nil, err
	}
	revertScript := func(cause error) error {
		if recErr := os.WriteFile(files.ScriptPath, files.ScriptBytes, 0600); recErr != nil {
			return fmt.Errorf("%v；自动回滚脚本失败，请从备份恢复：%s", cause, backupPath)
		}
		_ = deps.Ctrl.Reload(context.Background(), files.RuntimeYAML)
		return fmt.Errorf("%v（已同步回滚原脚本，备份：%s）", cause, backupPath)
	}
	if err := deps.Ctrl.Reload(ctx, candidateYAML); err != nil {
		return nil, revertScript(err)
	}
	if !rollback {
		if deps.Listeners != nil {
			ok := false
			for i := 0; i < 15; i++ {
				ls, lErr := deps.Listeners()
				if lErr == nil {
					allOwned := true
					for _, p := range nextPlan.Ports {
						if ls[p.Port] != pid {
							allOwned = false
							break
						}
					}
					if allOwned {
						ok = true
						break
					}
				}
				time.Sleep(150 * time.Millisecond)
			}
			if !ok {
				return nil, revertScript(errors.New("内核没有接管全部端口"))
			}
		}
		groups, err := deps.Ctrl.ActiveGroups(ctx)
		if err != nil {
			return nil, revertScript(err)
		}
		for _, g := range nextPlan.Groups {
			target := cfg.Target(g.Name)
			now, exists := groups[target]
			if !exists {
				return nil, revertScript(errors.New("策略组未加载：" + g.Name))
			}
			want := cfg.Alias(g.Name, g.Node)
			if now != want {
				if err := deps.Ctrl.SelectGroup(ctx, target, want); err != nil {
					return nil, revertScript(err)
				}
			}
		}
		orig := files.ScriptBytes
		if installed != nil && owned {
			orig = installed.Original
		}
		return &core.Installation{
			UID:      files.UID,
			Script:   filepath.Base(files.ScriptPath),
			Hash:     SHA256Hex(afterScript),
			Original: orig,
		}, nil
	}
	return nil, nil
}
