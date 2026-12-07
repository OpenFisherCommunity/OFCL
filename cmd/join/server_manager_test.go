//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFakeServer 在目录里生成服务端组件的占位文件（不是可执行程序，
// 只用于验证「是否齐全」这一层探测逻辑）。
func writeFakeServer(t *testing.T, dir string, include []string) {
	t.Helper()
	for _, name := range include {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("stub"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestServerManagerUnavailableWithoutBinaries 钉住「不是完整服务端包」时的判定。
// 用户把 join.exe 单独拿出来连别人的服务器时，不能因此报致命错误。
func TestServerManagerUnavailableWithoutBinaries(t *testing.T) {
	dir := t.TempDir()
	m := newServerManager(dir, filepath.Join(dir, "config.yaml"))
	ok, reason := m.Available()
	if ok {
		t.Fatal("目录里没有任何服务端组件时不应报告可用")
	}
	if !strings.Contains(reason, "gameserver.exe") {
		t.Fatalf("原因应指出缺少哪些可执行文件，实际=%q", reason)
	}
	// 不可用时 EnsureStarted 必须直接失败且不 panic。
	started, msg := m.EnsureStarted(0)
	if started {
		t.Fatal("不可用时不应启动成功")
	}
	if msg == "" {
		t.Fatal("不可用时应给出原因")
	}
}

// TestServerManagerReportsMissingSeed 钉住「缺 seed.exe 也算不完整」。
// 只放三个常驻进程、漏掉 seed 时，数据库不会初始化，登录必然失败，
// 这种半成品必须在探测阶段就识别出来。
func TestServerManagerReportsMissingSeed(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe"})
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("env: dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newServerManager(dir, filepath.Join(dir, "config.yaml"))
	ok, reason := m.Available()
	if ok {
		t.Fatal("缺 seed.exe 时不应报告可用")
	}
	if !strings.Contains(reason, "seed.exe") {
		t.Fatalf("原因应指出缺少 seed.exe，实际=%q", reason)
	}
}

// TestServerManagerRequiresConfig 钉住「没有 config.yaml 就不能启动」。
// 服务端四个进程都靠 -config 定位数据库与端口，缺配置时启动必然失败。
func TestServerManagerRequiresConfig(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe", "seed.exe"})
	m := newServerManager(dir, "")
	ok, reason := m.Available()
	if ok {
		t.Fatal("缺 config.yaml 时不应报告可用")
	}
	if !strings.Contains(reason, "config.yaml") {
		t.Fatalf("原因应指出缺少 config.yaml，实际=%q", reason)
	}
}

// TestServerManagerAvailableWithCompletePackage 钉住「齐全即可用」。
func TestServerManagerAvailableWithCompletePackage(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe", "seed.exe"})
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("env: dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newServerManager(dir, filepath.Join(dir, "config.yaml"))
	ok, reason := m.Available()
	if !ok {
		t.Fatalf("完整包应报告可用，实际原因=%q", reason)
	}
	// 尚未启动时三个组件都应显示 stopped，而不是空列表。
	statuses := m.Status()
	if len(statuses) != len(serverComponents) {
		t.Fatalf("组件数量=%d，期望 %d", len(statuses), len(serverComponents))
	}
	for _, s := range statuses {
		if s.State != "stopped" {
			t.Fatalf("未启动时 %s 状态=%q，期望 stopped", s.Name, s.State)
		}
	}
}

// TestServerComponentsOrder 钉住启动顺序：gameserver 必须先于 gateway，
// 因为 gateway 要通过隧道连 gameserver；顺序反了会出现持续的连接失败。
func TestServerComponentsOrder(t *testing.T) {
	want := []string{"gameserver", "gateway", "admin"}
	if len(serverComponents) != len(want) {
		t.Fatalf("组件数量=%d，期望 %d", len(serverComponents), len(want))
	}
	for i, name := range want {
		if serverComponents[i].Name != name {
			t.Fatalf("第 %d 个组件是 %q，期望 %q（依赖顺序不能变）", i, serverComponents[i].Name, name)
		}
	}
}

// TestTailLines 钉住错误摘要只取末尾几行非空内容。
func TestTailLines(t *testing.T) {
	text := "line1\r\n\r\nline2\nline3\n\n"
	if got := tailLines(text, 2); got != "line2 / line3" {
		t.Fatalf("tailLines=%q，期望 %q", got, "line2 / line3")
	}
	if got := tailLines("", 3); got != "" {
		t.Fatalf("空输入应返回空串，实际=%q", got)
	}
}
