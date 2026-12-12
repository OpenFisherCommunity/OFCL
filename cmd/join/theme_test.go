//go:build windows

package main

import (
	"path/filepath"
	"testing"
)

func TestThemeNormalizationAndHexParsing(t *testing.T) {
	if got := normalizeThemeID(""); got != defaultThemeID {
		t.Fatalf("empty theme ID -> %q, want %q", got, defaultThemeID)
	}
	if got := normalizeThemeID("UNKNOWN"); got != defaultThemeID {
		t.Fatalf("unknown theme ID -> %q, want %q", got, defaultThemeID)
	}
	if got := normalizeThemeID("LIGHT"); got != "light" {
		t.Fatalf("LIGHT -> %q, want light", got)
	}

	if got := normalizeHexColor("38bdf8"); got != "#38BDF8" {
		t.Fatalf("normalizeHexColor(38bdf8) = %q, want #38BDF8", got)
	}
	if got := normalizeHexColor(" #a78bfa "); got != "#A78BFA" {
		t.Fatalf("normalizeHexColor(#a78bfa) = %q, want #A78BFA", got)
	}
	for _, bad := range []string{"", "#12345", "#1234567", "#ZZZZZZ"} {
		if got := normalizeHexColor(bad); got != "" {
			t.Fatalf("invalid hex %q -> %q, want empty", bad, got)
		}
	}

	// COLORREF <-> ARGB 往返校验
	const sampleARGB = uint32(0xFF38BDF8)
	cref := argbToColorRef(sampleARGB)
	if cref != 0x00F8BD38 {
		t.Fatalf("argbToColorRef = 0x%08X, want 0x00F8BD38", cref)
	}
	if round := colorRefToARGB(cref); round != sampleARGB {
		t.Fatalf("colorRefToARGB = 0x%08X, want 0x%08X", round, sampleARGB)
	}

	// 亮色强调色应选深色前景色，深色强调色应选白色前景色
	if c := contrastOnColor(0xFFF59E0B); c != 0xFF04150D {
		t.Fatalf("bright amber OnAccent = 0x%08X, want dark ink", c)
	}
	if c := contrastOnColor(0xFF1D4ED8); c != 0xFFFFFFFF {
		t.Fatalf("deep blue OnAccent = 0x%08X, want white", c)
	}
}

func TestResolveAndApplyThemeUpdatesColors(t *testing.T) {
	t.Cleanup(func() { applyTheme(defaultThemeID, "") })

	p := resolveThemePalette("light", "#FF5500")
	if !p.IsLight || p.Accent != 0xFFFF5500 || p.CardBg != 0xFFFFFFFF {
		t.Fatalf("resolved palette unexpected: %+v", p)
	}

	applyTheme("ocean", "#A78BFA")
	if colSidebarBg != 0xFF08101C || colAccent != 0xFFA78BFA || colHoverBase != 0xFFFFFFFF {
		t.Fatalf("applyTheme(ocean) did not update variables: sidebar=0x%08X accent=0x%08X", colSidebarBg, colAccent)
	}

	applyTheme("light", "")
	if colBgTop != 0xFFF4F7FB || colHoverBase != 0xFF0F172A || colAccent != 0xFF18181B {
		t.Fatalf("applyTheme(light) did not update light colors: bg=0x%08X hover=0x%08X accent=0x%08X", colBgTop, colHoverBase, colAccent)
	}
	if defaultThemeID != "mono" {
		t.Fatalf("defaultThemeID = %q, want mono", defaultThemeID)
	}
}

func TestConfigAndDialogPersistThemeSettings(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Cleanup(func() { applyTheme(defaultThemeID, "") })

	dir := t.TempDir()
	path := filepath.Join(dir, "join.json")
	cfg := config{Cert: "server.crt", Region: "CN", Theme: "violet", AccentColor: "#38BDF8"}
	if err := saveConfigAt(path, cfg, dir); err != nil {
		t.Fatal(err)
	}
	loaded, _ := loadConfigAt(path, dir)
	if loaded.Theme != "violet" || loaded.AccentColor != "#38BDF8" {
		t.Fatalf("loaded theme=%q accent=%q, want violet/#38BDF8", loaded.Theme, loaded.AccentColor)
	}

	d := newDialogStateForTest(t)
	d.path = path
	d.applyAndSaveTheme("amber", "#FB7185")
	if d.themeID != "amber" || d.accentColor != "#FB7185" || colAccent != 0xFFFB7185 {
		t.Fatalf("dialog theme not applied: id=%q accent=%q colAccent=0x%08X", d.themeID, d.accentColor, colAccent)
	}
	reloaded, _ := loadConfigAt(d.path, filepath.Dir(d.path))
	if reloaded.Theme != "amber" || reloaded.AccentColor != "#FB7185" {
		t.Fatalf("reloaded dialog config mismatch: theme=%q accent=%q", reloaded.Theme, reloaded.AccentColor)
	}
}

func TestThemePrefsPersistAcrossRestartsAndReadonlySidecar(t *testing.T) {
	t.Cleanup(func() { applyTheme(defaultThemeID, "") })

	exe := t.TempDir()
	cache := t.TempDir()
	sidecar := filepath.Join(exe, "join.json")

	// 场景 1：存在旁注 join.json 但未写 theme 字段时，读取 ui_prefs.json 恢复用户上次设置的主题。
	if err := saveConfigAt(sidecar, config{Cert: "server.crt", Region: "CN"}, exe); err != nil {
		t.Fatal(err)
	}
	if err := saveThemePrefs(themeCacheDir(cache, exe), "ocean", "#38BDF8"); err != nil {
		t.Fatal(err)
	}
	loaded, _ := loadConfigWithPrefs(sidecar, exe, cache)
	if loaded.Theme != "ocean" || loaded.AccentColor != "#38BDF8" {
		t.Fatalf("expected ui_prefs fallback over unthemed sidecar, got theme=%q accent=%q", loaded.Theme, loaded.AccentColor)
	}

	// 场景 2：applyInitResult 同步更新 d.local 的 Theme 与 AccentColor，避免后续操作回退到旧主题。
	d := newDialogStateForTest(t)
	d.session = nil
	d.loginBusy = false
	d.themeID = "violet"
	d.accentColor = "#A78BFA"
	d.initResult = &initTaskResult{
		Resolved: runtimeConfig{
			Config: config{Host: "127.0.0.1", Port: 443, Cert: "server.crt", Region: "CN"},
		},
	}
	d.applyInitResult()
	if d.local.Theme != "violet" || d.local.AccentColor != "#A78BFA" {
		t.Fatalf("expected applyInitResult to preserve d.local theme/accent, got (%q, %q)", d.local.Theme, d.local.AccentColor)
	}
}

func TestNewInstallationStartsMonoWithSharedCache(t *testing.T) {
	cache, old, fresh := t.TempDir(), t.TempDir(), t.TempDir()
	shared := filepath.Join(cache, "join.json")
	if err := saveConfigAt(shared, config{Theme: "amber", AccentColor: "#FB7185", Account: "player"}, old); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{cache, themeCacheDir(cache, old)} {
		if err := saveThemePrefs(dir, "ocean", "#38BDF8"); err != nil {
			t.Fatal(err)
		}
	}
	cfg, _ := loadConfigWithPrefs(shared, fresh, cache)
	if cfg.Theme != "mono" || cfg.AccentColor != "" || cfg.Account != "player" {
		t.Fatalf("新包未独立使用黑白主题: %q %q", cfg.Theme, cfg.AccentColor)
	}
	cfg, _ = loadConfigWithPrefs(shared, old, cache)
	if cfg.Theme != "ocean" || cfg.AccentColor != "#38BDF8" {
		t.Fatal("同一安装目录应保留用户的主题和强调色")
	}
	sidecar := filepath.Join(fresh, "join.json")
	if err := saveConfigAt(sidecar, config{Theme: "violet"}, fresh); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := loadConfigWithPrefs(sidecar, fresh, cache); cfg.Theme != "violet" {
		t.Fatal("不能覆盖安装目录中明确设置的主题")
	}
}
