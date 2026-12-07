package main

import (
	"strings"
	"testing"
)

func TestPanelVersionCardIsBelowLogsAndLinksReleases(t *testing.T) {
	html := string(panelHTML)
	logsAt := strings.Index(html, `id="logs"`)
	cardAt := strings.Index(html, `id="versionCard"`)
	if logsAt < 0 || cardAt < 0 || cardAt < logsAt {
		t.Fatalf("版本卡片必须位于实时日志之后: logs=%d card=%d", logsAt, cardAt)
	}
	for _, want := range []string{
		`id="currentVersion"`,
		`id="latestVersion"`,
		`id="versionConnection"`,
		`https://gh-proxy.com/https://github.com/OpenFisherCommunity/OFCL/releases`,
		`https://github.com/OpenFisherCommunity/OFCL/releases`,
		`class="btn alt"`,
		`.btn.alt{`,
		`update_status`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("面板缺少版本卡片要素 %q", want)
		}
	}
}

func TestPanelNonChineseOpenSourceNoticeUsesDiscord(t *testing.T) {
	html := string(panelHTML)
	const discordNotice = "Discord: https://discord.com/invite/qaEQEG3TS"
	const frDiscordNotice = "Discord : https://discord.com/invite/qaEQEG3TS"
	if !strings.Contains(html, discordNotice) || !strings.Contains(html, frDiscordNotice) {
		t.Fatalf("面板多语言字典应展示 Discord 链接")
	}
	if strings.Contains(html, "Five QQ groups") || strings.Contains(html, "QQ 交流グループ") ||
		strings.Contains(html, "Cinq groupes QQ") || strings.Contains(html, "Пять QQ-групп") {
		t.Fatalf("非中文语言面板字典不应再出现 QQ 群翻译")
	}
}
