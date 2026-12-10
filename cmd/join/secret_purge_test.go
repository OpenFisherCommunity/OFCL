//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSecretCacheCandidatesNeverIncludeExe 登录凭据的落点候选必须永远不含
// 可执行文件目录。
//
// 事故背景：join.exe 曾把 login.bin / 证书缓存写在 exe/.rf4-join。开发者在本机
// 跑完再打包分发时，整个目录被复制出去，收到包的人运行后会免密登进打包者的
// 账号——表现就是「联机分包发出去，别人登录乱登」。
func TestSecretCacheCandidatesNeverIncludeExe(t *testing.T) {
	exe := `C:\Games\RF4\bin`
	userCache := `C:\Users\someone\AppData\Local`
	tempDir := `C:\Temp`

	for _, cand := range secretCacheCandidates(userCache, tempDir) {
		if strings.HasPrefix(strings.ToLower(cand), strings.ToLower(exe)) {
			t.Fatalf("凭据目录不能落在 exe 目录内: %s", cand)
		}
		if strings.EqualFold(filepath.Base(cand), ".rf4-join") {
			t.Fatalf("凭据目录不能是可执行文件旁边的 .rf4-join: %s", cand)
		}
	}
}

// TestSecretCachePrefersUserCache 优先用用户缓存目录，而不是临时目录。
func TestSecretCachePrefersUserCache(t *testing.T) {
	cands := secretCacheCandidates(`C:\Users\a\AppData\Local`, `C:\Temp`)
	if len(cands) == 0 {
		t.Fatal("必须有候选目录")
	}
	if !strings.Contains(strings.ToLower(cands[0]), "appdata") {
		t.Fatalf("首选应为用户缓存目录，实得 %s", cands[0])
	}
}

// TestRuntimeCacheMayIncludeExe 通用缓存（主题等非敏感状态）仍可使用 exe 目录，
// 这是既有行为，不要因为收窄凭据目录而误伤。
func TestRuntimeCacheMayIncludeExe(t *testing.T) {
	exe := `C:\Games\RF4\bin`
	found := false
	for _, cand := range runtimeCacheCandidates(exe, `C:\Users\a\AppData\Local`, `C:\Temp`) {
		if strings.EqualFold(cand, filepath.Join(exe, ".rf4-join")) {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("通用缓存候选应保留 exe/.rf4-join")
	}
}

// TestPurgeExeLocalSecretsRemovesCredentials 启动清理必须删掉 exe 目录里的登录凭据，
// 且**保留** join.json（那是 rf4ss 发布包生成的服务端配置，属于合法分发内容）。
func TestPurgeExeLocalSecretsRemovesCredentials(t *testing.T) {
	dir := t.TempDir()

	secrets := []string{"login.bin", "login-cert-abcdef0123456789.crt", "join-active-1122334455667788.crt"}
	for _, name := range secrets {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// join.json 与服务端下发的配置必须活着。
	keep := map[string]string{
		"join.json":   `{"config_key":"abc"}`,
		"join.exe":    "binary",
		"config.yaml": "x",
	}
	for name, body := range keep {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	removed := purgeExeLocalSecrets(dir, nil)
	if len(removed) != len(secrets) {
		t.Fatalf("应清理 %d 个凭据文件，实得 %d: %v", len(secrets), len(removed), removed)
	}
	for _, name := range secrets {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("凭据文件未被清理: %s", name)
		}
	}
	for name := range keep {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("不应删除 %s: %v", name, err)
		}
	}
}

// TestPurgeExeLocalSecretsNoopOnCleanDir 干净目录不应报错或误删。
func TestPurgeExeLocalSecretsNoopOnCleanDir(t *testing.T) {
	dir := t.TempDir()
	if got := purgeExeLocalSecrets(dir, nil); len(got) != 0 {
		t.Fatalf("干净目录不应清理任何文件，实得 %v", got)
	}
	if got := purgeExeLocalSecrets("", nil); len(got) != 0 {
		t.Fatalf("空目录参数应安全返回，实得 %v", got)
	}
}
