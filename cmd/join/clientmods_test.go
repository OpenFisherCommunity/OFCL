//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeTestMod(t *testing.T, dir, name string, body []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadModManifestSkipsMissingOrBroken(t *testing.T) {
	dir := t.TempDir()
	if _, ok := loadModManifest(filepath.Join(dir, "missing.json")); ok {
		t.Fatal("缺失清单不应被识别")
	}
	broken := writeTestMod(t, dir, "client-mods.json", []byte("{broken"))
	if _, ok := loadModManifest(broken); ok {
		t.Fatal("损坏清单不应被识别")
	}
	unknown := writeTestMod(t, dir, "schema.json", []byte(`{"schema":2,"mods":[]}`))
	if _, ok := loadModManifest(unknown); ok {
		t.Fatal("未知 schema 不应被识别")
	}
}

func TestApplyModsCopiesNewFileAndWritesState(t *testing.T) {
	exe := t.TempDir()
	game := t.TempDir()
	src := writeTestMod(t, exe, filepath.Join("mods", "avatar_mod.dll"), []byte("DLL-V1"))
	hash, err := sha256File(src)
	if err != nil {
		t.Fatal(err)
	}
	m := modManifest{Schema: 1, Mods: []modEntry{{
		Name: "avatar", Kind: "dll", Src: `mods\avatar_mod.dll`,
		Dst: `.rf4-mod\avatar_mod.dll`, SHA256: hash, Inject: true,
	}}}

	step, plans, err := applyMods(exe, game, m, true)
	if err != nil {
		t.Fatal(err)
	}
	if step == nil || step.State != "repaired" {
		t.Fatalf("首次部署应产生 repaired，step=%+v", step)
	}
	if len(plans) != 1 || plans[0].UpToDate {
		t.Fatalf("计划不正确: %+v", plans)
	}
	got, err := os.ReadFile(filepath.Join(game, ".rf4-mod", "avatar_mod.dll"))
	if err != nil || string(got) != "DLL-V1" {
		t.Fatalf("目标文件未就位: %q %v", got, err)
	}
	var state modState
	b, err := os.ReadFile(filepath.Join(game, ".rf4-mod", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Mods) != 1 || state.Mods[0].SHA256 != hash || state.Mods[0].Name != "avatar" {
		t.Fatalf("状态记录不正确: %+v", state)
	}
}

func TestApplyModsSkipsUpToDate(t *testing.T) {
	exe := t.TempDir()
	game := t.TempDir()
	writeTestMod(t, exe, filepath.Join("mods", "a.bundle"), []byte("BUNDLE"))
	writeTestMod(t, game, filepath.Join(".rf4-mod", "a.bundle"), []byte("BUNDLE"))
	m := modManifest{Schema: 1, Mods: []modEntry{{
		Name: "a", Kind: "bundle", Src: `mods\a.bundle`, Dst: `.rf4-mod\a.bundle`,
	}}}

	step, plans, err := applyMods(exe, game, m, true)
	if err != nil {
		t.Fatal(err)
	}
	if step != nil {
		t.Fatalf("内容一致时不应产生步骤: %+v", step)
	}
	if len(plans) != 1 || !plans[0].UpToDate {
		t.Fatalf("应判定为最新: %+v", plans)
	}
}

func TestApplyModsBacksUpTamperedTarget(t *testing.T) {
	exe := t.TempDir()
	game := t.TempDir()
	writeTestMod(t, exe, filepath.Join("mods", "a.dll"), []byte("GOOD"))
	tampered := writeTestMod(t, game, filepath.Join(".rf4-mod", "a.dll"), []byte("TAMPERED"))
	m := modManifest{Schema: 1, Mods: []modEntry{{
		Name: "a", Kind: "dll", Src: `mods\a.dll`, Dst: `.rf4-mod\a.dll`,
	}}}

	if _, _, err := applyMods(exe, game, m, true); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(game, ".rf4-mod", "a.dll"))
	if string(got) != "GOOD" {
		t.Fatalf("未覆盖为清单版本: %q", got)
	}
	backups, _ := filepath.Glob(filepath.Join(game, ".rf4-mod", ".backup", "*", "*a.dll"))
	if len(backups) != 1 {
		t.Fatalf("应保留一份旧文件备份，got=%v", backups)
	}
	saved, _ := os.ReadFile(backups[0])
	if string(saved) != "TAMPERED" {
		t.Fatalf("备份内容不一致: %q", saved)
	}
	_ = tampered
}

func TestApplyModsRejectsSourceHashMismatch(t *testing.T) {
	exe := t.TempDir()
	game := t.TempDir()
	writeTestMod(t, exe, filepath.Join("mods", "a.dll"), []byte("REAL"))
	m := modManifest{Schema: 1, Mods: []modEntry{{
		Name: "a", Kind: "dll", Src: `mods\a.dll`, Dst: `.rf4-mod\a.dll`,
		SHA256: "0000000000000000000000000000000000000000000000000000000000000000",
	}}}

	if _, _, err := applyMods(exe, game, m, true); err == nil {
		t.Fatal("哈希不符应报错")
	}
	if _, err := os.Stat(filepath.Join(game, ".rf4-mod", "a.dll")); err == nil {
		t.Fatal("校验失败时不应写入目标文件")
	}
}

func TestApplyModsRejectsEscapingDst(t *testing.T) {
	exe := t.TempDir()
	game := t.TempDir()
	writeTestMod(t, exe, filepath.Join("mods", "a.dll"), []byte("X"))
	for _, dst := range []string{`..\evil.dll`, `C:\Windows\evil.dll`} {
		m := modManifest{Schema: 1, Mods: []modEntry{{
			Name: "a", Kind: "dll", Src: `mods\a.dll`, Dst: dst,
		}}}
		if _, _, err := applyMods(exe, game, m, true); err == nil {
			t.Fatalf("越界路径应被拒绝: %s", dst)
		}
	}
}

func TestApplyModsDryRunDoesNotWrite(t *testing.T) {
	exe := t.TempDir()
	game := t.TempDir()
	writeTestMod(t, exe, filepath.Join("mods", "a.dll"), []byte("X"))
	m := modManifest{Schema: 1, Mods: []modEntry{{
		Name: "a", Kind: "dll", Src: `mods\a.dll`, Dst: `.rf4-mod\a.dll`,
	}}}

	step, _, err := applyMods(exe, game, m, false)
	if err != nil || step == nil {
		t.Fatalf("dry-run 应报告待部署: step=%+v err=%v", step, err)
	}
	if _, err := os.Stat(filepath.Join(game, ".rf4-mod", "a.dll")); err == nil {
		t.Fatal("dry-run 不应写文件")
	}
}
