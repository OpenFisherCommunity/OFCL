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
	if colBgTop != 0xFFF4F7FB || colHoverBase != 0xFF0F172A || colAccent != 0xFF10B981 {
		t.Fatalf("applyTheme(light) did not update light colors: bg=0x%08X hover=0x%08X", colBgTop, colHoverBase)
	}
}

func TestConfigAndDialogPersistThemeSettings(t *testing.T) {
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
