//go:build !windows

package main

// panelSystemPrimaryLanguage 在非 Windows 平台返回空字符串——
// 只有 Windows 有 GetUserPreferredUILanguages 等系统 API 可检测 UI 语言。
func panelSystemPrimaryLanguage() string { return "" }
