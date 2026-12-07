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
		{"ja", "en", "fr", "ru", "ja"},
		{"", "en-US", "fr", "ru", "en"},
		{"", "", "fr-FR", "ru", "fr"},
		{"", "", "", "ru-RU", "ru"},
		{"", "", "", "de-DE", "zh"},
	}
	for _, tc := range cases {
		if got := Resolve(tc.cli, tc.env, tc.saved, tc.system); got != tc.want {
			t.Fatalf("Resolve(%q,%q,%q,%q)=%q, want %q",
				tc.cli, tc.env, tc.saved, tc.system, got, tc.want)
		}
	}
}

func TestLanguageCycle(t *testing.T) {
	want := []string{"en", "ja", "fr", "ru", "zh"}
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
		if item.En == "" || item.Ja == "" || item.Fr == "" || item.Ru == "" {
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
		if rule.text.En == "" || rule.text.Ja == "" || rule.text.Fr == "" || rule.text.Ru == "" {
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

func TestOpenSourceNoticeUsesDiscordForNonChinese(t *testing.T) {
	const src = "本项目免费开源，作者未收取任何费用，谨防被骗，三个QQ交流群：1128152596、1134665746、1135201674"
	const discordURL = "https://discord.com/invite/qaEQEG3TS"

	zh := Text("zh", src)
	if !strings.Contains(zh, "QQ") || !strings.Contains(zh, "1128152596") || strings.Contains(zh, "discord.com") {
		t.Fatalf("zh notice unexpected: %q", zh)
	}
	for _, lang := range []string{"en", "ja", "fr", "ru"} {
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
