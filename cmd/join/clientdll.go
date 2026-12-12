package main

// 客户端 GameAssembly.dll 完整性自检与自动还原。
//
// 第三方「RF4钓鱼登录器」会把 GameAssembly.dll 替换成 LAN 补丁版：其
// .rf4-local/state.json 记录 version 含 required-launcher，客户端依赖登录器
// 自带的 monitorAuthPort 本地服务。RF4一键加入.exe 直接启动 rf4_x64.exe 时该
// 服务并不存在，登录会 Connection refused 并提示「游戏服务器未响应」。
//
// 这里在启动前识别补丁版，用同目录 server\GameAssembly.dll（原始副本）还原，
// 补丁版先备份到 .rf4-local，便于用户之后继续使用第三方登录器。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 只检查实际游戏程序所在目录，不自动修改玩家文件。
func steamAPI64LaunchWarning(gamePath string) string {
	dllPath := filepath.Join(filepath.Dir(gamePath), "steam_api64.dll")
	info, err := os.Stat(dllPath)
	if os.IsNotExist(err) || (err == nil && info.IsDir()) {
		return ""
	}
	if err != nil {
		return joinText("无法检查 steam_api64.dll，已取消启动。请检查游戏目录的访问权限。") + "\n" + err.Error()
	}
	return joinText("检测到 steam_api64.dll，已阻止启动。该文件可能导致游戏无法正常运行，请删除此文件后重试。") + "\n\n" + dllPath
}

const (
	clientDLLName     = "GameAssembly.dll"
	pristineSubDir    = "server"
	localStateDir     = ".rf4-local"
	launcherStateFile = "state.json"
	patchMarker       = "required-launcher"
	// bundledDLLDir 是随启动器分发的官方 GameAssembly.dll 目录。
	bundledDLLDir = "client-dll"
	// patchSizeSlack 是「同一版本被打补丁」允许的体积差；超过它视为
	// Steam 更新后的新版本，避免用旧副本覆盖新客户端。
	patchSizeSlack = 8 << 20
)

// bundledDLLInfo 返回自带原始副本的 SHA-256 与体积；同目录的 .sha256
// 旁注缓存避免每次启动都重算 90MB 文件。缓存带体积校验，文件被替换即失效。
func bundledDLLInfo(path string) (string, int64, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return "", 0, false
	}
	sidecar := path + ".sha256"
	if b, err := os.ReadFile(sidecar); err == nil {
		fields := strings.Fields(string(b))
		if len(fields) == 2 && len(fields[0]) == 64 && fields[1] == strconv.FormatInt(st.Size(), 10) {
			return strings.ToLower(fields[0]), st.Size(), true
		}
	}
	h, err := sha256File(path)
	if err != nil {
		return "", 0, false
	}
	_ = os.WriteFile(sidecar, []byte(h+" "+strconv.FormatInt(st.Size(), 10)+"\n"), 0o644)
	return h, st.Size(), true
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// launcherState 是第三方登录器写入的补丁状态记录。
type launcherState struct {
	Original        string `json:"original"`
	Current         string `json:"current"`
	Version         string `json:"version"`
	MonitorAuthPort int    `json:"monitorAuthPort"`
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func readLauncherState(gameDir string) (launcherState, bool) {
	b, err := os.ReadFile(filepath.Join(gameDir, localStateDir, launcherStateFile))
	if err != nil {
		return launcherState{}, false
	}
	var st launcherState
	if json.Unmarshal(b, &st) != nil {
		return launcherState{}, false
	}
	return st, true
}

// dllHasPatchMarker 分块扫描文件，判断是否含第三方补丁的版本标记。
func dllHasPatchMarker(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	marker := []byte(patchMarker)
	buf := make([]byte, 1<<20)
	var carry []byte
	for {
		n, err := f.Read(buf)
		if n > 0 {
			chunk := make([]byte, 0, len(carry)+n)
			chunk = append(chunk, carry...)
			chunk = append(chunk, buf[:n]...)
			if bytes.Contains(chunk, marker) {
				return true
			}
			keep := len(marker) - 1
			if len(chunk) > keep {
				carry = append(carry[:0], chunk[len(chunk)-keep:]...)
			} else {
				carry = append(carry[:0], chunk...)
			}
		}
		if err != nil {
			return false
		}
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// checkClientDLL 检查游戏目录的 GameAssembly.dll 是否被第三方登录器打补丁。
// apply=false 时只检测不落盘（供 --dry-run 使用）；apply=true 时备份补丁版并还原。
// 返回 nil 表示无需处理（正常原始客户端）。
func checkClientDLL(gamePath string, apply bool) (*preflightStep, error) {
	gameDir := filepath.Dir(gamePath)
	dllPath := filepath.Join(gameDir, clientDLLName)
	if _, err := os.Stat(dllPath); err != nil {
		// 没有 DLL 时交给后续启动流程自行报错，这里不阻断。
		return nil, nil
	}
	info, err := os.Stat(dllPath)
	if err != nil {
		// 没有 DLL 时交给后续启动流程自行报错，这里不阻断。
		return nil, nil
	}
	actual, err := sha256File(dllPath)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", clientDLLName, err)
	}
	logf("客户端 DLL: %s（%d 字节，sha256=%s）", dllPath, info.Size(), actual)

	// 启动器自带的原始副本：玩过其它服务器的客户端会被改成对方的版本，
	// 这里以自带文件为准直接还原，不依赖用户手动准备 server 目录。
	bundled := filepath.Join(exeDir(), bundledDLLDir, clientDLLName)
	bundledHash, bundledSize, bundledOK := bundledDLLInfo(bundled)
	if bundledOK {
		logf("自带原始副本: %s（%d 字节，sha256=%s）", bundled, bundledSize, bundledHash)
	} else {
		logf("没有可用的自带原始副本: %s", bundled)
	}

	state, hasState := readLauncherState(gameDir)
	logf("第三方登录器状态: 存在=%v 版本=%s 当前=%s 原始=%s", hasState, state.Version, state.Current, state.Original)
	patched := hasState && state.Current != "" &&
		strings.EqualFold(state.Current, actual) &&
		!strings.EqualFold(state.Original, state.Current)
	// state.json 与当前文件对不上时，退回按版本标记判断。
	if !patched && hasState && state.Current != "" && !strings.EqualFold(state.Current, actual) {
		patched = dllHasPatchMarker(dllPath)
	} else if !hasState {
		patched = dllHasPatchMarker(dllPath)
	}
	// 与自带副本内容不一致、但体积接近，说明是被第三方在原文件上改过；
	// 体积差很多则视为 Steam 更新后的新版本，不能拿旧副本覆盖。
	if !patched && bundledOK && !strings.EqualFold(actual, bundledHash) &&
		absInt64(info.Size()-bundledSize) <= patchSizeSlack {
		patched = true
	}
	if !patched {
		logf("客户端 DLL 判定: 原始版本，无需处理")
		return nil, nil
	}
	logf("客户端 DLL 判定: 被第三方登录器修改过")

	pristinePath := bundled
	pristine := bundledHash
	if !bundledOK {
		pristinePath = filepath.Join(gameDir, pristineSubDir, clientDLLName)
		if _, err := os.Stat(pristinePath); err != nil {
			return nil, fmt.Errorf("检测到客户端被第三方登录器修改，但缺少原始副本：\n%s\n请把官方 %s 放到该位置后重试", pristinePath, clientDLLName)
		}
		pristine, err = sha256File(pristinePath)
		if err != nil {
			return nil, fmt.Errorf("读取原始副本失败: %w", err)
		}
		if hasState && state.Original != "" && !strings.EqualFold(state.Original, pristine) {
			return nil, fmt.Errorf("原始副本校验失败：%s 与补丁记录不一致\n请确认 server 目录未被替换", pristinePath)
		}
	}

	if !apply {
		return &preflightStep{
			Title: "检测到客户端被第三方登录器修改",
			Note:  clientDLLName + " 待还原",
			State: "repaired",
		}, nil
	}

	backupDir := filepath.Join(gameDir, localStateDir)
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建备份目录失败: %w", err)
	}
	backupPath := filepath.Join(backupDir,
		fmt.Sprintf("%s.patched-%s", clientDLLName, time.Now().Format("20060102-150405")))
	if err := copyFile(dllPath, backupPath); err != nil {
		return nil, fmt.Errorf("备份补丁版 %s 失败: %w", clientDLLName, err)
	}
	if err := copyFile(pristinePath, dllPath); err != nil {
		return nil, fmt.Errorf("还原 %s 失败（请先关闭游戏再试）: %w", clientDLLName, err)
	}
	logf("已还原 %s：备份=%s 来源=%s", dllPath, backupPath, pristinePath)
	after, err := sha256File(dllPath)
	if err != nil || !strings.EqualFold(after, pristine) {
		return nil, fmt.Errorf("还原后校验失败：%s", dllPath)
	}
	return &preflightStep{
		Title: "客户端已被第三方登录器修改，已自动还原",
		Note:  fmt.Sprintf("%s 已还原为原始版本，补丁版备份在 %s", clientDLLName, filepath.Base(backupPath)),
		State: "repaired",
	}, nil
}
