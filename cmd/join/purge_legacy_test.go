//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPurgeExeLocalSecretsScansLegacyStateDir 旧凭据的主要落点是 exe/.rf4-join，
// 只扫 exe 直属文件会漏掉它们。
//
// 事故背景：老版本 join.exe 把 login.bin 与证书缓存写在 exe/.rf4-join/ 里。
// 打包分发时整个 exe 目录被复制，收到包的人运行后就会免密登进打包者的账号。
// 只在 exe 目录直属里扫 login.bin 是清不掉的——必须下钻到 .rf4-join 子目录。
func TestPurgeExeLocalSecretsScansLegacyStateDir(t *testing.T) {
	exe := t.TempDir()
	legacy := filepath.Join(exe, ".rf4-join")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}

	secrets := []string{
		filepath.Join(legacy, "login.bin"),
		filepath.Join(legacy, "login-cert-0123456789abcdef.crt"),
		filepath.Join(legacy, "join-active-fedcba9876543210.crt"),
	}
	for _, path := range secrets {
		if err := os.WriteFile(path, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// join.json 是服务端配置，必须活着；通用缓存（主题等）不是凭据，也不该动。
	keep := []string{
		filepath.Join(legacy, "join.json"),
		filepath.Join(legacy, "ui_prefs.json"),
	}
	for _, path := range keep {
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	removed := purgeExeLocalSecrets(exe, nil)
	if len(removed) != len(secrets) {
		t.Fatalf("应清理 %d 个旧凭据，实得 %d: %v", len(secrets), len(removed), removed)
	}
	for _, path := range secrets {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("旧凭据未被清理: %s", path)
		}
	}
	for _, path := range keep {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("不应删除 %s: %v", path, err)
		}
	}
	// 目录里还有合法文件（join.json / ui_prefs.json），不能整个删掉。
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("还有合法文件时不该删除 .rf4-join 目录: %v", err)
	}
}

// TestPurgeExeLocalSecretsRemovesLegacyDirWhenEmpty 凭据清空后 .rf4-join 只剩空壳，
// 应该整个删掉——它没有任何发布必需品。
func TestPurgeExeLocalSecretsRemovesLegacyDirWhenEmpty(t *testing.T) {
	exe := t.TempDir()
	legacy := filepath.Join(exe, ".rf4-join")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "login.bin"), []byte("token"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exe, "join.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	removed := purgeExeLocalSecrets(exe, nil)
	if len(removed) != 1 {
		t.Fatalf("应清理 1 个凭据，实得 %v", removed)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("凭据清空后应删除 .rf4-join 目录: %v", err)
	}
	if _, err := os.Stat(filepath.Join(exe, "join.json")); err != nil {
		t.Fatalf("exe 目录的 join.json 不能被误删: %v", err)
	}
}

// TestPurgeExeLocalSecretsStillScansExeRoot 老版本的残留也可能直接写在 exe 目录下，
// 收窄到 .rf4-join 之后不能把这条路径丢掉。
func TestPurgeExeLocalSecretsStillScansExeRoot(t *testing.T) {
	exe := t.TempDir()
	legacy := filepath.Join(exe, ".rf4-join")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exe, "login.bin"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "login.bin"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}

	removed := purgeExeLocalSecrets(exe, nil)
	if len(removed) != 2 {
		t.Fatalf("exe 直属与 .rf4-join 里的凭据都要清，实得 %v", removed)
	}
	// 返回的是相对路径，便于日志里不输出本机绝对路径。
	for _, rel := range removed {
		if filepath.IsAbs(rel) {
			t.Fatalf("返回路径不该是绝对路径: %s", rel)
		}
	}
}

// TestUpgradeDocsDoNotTellUsersToDeleteWAL 文档不能指导用户手工删 -wal/-shm。
//
// 这条是评审 P1 的回归：PR 已实测「保留 WAL 有 6 行、删掉只剩 1 行」，
// 但 upgrade.md 与面板同时教用户先删 WAL。文案必须统一成
// 「保留旁路文件，迁移报损坏时由启动器自动备份、修复和回滚」。
func TestUpgradeDocsDoNotTellUsersToDeleteWAL(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "upgrade.md"))
	if err != nil {
		t.Fatalf("读 upgrade.md: %v", err)
	}
	text := string(doc)

	// 1. 必须先讲「不要删」，而不是「删掉」。
	for _, want := range []string{"不要自己动手删", "不要手工删"} {
		if !strings.Contains(text, want) {
			t.Fatalf("upgrade.md 缺少「%s」的明确指引", want)
		}
	}
	// 2. 不能再出现「删掉残留的 -wal/-shm 就能正常迁移」这种一句话修法。
	for _, banned := range []string{
		"删掉残留的 `-wal`/`-shm` 就能正常迁移",
		"删掉它们（这两个是 SQLite 的 WAL 临时文件",
	} {
		if strings.Contains(text, banned) {
			t.Fatalf("upgrade.md 仍在指导用户删 WAL: %q", banned)
		}
	}
	// 3. 必须说明「启动器会先备份、只在报损坏时清理」这条自动路径。
	if !strings.Contains(text, "备份失败会直接中止迁移") {
		t.Fatal("upgrade.md 应说明备份失败会中止迁移")
	}
}
