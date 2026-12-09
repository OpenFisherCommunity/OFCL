package joini18n

import (
	"testing"
	"unicode"
)

func TestNewlyAddedStringsTranslatedAllLanguages(t *testing.T) {
	samples := []string{
		"正在校验并保存游戏目录…",
		"正在校验游戏目录与登录状态…",
		"已自动识别游戏目录：%s",
		"未检测到完整服务端包或 config.yaml（仅可连接外部服务器）",
		"点击右下角「一键还原官方配置」开始还原；如需修改系统 Hosts，Windows 会弹出 UAC 授权提示。",
		"正在清理 Hosts 映射并卸载本地服务端根证书，请在系统提权弹窗中点击允许…",
		"；玩家账号仅用于登录游戏与个人中心，不具备管理后台权限。",
		"1. 本机 config.yaml 当前配置单账号：player，密码仍为默认 player123（来自 gateway.login_password）。",
		"已实时同步",
		"镜像同步名单",
		"刷新名单",
		"正在同步最新名单…",
		"（报告已保存）",
		"开源项目凝聚了众多开发者的贡献；点击卡片可跳转其 GitHub 主页。",
		"感谢以上所有在 GitHub 提交记录中做出贡献的朋友，以及社区内协助测试、翻译、反馈问题的每一位成员。",
		"本服务仅限单机或局域网研究使用；任何公网暴露、运营及由此产生的攻击与法律责任均由使用者自行承担，项目方不承担责任。",
	}
	langs := []string{"en", "ja", "fr", "ru"}

	for _, lang := range langs {
		for _, src := range samples {
			got := Text(lang, src)
			if got == "" || got == src {
				t.Fatalf("lang=%s did not translate %q (got %q)", lang, src, got)
			}
			if lang == "ja" {
				continue
			}
			for _, r := range got {
				if unicode.Is(unicode.Han, r) || r == '，' {
					t.Fatalf("lang=%s translation for %q still contains Han/full-width comma (%q): %q",
						lang, src, r, got)
				}
			}
		}
	}
}
