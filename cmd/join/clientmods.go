package main

// 客户端模组与内容包部署。
//
// 第三方登录器把内容包和自定义 prefab 塞进客户端，但没有可校验的部署链路。
// 这里用一份可选清单（<exe 目录>/client-mods.json）描述"源文件 → 游戏目录"，
// 启动前按 SHA256 判断是否需要补齐：目标缺失或被改动时先备份再复制，
// 最后把结果写入 .rf4-mod/state.json。
//
// 清单缺失、损坏或 schema 不认识时完全跳过，等价于没有这个功能——不新增
// 启动失败点。真正的还原（GameAssembly.dll）仍由 clientdll.go 负责。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	modManifestFile = "client-mods.json"
	modDir          = ".rf4-mod"
	modStateFile    = "state.json"
	modBackupDir    = ".backup"
	modInjectLog    = "inject.log"
)

type modEntry struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // dll | file | bundle
	Src    string `json:"src"`
	Dst    string `json:"dst"`
	SHA256 string `json:"sha256"`
	Inject bool   `json:"inject"`
}

type modManifest struct {
	Schema int        `json:"schema"`
	Mods   []modEntry `json:"mods"`
}

// modPlan 是一次部署的判定结果：源/目标路径与哈希。
type modPlan struct {
	Entry    modEntry
	SrcPath  string
	DstPath  string
	SrcHash  string
	DstHash  string
	UpToDate bool
}

type modState struct {
	AppliedAt string        `json:"applied_at"`
	Mods      []modStateRow `json:"mods"`
}

type modStateRow struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Dst    string `json:"dst"`
	SHA256 string `json:"sha256"`
	Source string `json:"source"`
}

func loadModManifest(path string) (modManifest, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return modManifest{}, false
	}
	text := strings.TrimPrefix(string(b), "\ufeff")
	var m modManifest
	if json.Unmarshal([]byte(text), &m) != nil {
		return modManifest{}, false
	}
	if m.Schema != 1 {
		return modManifest{}, false
	}
	return m, true
}

func validateModEntry(e modEntry) error {
	if strings.TrimSpace(e.Name) == "" {
		return fmt.Errorf("缺少 name")
	}
	switch strings.ToLower(e.Kind) {
	case "dll", "file", "bundle":
	default:
		return fmt.Errorf("未知 kind: %q", e.Kind)
	}
	if strings.TrimSpace(e.Src) == "" {
		return fmt.Errorf("缺少 src")
	}
	if strings.TrimSpace(e.Dst) == "" {
		return fmt.Errorf("缺少 dst")
	}
	return nil
}

// resolveSrcPath 允许绝对路径，相对路径按 exe 目录解析。
func resolveSrcPath(exeDir, src string) string {
	if filepath.IsAbs(src) {
		return filepath.Clean(src)
	}
	return filepath.Join(exeDir, filepath.Clean(src))
}

// safeJoin 把清单里的相对 dst 拼到游戏目录下，拒绝越界与绝对路径。
func safeJoin(base, rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("dst 必须是相对路径: %s", rel)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("dst 越界: %s", rel)
	}
	return filepath.Join(base, clean), nil
}

func planMods(exeDir, gameDir string, m modManifest) ([]modPlan, error) {
	plans := make([]modPlan, 0, len(m.Mods))
	for i, e := range m.Mods {
		if err := validateModEntry(e); err != nil {
			return nil, fmt.Errorf("%s 第 %d 项无效: %w", modManifestFile, i+1, err)
		}
		src := resolveSrcPath(exeDir, e.Src)
		info, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("模组 %s 源文件缺失: %s", e.Name, src)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("模组 %s 源文件不是普通文件: %s", e.Name, src)
		}
		srcHash, err := sha256File(src)
		if err != nil {
			return nil, fmt.Errorf("读取模组 %s 失败: %w", e.Name, err)
		}
		if e.SHA256 != "" && !strings.EqualFold(e.SHA256, srcHash) {
			return nil, fmt.Errorf("模组 %s 校验失败：清单 %s，实际 %s", e.Name, e.SHA256, srcHash)
		}
		dst, err := safeJoin(gameDir, e.Dst)
		if err != nil {
			return nil, fmt.Errorf("模组 %s: %w", e.Name, err)
		}
		p := modPlan{Entry: e, SrcPath: src, DstPath: dst, SrcHash: srcHash}
		if h, err := sha256File(dst); err == nil {
			p.DstHash = h
			p.UpToDate = strings.EqualFold(h, srcHash)
		}
		plans = append(plans, p)
	}
	return plans, nil
}

func backupName(e modEntry) string {
	name := strings.TrimSpace(e.Name)
	name = strings.NewReplacer("\\", "_", "/", "_", ":", "_", " ", "_").Replace(name)
	return name + "__" + filepath.Base(e.Dst)
}

func writeModState(gameDir string, plans []modPlan, stamp string) error {
	state := modState{AppliedAt: stamp}
	for _, p := range plans {
		state.Mods = append(state.Mods, modStateRow{
			Name:   p.Entry.Name,
			Kind:   p.Entry.Kind,
			Dst:    p.Entry.Dst,
			SHA256: p.SrcHash,
			Source: p.SrcPath,
		})
	}
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(gameDir, modDir), 0o755); err != nil {
		return fmt.Errorf("创建模组目录失败: %w", err)
	}
	return os.WriteFile(filepath.Join(gameDir, modDir, modStateFile), append(b, '\n'), 0o644)
}

// applyMods 按清单补齐缺失或被改动的文件。
// apply=false 时只判定不落盘（--dry-run）。
func applyMods(exeDir, gameDir string, m modManifest, apply bool) (*preflightStep, []modPlan, error) {
	plans, err := planMods(exeDir, gameDir, m)
	if err != nil {
		return nil, nil, err
	}
	pending := 0
	for _, p := range plans {
		if !p.UpToDate {
			pending++
		}
	}
	logf("模组清单: %d 项，待部署 %d 项", len(plans), pending)
	if pending == 0 {
		return nil, plans, nil
	}
	if !apply {
		return &preflightStep{
			Title: "客户端模组待部署",
			Note:  fmt.Sprintf("%d 个文件", pending),
			State: "repaired",
		}, plans, nil
	}

	stamp := time.Now().Format("20060102-150405")
	backupDir := filepath.Join(gameDir, modDir, modBackupDir, stamp)
	for _, p := range plans {
		if p.UpToDate {
			continue
		}
		if p.DstHash != "" {
			if err := os.MkdirAll(backupDir, 0o755); err != nil {
				return nil, nil, fmt.Errorf("创建备份目录失败: %w", err)
			}
			backup := filepath.Join(backupDir, backupName(p.Entry))
			if err := copyFile(p.DstPath, backup); err != nil {
				return nil, nil, fmt.Errorf("备份 %s 失败: %w", p.Entry.Name, err)
			}
		}
		if err := os.MkdirAll(filepath.Dir(p.DstPath), 0o755); err != nil {
			return nil, nil, fmt.Errorf("创建目标目录失败: %w", err)
		}
		if err := copyFile(p.SrcPath, p.DstPath); err != nil {
			return nil, nil, fmt.Errorf("部署 %s 失败（请先关闭游戏再试）: %w", p.Entry.Name, err)
		}
		logf("部署模组 %s: %s → %s", p.Entry.Name, p.SrcPath, p.DstPath)
		after, err := sha256File(p.DstPath)
		if err != nil || !strings.EqualFold(after, p.SrcHash) {
			return nil, nil, fmt.Errorf("部署后校验失败: %s", p.DstPath)
		}
	}
	if err := writeModState(gameDir, plans, stamp); err != nil {
		return nil, nil, err
	}
	return &preflightStep{
		Title: "客户端模组已部署",
		Note:  fmt.Sprintf("%d 个文件", pending),
		State: "repaired",
	}, plans, nil
}

func logInject(gameDir, format string, args ...any) {
	if err := os.MkdirAll(filepath.Join(gameDir, modDir), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(gameDir, modDir, modInjectLog), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// injectMods 把 inject=true 的 DLL 注入已启动的游戏进程。
// 失败只写日志，不阻断游戏启动；DLL 内部会等待 GameAssembly.dll 就绪。
func injectMods(pid int, gameDir string, plans []modPlan) {
	for _, p := range plans {
		if !p.Entry.Inject || !strings.EqualFold(p.Entry.Kind, "dll") {
			continue
		}
		if _, err := os.Stat(p.DstPath); err != nil {
			logInject(gameDir, "skip %s: %v", p.Entry.Name, err)
			continue
		}
		var lastErr error
		for attempt := 0; attempt < 5; attempt++ {
			if attempt > 0 {
				time.Sleep(700 * time.Millisecond)
			}
			if lastErr = injectDLL(pid, p.DstPath); lastErr == nil {
				break
			}
		}
		if lastErr != nil {
			logInject(gameDir, "inject %s failed: %v", p.Entry.Name, lastErr)
			continue
		}
		logInject(gameDir, "inject %s ok (pid=%d)", p.Entry.Name, pid)
	}
}
