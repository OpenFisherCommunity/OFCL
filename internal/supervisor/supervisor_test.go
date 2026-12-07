package supervisor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewSupervisesServerProcesses(t *testing.T) {
	s := New(t.TempDir(), "config.yaml", "")
	status := s.Status()
	if len(status) != 3 {
		t.Fatalf("process count=%d, want 3", len(status))
	}
	want := []string{"gameserver", "gateway", "admin"}
	for i, name := range want {
		if status[i].Name != name {
			t.Fatalf("status[%d]=%q, want %q", i, status[i].Name, name)
		}
	}
}

func TestHelperPrintWorkDir(t *testing.T) {
	if os.Getenv("RF4_SUPERVISOR_TEST_PRINT_WD") != "1" {
		return
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("WORKDIR=%s\n", wd)
}

func TestSetWorkDirAppliesToRunOnce(t *testing.T) {
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wantDir := t.TempDir()
	s := New(filepath.Dir(selfExe), "config.yaml", "")
	s.SetWorkDir(wantDir)
	t.Setenv("RF4_SUPERVISOR_TEST_PRINT_WD", "1")
	out, err := s.RunOnce(filepath.Base(selfExe), "-test.run=^TestHelperPrintWorkDir$")
	if err != nil {
		t.Fatalf("RunOnce failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "WORKDIR="+wantDir) {
		t.Fatalf("RunOnce did not use SetWorkDir(%q): out=%q", wantDir, string(out))
	}
}

func TestHelperPrintEnv(t *testing.T) {
	if os.Getenv("RF4_SUPERVISOR_TEST_PRINT_ENV") != "1" {
		return
	}
	fmt.Printf("ENVVAL=%s\n", os.Getenv("RF4_SUPERVISOR_CUSTOM_VAR"))
}

func TestSetEnvAppliesToRunOnce(t *testing.T) {
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := New(filepath.Dir(selfExe), "config.yaml", "")
	s.SetEnv([]string{"RF4_SUPERVISOR_CUSTOM_VAR=hello-rf4ss"})
	t.Setenv("RF4_SUPERVISOR_TEST_PRINT_ENV", "1")
	out, err := s.RunOnce(filepath.Base(selfExe), "-test.run=^TestHelperPrintEnv$")
	if err != nil {
		t.Fatalf("RunOnce failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "ENVVAL=hello-rf4ss") {
		t.Fatalf("RunOnce did not receive SetEnv value: out=%q", string(out))
	}
}
