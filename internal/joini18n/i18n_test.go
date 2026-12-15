package joini18n

import (
	"strings"
	"testing"
	"unicode"
)

func TestResolvePrecedenceAndLocaleTags(t *testing.T) {
	cases := []struct {
		cli, env, saved, system, want string
	}{
		{"fr", "en", "ru", "zh", "fr"},
		{"", "en-US", "fr", "ru", "en"},
		{"", "", "fr-FR", "ru", "fr"},
		{"", "", "", "ru-RU", "ru"},
		{"", "", "", "ja-JP", "zh"},
		{"", "", "", "de-DE", "zh"},
	}
	for _, tc := range cases {
		if got := Resolve(tc.cli, tc.env, tc.saved, tc.system); got != tc.want {
			t.Fatalf("Resolve(%q,%q,%q,%q)=%q, want %q",
				tc.cli, tc.env, tc.saved, tc.system, got, tc.want)
		}
	}
}

func TestReconcileStartupLanguage(t *testing.T) {
	cases := []struct {
		name                       string
		savedLanguage, savedSystem string
		currentSystem              string
		wantLanguage, wantSystem   string
		wantChanged                bool
	}{
		{
			name:          "旧配置初始化系统基准但保留手动语言",
			savedLanguage: "fr",
			currentSystem: "zh-CN",
			wantLanguage:  "fr",
			wantSystem:    "zh",
			wantChanged:   true,
		},
		{
			name:          "系统语言变化时清除手动语言",
			savedLanguage: "fr",
			savedSystem:   "zh",
			currentSystem: "en-US",
			wantLanguage:  "",
			wantSystem:    "en",
			wantChanged:   true,
		},
		{
			name:          "系统语言未变化时保持配置",
			savedLanguage: "en",
			savedSystem:   "zh-CN",
			currentSystem: "zh-TW",
			wantLanguage:  "en",
			wantSystem:    "zh-CN",
			wantChanged:   false,
		},
		{
			name:          "无法检测系统语言时不修改配置",
			savedLanguage: "ru",
			savedSystem:   "zh",
			currentSystem: "",
			wantLanguage:  "ru",
			wantSystem:    "zh",
			wantChanged:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			language, system, changed := ReconcileStartupLanguage(tc.savedLanguage, tc.savedSystem, tc.currentSystem)
			if language != tc.wantLanguage || system != tc.wantSystem || changed != tc.wantChanged {
				t.Fatalf("ReconcileStartupLanguage()=(%q,%q,%v)，期望 (%q,%q,%v)",
					language, system, changed, tc.wantLanguage, tc.wantSystem, tc.wantChanged)
			}
		})
	}
}

func TestLanguageCycle(t *testing.T) {
	want := []string{"en", "fr", "ru", "zh"}
	got := "zh"
	for _, wantCode := range want {
		got = Next(got)
		if got != wantCode {
			t.Fatalf("Next cycle got %q, want %q", got, wantCode)
		}
	}
}

func TestCoreTranslationsHaveNoChineseForLatinAndCyrillicLanguages(t *testing.T) {
	keys := []string{
		"RF4 开源版启动器",
		"服务器地址",
		"账号",
		"密码",
		"游戏根目录",
		"一键还原官方配置",
		"连接诊断",
		"登录",
		"启动游戏加入服务器",
		"连接状态",
		"本地",
		"局域网",
		"全部检查通过，可以直接启动游戏",
		"RF4 诊断报告",
	}
	for _, lang := range []string{"en", "fr", "ru"} {
		for _, key := range keys {
			got := Text(lang, key)
			if got == key || hasHan(got) {
				t.Errorf("%s translation for %q is missing or still Chinese: %q", lang, key, got)
			}
		}
	}
}

func TestCatalogEntriesAreComplete(t *testing.T) {
	for source, item := range catalog {
		if item.En == "" || item.Fr == "" || item.Ru == "" {
			t.Errorf("catalog entry %q is incomplete: %+v", source, item)
			continue
		}
		for lang, value := range map[string]string{"en": item.En, "fr": item.Fr, "ru": item.Ru} {
			if hasHan(value) {
				t.Errorf("%s catalog value still contains Han characters: %q", lang, value)
			}
		}
	}
}

func TestRuleTranslationsAreComplete(t *testing.T) {
	for i, rule := range textRules {
		if rule.text.En == "" || rule.text.Fr == "" || rule.text.Ru == "" {
			t.Errorf("rule %d is incomplete: %+v", i, rule.text)
			continue
		}
		for lang, value := range map[string]string{"en": rule.text.En, "fr": rule.text.Fr, "ru": rule.text.Ru} {
			if hasHan(value) {
				t.Errorf("%s rule %d still contains Han characters: %q", lang, i, value)
			}
		}
	}
}

func TestFormattedText(t *testing.T) {
	if got := Sprintf("en", "一键修复（%d 项）", 3); got != "Repair all (3)" {
		t.Fatalf("formatted translation=%q", got)
	}
	if got := Text("en", "已登录 · angler"); got != "Signed in · angler" {
		t.Fatalf("rule translation=%q", got)
	}
}

func TestLauncherFilenameErrorTranslations(t *testing.T) {
	sources := []string{
		"缺少 gameserver.exe：RF4 开源版启动器.exe 不在完整服务端包内，只能连接别人已经开好的服务器",
		"找不到 config.yaml：请确认 RF4 开源版启动器.exe 与 config.yaml 在同一目录或上级目录",
		"缺少静态配置库 server_data/static.sqlite3（由 rf4_server_simulator 发布包提供；OFCL 仅含客户端启动器，请将 RF4 开源版启动器.exe 放入 rf4ss 完整包或补充 server_data/static.sqlite3）",
	}
	for _, lang := range []string{"en", "fr", "ru"} {
		for _, source := range sources {
			got := Text(lang, source)
			if got == source || hasHan(got) || strings.Contains(strings.ToLower(got), "join.exe") {
				t.Errorf("lang=%s 未正确翻译新启动器文件名文案: %q", lang, got)
			}
		}
	}
}

func TestOpenSourceNoticeUsesDiscordForNonChinese(t *testing.T) {
	const src = "本项目免费开源，作者未收取任何费用，谨防被骗，三个QQ交流群：1128152596、1134665746、1135201674"
	const discordURL = "https://discord.com/invite/qaEQEG3TS"

	zh := Text("zh", src)
	if !strings.Contains(zh, "QQ") || !strings.Contains(zh, "1128152596") || strings.Contains(zh, "discord.com") {
		t.Fatalf("zh notice unexpected: %q", zh)
	}
	for _, lang := range []string{"en", "fr", "ru"} {
		got := Text(lang, src)
		if !strings.Contains(got, discordURL) || strings.Contains(got, "QQ") || strings.Contains(got, "1128152596") {
			t.Fatalf("lang=%s notice should show Discord without QQ groups: %q", lang, got)
		}
	}
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return strings.ContainsRune(s, '，')
}
