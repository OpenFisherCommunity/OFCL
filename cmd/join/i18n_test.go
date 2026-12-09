//go:build windows

package main

import (
	"path/filepath"
	"testing"
)

func TestParseLanguageOverride(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--lang", "ja"}, "ja"},
		{[]string{"--lang=fr"}, "fr"},
		{[]string{"--server", "127.0.0.1:443", "--lang", "ru"}, "ru"},
		{[]string{"--lang"}, ""},
	} {
		if got := scanLanguageArg(tc.args); got != tc.want {
			t.Fatalf("scanLanguageArg(%v)=%q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestConfigPersistsLanguage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "join.json")
	cfg := config{Cert: "server.crt", Region: "CN", Language: "ja"}
	if err := saveConfigAt(path, cfg, dir); err != nil {
		t.Fatal(err)
	}
	loaded, _ := loadConfigAt(path, dir)
	if loaded.Language != "ja" {
		t.Fatalf("loaded language=%q, want ja", loaded.Language)
	}
}

func TestDialogLanguageCyclePersistsAndTranslates(t *testing.T) {
	old := currentJoinLanguage()
	t.Cleanup(func() { setJoinLanguage(old) })
	setJoinLanguage("zh")

	dir := t.TempDir()
	d := &joinDialog{
		path:   filepath.Join(dir, "join.json"),
		base:   config{Cert: "server.crt", Region: "CN", Language: "zh"},
		local:  config{Cert: "server.crt", Region: "CN", Language: "zh"},
		result: runtimeConfig{Config: config{Cert: "server.crt", Region: "CN", Language: "zh"}},
		lang:   "zh",
	}
	d.cycleLanguage()
	if d.lang != "en" || currentJoinLanguage() != "en" {
		t.Fatalf("language after cycle: dialog=%q global=%q", d.lang, currentJoinLanguage())
	}
	if got := joinText("服务器地址"); got != "Server address" {
		t.Fatalf("translated server label=%q", got)
	}
	loaded, _ := loadConfigAt(d.path, dir)
	if loaded.Language != "en" {
		t.Fatalf("persisted language=%q, want en", loaded.Language)
	}
}

func TestDialogLanguageButtonFitsHeader(t *testing.T) {
	d := &joinDialog{scale: 1, lang: "en"}
	l := d.layout(880, 556)
	if l.language.W <= 0 || l.language.H <= 0 {
		t.Fatalf("language button has no size: %+v", l.language)
	}
	if l.language.X+l.language.W > l.close.X {
		t.Fatalf("language button overlaps close button: language=%+v close=%+v", l.language, l.close)
	}
	if l.title.X+l.title.W > l.language.X {
		t.Fatalf("title overlaps language button: title=%+v language=%+v", l.title, l.language)
	}
}

func TestDialogLanguageDropdownSelectPersists(t *testing.T) {
	old := currentJoinLanguage()
	t.Cleanup(func() { setJoinLanguage(old) })
	setJoinLanguage("zh")

	dir := t.TempDir()
	d := &joinDialog{
		path:   filepath.Join(dir, "join.json"),
		base:   config{Cert: "server.crt", Region: "CN", Language: "zh"},
		local:  config{Cert: "server.crt", Region: "CN", Language: "zh"},
		result: runtimeConfig{Config: config{Cert: "server.crt", Region: "CN", Language: "zh"}},
		lang:   "zh",
		scale:  1.0,
	}

	d.selectLanguage("ja")
	if d.lang != "ja" || currentJoinLanguage() != "ja" {
		t.Fatalf("after selectLanguage(ja): dialog=%q global=%q", d.lang, currentJoinLanguage())
	}
	loaded, _ := loadConfigAt(d.path, dir)
	if loaded.Language != "ja" {
		t.Fatalf("persisted language=%q, want ja", loaded.Language)
	}

	d.selectLanguage("fr")
	if d.lang != "fr" || currentJoinLanguage() != "fr" {
		t.Fatalf("after selectLanguage(fr): dialog=%q global=%q", d.lang, currentJoinLanguage())
	}
	loaded, _ = loadConfigAt(d.path, dir)
	if loaded.Language != "fr" {
		t.Fatalf("persisted language=%q, want fr", loaded.Language)
	}

	// 验证展开下拉菜单后 layout 选项与非空区域无误
	l := d.layout(dialogWidth, dialogHeight)
	if l.langMenu.W <= 0 || l.langMenu.H <= 0 || len(l.langOptions) != 5 {
		t.Fatalf("invalid language dropdown geometry: menu=%+v opts=%d", l.langMenu, len(l.langOptions))
	}

	// 验证启动台底部常驻提示文案在非中文语言下已正确翻译
	const noteSrc = "服务器地址可填本机、局域网或公网；密码只用于本次登录，不落盘。"
	for _, lang := range []string{"en", "ja", "fr", "ru"} {
		setJoinLanguage(lang)
		for _, src := range []string{noteSrc, lanUsageDisclaimer} {
			got := joinText(src)
			if got == "" || got == src {
				t.Fatalf("lang=%s 未翻译提示文案: %q", lang, got)
			}
		}
	}
}
