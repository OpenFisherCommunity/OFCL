//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const defaultThemeID = "mono"

type themePalette struct {
	ID      string
	Name    string
	Desc    string
	IsLight bool

	SidebarBg  uint32
	TopBarBg   uint32
	BgTop      uint32
	BgBottom   uint32
	Border     uint32
	CardBg     uint32
	CardBorder uint32
	Divider    uint32
	MenuBg     uint32

	Accent   uint32
	AccentHi uint32
	AccentLo uint32
	OnAccent uint32

	Text      uint32
	TextMuted uint32
	Hint      uint32

	InputBg     uint32
	FieldBorder uint32
	Placeholder uint32

	SecText   uint32
	SecBorder uint32
	SecHover  uint32

	HoverBase  uint32
	ChipBg     uint32
	CloseHover uint32
	ClosePress uint32
	FlagBorder uint32

	Error        uint32
	Warn         uint32
	Ok           uint32
	Info         uint32
	DisabledFill uint32
	DisabledText uint32
}

type accentSwatch struct {
	Name string
	Hex  string
	ARGB uint32
}

var builtinThemes = []themePalette{
	{
		ID: "mono", Name: "极简黑白", Desc: "深色 · 纯粹黑白极简", IsLight: false,
		SidebarBg: 0xFF0A0A0B, TopBarBg: 0xFF0F0F11, BgTop: 0xFF111113, BgBottom: 0xFF09090B,
		Border: 0xFF232327, CardBg: 0xFF151518, CardBorder: 0xFF27272C, Divider: 0xFF202024, MenuBg: 0xFF18181C,
		Accent: 0xFFF4F4F6, AccentHi: 0xFFFFFFFF, AccentLo: 0xFFD4D4D8, OnAccent: 0xFF0A0A0B,
		Text: 0xFFF5F5F7, TextMuted: 0xFFA1A1AA, Hint: 0xFF71717A,
		InputBg: 0xFF0E0E10, FieldBorder: 0xFF2E2E34, Placeholder: 0xFF63636B,
		SecText: 0xFFF4F4F6, SecBorder: 0xFF323238, SecHover: 0xFF1F1F24,
		HoverBase: 0xFFFFFFFF, ChipBg: 0x1FFFFFFF, CloseHover: 0xFF2E2E34, ClosePress: 0xFF3F3F46, FlagBorder: 0x48FFFFFF,
		Error: 0xFFFF6E7A, Warn: 0xFFE0A743, Ok: 0xFF34D399, Info: 0xFFD4D4D8,
		DisabledFill: 0xFF1C1C20, DisabledText: 0xFF63636B,
	},
	{
		ID: "light", Name: "纯净浅白", Desc: "浅色 · 极简黑白纸感", IsLight: true,
		SidebarBg: 0xFFF0F1F4, TopBarBg: 0xFFFAFAFC, BgTop: 0xFFF4F7FB, BgBottom: 0xFFECEEF2,
		Border: 0xFFD4D4D8, CardBg: 0xFFFFFFFF, CardBorder: 0xFFE2E4E9, Divider: 0xFFE4E4E7, MenuBg: 0xFFFFFFFF,
		Accent: 0xFF18181B, AccentHi: 0xFF3F3F46, AccentLo: 0xFF09090B, OnAccent: 0xFFFFFFFF,
		Text: 0xFF0F172A, TextMuted: 0xFF52525B, Hint: 0xFF71717A,
		InputBg: 0xFFFAFAFA, FieldBorder: 0xFFD4D4D8, Placeholder: 0xFFA1A1AA,
		SecText: 0xFF18181B, SecBorder: 0xFFD4D4D8, SecHover: 0xFFF4F4F5,
		HoverBase: 0xFF0F172A, ChipBg: 0x140F172A, CloseHover: 0xFFE4E4E7, ClosePress: 0xFFD4D4D8, FlagBorder: 0x440F172A,
		Error: 0xFFDC2626, Warn: 0xFFD97706, Ok: 0xFF059669, Info: 0xFF3F3F46,
		DisabledFill: 0xFFE4E4E7, DisabledText: 0xFFA1A1AA,
	},
	{
		ID: "emerald", Name: "深邃翡翠", Desc: "深色 · 经典翡翠绿", IsLight: false,
		SidebarBg: 0xFF0C1118, TopBarBg: 0xFF0E141D, BgTop: 0xFF0F141D, BgBottom: 0xFF0B0F17,
		Border: 0xFF1E2633, CardBg: 0xFF141B25, CardBorder: 0xFF222C3B, Divider: 0xFF1D2533, MenuBg: 0xFF151E2A,
		Accent: 0xFF2FD48A, AccentHi: 0xFF5FE5AC, AccentLo: 0xFF22B573, OnAccent: 0xFF04150D,
		Text: 0xFFE7ECF2, TextMuted: 0xFF96A2B2, Hint: 0xFF6C7A8C,
		InputBg: 0xFF0E141B, FieldBorder: 0xFF2A3542, Placeholder: 0xFF5F6D7E,
		SecText: 0xFFE7ECF2, SecBorder: 0xFF2A3542, SecHover: 0xFF1A222C,
		HoverBase: 0xFFFFFFFF, ChipBg: 0x1FFFFFFF, CloseHover: 0xFF3A3C42, ClosePress: 0xFF45484F, FlagBorder: 0x48FFFFFF,
		Error: 0xFFFF6E7A, Warn: 0xFFE0A743, Ok: 0xFF2FD48A, Info: 0xFF4CB3D4,
		DisabledFill: 0xFF1A222C, DisabledText: 0xFF5F6D7E,
	},
	{
		ID: "ocean", Name: "午夜深海", Desc: "深色 · 靛蓝与天青", IsLight: false,
		SidebarBg: 0xFF08101C, TopBarBg: 0xFF0B1422, BgTop: 0xFF0C1625, BgBottom: 0xFF070E18,
		Border: 0xFF1B2B40, CardBg: 0xFF0F1C2E, CardBorder: 0xFF1E324B, Divider: 0xFF192A3F, MenuBg: 0xFF122034,
		Accent: 0xFF38BDF8, AccentHi: 0xFF7DD3FC, AccentLo: 0xFF0284C7, OnAccent: 0xFF04131E,
		Text: 0xFFE6F0FA, TextMuted: 0xFF8FA7C4, Hint: 0xFF647B98,
		InputBg: 0xFF0A1421, FieldBorder: 0xFF243952, Placeholder: 0xFF5B7390,
		SecText: 0xFFE6F0FA, SecBorder: 0xFF28405C, SecHover: 0xFF15253A,
		HoverBase: 0xFFFFFFFF, ChipBg: 0x1FFFFFFF, CloseHover: 0xFF283A52, ClosePress: 0xFF334966, FlagBorder: 0x48FFFFFF,
		Error: 0xFFFF6E7A, Warn: 0xFFE0A743, Ok: 0xFF2FD48A, Info: 0xFF38BDF8,
		DisabledFill: 0xFF152336, DisabledText: 0xFF5B7390,
	},
	{
		ID: "amber", Name: "黑曜琥珀", Desc: "深色 · 暖炭与琥珀金", IsLight: false,
		SidebarBg: 0xFF110F0D, TopBarBg: 0xFF161310, BgTop: 0xFF181512, BgBottom: 0xFF100E0C,
		Border: 0xFF2B251F, CardBg: 0xFF1E1A16, CardBorder: 0xFF332C25, Divider: 0xFF29231D, MenuBg: 0xFF221D19,
		Accent: 0xFFF59E0B, AccentHi: 0xFFFBBF24, AccentLo: 0xFFD97706, OnAccent: 0xFF1C1102,
		Text: 0xFFF5EFE6, TextMuted: 0xFFB0A394, Hint: 0xFF7D7266,
		InputBg: 0xFF14110F, FieldBorder: 0xFF3A322A, Placeholder: 0xFF6F655A,
		SecText: 0xFFF5EFE6, SecBorder: 0xFF3E352D, SecHover: 0xFF28221D,
		HoverBase: 0xFFFFFFFF, ChipBg: 0x1FFFFFFF, CloseHover: 0xFF3D342D, ClosePress: 0xFF4C4138, FlagBorder: 0x48FFFFFF,
		Error: 0xFFFF6E7A, Warn: 0xFFF59E0B, Ok: 0xFF34D399, Info: 0xFF60A5FA,
		DisabledFill: 0xFF241F1A, DisabledText: 0xFF6F655A,
	},
	{
		ID: "violet", Name: "星云极光", Desc: "深色 · 暗紫与极光紫", IsLight: false,
		SidebarBg: 0xFF0F0D1A, TopBarBg: 0xFF131021, BgTop: 0xFF141124, BgBottom: 0xFF0D0B17,
		Border: 0xFF26213D, CardBg: 0xFF19152B, CardBorder: 0xFF2E284B, Divider: 0xFF241F3A, MenuBg: 0xFF1D1832,
		Accent: 0xFFA78BFA, AccentHi: 0xFFC4B5FD, AccentLo: 0xFF7C3AED, OnAccent: 0xFF120926,
		Text: 0xFFEDE9FE, TextMuted: 0xFFA398C7, Hint: 0xFF756B99,
		InputBg: 0xFF110E1E, FieldBorder: 0xFF342D52, Placeholder: 0xFF685F8B,
		SecText: 0xFFEDE9FE, SecBorder: 0xFF383059, SecHover: 0xFF231E3C,
		HoverBase: 0xFFFFFFFF, ChipBg: 0x1FFFFFFF, CloseHover: 0xFF342D52, ClosePress: 0xFF423966, FlagBorder: 0x48FFFFFF,
		Error: 0xFFFF6E7A, Warn: 0xFFE0A743, Ok: 0xFF34D399, Info: 0xFF60A5FA,
		DisabledFill: 0xFF1F1A36, DisabledText: 0xFF685F8B,
	},
}

var accentSwatches = []accentSwatch{
	{Name: "纯白", Hex: "#F4F4F5", ARGB: 0xFFF4F4F5},
	{Name: "曜石黑", Hex: "#18181B", ARGB: 0xFF18181B},
	{Name: "翡翠绿", Hex: "#2FD48A", ARGB: 0xFF2FD48A},
	{Name: "天空蓝", Hex: "#38BDF8", ARGB: 0xFF38BDF8},
	{Name: "琥珀金", Hex: "#F59E0B", ARGB: 0xFFF59E0B},
	{Name: "极光紫", Hex: "#A78BFA", ARGB: 0xFFA78BFA},
	{Name: "绯樱红", Hex: "#FB7185", ARGB: 0xFFFB7185},
	{Name: "湖水青", Hex: "#2DD4BF", ARGB: 0xFF2DD4BF},
}

func normalizeThemeID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, th := range builtinThemes {
		if th.ID == id {
			return th.ID
		}
	}
	return defaultThemeID
}

func themeByID(id string) themePalette {
	id = normalizeThemeID(id)
	for _, th := range builtinThemes {
		if th.ID == id {
			return th
		}
	}
	return builtinThemes[0]
}

func parseHexColor(s string) (uint32, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return 0, false
	}
	var rgb uint32
	for i := 0; i < 6; i++ {
		c := s[i]
		var v uint32
		switch {
		case c >= '0' && c <= '9':
			v = uint32(c - '0')
		case c >= 'a' && c <= 'f':
			v = uint32(c-'a') + 10
		case c >= 'A' && c <= 'F':
			v = uint32(c-'A') + 10
		default:
			return 0, false
		}
		rgb = (rgb << 4) | v
	}
	return 0xFF000000 | rgb, true
}

func normalizeHexColor(s string) string {
	c, ok := parseHexColor(s)
	if !ok {
		return ""
	}
	return formatHexColor(c)
}

func formatHexColor(argb uint32) string {
	return fmt.Sprintf("#%06X", argb&0x00FFFFFF)
}

// contrastOnColor 根据感知亮度在强调色按钮上选择深色或白色前景文字。
func contrastOnColor(argb uint32) uint32 {
	r := float64((argb >> 16) & 0xFF)
	g := float64((argb >> 8) & 0xFF)
	b := float64(argb & 0xFF)
	luma := 0.299*r + 0.587*g + 0.114*b
	if luma >= 150 {
		return 0xFF04150D
	}
	return 0xFFFFFFFF
}

// resolveThemePalette 合并预设主题与可选自定义强调色。
func resolveThemePalette(themeID, customAccent string) themePalette {
	p := themeByID(themeID)
	if acc, ok := parseHexColor(customAccent); ok {
		p.Accent = acc
		p.AccentHi = mixColor(acc, 0xFFFFFFFF, 0.25)
		p.AccentLo = mixColor(acc, 0xFF000000, 0.22)
		p.OnAccent = contrastOnColor(acc)
	}
	return p
}

// applyTheme 将指定主题与自定义强调色应用到界面调色板变量。
func applyTheme(themeID, customAccent string) themePalette {
	p := resolveThemePalette(themeID, customAccent)
	colSidebarBg = p.SidebarBg
	colTopBarBg = p.TopBarBg
	colBgTop = p.BgTop
	colBgBottom = p.BgBottom
	colBorder = p.Border
	colCardBg = p.CardBg
	colCardBorder = p.CardBorder
	colDivider = p.Divider
	colMenuBg = p.MenuBg

	colAccent = p.Accent
	colAccentHi = p.AccentHi
	colAccentLo = p.AccentLo
	colOnAccent = p.OnAccent

	colText = p.Text
	colTextMuted = p.TextMuted
	colHint = p.Hint

	colInputBg = p.InputBg
	colFieldBorder = p.FieldBorder
	colPlaceholder = p.Placeholder

	colSecText = p.SecText
	colSecBorder = p.SecBorder
	colSecHover = p.SecHover

	colHoverBase = p.HoverBase
	colChipBg = p.ChipBg
	colCloseHover = p.CloseHover
	colClosePress = p.ClosePress
	colFlagBorder = p.FlagBorder

	colError = p.Error
	colWarn = p.Warn
	colOk = p.Ok
	colInfo = p.Info
	colDisabledFill = p.DisabledFill
	colDisabledText = p.DisabledText
	return p
}

var procChooseColor = modComdlg32.NewProc("ChooseColorW")

type chooseColorW struct {
	lStructSize    uint32
	_              uint32
	hwndOwner      uintptr
	hInstance      uintptr
	rgbResult      uint32
	_              uint32
	lpCustColors   *uint32
	flags          uint32
	_              uint32
	lCustData      uintptr
	lpfnHook       uintptr
	lpTemplateName *uint16
}

func argbToColorRef(argb uint32) uint32 {
	r := (argb >> 16) & 0xFF
	g := (argb >> 8) & 0xFF
	b := argb & 0xFF
	return b<<16 | g<<8 | r
}

func colorRefToARGB(cref uint32) uint32 {
	r := cref & 0xFF
	g := (cref >> 8) & 0xFF
	b := (cref >> 16) & 0xFF
	return 0xFF000000 | r<<16 | g<<8 | b
}

// pickAccentColor 弹出 Windows 原生调色板选择自定义强调色。
func pickAccentColor(owner uintptr, initialARGB uint32) (uint32, bool) {
	const (
		ccRGBInit  = 0x00000001
		ccFullOpen = 0x00000002
	)
	var cust [16]uint32
	for i := 0; i < len(cust); i++ {
		if i < len(accentSwatches) {
			cust[i] = argbToColorRef(accentSwatches[i].ARGB)
		} else {
			cust[i] = 0x00FFFFFF
		}
	}
	cc := chooseColorW{
		lStructSize:  uint32(unsafe.Sizeof(chooseColorW{})),
		hwndOwner:    owner,
		rgbResult:    argbToColorRef(initialARGB),
		lpCustColors: &cust[0],
		flags:        ccRGBInit | ccFullOpen,
	}
	r, _, _ := procChooseColor.Call(uintptr(unsafe.Pointer(&cc)))
	if r == 0 {
		return 0, false
	}
	return colorRefToARGB(cc.rgbResult), true
}

type uiThemePrefs struct {
	Theme       string `json:"theme,omitempty"`
	AccentColor string `json:"accent_color,omitempty"`
}

// 多份解压包共用用户缓存，但主题和强调色只属于当前安装目录。
func themeCacheDir(cacheDir, exe string) string {
	if cacheDir == "" {
		return ""
	}
	id := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(exe))))
	return filepath.Join(cacheDir, "themes", fmt.Sprintf("%x", id[:12]))
}

func themePrefsPath(cacheDir string) string {
	cacheDir = strings.TrimSpace(cacheDir)
	if cacheDir == "" {
		return ""
	}
	return filepath.Join(cacheDir, "ui_prefs.json")
}

func loadThemePrefs(cacheDir string) (uiThemePrefs, time.Time, bool) {
	p := themePrefsPath(cacheDir)
	if p == "" {
		return uiThemePrefs{}, time.Time{}, false
	}
	info, err := os.Stat(p)
	if err != nil {
		return uiThemePrefs{}, time.Time{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return uiThemePrefs{}, time.Time{}, false
	}
	var raw uiThemePrefs
	if err := json.Unmarshal([]byte(strings.TrimPrefix(string(data), "\ufeff")), &raw); err != nil {
		return uiThemePrefs{}, time.Time{}, false
	}
	if strings.TrimSpace(raw.Theme) == "" {
		return uiThemePrefs{}, time.Time{}, false
	}
	return uiThemePrefs{
		Theme:       normalizeThemeID(raw.Theme),
		AccentColor: normalizeHexColor(raw.AccentColor),
	}, info.ModTime(), true
}

func saveThemePrefs(cacheDir, themeID, accentHex string) error {
	p := themePrefsPath(cacheDir)
	if p == "" {
		return fmt.Errorf("主题偏好缓存目录为空")
	}
	data, err := json.MarshalIndent(uiThemePrefs{
		Theme:       normalizeThemeID(themeID),
		AccentColor: normalizeHexColor(accentHex),
	}, "", "  ")
	if err != nil {
		return err
	}
	return writeRuntimeFile(p, append(data, '\n'))
}
