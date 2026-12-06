package main

// 福袋池塘客户端补丁：清单校验、备份、覆盖、还原。

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writePondPatchFixture(t *testing.T, exe, gameDir string) pondPatchManifest {
	t.Helper()
	patch := filepath.Join(exe, pondPatchDirName)
	if err := os.MkdirAll(patch, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"GameAssembly.dll": []byte("POND-PATCHED-DLL"),
		"level3":           []byte("POND-LEVEL3"),
		"resources.assets": []byte("POND-ASSETS"),
	}
	targets := map[string]string{
		"GameAssembly.dll": "GameAssembly.dll",
		"level3":           "rf4_x64_Data/level3",
		"resources.assets": "rf4_x64_Data/resources.assets",
	}
	var m pondPatchManifest
	m.Schema = 1
	for src, data := range files {
		path := filepath.Join(patch, src)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		hash, err := sha256File(path)
		if err != nil {
			t.Fatal(err)
		}
		m.Files = append(m.Files, pondPatchEntry{
			Source: src, Target: targets[src], SHA256: hash, Size: int64(len(data)),
		})
	}
	// 目标文件先放官方版本，供备份/还原断言。
	if err := os.MkdirAll(filepath.Join(gameDir, "rf4_x64_Data"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"GameAssembly.dll", "rf4_x64_Data/level3", "rf4_x64_Data/resources.assets"} {
		if err := os.WriteFile(filepath.Join(gameDir, name), []byte("OFFICIAL-"+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(patch, pondManifestName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestPondPatchInstallAndRestore(t *testing.T) {
	exe, gameDir := t.TempDir(), t.TempDir()
	m := writePondPatchFixture(t, exe, gameDir)

	step, plans, err := applyPondPatch(exe, gameDir, true)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	if step == nil || step.State != "repaired" || len(plans) != len(m.Files) {
		t.Fatalf("安装结果异常: step=%+v plans=%d", step, len(plans))
	}
	got, err := os.ReadFile(filepath.Join(gameDir, "GameAssembly.dll"))
	if err != nil || !bytes.Equal(got, []byte("POND-PATCHED-DLL")) {
		t.Fatalf("DLL 未替换: %q err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(gameDir, "rf4_x64_Data", "resources.assets")); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(filepath.Join(gameDir, ".rf4-local", "pond-backup", "GameAssembly.dll.*"))
	if len(backups) != 1 {
		t.Fatalf("应保留一份原文件备份，got=%v", backups)
	}
	if saved, _ := os.ReadFile(backups[0]); !bytes.Equal(saved, []byte("OFFICIAL-GameAssembly.dll")) {
		t.Fatal("备份内容不是原文件")
	}

	// 再次安装应判定为最新。
	step, _, err = applyPondPatch(exe, gameDir, true)
	if err != nil || step != nil {
		t.Fatalf("重复安装不应再写盘: step=%+v err=%v", step, err)
	}

	restoreStep, err := restorePondPatch(gameDir)
	if err != nil {
		t.Fatal(err)
	}
	if restoreStep == nil || restoreStep.State != "repaired" {
		t.Fatalf("还原结果异常: %+v", restoreStep)
	}
	got, err = os.ReadFile(filepath.Join(gameDir, "GameAssembly.dll"))
	if err != nil || !bytes.Equal(got, []byte("OFFICIAL-GameAssembly.dll")) {
		t.Fatalf("DLL 未还原: %q err=%v", got, err)
	}
	if step, err := restorePondPatch(gameDir); err != nil || step != nil {
		t.Fatalf("没有记录时应跳过还原: step=%+v err=%v", step, err)
	}
}

func TestPondPatchRejectsBadManifest(t *testing.T) {
	exe, gameDir := t.TempDir(), t.TempDir()
	m := writePondPatchFixture(t, exe, gameDir)

	// 哈希不符：跳过而不是写坏客户端。
	bad := m
	bad.Files = append([]pondPatchEntry(nil), m.Files...)
	bad.Files[0].SHA256 = "deadbeef"
	raw, _ := json.Marshal(bad)
	if err := os.WriteFile(filepath.Join(exe, pondPatchDirName, pondManifestName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	step, plans, err := applyPondPatch(exe, gameDir, true)
	if err != nil || step != nil || plans != nil {
		t.Fatalf("哈希不符应跳过: step=%+v plans=%v err=%v", step, plans, err)
	}
	if got, _ := os.ReadFile(filepath.Join(gameDir, "GameAssembly.dll")); !bytes.Equal(got, []byte("OFFICIAL-GameAssembly.dll")) {
		t.Fatal("哈希不符时不得覆盖客户端")
	}

	// 白名单外的目标必须拒绝。
	escape := pondPatchManifest{Schema: 1, Files: []pondPatchEntry{{Source: "level3", Target: "../../evil.dll"}}}
	raw, _ = json.Marshal(escape)
	if err := os.WriteFile(filepath.Join(exe, pondPatchDirName, pondManifestName), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := applyPondPatch(exe, gameDir, true); err != nil {
		t.Fatalf("非法清单应跳过而不是报错: %v", err)
	}
}

func TestPondPatchMissingManifestIsSilent(t *testing.T) {
	exe, gameDir := t.TempDir(), t.TempDir()
	step, plans, err := applyPondPatch(exe, gameDir, true)
	if err != nil || step != nil || plans != nil {
		t.Fatalf("没有清单时应静默跳过: step=%+v plans=%v err=%v", step, plans, err)
	}
}
