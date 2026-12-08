package main

import (
	"os"
	"path/filepath"
	"testing"
)

// resolveBinDir 必须认得下面四种发布布局。
//
// 这些都是真实出现过的形态，漏掉任何一种都会让 launcher 在启动第一步报
// 「找不到 seed.exe」——而那时面板还没起来，用户只看得到一堆重启日志，
// 完全不知道是布局问题。
func TestServerProbeExeIsSeed(t *testing.T) {
	// 选 seed.exe 当探针是有意的：四个服务端程序里它一定存在，
	// 且不像 gateway/gameserver 那样容易与别的软件同名。
	if serverProbeExe != "seed.exe" {
		t.Fatalf("探针可执行文件=%q，期望 seed.exe", serverProbeExe)
	}
}

// candidateDirs 复刻 resolveBinDir 的候选顺序，便于在临时目录里逐布局验证。
// 单独列出来是为了让测试不依赖 os.Executable()（测试二进制的位置由 go test 决定）。
func candidateDirs(exeDir string) []string {
	parent := filepath.Dir(exeDir)
	return []string{
		exeDir,
		filepath.Join(exeDir, "bin"),
		parent,
		filepath.Join(parent, "bin"),
	}
}

func resolveIn(exeDir string) string {
	seen := map[string]bool{}
	for _, dir := range candidateDirs(exeDir) {
		key := filepath.Clean(dir)
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, err := os.Stat(filepath.Join(dir, serverProbeExe)); err == nil {
			return dir
		}
	}
	return exeDir
}

// 布局 1：平铺——服务端与 launcher 同目录（rf4ss 自打包）。
func TestLayoutServersBesideLauncher(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, serverProbeExe))
	if got := resolveIn(root); got != root {
		t.Fatalf("平铺布局: got=%q want=%q", got, root)
	}
}

// 布局 2：下探——launcher 在根，服务端在 bin\。
// 这正是之前报「找不到 seed.exe」的那种布局。
func TestLayoutServersUnderBin(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "bin", serverProbeExe))
	if got := resolveIn(root); got != filepath.Join(root, "bin") {
		t.Fatalf("下探布局: got=%q want=%q", got, filepath.Join(root, "bin"))
	}
}

// 布局 3：上探——launcher 在 bin\，服务端在上一层（rf4ss 嵌入 OFCL 的完整包）。
func TestLayoutServersOneLevelUp(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, serverProbeExe))
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveIn(binDir); got != root {
		t.Fatalf("上探布局: got=%q want=%q", got, root)
	}
}

// 布局 4：斜上——launcher 在 <root>\x\，服务端在 <root>\bin\。
func TestLayoutServersSiblingBin(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "bin", serverProbeExe))
	nested := filepath.Join(root, "x")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := resolveIn(nested); got != filepath.Join(root, "bin") {
		t.Fatalf("斜上布局: got=%q want=%q", got, filepath.Join(root, "bin"))
	}
}

// 同目录优先于子目录：两种都存在时，不能因为先找到了 bin\ 就忽略同目录那份。
func TestLayoutSameDirWinsOverBin(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, serverProbeExe))
	mustWrite(t, filepath.Join(root, "bin", serverProbeExe))
	if got := resolveIn(root); got != root {
		t.Fatalf("同目录应优先: got=%q want=%q", got, root)
	}
}

// 都找不到时返回 exe 同目录，让后续报错文案有确定的落点。
func TestLayoutNoneFallsBackToExeDir(t *testing.T) {
	root := t.TempDir()
	if got := resolveIn(root); got != root {
		t.Fatalf("找不到时应回退到 exe 同目录: got=%q want=%q", got, root)
	}
}

func mustWrite(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}
