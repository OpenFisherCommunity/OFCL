//go:build windows

package main

// 一键恢复官方服务器：撤销 RF4一键加入 对系统的改动。
//
// 只撤销本工具写入的内容：
//   - hosts 里生效的 api.rf4game.ru / api.rf4game.com 映射与本工具写入的标记块；
//   - 安装到「当前用户 → 受信任的根证书颁发机构」的本服证书。
//
// 加入流程已把 GameAssembly.dll 还原成原始版本，这里不再改动客户端文件；
// .rf4-local / .rf4-mod 下的备份保留，便于之后继续使用第三方登录器。

import (
	"crypto/sha1"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const hostsMarker = "# RF4 local server"

// restoreHostsText 删除生效的 RF4 映射和本工具写入的标记块，其余条目原样保留。
func restoreHostsText(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") && activeRF4Host.MatchString(trimmed) {
			continue
		}
		if trimmed == hostsMarker {
			continue
		}
		out = append(out, line)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\r\n") + "\r\n"
}

func hostsText() string {
	b, err := os.ReadFile(hostsPath())
	if err != nil {
		return ""
	}
	return string(b)
}

// hostsNeedsRestore 判断 hosts 是否还有需要撤销的 RF4 本地映射或标记。
func hostsNeedsRestore(text string) bool {
	if strings.Contains(text, hostsMarker) {
		return true
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") && activeRF4Host.MatchString(trimmed) {
			return true
		}
	}
	return false
}

// applyRestoreHosts 备份 hosts 后删除 RF4 映射，恢复系统默认（官方）解析。
func applyRestoreHosts() error {
	path := hostsPath()
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	restored := restoreHostsText(string(b))
	if restored == string(b) {
		return nil
	}
	backup := fmt.Sprintf("%s.rf4-backup-%s", path, time.Now().Format("20060102-150405"))
	if err := os.WriteFile(backup, b, 0o644); err != nil {
		return fmt.Errorf("备份 hosts 失败: %w", err)
	}
	return os.WriteFile(path, []byte(restored), 0o644)
}

// runElevatedRestoreHosts 提权执行 --restore-hosts，并等待 hosts 落盘。
// 已经是管理员时直接写，避免再弹一次 UAC。
func runElevatedRestoreHosts() error {
	if windows.GetCurrentProcessToken().IsElevated() {
		return applyRestoreHosts()
	}
	if err := runElevatedArgs("--restore-hosts"); err != nil {
		return err
	}
	for i := 0; i < 200; i++ {
		if !hostsNeedsRestore(hostsText()) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("等待 hosts 还原超时")
}

// certThumbprint 计算本地服务端证书的 SHA1 指纹，用于从证书存储中定位它。
func certThumbprint(path string) (string, error) {
	cert, err := readCertificate(path)
	if err != nil {
		return "", err
	}
	return certSHA1(cert), nil
}

func certSHA1(cert *x509.Certificate) string {
	sum := sha1.Sum(cert.Raw)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func certInUserStore(thumbprint string) bool {
	cmd := exec.Command("certutil.exe", "-user", "-store", "Root", thumbprint)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

func certInMachineStore(thumbprint string) bool {
	cmd := exec.Command("certutil.exe", "-store", "Root", thumbprint)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

func certInStore(thumbprint string) bool {
	return certInUserStore(thumbprint) || certInMachineStore(thumbprint)
}

// candidateThumbprints 收集可能属于本安装包的服务端证书指纹。
// 优先用内嵌证书，这样即使用户只拷贝了 exe，也能定位已安装的证书。
func candidateThumbprints() []string {
	var out []string
	if b, err := base64.StdEncoding.DecodeString(packagedCertB64); err == nil {
		if block, _ := pem.Decode(b); block != nil {
			if cert, err := x509.ParseCertificate(block.Bytes); err == nil {
				out = append(out, certSHA1(cert))
			}
		}
	}
	for _, path := range append([]string{filepath.Join(exeDir(), "server.crt")}, cfgCertPath()) {
		if thumb, err := certThumbprint(path); err == nil {
			out = append(out, thumb)
		}
	}
	// 动态配置缓存可能包含多套服务器证书，按 URL/公钥隔离后都要尝试清理。
	cachePaths, _ := filepath.Glob(filepath.Join(runtimeCacheDir(), "join-*.crt"))
	cachePaths = append(cachePaths, filepath.Join(runtimeCacheDir(), "builtin.crt"))
	for _, path := range cachePaths {
		if thumb, err := certThumbprint(path); err == nil {
			out = append(out, thumb)
		}
	}
	// 本机登录代理的自签证书也一并清理。
	if crt, _, err := proxyCertPaths(); err == nil {
		if thumb, err := certThumbprint(crt); err == nil {
			out = append(out, thumb)
		}
	}
	seen := map[string]bool{}
	unique := out[:0]
	for _, thumb := range out {
		if thumb == "" || seen[thumb] {
			continue
		}
		seen[thumb] = true
		unique = append(unique, thumb)
	}
	return unique
}

func applyRemoveMachineCert(thumb string) error {
	cmd := exec.Command("certutil.exe", "-delstore", "Root", thumb)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("删除系统根证书失败: %v\n%s", err, decodeConsoleOutput(out))
	}
	return nil
}

// removeTrustedCert 从「受信任的根证书颁发机构」（当前用户 / 本机系统存储）移除本服证书。
// 返回 true 表示确实删除了；证书不存在或无法定位时返回 false 且不报错。
func removeTrustedCert() (bool, error) {
	removed := false
	for _, thumb := range candidateThumbprints() {
		if certInUserStore(thumb) {
			cmd := exec.Command("certutil.exe", "-delstore", "-user", "Root", thumb)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			out, err := cmd.CombinedOutput()
			if err != nil {
				return removed, fmt.Errorf("删除证书失败: %v\n%s", err, decodeConsoleOutput(out))
			}
			removed = true
		}
		if certInMachineStore(thumb) {
			if windows.GetCurrentProcessToken().IsElevated() {
				if err := applyRemoveMachineCert(thumb); err != nil {
					return removed, err
				}
				removed = true
			} else {
				if err := runElevatedArgs("--remove-cert " + thumb); err != nil {
					return removed, err
				}
				removedOk := false
				for i := 0; i < 100; i++ {
					if !certInMachineStore(thumb) {
						removedOk = true
						break
					}
					time.Sleep(100 * time.Millisecond)
				}
				if !removedOk {
					return removed, fmt.Errorf("等待管理员删除系统根证书超时")
				}
				removed = true
			}
		}
	}
	return removed, nil
}

// cfgCertPath 返回 join.json 指定的证书路径；读不到时返回空串。
func cfgCertPath() string {
	cfg, _ := loadConfig()
	return cfg.Cert
}

// restoreSummary 执行还原并返回给 UI 展示的摘要。
func restoreSummary() ([]string, error) {
	var steps []string

	if hostsNeedsRestore(hostsText()) {
		if err := runElevatedRestoreHosts(); err != nil {
			return nil, fmt.Errorf("恢复 hosts 需要管理员权限: %w", err)
		}
		steps = append(steps, "hosts 已恢复官方解析")
	} else {
		steps = append(steps, "hosts 已是官方解析")
	}

	removed, err := removeTrustedCert()
	if err != nil {
		return nil, err
	}
	if removed {
		steps = append(steps, "已移除本服证书")
	} else {
		steps = append(steps, "证书存储中没有本服证书")
	}

	// 福袋池塘补丁：只撤销启动器自己安装过的文件。
	if cfg, _ := loadConfig(); cfg.GamePath != "" && isGameExe(cfg.GamePath) {
		if step, err := restorePondPatch(filepath.Dir(cfg.GamePath)); err != nil {
			return nil, err
		} else if step != nil {
			steps = append(steps, step.Title+"（"+step.Note+"）")
		} else {
			steps = append(steps, "没有福袋补丁安装记录")
		}
	}
	return steps, nil
}

// runRestore 执行一键还原，并把结果汇总给用户（命令行 / --restore 入口）。
func runRestore() {
	steps, err := restoreSummary()
	if err != nil {
		messageBox(err.Error(), "RF4 一键还原", mbOK|mbIconError)
		return
	}
	steps = append(steps, "客户端文件保持原始版本；.rf4-local / .rf4-mod 内的备份已保留。")
	messageBox(strings.Join(steps, "\n\n"), "RF4 一键还原", mbOK|mbIconInfo)
}
