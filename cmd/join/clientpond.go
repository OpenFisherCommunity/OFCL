package main

// 福袋池塘客户端补丁分发（GameAssembly.dll / level3 / resources.assets）。
//
// native 模式下服务端会把 category 73 福袋发进背包，客户端需要福袋池塘补丁
// 才能显示袋子本体并支持 4/8 开袋。补丁文件按清单随启动器分发：
//
//	pond-patch/manifest.json
//	pond-patch/<source...>
//
// 安装前校验源文件 SHA-256，目标文件先备份到 .rf4-local/pond-backup/ 再覆盖，
// 覆盖后再次校验。清单缺失或哈希不符时跳过并记日志，不阻断启动。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	pondPatchDirName    = "pond-patch"
	pondManifestName    = "manifest.json"
	pondBackupDir       = ".rf4-local/pond-backup"
	pondBackupStateFile = "state.json"
)

// pondPatchTargets 是允许写入的游戏文件白名单，防止清单越界改任意文件。
// 新地图（level_ban）除场景文件外还带自己的流式资源与 shared assets，
// 所以 level3 的成对文件都要放行。
var pondPatchTargets = map[string]string{
	"gameassembly.dll":                       "GameAssembly.dll",
	"rf4_x64_data/level3":                    "rf4_x64_Data/level3",
	"rf4_x64_data/level3.ress":               "rf4_x64_Data/level3.resS",
	"rf4_x64_data/sharedassets3.assets":      "rf4_x64_Data/sharedassets3.assets",
	"rf4_x64_data/sharedassets3.assets.ress": "rf4_x64_Data/sharedassets3.assets.resS",
	"rf4_x64_data/resources.assets":          "rf4_x64_Data/resources.assets",
}

type pondPatchEntry struct {
	Source string `json:"source"`
	Target string `json:"target"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type pondPatchManifest struct {
	Schema int              `json:"schema"`
	Files  []pondPatchEntry `json:"files"`
}

type pondPatchPlan struct {
	Entry    pondPatchEntry
	SrcPath  string
	DstPath  string
	SrcHash  string
	DstHash  string
	UpToDate bool
}

type pondBackupState struct {
	InstalledAt string          `json:"installed_at"`
	Files       []pondBackupRow `json:"files"`
}

type pondBackupRow struct {
	Target string `json:"target"`
	Backup string `json:"backup"`
	SHA256 string `json:"sha256"`
}

func normalizePondTarget(target string) (string, bool) {
	key := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(target), "\\", "/"))
	canonical, ok := pondPatchTargets[key]
	return canonical, ok
}

func loadPondManifest(exe string) (pondPatchManifest, string, bool) {
	path := filepath.Join(exe, pondPatchDirName, pondManifestName)
	b, err := os.ReadFile(path)
	if err != nil {
		return pondPatchManifest{}, path, false
	}
	var m pondPatchManifest
	if err := json.Unmarshal([]byte(strings.TrimPrefix(string(b), "\ufeff")), &m); err != nil {
		logf("福袋补丁清单损坏: %s: %v", path, err)
		return pondPatchManifest{}, path, false
	}
	if len(m.Files) == 0 {
		return pondPatchManifest{}, path, false
	}
	return m, path, true
}

func planPondPatch(exe, gameDir string, m pondPatchManifest) ([]pondPatchPlan, error) {
	base := filepath.Join(exe, pondPatchDirName)
	plans := make([]pondPatchPlan, 0, len(m.Files))
	seen := make(map[string]bool, len(m.Files))
	for i, entry := range m.Files {
		target, ok := normalizePondTarget(entry.Target)
		if !ok {
			return nil, fmt.Errorf("%s 第 %d 项目标不在白名单: %s", pondManifestName, i+1, entry.Target)
		}
		if seen[target] {
			return nil, fmt.Errorf("%s 目标重复: %s", pondManifestName, target)
		}
		seen[target] = true
		src, err := safeJoin(base, entry.Source)
		if err != nil {
			return nil, fmt.Errorf("%s 第 %d 项源路径无效: %w", pondManifestName, i+1, err)
		}
		info, err := os.Stat(src)
		if err != nil || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("福袋补丁源文件缺失: %s", src)
		}
		if entry.Size > 0 && info.Size() != entry.Size {
			return nil, fmt.Errorf("福袋补丁体积不符: %s 期望 %d 实际 %d", src, entry.Size, info.Size())
		}
		hash, err := sha256File(src)
		if err != nil {
			return nil, fmt.Errorf("读取福袋补丁失败: %w", err)
		}
		if entry.SHA256 != "" && !strings.EqualFold(entry.SHA256, hash) {
			return nil, fmt.Errorf("福袋补丁校验失败: %s 清单 %s 实际 %s", src, entry.SHA256, hash)
		}
		dst := filepath.Join(gameDir, filepath.FromSlash(target))
		plan := pondPatchPlan{Entry: entry, SrcPath: src, DstPath: dst, SrcHash: hash}
		if cur, err := sha256File(dst); err == nil {
			plan.DstHash = cur
			plan.UpToDate = strings.EqualFold(cur, hash)
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// applyPondPatch 安装或只校验福袋补丁；apply=false 时只判定不落盘。
func applyPondPatch(exe, gameDir string, apply bool) (*preflightStep, []pondPatchPlan, error) {
	m, manifestPath, ok := loadPondManifest(exe)
	if !ok {
		logf("没有可用的福袋补丁清单: %s", manifestPath)
		return nil, nil, nil
	}
	plans, err := planPondPatch(exe, gameDir, m)
	if err != nil {
		logf("福袋补丁清单无效: %v", err)
		return nil, nil, nil
	}
	pending := 0
	for _, p := range plans {
		if !p.UpToDate {
			pending++
		}
	}
	logf("福袋补丁: %d 项，待安装 %d 项", len(plans), pending)
	if pending == 0 {
		return nil, plans, nil
	}
	if !apply {
		return &preflightStep{
			Title: "福袋客户端补丁待安装",
			Note:  fmt.Sprintf("%d 个文件", pending),
			State: "repaired",
		}, plans, nil
	}
	stamp := time.Now().Format("20060102-150405")
	backupRoot := filepath.Join(gameDir, filepath.FromSlash(pondBackupDir))
	state := pondBackupState{InstalledAt: stamp}
	for _, p := range plans {
		if p.UpToDate {
			continue
		}
		if p.DstHash != "" {
			if err := os.MkdirAll(backupRoot, 0o755); err != nil {
				return nil, nil, fmt.Errorf("创建福袋补丁备份目录失败: %w", err)
			}
			backup := filepath.Join(backupRoot,
				fmt.Sprintf("%s.%s", filepath.Base(p.DstPath), stamp))
			if err := copyFile(p.DstPath, backup); err != nil {
				return nil, nil, fmt.Errorf("备份 %s 失败: %w", filepath.Base(p.DstPath), err)
			}
			state.Files = append(state.Files, pondBackupRow{
				Target: p.Entry.Target, Backup: filepath.ToSlash(backup), SHA256: p.DstHash,
			})
		}
		if err := os.MkdirAll(filepath.Dir(p.DstPath), 0o755); err != nil {
			return nil, nil, fmt.Errorf("创建目标目录失败: %w", err)
		}
		if err := copyFile(p.SrcPath, p.DstPath); err != nil {
			return nil, nil, fmt.Errorf("安装 %s 失败（请先关闭游戏再试）: %w", filepath.Base(p.DstPath), err)
		}
		after, err := sha256File(p.DstPath)
		if err != nil || !strings.EqualFold(after, p.SrcHash) {
			return nil, nil, fmt.Errorf("安装后校验失败: %s", p.DstPath)
		}
		logf("安装福袋补丁 %s: %s → %s", filepath.Base(p.DstPath), p.SrcPath, p.DstPath)
	}
	if err := writePondBackupState(gameDir, state); err != nil {
		return nil, nil, err
	}
	return &preflightStep{
		Title: "福袋客户端补丁已安装",
		Note:  fmt.Sprintf("%d 个文件，原文件已备份到 %s", pending, pondBackupDir),
		State: "repaired",
	}, plans, nil
}

func writePondBackupState(gameDir string, state pondBackupState) error {
	if len(state.Files) == 0 {
		return nil
	}
	dir := filepath.Join(gameDir, filepath.FromSlash(pondBackupDir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建福袋补丁备份目录失败: %w", err)
	}
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, pondBackupStateFile), append(b, '\n'), 0o644)
}

func readPondBackupState(gameDir string) (pondBackupState, bool) {
	b, err := os.ReadFile(filepath.Join(gameDir, filepath.FromSlash(pondBackupDir), pondBackupStateFile))
	if err != nil {
		return pondBackupState{}, false
	}
	var state pondBackupState
	if json.Unmarshal(b, &state) != nil || len(state.Files) == 0 {
		return pondBackupState{}, false
	}
	return state, true
}

// restorePondPatch 按安装记录把原文件写回；没有记录时返回 nil。
func restorePondPatch(gameDir string) (*preflightStep, error) {
	state, ok := readPondBackupState(gameDir)
	if !ok {
		return nil, nil
	}
	restored := 0
	for _, row := range state.Files {
		target, ok := normalizePondTarget(row.Target)
		if !ok {
			logf("跳过未知福袋补丁目标: %s", row.Target)
			continue
		}
		backup := filepath.FromSlash(row.Backup)
		if !filepath.IsAbs(backup) {
			backup = filepath.Join(gameDir, backup)
		}
		if _, err := os.Stat(backup); err != nil {
			logf("福袋补丁备份缺失，跳过 %s: %v", target, err)
			continue
		}
		dst := filepath.Join(gameDir, filepath.FromSlash(target))
		if err := copyFile(backup, dst); err != nil {
			return nil, fmt.Errorf("还原 %s 失败（请先关闭游戏再试）: %w", filepath.Base(dst), err)
		}
		if row.SHA256 != "" {
			after, err := sha256File(dst)
			if err != nil || !strings.EqualFold(after, row.SHA256) {
				return nil, fmt.Errorf("还原后校验失败: %s", dst)
			}
		}
		restored++
		logf("还原福袋补丁 %s ← %s", dst, backup)
	}
	if restored == 0 {
		return nil, nil
	}
	_ = os.Remove(filepath.Join(gameDir, filepath.FromSlash(pondBackupDir), pondBackupStateFile))
	return &preflightStep{
		Title: "福袋客户端补丁已还原",
		Note:  fmt.Sprintf("%d 个文件", restored),
		State: "repaired",
	}, nil
}

// runPondAction 是 --pond-install / --pond-verify / --pond-restore 的命令行入口。
func runPondAction(action string) {
	cfg, _ := loadConfig()
	game := cfg.GamePath
	if !isGameExe(game) {
		game = findGame()
	}
	if game == "" {
		messageBox("没有找到 rf4_x64.exe，无法处理福袋补丁。", "RF4 一键加入", mbOK|mbIconError)
		return
	}
	gameDir := filepath.Dir(game)
	switch action {
	case "install":
		step, plans, err := applyPondPatch(exeDir(), gameDir, true)
		if err != nil {
			logf("安装福袋补丁失败: %v", err)
			messageBox(err.Error(), "RF4 一键加入", mbOK|mbIconError)
			return
		}
		messageBox(pondPlanSummary("福袋客户端补丁已安装", step, plans), "RF4 一键加入", mbOK|mbIconInfo)
	case "verify":
		step, plans, err := applyPondPatch(exeDir(), gameDir, false)
		if err != nil {
			logf("校验福袋补丁失败: %v", err)
			messageBox(err.Error(), "RF4 一键加入", mbOK|mbIconError)
			return
		}
		messageBox(pondPlanSummary("福袋客户端补丁校验", step, plans), "RF4 一键加入", mbOK|mbIconInfo)
	case "restore":
		step, err := restorePondPatch(gameDir)
		if err != nil {
			logf("还原福袋补丁失败: %v", err)
			messageBox(err.Error(), "RF4 一键加入", mbOK|mbIconError)
			return
		}
		if step == nil {
			messageBox("没有找到福袋补丁安装记录，客户端文件未改动。", "RF4 一键加入", mbOK|mbIconInfo)
			return
		}
		messageBox(step.Title+"\n\n"+step.Note, "RF4 一键加入", mbOK|mbIconInfo)
	}
}

func pondPlanSummary(title string, step *preflightStep, plans []pondPatchPlan) string {
	var b strings.Builder
	b.WriteString(title)
	if step != nil {
		b.WriteString("\n\n")
		b.WriteString(step.Note)
	}
	if len(plans) == 0 {
		b.WriteString("\n\n没有可用的福袋补丁清单（pond-patch/manifest.json）。")
		return b.String()
	}
	for _, p := range plans {
		state := "待安装"
		if p.UpToDate {
			state = "已是最新"
		}
		b.WriteString(fmt.Sprintf("\n- %s：%s", filepath.Base(p.DstPath), state))
	}
	return b.String()
}
