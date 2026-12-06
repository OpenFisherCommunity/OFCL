//go:build windows

package main

import (
	"os"
	"strings"
	"sync/atomic"

	"github.com/OpenFisherCommunity/OFCL/internal/joini18n"
)

var currentJoinLang atomic.Value

var procGetUserDefaultUILanguage = modKernel.NewProc("GetUserDefaultUILanguage")

func init() {
	currentJoinLang.Store(joini18n.Default)
}

func currentJoinLanguage() string {
	if code, _ := currentJoinLang.Load().(string); joini18n.IsSupported(code) {
		return code
	}
	return joini18n.Default
}

func setJoinLanguage(code string) bool {
	code = joini18n.Normalize(code)
	if !joini18n.IsSupported(code) {
		code = joini18n.Default
	}
	if currentJoinLanguage() == code {
		return false
	}
	currentJoinLang.Store(code)
	return true
}

func joinLanguageFromEnv() string {
	if value := strings.TrimSpace(os.Getenv("RF4_JOIN_LANG")); value != "" {
		return value
	}
	return strings.TrimSpace(os.Getenv("RF4_LANG"))
}

func scanLanguageArg(args []string) string {
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		if name != "--lang" {
			continue
		}
		if inline {
			return strings.TrimSpace(value)
		}
		if i+1 < len(args) {
			return strings.TrimSpace(args[i+1])
		}
	}
	return ""
}

func systemJoinLanguage() string {
	if procGetUserDefaultUILanguage.Find() == nil {
		if langID, _, _ := procGetUserDefaultUILanguage.Call(); langID != 0 {
			switch langID & 0x3ff {
			case 0x04:
				return "zh"
			case 0x09:
				return "en"
			case 0x0c:
				return "fr"
			case 0x11:
				return "ja"
			case 0x19:
				return "ru"
			}
		}
	}
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if code := joini18n.Normalize(os.Getenv(name)); code != "" {
			return code
		}
	}
	return joini18n.Default
}

func resolveJoinLanguage(cli, env, saved string) string {
	return joini18n.Resolve(cli, env, saved, systemJoinLanguage())
}

func joinText(source string) string {
	return joini18n.Text(currentJoinLanguage(), source)
}

func joinTextf(format string, args ...any) string {
	return joini18n.Sprintf(currentJoinLanguage(), format, args...)
}
