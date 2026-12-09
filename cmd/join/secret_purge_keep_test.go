//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPurgeExeLocalSecretsKeepsJoinJSON 兜底：清理凭据绝不能误删 join.json。
//
// join.json 由 rf4ss 发布包生成（服务器地址 + 配置签名公钥），是合法分发内容；
// 误删会让新用户拿不到本机服务端配置，join 直接连不上。
func TestPurgeExeLocalSecretsKeepsJoinJSON(t *testing.T) {
	dir := t.TempDir()

	keep := map[string]string{
		"join.json":        `{"config_url":"https://127.0.0.1:443/","config_key":"k"}`,
		"join.json.bak":    `{}`,
		"join-backup.json": `{}`,
		"config.yaml":      "x",
		"join.exe":         "bin",
		"server.crt":       "cert", // 服务端证书不是登录缓存
	}
	for name, body := range keep {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 真正该删的
	secrets := []string{"login.bin", "login-cert-aabb.crt", "join-active-ccdd.crt"}
	for _, name := range secrets {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("s"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	purgeExeLocalSecrets(dir, nil)

	for name := range keep {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("误删了合法文件 %s: %v", name, err)
		}
	}
	for _, name := range secrets {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("凭据未被清理: %s", name)
		}
	}
}
