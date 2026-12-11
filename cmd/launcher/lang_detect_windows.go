//go:build windows

package main

import (
	"os"
	"strings"
	"unsafe"

	"github.com/OpenFisherCommunity/OFCL/internal/panelui"
	"golang.org/x/sys/windows"
)

var (
	modKernelLauncher                       = windows.NewLazyDLL("kernel32.dll")
	procLauncherGetUserPreferredUILanguages = modKernelLauncher.NewProc("GetUserPreferredUILanguages")
	procLauncherGetUserDefaultUILanguage    = modKernelLauncher.NewProc("GetUserDefaultUILanguage")
	procLauncherGetUserDefaultLocaleName    = modKernelLauncher.NewProc("GetUserDefaultLocaleName")
)

const (
	launcherMuiLanguageName    = 0x08
	launcherLocaleNameMaxBytes = 85
)

// detectPanelPreferredUILang 调用 GetUserPreferredUILanguages 取用户首选显示语言列表（MUI 格式）。
func detectPanelPreferredUILang() string {
	if procLauncherGetUserPreferredUILanguages.Find() != nil {
		return ""
	}
	var numLangs, bufLen uint32
	ret, _, _ := procLauncherGetUserPreferredUILanguages.Call(
		uintptr(launcherMuiLanguageName),
		uintptr(unsafe.Pointer(&numLangs)),
		0,
		uintptr(unsafe.Pointer(&bufLen)),
	)
	if ret == 0 || bufLen == 0 {
		return ""
	}
	buf := make([]uint16, bufLen)
	ret, _, _ = procLauncherGetUserPreferredUILanguages.Call(
		uintptr(launcherMuiLanguageName),
		uintptr(unsafe.Pointer(&numLangs)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufLen)),
	)
	if ret == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buf))
}

// detectPanelDefaultUILangID 调用 GetUserDefaultUILanguage 取默认 UI 语言 LANGID。
func detectPanelDefaultUILangID() uint16 {
	if procLauncherGetUserDefaultUILanguage.Find() != nil {
		return 0
	}
	langID, _, _ := procLauncherGetUserDefaultUILanguage.Call()
	return uint16(langID)
}

// detectPanelDefaultLocaleName 调用 GetUserDefaultLocaleName 取默认 locale 名称（如 zh-CN、en-US）。
func detectPanelDefaultLocaleName() string {
	if procLauncherGetUserDefaultLocaleName.Find() != nil {
		return ""
	}
	buf := make([]uint16, launcherLocaleNameMaxBytes)
	ret, _, _ := procLauncherGetUserDefaultLocaleName.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if ret == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buf))
}

// panelLangIDToPrimarySubtag 把 LANGID 映射到主语言 subtag（zh/en/ru/fr）。
// 只支持 launcher 面板当前受支持的四种语言；其他返回空字符串。
func panelLangIDToPrimarySubtag(langID uint16) string {
	switch langID & 0x3ff {
	case 0x04:
		return "zh"
	case 0x09:
		return "en"
	case 0x0c:
		return "fr"
	case 0x19:
		return "ru"
	default:
		return ""
	}
}

// detectPanelWindowsLanguageTag 综合调用 Windows API 与环境变量，
// 返回当前 Windows 用户的首选语言标签（如 zh-CN、en-US），以及是否检测成功。
func detectPanelWindowsLanguageTag() (string, bool) {
	if tag := strings.TrimSpace(detectPanelPreferredUILang()); tag != "" {
		return tag, true
	}
	if langID := detectPanelDefaultUILangID(); langID != 0 {
		if subtag := panelLangIDToPrimarySubtag(langID); subtag != "" {
			return subtag, true
		}
	}
	if tag := strings.TrimSpace(detectPanelDefaultLocaleName()); tag != "" {
		return tag, true
	}
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if val := strings.TrimSpace(os.Getenv(name)); val != "" {
			return val, true
		}
	}
	return "", false
}

// panelPrimaryLangSubtag 从任意 locale 标签（zh-CN、zh、en_US.UTF-8）里提取主语言 subtag。
// 只保留 alphanumeric 字符，支持下划线、分号、点作为分隔符。
func panelPrimaryLangSubtag(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	for _, sep := range []string{"_", ",", ";", ".", "-"} {
		if i := strings.Index(tag, sep); i >= 0 {
			tag = tag[:i]
		}
	}
	return strings.TrimSpace(tag)
}

// panelSystemPrimaryLanguage 返回 Windows 当前用户主语言的 subtag（zh/en/ru/fr），
// 且该 subtag 必须是 launcher 面板支持的语言。返回空字符串表示无法检测或检测到不支持的语言。
func panelSystemPrimaryLanguage() string {
	tag, ok := detectPanelWindowsLanguageTag()
	if !ok {
		return ""
	}
	subtag := panelPrimaryLangSubtag(tag)
	if panelui.IsLang(subtag) {
		return subtag
	}
	return ""
}
