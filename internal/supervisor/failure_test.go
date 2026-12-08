package supervisor

import (
	"errors"
	"os"
	"testing"
)

func TestStartAllClassifiesMissingExecutable(t *testing.T) {
	s := New(t.TempDir(), "config.yaml", "")

	err := s.StartAll()
	if err == nil {
		t.Fatal("缺少可执行文件时 StartAll 应失败")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("错误链里应保留 os.ErrNotExist：%v", err)
	}
	failure := s.LastFailure()
	if failure == nil {
		t.Fatal("缺少结构化失败信息")
	}
	if failure.Kind != FailMissingExe {
		t.Fatalf("failure.Kind=%q, want %q", failure.Kind, FailMissingExe)
	}
	if failure.Process != "gameserver" {
		t.Fatalf("failure.Process=%q, want gameserver", failure.Process)
	}
}
