package main

import (
	"net/http"
	"strings"

	"github.com/OpenFisherCommunity/OFCL/internal/panelui"
)

// 面板语言判定与页面壳渲染在 internal/panelui：cmd/launcher 整包依赖
// golang.org/x/sys/windows，Linux 上编译不了，函数留在本包里就没有可跑的测试。
// 这里只保留同名转发，main.go 的调用点不动。

const panelLangCookieMaxAge = panelui.CookieMaxAge

func panelIsLang(v string) bool { return panelui.IsLang(v) }

// panelLangFromRequest 读取本次请求应使用的面板语言。
// 优先级：?lang= 参数 > （cookie 但先对比 Windows 系统语言）> Accept-Language > 默认 zh。
//
// 前置识别：读取 cookie 之前先检测 Windows 当前主语言。若 cookie 中保存的语言
// 与 Windows 当前主语言 subtag 不一致（说明用户改了系统语言），则清除 cookie、
// 丢弃旧偏好，继续往下走 Accept-Language / 默认 zh。
func panelLangFromRequest(r *http.Request, w http.ResponseWriter) (string, bool) {
	// 1) ?lang= 查询参数：用户主动选择，直接尊重。
	if v := r.URL.Query().Get("lang"); panelui.IsLang(v) {
		return v, true
	}

	// 2) Cookie：先对比 Windows 当前主语言再决定是否采纳。
	if c, err := r.Cookie("lang"); err == nil && panelui.IsLang(c.Value) {
		sysLang := panelSystemPrimaryLanguage()
		if sysLang != "" && sysLang != c.Value {
			// Windows 语言已变更，丢弃过期的 cookie 偏好。
			http.SetCookie(w, &http.Cookie{
				Name: "lang", Value: "", Path: "/", MaxAge: -1, SameSite: http.SameSiteLaxMode,
			})
		} else {
			return c.Value, false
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

func panelLangSwitchHTML(lang string) string { return panelui.LangSwitchHTML(lang) }

func renderPanel(raw []byte, lang string) []byte { return panelui.RenderPanel(raw, lang) }
