package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/joini18n"
)

func TestDiscordURLWrapPreservedAllLanguages(t *testing.T) {
	if err := initGdiplus(); err != nil {
		t.Fatalf("initGdiplus failed: %v", err)
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc == 0 {
		t.Fatal("GetDC(0) returned 0")
	}
	defer procReleaseDC.Call(0, hdc)

	g, err := newGraphics(hdc)
	if err != nil {
		t.Fatalf("newGraphics failed: %v", err)
	}
	defer g.free()

	fs := newFontSet(1.0)
	defer fs.free()

	prevLang := currentJoinLanguage()
	t.Cleanup(func() { setJoinLanguage(prevLang) })

	const discordURL = "https://discord.com/invite/qaEQEG3TS"
	d := &joinDialog{scale: 1.0}
	// 默认 940px 窗口宽度下的 openSource 横幅内宽。
	l := d.layout(minDialogWidth, dialogHeight)
	innerW := l.openSource.W - d.dip(28)

	for _, opt := range joini18n.Supported() {
		setJoinLanguage(opt.Code)
		text := joinText(openSourceNotice)
		wantToken := discordURL
		if opt.Code == "zh" {
			wantToken = "1135201674"
		}
		if !strings.Contains(text, wantToken) {
			t.Fatalf("lang %s openSourceNotice missing token %q: %q", opt.Code, wantToken, text)
		}
		lines := wrapByWidth(g, fs.small, text, innerW, 3)
		if len(lines) == 0 || len(lines) > 3 {
			t.Fatalf("lang %s unexpected wrapped line count %d: %v", opt.Code, len(lines), lines)
		}
		joined := strings.Join(lines, "")
		if !strings.Contains(joined, wantToken) {
			t.Fatalf("lang %s wrapped lines truncated token %q (innerW=%.1f): lines=%v", opt.Code, wantToken, innerW, lines)
		}
	}
}

func TestApplyInitResultAutoDetectAndManualPath(t *testing.T) {
	tmpDir := t.TempDir()
	autoDir := filepath.Join(tmpDir, "RF4Auto")
	autoExe := filepath.Join(autoDir, "rf4_x64.exe")
	manualDir := filepath.Join(tmpDir, "RF4Manual")

	t.Run("AutoDetectedWhenEmpty", func(t *testing.T) {
		d := &joinDialog{
			scale:       1.0,
			lang:        "en",
			themeID:     defaultThemeID,
			initPending: true,
			path:        filepath.Join(tmpDir, "join.yaml"),
		}
		d.initResult = &initTaskResult{
			AutoGameDir: autoDir,
			AutoGameExe: autoExe,
		}
		d.applyInitResult()
		if d.initPending {
			t.Fatal("expected initPending cleared")
		}
		if d.fields[targetGame].value() != autoDir {
			t.Fatalf("game field = %q, want %q", d.fields[targetGame].value(), autoDir)
		}
		if d.infoText == "" {
			t.Fatal("expected auto-detect notice populated")
		}
	})

	t.Run("PreservesExistingManualPath", func(t *testing.T) {
		_ = os.MkdirAll(manualDir, 0o755)
		d := &joinDialog{
			scale:       1.0,
			lang:        "zh",
			themeID:     defaultThemeID,
			initPending: true,
			path:        filepath.Join(tmpDir, "join.yaml"),
		}
		d.fields[targetGame] = newInputField(manualDir, 260)
		// 初始化解析未带有已保存目录（例如用户提前手动填入），自动识别不得覆盖。
		d.initResult = &initTaskResult{
			AutoGameDir: autoDir,
			AutoGameExe: autoExe,
		}
		d.applyInitResult()
		if d.fields[targetGame].value() != manualDir {
			t.Fatalf("manual game dir overwritten: got %q, want %q", d.fields[targetGame].value(), manualDir)
		}
		if strings.Contains(d.infoText, "已自动识别游戏目录") {
			t.Fatalf("unexpected misleading auto-detect notice when manual path preserved: %q", d.infoText)
		}
	})
}

func TestApplyInitResultPersistsAutoGameDirBeforeReturn(t *testing.T) {
	tmpDir := t.TempDir()
	autoDir := filepath.Join(tmpDir, "RF4Auto")
	autoExe := filepath.Join(autoDir, "rf4_x64.exe")
	if err := os.MkdirAll(autoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(autoExe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(tmpDir, "join.json")
	base := config{Host: "127.0.0.1", Port: 443, Server: "127.0.0.1:443", Account: "angler", Cert: "server.crt", Region: "CN"}
	d := &joinDialog{
		scale:         1.0,
		lang:          "en",
		themeID:       defaultThemeID,
		initPending:   true,
		path:          path,
		base:          base,
		local:         base,
		result:        runtimeConfig{Config: base, Path: path},
		initialServer: base.Server,
	}
	d.fields[targetServer] = newInputField(base.Server, 260)
	d.fields[targetAccount] = newInputField(base.Account, 128)
	d.fields[targetGame] = newInputField("", 260)
	d.initResult = &initTaskResult{
		Resolved:    runtimeConfig{Config: base, Path: path},
		AutoGameDir: autoDir,
		AutoGameExe: autoExe,
	}

	d.applyInitResult()

	loaded, _ := loadConfigAt(path, tmpDir)
	if loaded.GamePath != autoExe {
		t.Fatalf("auto-detected game path was not persisted before applyInitResult returned: got %q, want %q", loaded.GamePath, autoExe)
	}
	wantSnapshot := base.Server + "\x00" + base.Account + "\x00" + autoExe
	if d.lastPersisted != wantSnapshot {
		t.Fatalf("lastPersisted = %q, want %q", d.lastPersisted, wantSnapshot)
	}
}
