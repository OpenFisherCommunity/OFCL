package main

import (
	"net/http"
	"strings"

	"github.com/OpenFisherCommunity/OFCL/internal/panelui"
)

// 面板语言判定与页面壳渲染在 internal/panelui：cmd/launcher 整包依赖
// golang.org/x/sys/windows，Linux 上编译不了，函数留在本包里就没有可跑的测试。
// 这里只保留同名转发，main.go 的调用点不动。

const (
	panelLangCookieMaxAge  = panelui.CookieMaxAge
	panelLangCookieName    = "lang"
	panelSysLangCookieName = "last_sys_lang"
)

func panelIsLang(v string) bool { return panelui.IsLang(v) }

// panelLangFromRequest 读取本次请求应使用的面板语言。
// 优先级：?lang= 参数 > lang cookie（配合 last_sys_lang 前置识别）> Accept-Language > 默认 zh。
//
// 双轨 cookie：
//   - lang          = 用户界面语言偏好（手动选择或自动检测结果）
//   - last_sys_lang = 上次启动时检测到的 Windows 系统语言 subtag
//
// 前置识别规则：只有当 last_sys_lang 存在且与当前系统语言不一致时，
// 才清除 lang cookie。这样用户手动选择的与系统不同的语言不会被误清——
// 因为系统没变，last_sys_lang 仍等于当前系统语言。
//
// 返回值：(选择的语言, 是否由用户 ?lang= 参数主动选择)
func panelLangFromRequest(r *http.Request, w http.ResponseWriter) (string, bool) {
	// 1) ?lang= 查询参数：用户主动选择，直接尊重。
	if v := r.URL.Query().Get("lang"); panelui.IsLang(v) {
		return v, true
	}

	// 2) 双轨 cookie：读取 lang 和 last_sys_lang 两个 cookie，配合前置识别决定是否采纳。
	cookieLang, _ := r.Cookie(panelLangCookieName)
	cookieSys, _ := r.Cookie(panelSysLangCookieName)

	if cookieLang != nil && panelui.IsLang(cookieLang.Value) {
		sysLang := panelSystemPrimaryLanguage()

		if cookieSys != nil && sysLang != "" && cookieSys.Value != sysLang {
			// 明确记录过的系统语言真的变了：丢弃旧的 lang 偏好，同时更新 last_sys_lang。
			http.SetCookie(w, &http.Cookie{
				Name: panelLangCookieName, Value: "", Path: "/", MaxAge: -1, SameSite: http.SameSiteLaxMode,
			})
			http.SetCookie(w, &http.Cookie{
				Name: panelSysLangCookieName, Value: sysLang, Path: "/", MaxAge: panelLangCookieMaxAge, SameSite: http.SameSiteLaxMode,
			})
		} else {
			// 系统没变或无法判断 → 采纳现有 lang cookie。
			// 升级迁移补全：旧版用户可能已有 lang 但没有 last_sys_lang。
			// 此时保留 lang，同时在响应里补写 last_sys_lang，让系统语言基准得以建立。
			if cookieSys == nil && sysLang != "" {
				http.SetCookie(w, &http.Cookie{
					Name: panelSysLangCookieName, Value: sysLang, Path: "/", MaxAge: panelLangCookieMaxAge, SameSite: http.SameSiteLaxMode,
				})
			}
			return cookieLang.Value, false
		}
	}

	// 3) Accept-Language：浏览器发送的语言偏好，按 panelui.LangFromRequest 的同一口径匹配。
	accept := r.Header.Get("Accept-Language")
	for _, part := range strings.Split(accept, ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if tag == "" {
			continue
		}
		primary := strings.SplitN(tag, "-", 2)[0]
		if primary == "" {
			continue
		}
		for _, s := range panelLangsForAcceptLanguage() {
			for _, a := range s.accept {
				if primary == a {
					return s.code, false
				}
			}
		}
	}

	return panelui.DefaultLang, false
}

// langAcceptSpec 是 panelui.langSpec 的最小镜像——只暴露 Accept-Language 匹配所需字段。
// panelui.langSpec 首字母小写（包私有），panel_lang.go 没法直接迭代，所以在这里
// 用一张独立的小表把 accept 列出来。新增支持语言时别忘了同步这里。
type langAcceptSpec struct {
	code   string
	accept []string
}

func panelLangsForAcceptLanguage() []langAcceptSpec {
	return []langAcceptSpec{
		{code: "zh", accept: []string{"zh"}},
		{code: "en", accept: []string{"en"}},
		{code: "ru", accept: []string{"ru"}},
		{code: "fr", accept: []string{"fr"}},
	}
}

// setPanelLangCookies 把用户选择的语言和当前系统语言同时写入 cookie。
// 每次用户通过 ?lang= 切换时都调用，确保 next request 有最新的双轨记录。
func setPanelLangCookies(w http.ResponseWriter, lang string) {
	http.SetCookie(w, &http.Cookie{
		Name: panelLangCookieName, Value: lang, Path: "/", MaxAge: panelLangCookieMaxAge, SameSite: http.SameSiteLaxMode,
	})
	if sysLang := panelSystemPrimaryLanguage(); sysLang != "" {
		http.SetCookie(w, &http.Cookie{
			Name: panelSysLangCookieName, Value: sysLang, Path: "/", MaxAge: panelLangCookieMaxAge, SameSite: http.SameSiteLaxMode,
		})
	}
}

func panelLangSwitchHTML(lang string) string { return panelui.LangSwitchHTML(lang) }

func renderPanel(raw []byte, lang string) []byte { return panelui.RenderPanel(raw, lang) }
