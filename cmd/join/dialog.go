//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/OpenFisherCommunity/OFCL/internal/dataguard"
	"github.com/OpenFisherCommunity/OFCL/internal/joini18n"
	"golang.org/x/sys/windows"
)

// 一个自绘的现代风格 Win32 弹窗，用于在启动时填写服务器地址。
// 不引入 GUI 依赖：所有绘制通过 gdiplus.dll 完成，文字为 GDI+ 抗锯齿渲染，
// 保留系统窗口样式，在 WM_NCCALCSIZE 中去掉原生边框，按 DPI 缩放布局。

const (
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	dialogStyle   = wsCaption | wsSysMenu | wsMinimizeBox | wsThickFrame
	wsVisible     = 0x10000000
	wsMinimizeBox = 0x00020000 // WS_MINIMIZEBOX：允许最小化到任务栏
	wsThickFrame  = 0x00040000 // WS_THICKFRAME：允许拖动边框调整窗口大小
	csDropShadow  = 0x00020000
	// CS_HREDRAW|CS_VREDRAW：宽或高变化时让系统重绘整个客户区。
	// 自绘窗口在尺寸变化后若只重绘新增的条带，标题栏与卡片边缘会留下旧像素；
	// 与 WM_SIZE 里的整窗 InvalidateRect 配合，拖动缩放/切屏回来都不会有残影。
	csHredraw = 0x0002
	csVredraw = 0x0001

	// 普通窗口扩展样式 + 任务栏按钮：不强制置顶，避免遮挡其他应用窗口，同时在任务栏/Alt+Tab 中可见。
	wsExAppWindow = 0x00040000
	dialogExStyle = wsExAppWindow

	wmDestroy          = 0x0002
	wmSize             = 0x0005
	wmActivate         = 0x0006
	wmSysCommand       = 0x0112
	wmSetFocus         = 0x0007
	wmPaint            = 0x000F
	wmClose            = 0x0010
	wmEraseBkgnd       = 0x0014
	wmSetCursor        = 0x0020
	wmGetMinMaxInfo    = 0x0024
	wmNCCalcSize       = 0x0083
	wmNCHitTest        = 0x0084
	wmDpiChanged       = 0x02E0
	wmAppRestoreDone   = 0x8001 // WM_APP+1：后台还原完成
	wmAppLoginDone     = 0x8002 // WM_APP+2：后台登录完成
	wmAppInitDone      = 0x8003 // WM_APP+3：后台初始化（远程配置 + 登录缓存）完成
	wmAppBrowseDone    = 0x8004 // WM_APP+4：后台校验并保存游戏目录完成
	wmAppStartDone     = 0x8005 // WM_APP+5：后台启动前校验完成
	wmAppPasteDone     = 0x8006 // WM_APP+6：后台读取剪贴板完成
	wmAppDiagnoseDone  = 0x8007 // WM_APP+7：后台连接诊断完成
	wmAppFixDone       = 0x8008 // WM_APP+8：后台一键修复完成
	wmAppServerDone    = 0x8009 // WM_APP+9：后台服务端组件操作完成
	wmAppStatusTick    = 0x800A // WM_APP+10：后台进程快照刷新完成
	wmAppCreditsDone   = 0x800B // WM_APP+11：后台贡献者名单同步完成
	wmAppCreditsAvatar = 0x800C // WM_APP+12：后台贡献者头像就绪
	wmAppMigrateDone   = 0x800D // WM_APP+13：后台存档迁移完成
	wmAppLoginStage    = 0x800E
	wmKeyDown          = 0x0100
	wmKeyUp            = 0x0101
	wmChar             = 0x0102
	wmTimer            = 0x0113
	wmMouseMove        = 0x0200
	wmLButtonDown      = 0x0201
	wmLButtonUp        = 0x0202
	wmMouseWheel       = 0x020A
	wmMouseLeave       = 0x02A3
	wmCaptureChanged   = 0x0215
	wmSetIcon          = 0x0080

	iconSmall  = 0
	iconBig    = 1
	imageIcon  = 1
	smCxIcon   = 11
	smCyIcon   = 12
	smCxSmIcon = 49
	smCySmIcon = 50

	swShow           = 5
	scMinimize       = 0xF020
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010
	swpNoOwnerZOrder = 0x0200

	htClient      = 1
	htCaption     = 2
	htLeft        = 10
	htRight       = 11
	htTop         = 12
	htTopLeft     = 13
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17

	srccopy      = 0x00CC0020
	idtimerAnim  = 1
	idtimerCaret = 2
	// idtimerSave 是输入防抖保存：用户停手约 1 秒后把服务器/账号/目录写回 join.json。
	idtimerSave   = 3
	idtimerStatus = 4

	tmeLeave = 0x00000002

	spiGetWorkArea          = 0x0030
	monitorDefaultToNearest = 0x00000002

	cfUnicodeText = 13
	gmemMoveable  = 0x0042

	vkBack    = 0x08
	vkTab     = 0x09
	vkReturn  = 0x0D
	vkEscape  = 0x1B
	vkShift   = 0x10
	vkControl = 0x11
	vkEnd     = 0x23
	vkHome    = 0x24
	vkLeft    = 0x25
	vkUp      = 0x26
	vkRight   = 0x27
	vkDown    = 0x28
	vkDelete  = 0x2E
	vkA       = 0x41
	vkC       = 0x43
	vkV       = 0x56
	vkX       = 0x58

	targetNone     = -1
	targetServer   = 0
	targetAccount  = 1
	targetPassword = 2
	targetGame     = 3
	// targetLogin 已废弃：登录并入 targetStart（点一次即登录+启动）。
	// 保留编号占位，避免后续 target 编号移动导致 hover/press 数组与测试错位。
	targetLoginReserved = 4
	targetClose         = 5
	targetAuto          = 6
	targetRestore       = 7
	targetStart         = 8
	targetDiagnose      = 9
	targetDiagRerun     = 10
	targetDiagReport    = 11
	targetDiagFix       = 12
	targetModeLocal     = 13
	targetModeLAN       = 14
	targetLanguage      = 15

	// 左侧 Tab 菜单与顶部状态栏跳转。
	targetTabLaunch   = 16
	targetTabServer   = 17
	targetTabDiagnose = 18
	targetTabAccount  = 19
	targetTopStatus   = 20
	targetGoServer    = 21

	// 服务端管理页操作（全局 + 5 个组件）。
	targetServerStart   = 22
	targetServerStop    = 23
	targetServerRestart = 24
	targetServerRefresh = 25
	targetServerLogs    = 26
	targetOpenAdmin     = 27
	targetOpenLauncher  = 28
	targetCompPrimary0  = 29 // seed.exe 初始化
	targetCompPrimary1  = 30 // gameserver.exe 启动/停止
	targetCompPrimary2  = 31 // gateway.exe 启动/停止
	targetCompPrimary3  = 32 // admin.exe 启动/停止
	targetCompPrimary4  = 33 // launcher.exe 启动/停止
	targetCompRestart1  = 34 // gameserver.exe 重启
	targetCompRestart2  = 35 // gateway.exe 重启
	targetCompRestart3  = 36 // admin.exe 重启

	// 账号说明页返回启动台 & 一键还原页 & 语言下拉选项 & 主题设置。
	targetAccountGoLaunch = 37
	targetAccountAdmin    = 38
	targetTabRestore      = 39
	targetLangOpt0        = 40
	targetLangOpt1        = 41
	targetLangOpt2        = 42
	targetLangOpt3        = 43
	targetTabTheme        = 44
	targetThemePreset0    = 45
	targetThemePreset1    = 46
	targetThemePreset2    = 47
	targetThemePreset3    = 48
	targetThemePreset4    = 49
	targetThemePreset5    = 50
	targetAccentSwatch0   = 51
	targetAccentSwatch1   = 52
	targetAccentSwatch2   = 53
	targetAccentSwatch3   = 54
	targetAccentSwatch4   = 55
	targetAccentSwatch5   = 56
	targetAccentSwatch6   = 57
	targetAccentSwatch7   = 58
	targetAccentCustom    = 59
	targetThemeReset      = 60

	// 标题栏最小化键与贡献者页。
	targetMinimize       = 61
	targetTabCredits     = 62
	targetCreditsRefresh = 63
	targetCreditsRepo    = 64

	// 数据迁移页：备份列表、立即备份、打开备份目录、打开顺序说明。
	targetTabMigrate     = 65
	targetMigrateBackup  = 66
	targetMigrateOpenDir = 67
	targetMigrateRun     = 68
	targetMigrateNext    = 69

	targetGuide     = 70
	targetGuideSkip = 71
	targetGuideBack = 72
	targetGuideNext = 73

	targetCount = targetGuideNext + 1

	tabLaunch   = 0
	tabServer   = 1
	tabDiagnose = 2
	tabRestore  = 3
	tabTheme    = 4
	tabAccount  = 5
	tabMigrate  = 6
	tabCredits  = 7
	tabTotal    = 8

	connModeLocal = 0
	connModeLAN   = 1

	dialogWidth  = 1120
	dialogHeight = 740

	// 窗口可拖动调整大小，但不能小到布局互相挤压。
	minDialogWidth  = 940
	minDialogHeight = 620

	sidebarWidth = 200
	topBarHeight = 58
	footerHeight = 66

	openSourceNotice   = "本项目免费开源，作者未收取任何费用，谨防被骗，三个QQ交流群：1128152596、1134665746、1135201674"
	lanUsageDisclaimer = "局域网联机仅限单机或局域网研究使用；任何公网暴露、运营及由此产生的攻击与法律责任均由使用者自行承担，项目方不承担责任。"

	unitPixel              = 2
	smoothingHighQuality   = 4
	textHintClearType      = 5
	pixelOffsetHighQuality = 2
)

// preferredHeight 返回窗口高度（DIP 逻辑值）。Tab 布局下四页共用同一尺寸，切换标签不跳动。
func (d *joinDialog) preferredHeight() int32 {
	return dialogHeight
}

// 配色（ARGB）：默认采用极简黑白暗色主题，运行时可通过 applyTheme 切换。
var (
	colSidebarBg  uint32 = 0xFF0A0A0B
	colTopBarBg   uint32 = 0xFF0F0F11
	colBgTop      uint32 = 0xFF111113
	colBgBottom   uint32 = 0xFF09090B
	colBorder     uint32 = 0xFF232327
	colCardBg     uint32 = 0xFF151518
	colCardBorder uint32 = 0xFF27272C
	colDivider    uint32 = 0xFF202024
	colMenuBg     uint32 = 0xFF18181C

	colAccent   uint32 = 0xFFF4F4F6
	colAccentHi uint32 = 0xFFFFFFFF
	colAccentLo uint32 = 0xFFD4D4D8
	colOnAccent uint32 = 0xFF0A0A0B

	colText      uint32 = 0xFFF5F5F7
	colTextMuted uint32 = 0xFFA1A1AA
	colHint      uint32 = 0xFF71717A

	colInputBg     uint32 = 0xFF0E0E10
	colFieldBorder uint32 = 0xFF2E2E34
	colPlaceholder uint32 = 0xFF63636B

	colSecText   uint32 = 0xFFF4F4F6
	colSecBorder uint32 = 0xFF323238
	colSecHover  uint32 = 0xFF1F1F24

	colHoverBase  uint32 = 0xFFFFFFFF
	colChipBg     uint32 = 0x1FFFFFFF
	colCloseHover uint32 = 0xFF2E2E34
	colClosePress uint32 = 0xFF3F3F46
	colFlagBorder uint32 = 0x48FFFFFF

	colError        uint32 = 0xFFFF6E7A
	colWarn         uint32 = 0xFFE0A743
	colOk           uint32 = 0xFF34D399
	colInfo         uint32 = 0xFFD4D4D8
	colDisabledFill uint32 = 0xFF1C1C20
	colDisabledText uint32 = 0xFF63636B
)

// 按钮形态。
const (
	btnPrimary   = iota // 实心强调色，全窗唯一
	btnSecondary        // 描边
	btnGhost            // 无边框，悬停才出现底色
)

var (
	modGdi32   = windows.NewLazySystemDLL("gdi32.dll")
	modGdiplus = windows.NewLazySystemDLL("gdiplus.dll")
	modDwmapi  = windows.NewLazySystemDLL("dwmapi.dll")
	modImm32   = windows.NewLazySystemDLL("imm32.dll")
	modKernel  = windows.NewLazySystemDLL("kernel32.dll")

	procDefWindowProcW        = modUser32.NewProc("DefWindowProcW")
	procRegisterClassExW      = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW       = modUser32.NewProc("CreateWindowExW")
	procShowWindow            = modUser32.NewProc("ShowWindow")
	procUpdateWindow          = modUser32.NewProc("UpdateWindow")
	procDestroyWindow         = modUser32.NewProc("DestroyWindow")
	procGetMessageW           = modUser32.NewProc("GetMessageW")
	procTranslateMessage      = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW      = modUser32.NewProc("DispatchMessageW")
	procPostQuitMessage       = modUser32.NewProc("PostQuitMessage")
	procPostMessage           = modUser32.NewProc("PostMessageW")
	procSendMessageW          = modUser32.NewProc("SendMessageW")
	procSetForegroundWindow   = modUser32.NewProc("SetForegroundWindow")
	procSetFocus              = modUser32.NewProc("SetFocus")
	procLoadCursorW           = modUser32.NewProc("LoadCursorW")
	procLoadImageW            = modUser32.NewProc("LoadImageW")
	procDestroyIcon           = modUser32.NewProc("DestroyIcon")
	procGetSystemMetrics      = modUser32.NewProc("GetSystemMetrics")
	procSetCursor             = modUser32.NewProc("SetCursor")
	procBeginPaint            = modUser32.NewProc("BeginPaint")
	procEndPaint              = modUser32.NewProc("EndPaint")
	procGetClientRect         = modUser32.NewProc("GetClientRect")
	procScreenToClient        = modUser32.NewProc("ScreenToClient")
	procInvalidateRect        = modUser32.NewProc("InvalidateRect")
	procSetTimer              = modUser32.NewProc("SetTimer")
	procKillTimer             = modUser32.NewProc("KillTimer")
	procGetDC                 = modUser32.NewProc("GetDC")
	procReleaseDC             = modUser32.NewProc("ReleaseDC")
	procSetCapture            = modUser32.NewProc("SetCapture")
	procReleaseCapture        = modUser32.NewProc("ReleaseCapture")
	procTrackMouseEvent       = modUser32.NewProc("TrackMouseEvent")
	procSetWindowPos          = modUser32.NewProc("SetWindowPos")
	procSetWindowRgn          = modUser32.NewProc("SetWindowRgn")
	procSetWindowTextW        = modUser32.NewProc("SetWindowTextW")
	procSystemParametersInfo  = modUser32.NewProc("SystemParametersInfoW")
	procMonitorFromWindow     = modUser32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW       = modUser32.NewProc("GetMonitorInfoW")
	procGetKeyState           = modUser32.NewProc("GetKeyState")
	procOpenClipboard         = modUser32.NewProc("OpenClipboard")
	procCloseClipboard        = modUser32.NewProc("CloseClipboard")
	procEmptyClipboard        = modUser32.NewProc("EmptyClipboard")
	procGetClipboardData      = modUser32.NewProc("GetClipboardData")
	procSetClipboardData      = modUser32.NewProc("SetClipboardData")
	procGetDpiForWindow       = modUser32.NewProc("GetDpiForWindow")
	procSetProcessDpiAware    = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDpiAwareOld = modUser32.NewProc("SetProcessDPIAware")

	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procDeleteObject           = modGdi32.NewProc("DeleteObject")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procGetDeviceCaps          = modGdi32.NewProc("GetDeviceCaps")
	procCreateRoundRectRgn     = modGdi32.NewProc("CreateRoundRectRgn")

	procDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")
	procImmAssociateContext   = modImm32.NewProc("ImmAssociateContext")

	procGlobalAlloc      = modKernel.NewProc("GlobalAlloc")
	procGlobalLock       = modKernel.NewProc("GlobalLock")
	procGlobalUnlock     = modKernel.NewProc("GlobalUnlock")
	procGlobalFree       = modKernel.NewProc("GlobalFree")
	procGetModuleHandleW = modKernel.NewProc("GetModuleHandleW")
	procCurrentThreadID  = modKernel.NewProc("GetCurrentThreadId")

	procGdipStartup               = modGdiplus.NewProc("GdiplusStartup")
	procGdipCreateFromHDC         = modGdiplus.NewProc("GdipCreateFromHDC")
	procGdipDeleteGraphics        = modGdiplus.NewProc("GdipDeleteGraphics")
	procGdipSetSmoothing          = modGdiplus.NewProc("GdipSetSmoothingMode")
	procGdipSetTextHint           = modGdiplus.NewProc("GdipSetTextRenderingHint")
	procGdipSetPixelOffset        = modGdiplus.NewProc("GdipSetPixelOffsetMode")
	procGdipCreatePath            = modGdiplus.NewProc("GdipCreatePath")
	procGdipDeletePath            = modGdiplus.NewProc("GdipDeletePath")
	procGdipAddArc                = modGdiplus.NewProc("GdipAddPathArc")
	procGdipAddLine               = modGdiplus.NewProc("GdipAddPathLine")
	procGdipCloseFigure           = modGdiplus.NewProc("GdipClosePathFigure")
	procGdipFillPath              = modGdiplus.NewProc("GdipFillPath")
	procGdipDrawPath              = modGdiplus.NewProc("GdipDrawPath")
	procGdipCreateSolid           = modGdiplus.NewProc("GdipCreateSolidFill")
	procGdipDeleteBrush           = modGdiplus.NewProc("GdipDeleteBrush")
	procGdipCreateGrad            = modGdiplus.NewProc("GdipCreateLineBrushFromRect")
	procGdipCreatePen             = modGdiplus.NewProc("GdipCreatePen1")
	procGdipDeletePen             = modGdiplus.NewProc("GdipDeletePen")
	procGdipSetPenCap             = modGdiplus.NewProc("GdipSetPenLineCap197819")
	procGdipFillRect              = modGdiplus.NewProc("GdipFillRectangle")
	procGdipDrawLine              = modGdiplus.NewProc("GdipDrawLine")
	procGdipSetClipRect           = modGdiplus.NewProc("GdipSetClipRect")
	procGdipResetClip             = modGdiplus.NewProc("GdipResetClip")
	procGdipFamily                = modGdiplus.NewProc("GdipCreateFontFamilyFromName")
	procGdipDeleteFamily          = modGdiplus.NewProc("GdipDeleteFontFamily")
	procGdipGenericFamily         = modGdiplus.NewProc("GdipGetGenericFontFamilySansSerif")
	procGdipCreateFont            = modGdiplus.NewProc("GdipCreateFont")
	procGdipDeleteFont            = modGdiplus.NewProc("GdipDeleteFont")
	procGdipDrawString            = modGdiplus.NewProc("GdipDrawString")
	procGdipMeasureString         = modGdiplus.NewProc("GdipMeasureString")
	procGdipCreateFormat          = modGdiplus.NewProc("GdipCreateStringFormat")
	procGdipDeleteFormat          = modGdiplus.NewProc("GdipDeleteStringFormat")
	procGdipSetFmtAlign           = modGdiplus.NewProc("GdipSetStringFormatAlign")
	procGdipSetFmtLine            = modGdiplus.NewProc("GdipSetStringFormatLineAlign")
	procGdipSetFmtFlags           = modGdiplus.NewProc("GdipSetStringFormatFlags")
	procGdipCreateBitmapFromHICON = modGdiplus.NewProc("GdipCreateBitmapFromHICON")
	procGdipDrawImageRect         = modGdiplus.NewProc("GdipDrawImageRect")
	procGdipDisposeImage          = modGdiplus.NewProc("GdipDisposeImage")

	gdiplusOnce  sync.Once
	gdiplusToken uintptr
	gdiplusErr   error

	paintErrLogged bool // 绘制失败只记一次，避免日志被刷屏
)

// ---------------------------------------------------------------------------
// 基础几何 / 颜色
// ---------------------------------------------------------------------------

type rectF struct{ X, Y, W, H float32 }

func (r rectF) contains(x, y float32) bool {
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

func (r rectF) inset(d float32) rectF {
	return rectF{r.X + d, r.Y + d, r.W - 2*d, r.H - 2*d}
}

func f32bits(v float32) uintptr { return uintptr(math.Float32bits(v)) }

// ptrFromUintptr 把 Win32 返回的句柄/地址转成指针，避免 vet 的 unsafeptr 告警。
func ptrFromUintptr(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

func withAlpha(c uint32, a uint8) uint32 {
	return (c & 0x00FFFFFF) | uint32(a)<<24
}

func mixColor(c1, c2 uint32, t float32) uint32 {
	if t <= 0 {
		return c1
	}
	if t >= 1 {
		return c2
	}
	ch := func(shift uint) uint32 {
		a := float32((c1 >> shift) & 0xFF)
		b := float32((c2 >> shift) & 0xFF)
		return uint32(a+(b-a)*t) & 0xFF
	}
	return ch(24)<<24 | ch(16)<<16 | ch(8)<<8 | ch(0)
}

func boolT(v bool) float32 {
	if v {
		return 1
	}
	return 0
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// ---------------------------------------------------------------------------
// GDI+ 封装
// ---------------------------------------------------------------------------

type startupInput struct {
	Version                  uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

func initGdiplus() error {
	gdiplusOnce.Do(func() {
		var in startupInput
		in.Version = 1
		status, _, _ := procGdipStartup.Call(
			uintptr(unsafe.Pointer(&gdiplusToken)),
			uintptr(unsafe.Pointer(&in)),
			0,
		)
		if status != 0 {
			gdiplusErr = fmt.Errorf("GDI+ 初始化失败 (status %d)", status)
		}
	})
	return gdiplusErr
}

type gfx struct {
	g         uintptr
	fmtLeft   uintptr
	fmtCenter uintptr
	fmtTypo   uintptr
}

func newGraphics(hdc uintptr) (*gfx, error) {
	var g uintptr
	if status, _, _ := procGdipCreateFromHDC.Call(hdc, uintptr(unsafe.Pointer(&g))); status != 0 || g == 0 {
		return nil, fmt.Errorf("GDI+ 绘图上下文创建失败 (status %d)", status)
	}
	procGdipSetSmoothing.Call(g, smoothingHighQuality)
	procGdipSetTextHint.Call(g, textHintClearType)
	procGdipSetPixelOffset.Call(g, pixelOffsetHighQuality)

	x := &gfx{g: g}
	x.fmtLeft = newStringFormat(0, 1, 0x1000)   // 左对齐 / 垂直居中 / 不换行
	x.fmtCenter = newStringFormat(1, 1, 0x1000) // 居中 / 垂直居中 / 不换行
	x.fmtTypo = newStringFormat(0, 0, 0x1000|0x4000|0x800)
	return x, nil
}

func newStringFormat(align, lineAlign int32, flags int32) uintptr {
	var f uintptr
	if status, _, _ := procGdipCreateFormat.Call(uintptr(align), 0, uintptr(unsafe.Pointer(&f))); status != 0 {
		return 0
	}
	procGdipSetFmtAlign.Call(f, uintptr(align))
	procGdipSetFmtLine.Call(f, uintptr(lineAlign))
	procGdipSetFmtFlags.Call(f, uintptr(flags))
	return f
}

func (x *gfx) free() {
	for _, f := range []uintptr{x.fmtLeft, x.fmtCenter, x.fmtTypo} {
		if f != 0 {
			procGdipDeleteFormat.Call(f)
		}
	}
	procGdipDeleteGraphics.Call(x.g)
}

func (x *gfx) roundPath(r rectF, radius float32) uintptr {
	if radius*2 > r.W {
		radius = r.W / 2
	}
	if radius*2 > r.H {
		radius = r.H / 2
	}
	d := radius * 2
	var p uintptr
	if status, _, _ := procGdipCreatePath.Call(0, uintptr(unsafe.Pointer(&p))); status != 0 {
		return 0
	}
	procGdipAddArc.Call(p, f32bits(r.X), f32bits(r.Y), f32bits(d), f32bits(d), f32bits(180), f32bits(90))
	procGdipAddArc.Call(p, f32bits(r.X+r.W-d), f32bits(r.Y), f32bits(d), f32bits(d), f32bits(270), f32bits(90))
	procGdipAddArc.Call(p, f32bits(r.X+r.W-d), f32bits(r.Y+r.H-d), f32bits(d), f32bits(d), f32bits(0), f32bits(90))
	procGdipAddArc.Call(p, f32bits(r.X), f32bits(r.Y+r.H-d), f32bits(d), f32bits(d), f32bits(90), f32bits(90))
	procGdipCloseFigure.Call(p)
	return p
}

func (x *gfx) solid(color uint32) uintptr {
	var b uintptr
	if status, _, _ := procGdipCreateSolid.Call(uintptr(color), uintptr(unsafe.Pointer(&b))); status != 0 {
		return 0
	}
	return b
}

func (x *gfx) fillRound(r rectF, radius float32, color uint32) {
	p := x.roundPath(r, radius)
	if p == 0 {
		return
	}
	b := x.solid(color)
	if b != 0 {
		procGdipFillPath.Call(x.g, b, p)
		procGdipDeleteBrush.Call(b)
	}
	procGdipDeletePath.Call(p)
}

// fillRoundGrad 用竖直或水平线性渐变填充圆角矩形，失败时退回纯色。
func (x *gfx) fillRoundGrad(r rectF, radius float32, c1, c2 uint32, vertical bool) {
	p := x.roundPath(r, radius)
	if p == 0 {
		return
	}
	mode := 0
	if vertical {
		mode = 1
	}
	var b uintptr
	status := uintptr(1)
	if procGdipCreateGrad.Find() == nil {
		status, _, _ = procGdipCreateGrad.Call(
			uintptr(unsafe.Pointer(&r)),
			uintptr(c1),
			uintptr(c2),
			uintptr(mode),
			0, // GpWrapMode
			uintptr(unsafe.Pointer(&b)),
		)
	}
	if status == 0 && b != 0 {
		procGdipFillPath.Call(x.g, b, p)
		procGdipDeleteBrush.Call(b)
	} else {
		s := x.solid(c1)
		if s != 0 {
			procGdipFillPath.Call(x.g, s, p)
			procGdipDeleteBrush.Call(s)
		}
	}
	procGdipDeletePath.Call(p)
}

func (x *gfx) fillRect(r rectF, color uint32) {
	b := x.solid(color)
	if b == 0 {
		return
	}
	procGdipFillRect.Call(x.g, b,
		f32bits(r.X), f32bits(r.Y), f32bits(r.W), f32bits(r.H))
	procGdipDeleteBrush.Call(b)
}

// fillPoly 填充任意闭合多边形（品牌标的鱼尾这类小图形用得上）。
func (x *gfx) fillPoly(pts [][2]float32, color uint32) {
	if len(pts) < 3 {
		return
	}
	var p uintptr
	if status, _, _ := procGdipCreatePath.Call(0, uintptr(unsafe.Pointer(&p))); status != 0 || p == 0 {
		return
	}
	for i := range pts {
		a, b := pts[i], pts[(i+1)%len(pts)]
		procGdipAddLine.Call(p, f32bits(a[0]), f32bits(a[1]), f32bits(b[0]), f32bits(b[1]))
	}
	procGdipCloseFigure.Call(p)
	if br := x.solid(color); br != 0 {
		procGdipFillPath.Call(x.g, br, p)
		procGdipDeleteBrush.Call(br)
	}
	procGdipDeletePath.Call(p)
}

func (x *gfx) strokeRound(r rectF, radius float32, color uint32, width float32) {
	p := x.roundPath(r, radius)
	if p == 0 {
		return
	}
	var pen uintptr
	if status, _, _ := procGdipCreatePen.Call(uintptr(color), f32bits(width), unitPixel, uintptr(unsafe.Pointer(&pen))); status == 0 && pen != 0 {
		procGdipDrawPath.Call(x.g, pen, p)
		procGdipDeletePen.Call(pen)
	}
	procGdipDeletePath.Call(p)
}

func (x *gfx) line(x1, y1, x2, y2 float32, color uint32, width float32) {
	var pen uintptr
	if status, _, _ := procGdipCreatePen.Call(uintptr(color), f32bits(width), unitPixel, uintptr(unsafe.Pointer(&pen))); status != 0 || pen == 0 {
		return
	}
	procGdipSetPenCap.Call(pen, 2, 2, 0) // 圆头
	procGdipDrawLine.Call(x.g, pen, f32bits(x1), f32bits(y1), f32bits(x2), f32bits(y2))
	procGdipDeletePen.Call(pen)
}

func (x *gfx) setClip(r rectF) {
	procGdipSetClipRect.Call(x.g, f32bits(r.X), f32bits(r.Y), f32bits(r.W), f32bits(r.H), 1)
}

func (x *gfx) resetClip() { procGdipResetClip.Call(x.g) }

func (x *gfx) textRect(str string, font uintptr, color uint32, r rectF, centered bool) {
	if str == "" || font == 0 {
		return
	}
	format := x.fmtLeft
	if centered {
		format = x.fmtCenter
	}
	u := append(utf16.Encode([]rune(str)), 0)
	b := x.solid(color)
	if b == 0 {
		return
	}
	procGdipDrawString.Call(x.g, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), font,
		uintptr(unsafe.Pointer(&r)), format, b)
	procGdipDeleteBrush.Call(b)
}

func (x *gfx) textAt(str string, font uintptr, color uint32, px, py float32) {
	if str == "" || font == 0 {
		return
	}
	u := append(utf16.Encode([]rune(str)), 0)
	b := x.solid(color)
	if b == 0 {
		return
	}
	r := rectF{px, py, 4000, 400}
	procGdipDrawString.Call(x.g, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), font,
		uintptr(unsafe.Pointer(&r)), x.fmtTypo, b)
	procGdipDeleteBrush.Call(b)
}

func (x *gfx) measure(str string, font uintptr) rectF {
	if str == "" || font == 0 {
		return rectF{}
	}
	u := append(utf16.Encode([]rune(str)), 0)
	layout := rectF{0, 0, 4000, 400}
	var box rectF
	status, _, _ := procGdipMeasureString.Call(x.g, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), font,
		uintptr(unsafe.Pointer(&layout)), x.fmtTypo, uintptr(unsafe.Pointer(&box)), 0, 0)
	if status != 0 {
		return rectF{}
	}
	return box
}

// ---------------------------------------------------------------------------
// 字体
// ---------------------------------------------------------------------------

type fontSet struct {
	family   uintptr
	title    uintptr // 20 粗：窗口标题
	subtitle uintptr // 12.5 常规：副标题
	section  uintptr // 13 粗：面板小标题
	label    uintptr // 12 常规：字段标签
	body     uintptr // 15 常规：输入框正文
	value    uintptr // 13.5 常规：状态值
	button   uintptr // 13.5 粗：按钮
	small    uintptr // 12 常规：提示与换行文案
	badge    uintptr
}

func newFontSet(scale float32) *fontSet {
	fs := &fontSet{}
	for _, name := range []string{"Segoe UI Variable Text", "Segoe UI", "Microsoft YaHei UI"} {
		p, err := windows.UTF16PtrFromString(name)
		if err != nil {
			continue
		}
		var fam uintptr
		if status, _, _ := procGdipFamily.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&fam))); status == 0 && fam != 0 {
			fs.family = fam
			break
		}
	}
	if fs.family == 0 {
		procGdipGenericFamily.Call(uintptr(unsafe.Pointer(&fs.family)))
	}
	font := func(dip float32, bold bool) uintptr {
		style := 0
		if bold {
			style = 1
		}
		var f uintptr
		if status, _, _ := procGdipCreateFont.Call(fs.family, f32bits(dip*scale), uintptr(style), unitPixel, uintptr(unsafe.Pointer(&f))); status != 0 {
			return 0
		}
		return f
	}
	fs.title = font(20, true)
	fs.subtitle = font(12.5, false)
	fs.section = font(13, true)
	fs.label = font(12, false)
	fs.body = font(15, false)
	fs.value = font(13.5, false)
	fs.button = font(13.5, true)
	fs.small = font(12, false)
	fs.badge = font(12, true)
	return fs
}

func (f *fontSet) free() {
	for _, h := range []uintptr{f.title, f.subtitle, f.section, f.label, f.body,
		f.value, f.button, f.small, f.badge} {
		if h != 0 {
			procGdipDeleteFont.Call(h)
		}
	}
	if f.family != 0 {
		procGdipDeleteFamily.Call(f.family)
	}
}

// ---------------------------------------------------------------------------
// 输入框模型
// ---------------------------------------------------------------------------

type inputField struct {
	text   []rune
	caret  int
	anchor int
	maxLen int

	scroll float32 // 水平滚动（设备像素）
	glyphX []float32
	textH  float32
	textX  float32 // 上次绘制时文本左边界（设备像素）

	cacheText  string
	cacheScale float32
	cacheFont  uintptr
	secret     bool
}

func (f *inputField) displayValue() string {
	if f.secret {
		return strings.Repeat("•", len(f.text))
	}
	return string(f.text)
}

func newInputField(text string, maxLen int) inputField {
	f := inputField{text: []rune(text), maxLen: maxLen}
	f.caret = len(f.text)
	f.anchor = f.caret
	return f
}

func newSecretInputField(text string, maxLen int) inputField {
	f := newInputField(text, maxLen)
	f.secret = true
	return f
}

func (f *inputField) value() string { return string(f.text) }

func (f *inputField) sel() (int, int) {
	if f.caret < f.anchor {
		return f.caret, f.anchor
	}
	return f.anchor, f.caret
}

func (f *inputField) hasSel() bool { return f.caret != f.anchor }

func (f *inputField) deleteSel() bool {
	s, e := f.sel()
	if s == e {
		return false
	}
	f.text = append(f.text[:s], f.text[e:]...)
	f.caret, f.anchor = s, s
	return true
}

func (f *inputField) insert(s string) {
	f.deleteSel()
	runes := []rune(s)
	if f.maxLen > 0 {
		room := f.maxLen - len(f.text)
		if room <= 0 {
			return
		}
		if len(runes) > room {
			runes = runes[:room]
		}
	}
	if len(runes) == 0 {
		return
	}
	out := make([]rune, 0, len(f.text)+len(runes))
	out = append(out, f.text[:f.caret]...)
	out = append(out, runes...)
	out = append(out, f.text[f.caret:]...)
	f.text = out
	f.caret += len(runes)
	f.anchor = f.caret
}

func (f *inputField) moveTo(pos int, extend bool) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(f.text) {
		pos = len(f.text)
	}
	f.caret = pos
	if !extend {
		f.anchor = pos
	}
}

// ensureGlyphs 计算每个插入点相对文本左端的横坐标。
// 必须测"前缀串"而不是逐字符宽度相加：GDI+ 的 MeasureString 会带上字形两侧的
// bearing（每字约 1px），逐字累加十几个字符后光标就会明显跑到文字末尾之外。
// 前缀测量只在整串上多算一次 bearing，光标与已绘制文字末尾基本重合。
func (f *inputField) ensureGlyphs(g *gfx, font uintptr, scale float32) {
	visible := f.displayValue()
	fontChanged := f.cacheFont != font || f.cacheScale != scale
	if f.cacheText == visible && !fontChanged && f.glyphX != nil {
		return
	}
	f.cacheText = visible
	f.cacheScale = scale
	f.cacheFont = font
	runes := []rune(visible)
	f.glyphX = make([]float32, len(runes)+1)
	for i := 1; i <= len(runes); i++ {
		f.glyphX[i] = g.measure(string(runes[:i]), font).W
	}
	if fontChanged || f.textH <= 0 {
		h := g.measure("0", font).H
		if h <= 0 {
			h = 18 * scale
		}
		f.textH = h
	}
}

// ---------------------------------------------------------------------------
// 弹窗
// ---------------------------------------------------------------------------

type dialogLayout struct {
	// 左侧边栏
	sidebar                  rectF
	badge, title, subtitle   rectF
	tabs                     [tabTotal]rectF
	sidebarMode, sidebarPerm rectF

	// 顶部栏
	topBar        rectF
	modeSwitch    rectF
	modeLocal     rectF
	modeLAN       rectF
	topStatusArea rectF
	language      rectF
	langMenu      rectF
	langOptions   [4]rectF
	close         rectF
	minimize      rectF

	// 启动台 Tab
	heroCard                     rectF
	stepCircles                  [3]rectF
	stepLabel                    rectF
	start                        rectF
	formCard                     rectF
	serverLabel, serverField     rectF
	accountLabel, accountField   rectF
	passwordLabel, passwordField rectF
	gameLabel, gameField         rectF
	auto                         rectF
	note                         rectF
	statusCard                   rectF
	statusTitle                  rectF
	statusRow                    rectF
	statusDivider                rectF
	statusLabels                 [3]rectF
	statusValues                 [3]rectF
	statusDivider2               rectF
	statusServices               [4]rectF
	goServer                     rectF
	openSource                   rectF
	guideButton                  rectF

	// 服务器管理 Tab
	serverHeaderCard                       rectF
	serverStart, serverStop, serverRestart rectF
	compCards                              [5]rectF
	compPrimary                            [5]rectF // seed/gameserver/gateway/admin/launcher 主按钮（初始化 或 启动/停止）
	compRestart                            [5]rectF // 1..3 (gameserver/gateway/admin) 重启按钮
	openAdmin                              rectF    // admin 卡片「打开后台」
	openLauncher                           rectF    // launcher 卡片「打开面板」
	serverNoteRect                         rectF
	serverRefresh                          rectF
	serverLogs                             rectF
	serverToDiag                           rectF

	// 连接诊断 Tab
	diagSummaryCard rectF
	diagRows        [7]rectF
	diagRerun       rectF
	diagReport      rectF
	diagFix         rectF

	// 一键还原官方配置 Tab
	restoreCards     [3]rectF
	restoreToDiag    rectF
	restoreGoLaunch  rectF
	restoreActionBtn rectF

	// 主题设置 Tab
	themeHeaderCard  rectF
	themePresets     [6]rectF
	themeAccentCard  rectF
	accentSwatches   [8]rectF
	accentCustomBtn  rectF
	themePreviewCard rectF
	themeResetBtn    rectF
	themeGoLaunch    rectF

	// 账号与说明 Tab
	accountCards    [4]rectF
	accountAdmin    rectF
	accountGoLaunch rectF

	// 数据迁移 Tab
	migrateCards    [3]rectF
	migrateBackup   rectF
	migrateOpenDir  rectF
	migrateRun      rectF
	migrateNext     rectF
	migrateGoLaunch rectF

	// 贡献者名单 Tab
	creditsHeader   rectF
	creditsRefresh  rectF
	creditsGrid     rectF
	creditsNote     rectF
	creditsRepo     rectF
	creditsGoLaunch rectF
}

type loginTaskResult struct {
	BanNotice string
	Resolved  runtimeConfig
	Session   launcherSession
	Cached    *launcherSession
	Canonical string
	Warning   string
	Err       string
	Field     int
}

// initTaskResult 是窗口创建后后台补齐的初始化结果：远程签名配置 + 本地登录缓存 + 自动识别游戏目录。
type initTaskResult struct {
	Resolved    runtimeConfig
	Session     *launcherSession
	Config      config
	Login       string
	Message     string
	AuthRevoked bool
	AutoGameExe string
	AutoGameDir string
}

type browseTaskResult struct {
	Dir   string
	Err   string
	Field int
}

type startTaskResult struct {
	Config         config
	Err            string
	PopupErr       string
	RepairedNotice string
	Field          int
	InvalidSession bool
	Launched       bool
	GamePID        int
}

type saveMigrationTaskResult struct {
	ok  bool
	msg string
}

type pasteTaskResult struct {
	Text          string
	Field         int
	revision      uint64
	caret, anchor int
}

type joinDialog struct {
	hwnd   uintptr
	scale  float32
	corner float32

	fields [4]inputField
	focus  int

	errText  string
	errField int
	infoText string

	hover     [targetCount]float32 // 按 target 索引
	focusAnim [4]float32

	hoverTarget         [targetCount]bool
	pressBtn            int
	lang                string
	pendingGameLanguage string // 下次主动启动时提交。自动检测和缓存检查不能覆盖账号偏好。
	langMenuOpen        bool
	guide               usageGuide
	themeID             string
	accentColor         string

	caretOn bool

	mouseX, mouseY float32
	tracking       bool
	dragField      int

	animTimer    bool
	introStart   time.Time
	introKey     uintptr
	inactive     bool
	dim, tabFade float32
	caretTimer   bool

	ok     bool
	result runtimeConfig

	initial        runtimeConfig
	base           config
	path           string
	local          config
	overrides      runtimeOverrides
	serverLocked   bool
	initialServer  string
	serverDirty    bool
	identityEdited bool
	gameEdited     bool
	initSuperseded bool
	connMode       int
	lastLANServer  string

	loginBusy     bool
	loginMu       sync.Mutex
	loginResult   *loginTaskResult
	session       *launcherSession
	cached        *launcherSession
	cacheFallback bool

	// 启动按钮可用状态由输入/登录状态变化驱动，绘制时不再读证书文件：
	// WM_PAINT 里做磁盘 I/O 会让窗口在慢盘或网络盘上整块变白、无法点击。
	// 由「启动游戏加入服务器」触发的登录：登录成功后自动继续启动游戏。
	// 让「登录 + 启动」变成一次点击，避免用户点两次或忘记点启动。
	autoStartAfterLogin bool

	// authRevoked 表示服务端已明确吊销会话（密码被改 / 账号被停用 / token 失效）。
	// 此时主按钮必须禁用，而不是把点击当成一次静默重试。
	//
	// 但它**不能是死路**：独立「登录」按钮已并入主按钮，吊销状态下主按钮又是灰的，
	// 如果这个标志只能靠重启程序清除，普通鼠标用户就永远登不回来（实测评审指出：
	// 只有密码框回车能绕过禁用状态，而那是隐藏操作）。
	// 出口是「用户重新输入密码」：clearRevokedOnPasswordReentry 在密码非空时
	// 清掉吊销标记，让主按钮变回可点，见 markFieldChanged。
	authRevoked bool

	startReady   bool
	startField   int
	browsing     bool
	starting     bool
	pasting      bool
	editRevision uint64
	diagnosing   bool
	fixing       bool
	activeTab    int
	elevated     bool
	statusTimer  bool
	statusBusy   bool
	initPending  bool

	// 后台任务结果（goroutine 写，UI 线程在对应 WM_APP 消息里读）。
	taskMu         sync.Mutex
	initResult     *initTaskResult
	browseResult   *browseTaskResult
	startResult    *startTaskResult
	pasteResult    *pasteTaskResult
	diagnoseResult *diagnoseSummary
	diagSummary    *diagnoseSummary
	fixResult      *diagFixResult
	fixStatus      string
	fixStatusErr   bool

	// 创建窗口的 OS 线程，用于发现消息循环线程被调度器迁移。
	uiThreadID uintptr

	// 字体只随 DPI 变化重建，避免每次 WM_PAINT 都创建/删除一组 GDI+ 对象。
	fonts     *fontSet
	fontScale float32
	brandLogo *gdipMemBitmap

	// 一键还原需要提权（UAC）和写 hosts，放到后台执行，避免阻塞窗口消息循环。
	restoring          bool
	restoreMu          sync.Mutex
	restoreInfo        []string
	restoreErr         string
	migrateInfo        string
	migrateErr         string
	migrateCandidates  []saveMigrationCandidate
	migrateSelected    int
	migrateBusy        bool
	backupBusy         bool
	migrateResult      *saveMigrationTaskResult
	lastRestoreSummary []string
	lastRestoreErr     string

	// 用户输入自动保存：防抖写回 join.json（只写服务器/账号/游戏目录）。
	saveTimer     bool
	saveHint      string
	lastPersisted string

	// 提示条换行缓存：悬停动画期间窗口每秒重绘数十次，每帧逐字测量会白烧 CPU。
	noteCacheText  string
	noteCacheWidth float32
	noteCacheLines []string

	// server 管理同目录下的 rf4ss 服务端组件（seed/gameserver/gateway/admin）。
	// 目标服务器是本机时，登录前用它做「服务器启动前置」。为 nil 表示不管理
	// 服务端（例如测试或非完整包场景）。
	server *serverManager

	// serverBusy 表示正在做启动/停止/重启，避免用户连点导致重复拉起。
	// serverMu 保护 serverBusy 与 serverNote/serverErr：后台 goroutine 写、
	// UI 线程读，不能只靠 serverBusy 的裸读写。
	serverMu   sync.Mutex
	serverBusy bool
	serverNote string // 组件操作的结果提示
	serverErr  bool   // serverNote 是否为错误

	creditsMu            sync.Mutex
	credits              []creditEntry
	creditsSource        string
	creditsAdded         int
	creditsSyncing       bool
	creditsFetched       bool
	creditsScroll        float32
	creditHoverIdx       int
	creditPressIdx       int
	creditAvatars        map[string]*gdipMemBitmap
	creditAvatarInFlight map[string]bool
	creditAvatarPending  []creditAvatarPayload
	topStatusActualW     float32

	closed     atomic.Bool
	gameActive atomic.Bool

	proxyMu          sync.Mutex
	loginProxy       *localProxy
	loginProxyTarget string
	startProxyFn     func(host string, port int, upstreamCA string) (*localProxy, error)
	launchFn         func(launchRequest) startTaskResult
	destroyFn        func(uintptr)
	confirmFn        func(string, string) bool
	prompt           *joinPrompt
}

type creditAvatarPayload struct {
	key  string
	rgba *image.RGBA
}

// 服务端组件卡片上的操作种类。
const (
	serverActionStart = iota
	serverActionStop
	serverActionRestart
)

func (d *joinDialog) dip(v float32) float32 { return v * d.scale }

func (d *joinDialog) ensureFonts() *fontSet {
	if d.fonts == nil || d.fontScale != d.scale {
		if d.fonts != nil {
			d.fonts.free()
		}
		d.fonts = newFontSet(d.scale)
		d.fontScale = d.scale
	}
	return d.fonts
}

func (d *joinDialog) freeFonts() {
	if d.fonts != nil {
		d.fonts.free()
		d.fonts = nil
	}
}

// layout 用 DIP 计算全部命中区域：左侧固定 Tab 导航栏 + 顶部状态条 + 当前 Tab 主体 + 页脚。
func (d *joinDialog) layout(w, h float32) dialogLayout {
	var l dialogLayout
	sbW := d.dip(sidebarWidth)
	topH := d.dip(topBarHeight)
	footH := d.dip(footerHeight)

	// 左侧导航栏
	l.sidebar = rectF{0, 0, sbW, h}
	l.badge = rectF{d.dip(16), d.dip(12), d.dip(38), d.dip(38)}
	l.title = rectF{d.dip(62), d.dip(12), sbW - d.dip(72), d.dip(20)}
	l.subtitle = rectF{d.dip(62), d.dip(34), sbW - d.dip(72), d.dip(16)}

	tabY := d.dip(78)
	tabH := d.dip(44)
	tabGap := d.dip(5)
	modeY := h - d.dip(76)
	tabAvail := modeY - d.dip(12) - tabY
	tabNeed := float32(len(l.tabs))*tabH + float32(len(l.tabs)-1)*tabGap
	if tabAvail > 0 && tabAvail < tabNeed {
		tabGap = d.dip(4)
		tabH = (tabAvail - float32(len(l.tabs)-1)*tabGap) / float32(len(l.tabs))
		// 空间实在不够时继续压缩间距，而不是死守固定下限：
		// Tab 数量增加后（例如新增「数据迁移」），高 DPI 小窗口下固定下限
		// 会让最后一个 Tab 压到左下角的运行状态上。
		if tabH < d.dip(36) {
			tabGap = d.dip(2)
			tabH = (tabAvail - float32(len(l.tabs)-1)*tabGap) / float32(len(l.tabs))
		}
		if tabH < d.dip(24) {
			tabH = d.dip(24)
			tabGap = 0
		}
	}
	for i := 0; i < len(l.tabs); i++ {
		l.tabs[i] = rectF{d.dip(12), tabY + float32(i)*(tabH+tabGap), sbW - d.dip(24), tabH}
	}
	l.sidebarMode = rectF{d.dip(16), modeY, sbW - d.dip(32), d.dip(22)}
	l.sidebarPerm = rectF{d.dip(16), h - d.dip(46), sbW - d.dip(32), d.dip(22)}

	// 顶部栏
	contentX := sbW + d.dip(24)
	contentW := w - contentX - d.dip(24)
	l.topBar = rectF{sbW, 0, w - sbW, topH}
	l.modeSwitch = rectF{contentX, d.dip(14), d.dip(144), d.dip(30)}
	halfMode := l.modeSwitch.W / 2
	l.modeLocal = rectF{l.modeSwitch.X, l.modeSwitch.Y, halfMode, l.modeSwitch.H}
	l.modeLAN = rectF{l.modeSwitch.X + halfMode, l.modeSwitch.Y, l.modeSwitch.W - halfMode, l.modeSwitch.H}

	l.close = rectF{w - d.dip(50), d.dip(14), d.dip(38), d.dip(30)}
	l.minimize = rectF{l.close.X - d.dip(6) - d.dip(38), d.dip(14), d.dip(38), d.dip(30)}
	l.language = rectF{l.minimize.X - d.dip(10) - d.dip(142), d.dip(14), d.dip(142), d.dip(30)}
	menuW := d.dip(172)
	menuItemH := d.dip(36)
	l.langMenu = rectF{l.language.X + l.language.W - menuW, l.language.Y + l.language.H + d.dip(6), menuW, d.dip(12) + float32(len(l.langOptions))*menuItemH}
	for i := 0; i < len(l.langOptions); i++ {
		l.langOptions[i] = rectF{l.langMenu.X + d.dip(6), l.langMenu.Y + d.dip(6) + float32(i)*menuItemH, l.langMenu.W - d.dip(12), menuItemH - d.dip(2)}
	}
	statusX := l.modeSwitch.X + l.modeSwitch.W + d.dip(14)
	statusW := l.language.X - d.dip(12) - statusX
	if statusW < 0 {
		statusW = 0
	}
	l.topStatusArea = rectF{statusX, d.dip(14), statusW, d.dip(30)}

	bodyTop := topH + d.dip(16)
	footerBtn := h - footH + d.dip(14)
	btnH := d.dip(38)
	defaultBodyTop := d.dip(topBarHeight + 16)
	defaultFooterBtn := d.dip(dialogHeight - footerHeight + 14)
	contentFactor := float32(1)
	if footerBtn > bodyTop && defaultFooterBtn > defaultBodyTop &&
		footerBtn-bodyTop < defaultFooterBtn-defaultBodyTop {
		contentFactor = (footerBtn - bodyTop) / (defaultFooterBtn - defaultBodyTop)
	}
	compactY := func(r rectF) rectF {
		if contentFactor >= 0.999 || r.H <= 0 || r.Y < bodyTop-0.5 {
			return r
		}
		h := r.H * contentFactor
		if h < d.scale {
			h = d.scale
		}
		return rectF{r.X, bodyTop + (r.Y-bodyTop)*contentFactor, r.W, h}
	}

	// ---- Tab 0: 启动台 ----
	l.heroCard = rectF{contentX, bodyTop, contentW, d.dip(138)}
	startW := min(d.dip(236), contentW*.33)
	l.start = rectF{contentX + contentW - startW, bodyTop + d.dip(46), startW, d.dip(46)}
	// 只标出当前步骤，给中间的湖景留出空间。
	for i := range l.stepCircles {
		sx := contentX + float32(i)*d.dip(18)
		l.stepCircles[i] = rectF{sx, bodyTop + d.dip(86), d.dip(9), d.dip(9)}
	}
	l.stepLabel = rectF{contentX + d.dip(64), bodyTop + d.dip(80), contentW*.32 - d.dip(64), d.dip(21)}

	row2Y := l.heroCard.Y + l.heroCard.H + d.dip(16)
	statusWCard := min(d.dip(300), contentW*.36)
	formW := contentW - statusWCard - d.dip(24)
	cardH := d.dip(364)
	l.formCard = rectF{contentX, row2Y, formW, cardH}

	fx := contentX
	fw := formW - d.dip(4)
	l.serverLabel = rectF{fx, row2Y + d.dip(12), fw, d.dip(18)}
	l.serverField = rectF{fx, row2Y + d.dip(38), fw, d.dip(42)}

	half := (fw - d.dip(16)) / 2
	l.accountLabel = rectF{fx, row2Y + d.dip(96), half, d.dip(18)}
	l.accountField = rectF{fx, row2Y + d.dip(122), half, d.dip(42)}
	l.passwordLabel = rectF{fx + half + d.dip(16), row2Y + d.dip(96), half, d.dip(18)}
	l.passwordField = rectF{fx + half + d.dip(16), row2Y + d.dip(122), half, d.dip(42)}

	browseW := d.dip(98)
	l.gameLabel = rectF{fx, row2Y + d.dip(180), fw, d.dip(18)}
	l.gameField = rectF{fx, row2Y + d.dip(206), fw - browseW - d.dip(12), d.dip(42)}
	l.auto = rectF{fx + fw - browseW, row2Y + d.dip(206), browseW, d.dip(42)}
	l.note = rectF{fx, row2Y + d.dip(260), fw, d.dip(104)}

	l.statusCard = rectF{contentX + contentW - statusWCard, row2Y, statusWCard, cardH}
	cx := l.statusCard.X + d.dip(20)
	innerW := l.statusCard.W - d.dip(40)
	l.statusTitle = rectF{cx, row2Y + d.dip(16), innerW, d.dip(20)}
	l.statusRow = rectF{cx, row2Y + d.dip(43), innerW, d.dip(20)}
	l.statusDivider = rectF{cx, row2Y + d.dip(76), innerW, d.scale}
	labelW := min(d.dip(100), innerW*.5)
	for i := range l.statusLabels {
		y := row2Y + d.dip(86+float32(i)*30)
		l.statusLabels[i] = rectF{cx, y, labelW, d.dip(22)}
		l.statusValues[i] = rectF{cx + labelW, y, innerW - labelW, d.dip(22)}
	}
	l.statusDivider2 = rectF{cx, row2Y + d.dip(180), innerW, d.scale}
	for i := range l.statusServices {
		l.statusServices[i] = rectF{cx, row2Y + d.dip(191+float32(i)*28), innerW, d.dip(22)}
	}
	l.goServer = rectF{cx, row2Y + cardH - d.dip(50), innerW, d.dip(34)}

	l.openSource = rectF{contentX, row2Y + cardH + d.dip(10), contentW, d.dip(54)}
	l.guideButton = rectF{contentX + contentW - d.dip(146), footerBtn, d.dip(146), btnH}

	// ---- Tab 1: 服务器管理（5 组件） ----
	l.serverHeaderCard = rectF{contentX, bodyTop, contentW, d.dip(76)}
	shBtnH := d.dip(34)
	shBtnY := l.serverHeaderCard.Y + (l.serverHeaderCard.H-shBtnH)/2
	shRight := l.serverHeaderCard.X + l.serverHeaderCard.W - d.dip(18)
	l.serverRestart = rectF{shRight - d.dip(92), shBtnY, d.dip(92), shBtnH}
	l.serverStop = rectF{l.serverRestart.X - d.dip(10) - d.dip(92), shBtnY, d.dip(92), shBtnH}
	l.serverStart = rectF{l.serverStop.X - d.dip(10) - d.dip(124), shBtnY, d.dip(124), shBtnH}

	compY := l.serverHeaderCard.Y + l.serverHeaderCard.H + d.dip(14)
	compH := d.dip(76)
	compGap := d.dip(10)
	compBtnH := d.dip(32)
	for i := 0; i < 5; i++ {
		r := rectF{contentX, compY + float32(i)*(compH+compGap), contentW, compH}
		l.compCards[i] = r
		by := r.Y + (r.H-compBtnH)/2
		right := r.X + r.W - d.dip(16)
		switch i {
		case 0: // seed.exe
			l.compPrimary[0] = rectF{right - d.dip(116), by, d.dip(116), compBtnH}
		case 1, 2: // gameserver.exe, gateway.exe
			l.compRestart[i] = rectF{right - d.dip(76), by, d.dip(76), compBtnH}
			l.compPrimary[i] = rectF{l.compRestart[i].X - d.dip(8) - d.dip(82), by, d.dip(82), compBtnH}
		case 3: // admin.exe
			l.compRestart[3] = rectF{right - d.dip(76), by, d.dip(76), compBtnH}
			l.compPrimary[3] = rectF{l.compRestart[3].X - d.dip(8) - d.dip(82), by, d.dip(82), compBtnH}
			l.openAdmin = rectF{l.compPrimary[3].X - d.dip(8) - d.dip(96), by, d.dip(96), compBtnH}
		case 4: // launcher.exe
			l.compPrimary[4] = rectF{right - d.dip(82), by, d.dip(82), compBtnH}
			l.openLauncher = rectF{l.compPrimary[4].X - d.dip(8) - d.dip(96), by, d.dip(96), compBtnH}
		}
	}
	l.serverNoteRect = rectF{contentX, compY + 5*compH + 4*compGap + d.dip(14), contentW, d.dip(60)}
	l.serverRefresh = rectF{contentX, footerBtn, d.dip(124), btnH}
	l.serverLogs = rectF{l.serverRefresh.X + l.serverRefresh.W + d.dip(12), footerBtn, d.dip(140), btnH}
	l.serverToDiag = rectF{contentX + contentW - d.dip(160), footerBtn, d.dip(160), btnH}

	// ---- Tab 2: 连接诊断 ----
	l.diagSummaryCard = rectF{contentX, bodyTop, contentW, d.dip(76)}
	diagRowCount := 6
	if d.diagSummary != nil && len(d.diagSummary.Checks) > 6 {
		diagRowCount = 7
	}
	rowH, rowGap := d.dip(72), d.dip(10)
	if diagRowCount > 6 {
		rowH, rowGap = d.dip(62), d.dip(8)
	}
	rowY := l.diagSummaryCard.Y + l.diagSummaryCard.H + d.dip(14)
	for i := 0; i < len(l.diagRows); i++ {
		l.diagRows[i] = rectF{contentX, rowY + float32(i)*(rowH+rowGap), contentW, rowH}
	}
	l.diagRerun = rectF{contentX, footerBtn, d.dip(128), btnH}
	l.diagReport = rectF{l.diagRerun.X + l.diagRerun.W + d.dip(12), footerBtn, d.dip(128), btnH}
	l.diagFix = rectF{contentX + contentW - d.dip(216), footerBtn, d.dip(216), btnH}

	// ---- Tab 3: 一键还原官方配置 ----
	l.restoreCards[0] = rectF{contentX, bodyTop, contentW, d.dip(96)}
	l.restoreCards[1] = rectF{contentX, bodyTop + d.dip(112), contentW, d.dip(220)}
	l.restoreCards[2] = rectF{contentX, bodyTop + d.dip(348), contentW, d.dip(180)}
	l.restoreToDiag = rectF{contentX, footerBtn, d.dip(156), btnH}
	l.restoreActionBtn = rectF{contentX + contentW - d.dip(186), footerBtn, d.dip(186), btnH}
	l.restoreGoLaunch = rectF{l.restoreActionBtn.X - d.dip(12) - d.dip(144), footerBtn, d.dip(144), btnH}

	// ---- Tab 4: 主题设置 ----
	l.themeHeaderCard = rectF{contentX, bodyTop, contentW, d.dip(266)}
	gx := contentX + d.dip(18)
	gw := contentW - d.dip(36)
	gapX := d.dip(12)
	gapY := d.dip(12)
	pCardW := (gw - 2*gapX) / 3
	pCardH := d.dip(92)
	gridY := bodyTop + d.dip(54)
	for i := 0; i < 6; i++ {
		col := float32(i % 3)
		row := float32(i / 3)
		l.themePresets[i] = rectF{gx + col*(pCardW+gapX), gridY + row*(pCardH+gapY), pCardW, pCardH}
	}
	l.themeAccentCard = rectF{contentX, bodyTop + d.dip(280), contentW, d.dip(140)}
	swSize := d.dip(38)
	swGap := d.dip(14)
	swX := l.themeAccentCard.X + d.dip(20)
	swY := l.themeAccentCard.Y + d.dip(74)
	for i := 0; i < len(l.accentSwatches); i++ {
		l.accentSwatches[i] = rectF{swX + float32(i)*(swSize+swGap), swY, swSize, swSize}
	}
	l.accentCustomBtn = rectF{l.themeAccentCard.X + l.themeAccentCard.W - d.dip(20) - d.dip(148), swY, d.dip(148), swSize}
	l.themePreviewCard = rectF{contentX, bodyTop + d.dip(434), contentW, d.dip(144)}
	l.themeResetBtn = rectF{contentX, footerBtn, d.dip(148), btnH}
	l.themeGoLaunch = rectF{contentX + contentW - d.dip(144), footerBtn, d.dip(144), btnH}

	// ---- Tab 5: 账号与说明 ----
	ay := bodyTop
	l.accountCards[0] = rectF{contentX, ay, contentW, d.dip(142)}
	l.accountCards[1] = rectF{contentX, ay + d.dip(152), contentW, d.dip(138)}
	l.accountCards[2] = rectF{contentX, ay + d.dip(300), contentW, d.dip(138)}
	l.accountCards[3] = rectF{contentX, ay + d.dip(448), contentW, d.dip(126)}
	l.accountGoLaunch = rectF{contentX + contentW - d.dip(144), footerBtn, d.dip(144), btnH}
	l.accountAdmin = rectF{l.accountGoLaunch.X - d.dip(12) - d.dip(146), footerBtn, d.dip(146), btnH}

	// ---- Tab 6: 数据迁移 ----
	my := bodyTop
	l.migrateCards[0] = rectF{contentX, my, contentW, d.dip(150)}
	l.migrateCards[1] = rectF{contentX, my + d.dip(160), contentW, d.dip(178)}
	l.migrateCards[2] = rectF{contentX, my + d.dip(348), contentW, d.dip(120)}
	l.migrateBackup = rectF{contentX, footerBtn, d.dip(144), btnH}
	l.migrateOpenDir = rectF{contentX + d.dip(156), footerBtn, d.dip(144), btnH}
	l.migrateRun = rectF{contentX + d.dip(312), footerBtn, d.dip(144), btnH}
	l.migrateNext = rectF{contentX + contentW - d.dip(112), l.migrateCards[2].Y + d.dip(12), d.dip(94), d.dip(28)}
	l.migrateGoLaunch = rectF{contentX + contentW - d.dip(144), footerBtn, d.dip(144), btnH}

	// ---- Tab 6: 贡献者名单 ----
	// 名单按头像卡片网格展示，超出可视高度时支持滚轮滑动，点击卡片可跳转其 GitHub 主页。
	l.creditsHeader = rectF{contentX, bodyTop, contentW, d.dip(92)}
	l.creditsRefresh = rectF{contentX + contentW - d.dip(116), l.creditsHeader.Y + d.dip(14), d.dip(98), d.dip(28)}
	gridTop := l.creditsHeader.Y + l.creditsHeader.H + d.dip(14)
	l.creditsNote = rectF{contentX, footerBtn - d.dip(100), contentW, d.dip(92)}
	l.creditsRepo = rectF{l.creditsNote.X + d.dip(18), l.creditsNote.Y + l.creditsNote.H - d.dip(24), l.creditsNote.W - d.dip(36), d.dip(18)}
	gridBottom := l.creditsNote.Y - d.dip(12)
	l.creditsGrid = rectF{contentX, gridTop, contentW, gridBottom - gridTop}
	if l.creditsGrid.H < d.dip(80) {
		l.creditsGrid.H = d.dip(80)
	}
	l.creditsGoLaunch = rectF{contentX + contentW - d.dip(144), footerBtn, d.dip(144), btnH}

	if contentFactor < 0.999 {
		l.heroCard = compactY(l.heroCard)
		l.start = compactY(l.start)
		for i := range l.stepCircles {
			l.stepCircles[i] = compactY(l.stepCircles[i])
		}
		l.stepLabel = compactY(l.stepLabel)
		l.formCard = compactY(l.formCard)
		l.serverLabel, l.serverField = compactY(l.serverLabel), compactY(l.serverField)
		l.accountLabel, l.accountField = compactY(l.accountLabel), compactY(l.accountField)
		l.passwordLabel, l.passwordField = compactY(l.passwordLabel), compactY(l.passwordField)
		l.gameLabel, l.gameField = compactY(l.gameLabel), compactY(l.gameField)
		l.auto, l.note = compactY(l.auto), compactY(l.note)
		l.statusCard, l.statusTitle, l.statusRow = compactY(l.statusCard), compactY(l.statusTitle), compactY(l.statusRow)
		l.statusDivider, l.statusDivider2 = compactY(l.statusDivider), compactY(l.statusDivider2)
		for i := range l.statusLabels {
			l.statusLabels[i] = compactY(l.statusLabels[i])
			l.statusValues[i] = compactY(l.statusValues[i])
		}
		for i := range l.statusServices {
			l.statusServices[i] = compactY(l.statusServices[i])
		}
		l.goServer, l.openSource = compactY(l.goServer), compactY(l.openSource)
		// 高 DPI 小屏将开源声明和指引并排，留足五行提示的高度。
		if l.note.H < d.dip(78) {
			l.note.H = h - footH - l.note.Y - d.dip(4)
			l.formCard.H = l.note.Y + l.note.H - l.formCard.Y
			l.openSource = rectF{contentX, h - footH, l.guideButton.X - contentX - d.dip(14), footH}
		}

		l.serverHeaderCard = compactY(l.serverHeaderCard)
		l.serverStart, l.serverStop, l.serverRestart = compactY(l.serverStart), compactY(l.serverStop), compactY(l.serverRestart)
		for i := range l.compCards {
			l.compCards[i] = compactY(l.compCards[i])
			l.compPrimary[i] = compactY(l.compPrimary[i])
			l.compRestart[i] = compactY(l.compRestart[i])
		}
		l.openAdmin, l.openLauncher = compactY(l.openAdmin), compactY(l.openLauncher)
		l.serverNoteRect = compactY(l.serverNoteRect)

		l.diagSummaryCard = compactY(l.diagSummaryCard)
		for i := range l.diagRows {
			l.diagRows[i] = compactY(l.diagRows[i])
		}

		for i := range l.restoreCards {
			l.restoreCards[i] = compactY(l.restoreCards[i])
		}

		l.themeHeaderCard = compactY(l.themeHeaderCard)
		for i := range l.themePresets {
			l.themePresets[i] = compactY(l.themePresets[i])
		}
		l.themeAccentCard = compactY(l.themeAccentCard)
		for i := range l.accentSwatches {
			l.accentSwatches[i] = compactY(l.accentSwatches[i])
		}
		l.accentCustomBtn = compactY(l.accentCustomBtn)
		l.themePreviewCard = compactY(l.themePreviewCard)

		for i := range l.accountCards {
			l.accountCards[i] = compactY(l.accountCards[i])
		}
	}

	return l
}

func (d *joinDialog) currentLayout() dialogLayout {
	var rc winRect
	if d.hwnd != 0 {
		procGetClientRect.Call(d.hwnd, uintptr(unsafe.Pointer(&rc)))
	}
	w := float32(rc.Right - rc.Left)
	h := float32(rc.Bottom - rc.Top)
	if w <= 0 || h <= 0 {
		sc := d.scale
		if sc <= 0 {
			sc = 1
		}
		w = float32(dialogWidth) * sc
		h = float32(dialogHeight) * sc
	}
	return d.layout(w, h)
}

func (d *joinDialog) hitTarget(x, y float32) int {
	return d.hitTargetInLayout(d.currentLayout(), x, y)
}

func (d *joinDialog) isClientHit(l dialogLayout, x, y float32) bool {
	if d.langMenuOpen || d.hitTargetInLayout(l, x, y) != targetNone {
		return true
	}
	if d.guide.open() {
		return y >= l.topBar.H || l.modeSwitch.contains(x, y)
	}
	return d.activeTab == tabCredits && l.creditsGrid.contains(x, y)
}

func (d *joinDialog) hitTargetInLayout(l dialogLayout, x, y float32) int {
	// 语言弹出菜单展开时优先截取点击，防止穿透到下层控件。
	if d.langMenuOpen {
		for i := 0; i < len(l.langOptions); i++ {
			if l.langOptions[i].contains(x, y) {
				return targetLangOpt0 + i
			}
		}
		if l.language.contains(x, y) {
			return targetLanguage
		}
		return targetNone
	}

	// 共享导航与顶部栏
	switch {
	case l.close.contains(x, y):
		return targetClose
	case l.minimize.contains(x, y):
		return targetMinimize
	case !d.introStart.IsZero():
		return targetNone
	case l.language.contains(x, y):
		return targetLanguage
	case d.guide.open():
		return d.guideLayout(l).hit(x, y)
	case l.modeLocal.contains(x, y):
		return targetModeLocal
	case l.modeLAN.contains(x, y):
		return targetModeLAN
	case l.topStatusArea.contains(x, y):
		statusHit := l.topStatusArea
		if d.topStatusActualW > 0 && d.topStatusActualW < statusHit.W {
			statusHit.W = d.topStatusActualW
		}
		if statusHit.contains(x, y) {
			return targetTopStatus
		}
		return targetNone
	case l.tabs[tabLaunch].contains(x, y):
		return targetTabLaunch
	case l.tabs[tabServer].contains(x, y):
		return targetTabServer
	case l.tabs[tabDiagnose].contains(x, y):
		return targetTabDiagnose
	case l.tabs[tabRestore].contains(x, y):
		return targetTabRestore
	case l.tabs[tabTheme].contains(x, y):
		return targetTabTheme
	case l.tabs[tabAccount].contains(x, y):
		return targetTabAccount
	case l.tabs[tabMigrate].contains(x, y):
		return targetTabMigrate
	case l.tabs[tabCredits].contains(x, y):
		return targetTabCredits
	}

	switch d.activeTab {
	case tabServer:
		switch {
		case l.serverStart.contains(x, y):
			return targetServerStart
		case l.serverStop.contains(x, y):
			return targetServerStop
		case l.serverRestart.contains(x, y):
			return targetServerRestart
		case l.compPrimary[0].contains(x, y):
			return targetCompPrimary0
		case l.compPrimary[1].contains(x, y):
			return targetCompPrimary1
		case l.compRestart[1].contains(x, y):
			return targetCompRestart1
		case l.compPrimary[2].contains(x, y):
			return targetCompPrimary2
		case l.compRestart[2].contains(x, y):
			return targetCompRestart2
		case l.openAdmin.contains(x, y):
			return targetOpenAdmin
		case l.compPrimary[3].contains(x, y):
			return targetCompPrimary3
		case l.compRestart[3].contains(x, y):
			return targetCompRestart3
		case l.openLauncher.contains(x, y):
			return targetOpenLauncher
		case l.compPrimary[4].contains(x, y):
			return targetCompPrimary4
		case l.serverRefresh.contains(x, y):
			return targetServerRefresh
		case l.serverLogs.contains(x, y):
			return targetServerLogs
		case l.serverToDiag.contains(x, y):
			return targetDiagnose
		}
	case tabDiagnose:
		switch {
		case l.diagRerun.contains(x, y):
			return targetDiagRerun
		case l.diagReport.contains(x, y):
			return targetDiagReport
		case l.diagFix.contains(x, y):
			return targetDiagFix
		}
	case tabRestore:
		switch {
		case l.restoreToDiag.contains(x, y):
			return targetTabDiagnose
		case l.restoreGoLaunch.contains(x, y):
			return targetAccountGoLaunch
		case l.restoreActionBtn.contains(x, y):
			return targetRestore
		}
	case tabTheme:
		for i := 0; i < len(l.themePresets); i++ {
			if l.themePresets[i].contains(x, y) {
				return targetThemePreset0 + i
			}
		}
		for i := 0; i < len(l.accentSwatches); i++ {
			if l.accentSwatches[i].contains(x, y) {
				return targetAccentSwatch0 + i
			}
		}
		switch {
		case l.accentCustomBtn.contains(x, y):
			return targetAccentCustom
		case l.themeResetBtn.contains(x, y):
			return targetThemeReset
		case l.themeGoLaunch.contains(x, y):
			return targetAccountGoLaunch
		}
	case tabAccount:
		switch {
		case l.accountAdmin.contains(x, y):
			return targetAccountAdmin
		case l.accountGoLaunch.contains(x, y):
			return targetAccountGoLaunch
		}
	case tabMigrate:
		switch {
		case l.migrateBackup.contains(x, y):
			return targetMigrateBackup
		case l.migrateOpenDir.contains(x, y):
			return targetMigrateOpenDir
		case l.migrateRun.contains(x, y):
			return targetMigrateRun
		case l.migrateNext.contains(x, y):
			return targetMigrateNext
		case l.migrateGoLaunch.contains(x, y):
			return targetAccountGoLaunch
		}
	case tabCredits:
		switch {
		case l.creditsRefresh.contains(x, y):
			return targetCreditsRefresh
		case l.creditsRepo.contains(x, y):
			return targetCreditsRepo
		case l.creditsGoLaunch.contains(x, y):
			return targetAccountGoLaunch
		}
	default: // tabLaunch
		switch {
		case l.guideButton.contains(x, y):
			return targetGuide
		case l.start.contains(x, y):
			return targetStart
		case l.auto.contains(x, y):
			return targetAuto
		case l.goServer.contains(x, y):
			return targetGoServer
		case l.serverField.contains(x, y):
			return targetServer
		case l.accountField.contains(x, y):
			return targetAccount
		case l.passwordField.contains(x, y):
			return targetPassword
		case l.gameField.contains(x, y):
			return targetGame
		}
	}
	return targetNone
}

// ---------------------------------------------------------------------------
// 窗口生命周期
// ---------------------------------------------------------------------------

type winRect struct{ Left, Top, Right, Bottom int32 }

// minMaxInfo 对应 MINMAXINFO。这里只用 PtMinTrackSize 限制拖动缩小的下限。
type minMaxInfo struct {
	PtReserved     winPoint
	PtMaxSize      winPoint
	PtMaxPosition  winPoint
	PtMinTrackSize winPoint
	PtMaxTrackSize winPoint
}

type winPoint struct{ X, Y int32 }

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     winRect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     windows.Handle
	HIcon         windows.Handle
	HCursor       windows.Handle
	HbrBackground windows.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       windows.Handle
}

type trackMouseEvent struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

func enableDpiAwareness() {
	if procSetProcessDpiAware.Find() != nil {
		procSetProcessDpiAwareOld.Call()
		return
	}
	// -4 = DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	if status, _, _ := procSetProcessDpiAware.Call(^uintptr(3)); status == 0 {
		procSetProcessDpiAwareOld.Call()
	}
}

func windowDPI(hwnd uintptr) float32 {
	if err := procGetDpiForWindow.Find(); err == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi > 0 {
			return float32(dpi) / 96
		}
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc != 0 {
		dpi, _, _ := procGetDeviceCaps.Call(hdc, 88) // LOGPIXELSX
		procReleaseDC.Call(0, hdc)
		if dpi > 0 {
			return float32(dpi) / 96
		}
	}
	return 1
}

// windowWorkArea 返回窗口所在显示器的工作区；取不到时退回主显示器工作区。
func windowWorkArea(hwnd uintptr) (winRect, bool) {
	if hwnd != 0 {
		monitor, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
		if monitor != 0 {
			mi := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
			if ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&mi))); ok != 0 {
				return mi.RcWork, true
			}
		}
	}
	var work winRect
	if ok, _, _ := procSystemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0); ok != 0 {
		return work, true
	}
	return winRect{}, false
}

// fitMinTrackToWorkArea 将用户可拖出的最小窗口限制在显示器工作区内。
// 内容本身会按高度压缩；如果不封顶，125%/150% 缩放的 1366×768 屏幕会得到
// 比工作区还高的最小窗口，底部按钮永远无法完整显示。
func fitMinTrackToWorkArea(minW, minH, workW, workH, margin int32) (int32, int32) {
	if workW > 0 && workH > 0 {
		maxW := workW - margin*2
		maxH := workH - margin*2
		if maxW > 0 && minW > maxW {
			minW = maxW
		}
		if maxH > 0 && minH > maxH {
			minH = maxH
		}
	}
	if minW < 1 {
		minW = 1
	}
	if minH < 1 {
		minH = 1
	}
	return minW, minH
}

func loadAppIcon(inst uintptr, w, h int32) windows.Handle {
	r, _, _ := procLoadImageW.Call(inst, 1, imageIcon, uintptr(w), uintptr(h), 0)
	return windows.Handle(r)
}

func sysMetric(index, fallback int32) int32 {
	v, _, _ := procGetSystemMetrics.Call(uintptr(index))
	if int32(v) > 0 {
		return int32(v)
	}
	return fallback
}

// promptConfig 弹出启动窗口，完成服务器登录、本地服务端管理与游戏启动；
// 启动游戏后窗口保持运行，只有玩家手动关闭窗口时才清理代理与受管服务端并退出。
func promptConfig(initial runtimeConfig, local config, overrides runtimeOverrides) {
	// Win32 消息循环必须始终跑在创建窗口的同一个 OS 线程上。GetMessageW 是阻塞
	// 调用，Go 调度器在它返回后可能把 goroutine 迁到别的线程，那时窗口消息再也
	// 没人取，表现为窗口已经画好、却整块不响应（点任何按钮都像卡死）。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	base := initial.Config
	gameDir := ""
	if base.GamePath != "" {
		// 只做字符串处理，不碰磁盘：配置里的旧路径可能指向已断开的网络盘/离线盘，
		// 这里若同步 os.Stat 会让窗口等到系统超时才创建，表现为「双击后卡死」。
		if strings.EqualFold(filepath.Base(base.GamePath), "rf4_x64.exe") {
			gameDir = filepath.Dir(base.GamePath)
		} else {
			gameDir = base.GamePath
		}
	}

	enableDpiAwareness()
	if err := initGdiplus(); err != nil {
		logfAsync("GDI+ 初始化失败: %v", err)
		messageBox(err.Error(), appTitle, mbOK|mbIconError)
		return
	}

	binDir := resolveServerBinDir(exeDir())
	srvCfg := pickServerConfigPathFor(initial.Path, binDir)
	d := &joinDialog{
		focus: targetAccount, errField: -1, pressBtn: -1, dragField: -1, caretOn: true,
		initial: initial, base: base, path: initial.Path, local: local, overrides: overrides, result: initial,
		serverLocked:         strings.TrimSpace(overrides.Server) != "" || strings.TrimSpace(runtimeOverridesFromEnv().Server) != "",
		initPending:          true,
		guide:                loadUsageGuide(runtimeCacheDir()),
		lang:                 currentJoinLanguage(),
		themeID:              normalizeThemeID(base.Theme),
		accentColor:          normalizeHexColor(base.AccentColor),
		elevated:             isElevated(),
		server:               newServerManager(binDir, srvCfg),
		credits:              append([]creditEntry(nil), projectCredits...),
		creditsSource:        creditsSourceBuiltin,
		creditHoverIdx:       -1,
		creditPressIdx:       -1,
		creditAvatars:        make(map[string]*gdipMemBitmap),
		creditAvatarInFlight: make(map[string]bool),
	}
	palette := applyTheme(d.themeID, d.accentColor)
	d.rebuildBrandLogo(palette)
	d.server.RefreshExternalProcesses()
	if d.path == "" {
		d.path = configPath()
	}
	d.initialServer = canonicalServer(base.Host, base.Port)
	d.connMode = detectConnMode(d.initialServer)
	if d.connMode == connModeLAN {
		d.lastLANServer = d.initialServer
	}
	d.fields[targetServer] = newInputField(d.initialServer, 260)
	d.fields[targetGame] = newInputField(gameDir, 260)
	d.fields[targetPassword] = newSecretInputField("", 256)

	account := strings.TrimSpace(base.Account)
	d.fields[targetAccount] = newInputField(account, 128)
	d.refreshStartReady()
	d.lastPersisted = strings.Join([]string{strings.TrimSpace(base.Server), account, strings.TrimSpace(base.GamePath)}, "\x00")
	logfAsync("准备弹出配置窗口: 服务器=%s 账号=%s 初始目录=%q（远程配置与登录缓存在后台加载）", d.initialServer, account, gameDir)

	wndProc := syscall.NewCallback(func(wnd, msg, wparam, lparam uintptr) (ret uintptr) {
		// GDI+/窗口消息里的 panic 无法跨回调恢复，必须在这里兜住并写日志。
		defer func() {
			if r := recover(); r != nil {
				logPanicAsync(fmt.Sprintf("WndProc msg=0x%X", msg), r)
			}
		}()
		d.hwnd = wnd
		return d.handleMessage(msg, wparam, lparam)
	})

	className := "RF4JoinConfigDialogModern"
	cls, _ := windows.UTF16PtrFromString(className)
	inst, _, _ := procGetModuleHandleW.Call(0)
	bigIcon := loadAppIcon(inst, sysMetric(smCxIcon, 32), sysMetric(smCyIcon, 32))
	smallIcon := loadAppIcon(inst, sysMetric(smCxSmIcon, 16), sysMetric(smCySmIcon, 16))
	defer func() {
		if bigIcon != 0 {
			procDestroyIcon.Call(uintptr(bigIcon))
		}
		if smallIcon != 0 {
			procDestroyIcon.Call(uintptr(smallIcon))
		}
	}()
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	wc := wndClassExW{
		Style:         csDropShadow | csHredraw | csVredraw,
		LpfnWndProc:   wndProc,
		HInstance:     windows.Handle(inst),
		HIcon:         bigIcon,
		HIconSm:       smallIcon,
		HCursor:       windows.Handle(cursor),
		LpszClassName: cls,
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		logfAsync("RegisterClassExW 失败: %v", err)
		messageBox("创建服务器配置窗口失败: "+err.Error(), appTitle, mbOK|mbIconError)
		if d.server != nil {
			d.server.Close()
		}
		return
	}

	title, _ := windows.UTF16PtrFromString(joinText(appTitle))
	prefH := float32(d.preferredHeight())
	// WS_THICKFRAME 让用户能拖窗口边缘改大小（自绘圆角仍在 WM_NCCALCSIZE 之外生效）；
	// WS_MINIMIZEBOX 让标题栏的自绘最小化键有对应语义，也让任务栏右键菜单可用。
	// 两者都要求窗口不是纯 WS_POPUP 的「无边框」语义，因此与 CAPTION 一起给出。
	h, _, createErr := procCreateWindowExW.Call(
		dialogExStyle,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(title)),
		dialogStyle,
		0, 0, uintptr(dialogWidth), uintptr(prefH),
		0, 0, inst, 0,
	)
	if h == 0 {
		logfAsync("CreateWindowExW 失败: %v", createErr)
		messageBox("创建服务器配置窗口失败: "+createErr.Error(), appTitle, mbOK|mbIconError)
		if d.server != nil {
			d.server.Close()
		}
		return
	}
	d.hwnd = h
	if bigIcon != 0 {
		procSendMessageW.Call(h, wmSetIcon, iconBig, uintptr(bigIcon))
	}
	if smallIcon != 0 {
		procSendMessageW.Call(h, wmSetIcon, iconSmall, uintptr(smallIcon))
	}
	d.scale = windowDPI(h)
	if d.scale < 1 {
		d.scale = 1
	}
	d.corner = d.dip(8)

	// 居中到工作区
	w := int32(d.dip(dialogWidth))
	hh := int32(d.dip(prefH))
	work, ok := windowWorkArea(h)
	if !ok || work.Right <= work.Left || work.Bottom <= work.Top {
		work = winRect{0, 0, 1920, 1080}
	}
	// 高 DPI 小屏（如 1366×768@125%）要保证整窗落在工作区内，否则底部按钮会跑到屏幕外。
	if maxW := work.Right - work.Left - int32(d.dip(16)); w > maxW && maxW > 0 {
		w = maxW
	}
	if maxH := work.Bottom - work.Top - int32(d.dip(16)); hh > maxH && maxH > 0 {
		hh = maxH
	}
	x := work.Left + (work.Right-work.Left-w)/2
	y := work.Top + (work.Bottom-work.Top-hh)/2
	procSetWindowPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(hh),
		swpNoZOrder|swpNoActivate|swpNoOwnerZOrder)

	d.applyShape()
	d.beginIntro()
	procShowWindow.Call(h, swShow)
	procUpdateWindow.Call(h)
	fg, _, _ := procSetForegroundWindow.Call(h)
	procSetFocus.Call(h)
	procSetTimer.Call(h, idtimerCaret, 530, 0)
	d.caretTimer = true
	procSetTimer.Call(h, idtimerStatus, 2500, 0)
	d.statusTimer = true
	d.uiThreadID, _, _ = procCurrentThreadID.Call()
	logfAsync("窗口已显示: dpi缩放=%.2f 尺寸=%dx%d 前置=%v 线程=%d", d.scale, w, hh, fg != 0, d.uiThreadID)

	// 远程签名配置、登录缓存（DPAPI 解密 + 证书比对）都可能耗时，必须等窗口
	// 进入消息循环后再在后台执行，结果通过 WM_APP 回传 UI 线程。
	d.startInitTask(account)

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	logfAsync("配置窗口已手动关闭，清理本地代理与服务端组件")
	d.closeLoginProxy()
	if d.server != nil {
		d.server.Close()
	}
}

// collect 从窗口读取当前输入；requireGame=false 时只收集登录所需字段，不校验游戏目录。
func (d *joinDialog) collect(requireGame bool) (config, int, error) {
	return d.collectFrom(d.fields[targetServer].value(), d.fields[targetAccount].value(), d.fields[targetGame].value(), requireGame)
}

// collectFrom 用给定的输入文本合并配置；只做字符串校验，不碰磁盘，可安全用于后台。
func (d *joinDialog) collectFrom(serverText, accountText, gameText string, requireGame bool) (config, int, error) {
	return collectConfigFrom(d.base, d.serverDirty, d.serverLocked, serverText, accountText, gameText, requireGame)
}

// collectConfigFrom 是 collect 的纯函数版本：后台 goroutine 用快照调用，避免读 UI 状态。
func collectConfigFrom(base config, serverDirty, serverLocked bool, serverText, accountText, gameText string, requireGame bool) (config, int, error) {
	cfg := base
	host, port, canonical, err := normalizeServerInput(serverText, joinInputPort())
	if err != nil {
		return config{}, targetServer, err
	}
	if err := validateLocalOrLANHost(host); err != nil {
		return config{}, targetServer, err
	}
	cfg.Host, cfg.Port = host, port
	cfg.Server = base.Server
	if !serverLocked && serverDirty {
		cfg.Server = canonical
	}
	cfg.Account = strings.TrimSpace(accountText)
	cfg.GamePath = ""
	if requireGame {
		rawGame := strings.TrimSpace(gameText)
		if rawGame == "" {
			return config{}, targetGame, fmt.Errorf("请填写游戏根目录，或点击「浏览…」选择 rf4_x64.exe")
		}
		exe, err := normalizeGamePath(rawGame)
		if err != nil {
			return config{}, targetGame, err
		}
		cfg.GamePath = exe
	}
	return cfg, targetNone, nil
}

func (d *joinDialog) fieldEditable(idx int) bool {
	if idx < targetServer || idx > targetGame || d.busy() {
		return false
	}
	return idx != targetServer || !d.serverLocked
}

// busy 表示有后台任务在跑，按钮与输入需要暂时禁用。
func (d *joinDialog) busy() bool {
	return d.loginBusy || d.restoring || d.browsing || d.starting || d.diagnosing || d.fixing ||
		d.migrateBusy || d.backupBusy || d.isServerBusy()
}

func (d *joinDialog) canLogin() bool {
	return !d.busy() &&
		strings.TrimSpace(d.fields[targetServer].value()) != "" &&
		strings.TrimSpace(d.fields[targetAccount].value()) != "" &&
		d.fields[targetPassword].value() != ""
}

// sessionConfigFrom 用会话基配置补齐主机、端口与账号，供后台启动前校验使用。
func sessionConfigFrom(base, fallback, cfg config) config {
	sessionCfg := base
	if strings.TrimSpace(sessionCfg.Host) == "" {
		sessionCfg = fallback
	}
	sessionCfg.Host, sessionCfg.Port, sessionCfg.Account = cfg.Host, cfg.Port, cfg.Account
	return sessionCfg
}

// canStart 决定右上角「启动游戏加入服务器」是否可点。
//
// 三种状态要分开：
//   - 已登录且凭证匹配：可点，直接启动；
//   - 从未登录：账号与密码填齐后也可点，点一下先登录再自动启动；
//   - 会话已失效（密码被改 / 账号被停用 / token 被吊销）：**不可点**。
//     这时必须明确报错让用户重新认证，不能把点击变成一次静默的重试。
func (d *joinDialog) canStart() bool {
	_, problem := d.launchProblem()
	return !d.busy() && !d.isClosed() && problem == ""
}

// startButtonLabel 是主按钮的文案，反映「这一下会做什么」。
//
// 抽成方法而不是画的时候现拼，是为了让测试能直接断言文案：
// 按钮在吊销态是灰的，如果文案还写着「启动游戏加入服务器」，用户会以为按钮坏了。
// 吊销态必须明说「请重新输入密码」——那是解除禁用唯一的鼠标出口。
func (d *joinDialog) startButtonLabel() string {
	switch {
	case d.starting:
		return "正在校验…"
	case d.gameRunning():
		return "游戏运行中"
	case d.loginBusy && d.autoStartAfterLogin:
		return "正在登录并启动…"
	case d.loginBusy:
		return "正在登录，请稍候…"
	case d.authRevoked:
		return "请重新输入密码后登录"
	case d.busy():
		return "处理中…"
	case !d.startReady && d.startField != targetNone:
		return d.launchHint()
	case d.session == nil:
		return "登录并启动游戏"
	}
	return "启动游戏加入服务器"
}

// canStartWithLogin 是「已登录」的严格判断，供需要区分两态的绘制逻辑使用。
func (d *joinDialog) canStartWithLogin() bool {
	return d.session != nil && d.canStart()
}

// sessionReady 是 sessionMatches 的内存版本：只在证书已加载到内存（certPEM）时比对指纹。
// 输入/绘制路径不能读证书文件，否则慢盘或网络盘会让窗口卡住；真正的启动前校验
// 仍在后台用 sessionMatches 完整执行。
func (d *joinDialog) sessionReady(s launcherSession, cfg config) bool {
	if s.Version != 1 || s.Token == "" || s.Logintoken == "" || s.Userid <= 0 {
		return false
	}
	if !strings.EqualFold(s.Server, canonicalServer(cfg.Host, cfg.Port)) {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(s.Login), strings.TrimSpace(cfg.Account)) {
		return false
	}
	if s.ExpiresAt <= time.Now().Add(loginSessionSafety).Unix() {
		return false
	}
	if pem := d.result.Config.certPEM; len(pem) > 0 {
		sum := sha256.Sum256(pem)
		return strings.EqualFold(s.CertSHA256, hex.EncodeToString(sum[:]))
	}
	return true
}

// refreshStartReady 只在状态变化时调用。绘制（WM_PAINT）只读该缓存值，
// 否则慢盘上的证书读取会让窗口在重绘时卡住。
func (d *joinDialog) refreshStartReady() {
	if !d.busy() && !d.gameRunning() && d.session != nil && d.session.ExpiresAt <= time.Now().Add(loginSessionSafety).Unix() {
		d.session, d.cached, d.cacheFallback = nil, nil, false
		d.clearPassword()
		if d.errText == "" {
			d.infoText = expiredHint()
		}
	}
	field, problem := d.launchProblem()
	d.startField = field
	d.startReady = !d.busy() && !d.isClosed() && problem == ""
}

func (d *joinDialog) targetEnabled(target int) bool {
	if d.guide.open() {
		switch target {
		case targetClose, targetMinimize, targetLanguage, targetLangOpt0, targetLangOpt1, targetLangOpt2, targetLangOpt3,
			targetGuideSkip, targetGuideNext:
			return true
		case targetGuideBack:
			return d.guide.step > guideMode
		}
		return false
	}
	if (target >= targetThemePreset0 && target <= targetThemePreset5) ||
		(target >= targetAccentSwatch0 && target <= targetAccentSwatch7) ||
		target == targetAccentCustom || target == targetThemeReset {
		return true
	}
	switch target {
	case targetGuide:
		return d.activeTab == tabLaunch && !d.busy()
	case targetClose, targetMinimize, targetLanguage, targetLangOpt0, targetLangOpt1, targetLangOpt2, targetLangOpt3,
		targetTabLaunch, targetTabServer, targetTabDiagnose, targetTabRestore, targetTabTheme, targetTabAccount,
		targetTabMigrate, targetTabCredits,
		targetTopStatus, targetGoServer, targetAccountGoLaunch, targetCreditsRepo:
		return true
	case targetMigrateOpenDir:
		return true
	case targetMigrateNext:
		return !d.busy() && len(d.migrateCandidates) > 1
	case targetMigrateBackup:
		return !d.busy() && !d.gameRunning()
	case targetMigrateRun:
		return !d.busy() && !d.gameRunning() && d.server != nil && len(d.migrateCandidates) > 0
	case targetCreditsRefresh:
		d.creditsMu.Lock()
		syncing := d.creditsSyncing
		d.creditsMu.Unlock()
		return !syncing
	case targetServer, targetAccount, targetPassword, targetGame:
		return d.activeTab == tabLaunch && d.fieldEditable(target)
	case targetStart:
		return d.activeTab == tabLaunch && d.startReady && !d.busy() && !d.gameRunning()
	case targetRestore:
		return !d.busy() && !d.gameRunning()
	case targetAuto, targetDiagnose, targetDiagRerun:
		return !d.busy()
	case targetModeLocal, targetModeLAN:
		return !d.busy() && !d.serverLocked
	case targetDiagReport:
		return !d.busy() && d.diagSummary != nil && d.diagSummary.ReportPath != ""
	case targetDiagFix:
		return !d.busy() && !d.gameRunning() && d.diagSummary != nil && d.diagSummary.FixPlan.Count() > 0
	case targetServerStart, targetServerStop, targetServerRestart:
		return !d.busy() && !d.gameRunning() && d.localServerManaged()
	case targetServerRefresh, targetServerLogs:
		return d.server != nil
	case targetOpenAdmin, targetOpenLauncher, targetAccountAdmin:
		return d.server != nil
	case targetCompPrimary0, targetCompPrimary1, targetCompPrimary2, targetCompPrimary3, targetCompPrimary4,
		targetCompRestart1, targetCompRestart2, targetCompRestart3:
		return d.compTargetEnabled(target)
	default:
		return false
	}
}

func (d *joinDialog) isServerBusy() bool {
	if d == nil {
		return false
	}
	d.serverMu.Lock()
	busy := d.serverBusy
	d.serverMu.Unlock()
	return busy
}

func (d *joinDialog) compTargetEnabled(target int) bool {
	if d.server == nil || d.busy() || d.gameRunning() {
		return false
	}
	all := d.server.AllComponentStatus()
	if len(all) < 5 {
		return false
	}
	switch target {
	case targetCompPrimary0:
		return all[0].Exists
	case targetCompPrimary1:
		return all[1].Exists
	case targetCompPrimary2:
		return all[2].Exists
	case targetCompPrimary3:
		return all[3].Exists
	case targetCompPrimary4:
		return all[4].Exists
	case targetCompRestart1:
		return all[1].Exists
	case targetCompRestart2:
		return all[2].Exists
	case targetCompRestart3:
		return all[3].Exists
	default:
		return false
	}
}

func (d *joinDialog) invalidateLogin() {
	d.session, d.cached = nil, nil
	d.cacheFallback = false
	d.refreshStartReady()
}

// clearRevokedOnPasswordReentry 在用户**重新输入了密码**时解除吊销禁用。
//
// 为什么只在「密码非空」时解除，而不是在任意输入上：
// 密码非空是 canStart() 的必要条件，所以这个判据不会让吊销状态在没有新密码的
// 情况下被放开——没有新密码时按钮依旧灰着，用户不会把点击变成一次静默重试。
//
// 为什么不会在同一次回调里自己拆掉闸门：
// 吊销标记来自后台结果（applyInitResult / finishStart），那些路径是**程序**改
// 密码框（newSecretInputField 直接替换、不经过 markFieldChanged），因此不会触发
// 这里的解除。只有用户真正键入/粘贴/删除密码才会走进 markFieldChanged。
//
// 解除后主按钮恢复可点，点一下就会带着新密码走「登录 + 启动」一步流程；
// 这是吊销后普通鼠标用户唯一的出口（独立登录按钮已随本 PR 删除）。
func (d *joinDialog) clearRevokedOnPasswordReentry() {
	if !d.authRevoked {
		return
	}
	if strings.TrimSpace(d.fields[targetPassword].value()) == "" {
		return
	}
	d.authRevoked = false
	logfAsync("用户重新输入密码，已解除会话吊销锁定，可重新登录启动")
}

func detectConnMode(serverText string) int {
	raw := strings.TrimSpace(serverText)
	if raw == "" {
		return connModeLocal
	}
	host := raw
	if parsed, _, _, err := normalizeServerInput(raw, 443); err == nil {
		host = parsed
	}
	if isLoopbackHost(host) {
		return connModeLocal
	}
	return connModeLAN
}

func currentServerPort(serverText string) int {
	if _, port, _, err := normalizeServerInput(serverText, joinInputPort()); err == nil {
		return port
	}
	return joinInputPort()
}

func (d *joinDialog) syncConnModeFromServer() {
	raw := strings.TrimSpace(d.fields[targetServer].value())
	if raw == "" {
		return
	}
	if host, _, _, err := normalizeServerInput(raw, joinInputPort()); err == nil && addressProblem(host) == "" {
		if isLoopbackHost(host) {
			d.connMode = connModeLocal
		} else {
			d.connMode = connModeLAN
			d.lastLANServer = raw
		}
	}
}

func (d *joinDialog) setConnMode(mode int) {
	if d.busy() || d.serverLocked {
		return
	}
	prevMode := d.connMode
	cur := strings.TrimSpace(d.fields[targetServer].value())
	port := currentServerPort(cur)
	if mode == connModeLocal {
		if host, _, _, err := normalizeServerInput(cur, joinInputPort()); err == nil && addressProblem(host) == "" && !isLoopbackHost(host) {
			d.lastLANServer = cur
		}
		d.connMode = connModeLocal
		localAddr := canonicalServer("127.0.0.1", port)
		if !strings.EqualFold(cur, localAddr) {
			d.setFieldText(targetServer, localAddr)
		}
		d.clearError()
	} else {
		d.connMode = connModeLAN
		if d.lastLANServer != "" && !strings.EqualFold(cur, d.lastLANServer) {
			d.setFieldText(targetServer, d.lastLANServer)
		} else if cur == "" || detectConnMode(cur) == connModeLocal {
			d.setFieldText(targetServer, "")
		}
		d.clearError()
	}
	if prevMode != d.connMode {
		d.resetDiagnosis()
		if d.activeTab == tabLaunch && d.connMode == connModeLAN {
			d.setFocus(targetServer)
			d.fields[targetServer].anchor = 0
			d.fields[targetServer].caret = len(d.fields[targetServer].text)
		}
		if d.activeTab == tabDiagnose && d.hwnd != 0 && !d.busy() {
			d.diagnoseAction()
			return
		}
	}
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

func (d *joinDialog) markFieldChanged(idx int) {
	d.editRevision++
	if idx == targetServer && !d.serverLocked {
		d.serverDirty = strings.TrimSpace(d.fields[targetServer].value()) != d.initialServer
		d.syncConnModeFromServer()
	}
	if idx == targetServer || idx == targetGame {
		d.resetDiagnosis()
	}
	if idx == targetGame {
		d.gameEdited = true
	}
	if idx == targetServer || idx == targetAccount || idx == targetPassword {
		d.identityEdited = true
		if idx != targetPassword {
			if d.session != nil {
				// 已登录时选择的语言不能随切号提交给另一个玩家。
				d.pendingGameLanguage = ""
			}
			d.clearPassword()
		}
		d.invalidateLogin()
		d.infoText = ""
	}
	if idx == targetPassword {
		// 吊销后主按钮是灰的、独立登录键也已删除，重新输入密码是用户唯一的鼠标
		// 出口；没有这一步，普通用户只能重启程序（见 authRevoked 的注释）。
		d.clearRevokedOnPasswordReentry()
	} else {
		d.scheduleUserSave()
	}
	d.refreshStartReady()
}

// mergePersistableInput 只合并可持久化字段（服务器/账号/游戏目录）。
// 纯字符串处理：非法服务器文本保留旧值，空游戏目录允许写空；密码不在参数里。
func mergePersistableInput(base config, serverDirty, serverLocked bool, serverText, accountText, gameText string) (config, bool) {
	cfg := base
	changed := false
	if serverDirty && !serverLocked {
		if host, port, canonical, err := normalizeServerInput(serverText, joinInputPort()); err == nil && addressProblem(host) == "" {
			if !strings.EqualFold(strings.TrimSpace(cfg.Server), canonical) {
				cfg.Host, cfg.Port, cfg.Server = host, port, canonical
				changed = true
			}
		}
	}
	if account := strings.TrimSpace(accountText); account != strings.TrimSpace(cfg.Account) {
		cfg.Account = account
		changed = true
	}
	game := strings.Trim(strings.TrimSpace(gameText), `"`)
	if strings.EqualFold(filepath.Ext(game), ".exe") && !strings.EqualFold(filepath.Base(game), "rf4_x64.exe") {
		return cfg, changed
	}
	// 窗口里显示的是游戏根目录，join.json 统一存 rf4_x64.exe；这里只做字符串
	// 补全，不 stat（网络盘/离线盘会超时），真正的目录校验留给登录/启动。
	if game != "" && !strings.EqualFold(filepath.Ext(game), ".exe") {
		game = filepath.Join(game, "rf4_x64.exe")
	}
	if !strings.EqualFold(game, strings.TrimSpace(cfg.GamePath)) {
		cfg.GamePath = game
		changed = true
	}
	return cfg, changed
}

// scheduleUserSave 重置防抖计时器：用户停手约 1 秒后写盘，避免每次按键都落盘。
func (d *joinDialog) scheduleUserSave() {
	if d.hwnd == 0 {
		return
	}
	if d.saveTimer {
		procKillTimer.Call(d.hwnd, idtimerSave)
	}
	procSetTimer.Call(d.hwnd, idtimerSave, 900, 0)
	d.saveTimer = true
}

func (d *joinDialog) selectLanguage(code string) {
	code = joini18n.Normalize(code)
	if !joini18n.IsSupported(code) {
		code = joini18n.Default
	}
	d.lang = code
	setJoinLanguage(d.lang)
	if !d.regionOverrideLocked() {
		d.pendingGameLanguage = code
		region := gameRegionFromLocaleTag(d.lang)
		d.base.Region = region
		d.local.Region = region
		d.result.Config.Region = region
	}

	sysLang := systemPrimaryLanguage()
	cfg := d.base
	cfg.Language = d.lang
	cfg.SystemLanguage = sysLang
	if err := saveConfig(d.path, cfg); err != nil {
		logfAsync("保存界面语言失败: %v", err)
		d.setError("保存配置失败: "+err.Error(), targetNone)
	} else {
		d.base.Language = d.lang
		d.local.Language = d.lang
		d.result.Config.Language = d.lang
		d.base.SystemLanguage = sysLang
		d.local.SystemLanguage = sysLang
		d.result.Config.SystemLanguage = sysLang
		d.saveHint = "已保存"
		d.clearError()
	}
	d.noteCacheLines = nil
	if d.hwnd != 0 {
		title, _ := windows.UTF16PtrFromString(joinText(appTitle))
		procSetWindowTextW.Call(d.hwnd, uintptr(unsafe.Pointer(title)))
		procInvalidateRect.Call(d.hwnd, 0, 1)
	}
}

func (d *joinDialog) launchLocale() launchLocale {
	env := runtimeOverridesFromEnv()
	if region, _ := firstOverride(d.overrides.Region, env.Region); region != "" {
		return launchLocale{region: strings.ToUpper(region)}
	}
	lang := d.pendingGameLanguage
	if lang == "" {
		lang, _ = firstOverride(d.overrides.Language, env.Language)
	}
	return launchLocale{language: joini18n.Normalize(lang)}
}

func (d *joinDialog) regionOverrideLocked() bool {
	region, _ := firstOverride(d.overrides.Region, runtimeOverridesFromEnv().Region)
	return region != ""
}

func (d *joinDialog) cycleLanguage() {
	d.selectLanguage(joini18n.Next(d.lang))
}

func (d *joinDialog) applyAndSaveTheme(themeID, accentHex string) {
	themeID = normalizeThemeID(themeID)
	accentHex = normalizeHexColor(accentHex)
	palette := applyTheme(themeID, accentHex)
	d.rebuildBrandLogo(palette)
	d.themeID = themeID
	d.accentColor = accentHex
	d.base.Theme = themeID
	d.base.AccentColor = accentHex
	d.local.Theme = themeID
	d.local.AccentColor = accentHex
	d.result.Config.Theme = themeID
	d.result.Config.AccentColor = accentHex

	cfg := d.base
	cfgErr := saveConfig(d.path, cfg)
	prefsErr := saveThemePrefs(themeCacheDir(runtimeCacheDir(), exeDir()), themeID, accentHex)
	if cfgErr != nil && prefsErr != nil {
		logfAsync("保存主题设置失败: config=%v prefs=%v", cfgErr, prefsErr)
		d.setError("保存配置失败: "+cfgErr.Error(), targetNone)
	} else {
		if cfgErr != nil {
			logfAsync("保存配置中的主题设置失败，已写入用户主题偏好文件: %v", cfgErr)
		}
		d.saveHint = "已保存"
		d.clearError()
	}
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 1)
	}
}

func (d *joinDialog) customAccentAction() {
	if picked, ok := pickAccentColor(d.hwnd, colAccent); ok {
		d.applyAndSaveTheme(d.themeID, formatHexColor(picked))
	}
}

// persistUserInput 把当前输入写回 join.json；只写服务器/账号/游戏目录。
// 失败只记日志，不打断登录或启动流程。
func (d *joinDialog) persistUserInput() error {
	cfg, changed := mergePersistableInput(d.base, d.serverDirty, d.serverLocked,
		d.fields[targetServer].value(), d.fields[targetAccount].value(), d.fields[targetGame].value())
	if !changed {
		return nil
	}
	if err := saveConfig(d.path, cfg); err != nil {
		d.saveHint = workflowText("保存失败", "Save failed", "Échec de sauvegarde", "Ошибка сохранения")
		logfAsync("自动保存连接配置失败: %v", err)
		return err
	}
	if cfg.Server != d.base.Server {
		// 从局域网切回原本机地址时，以最后一次实际保存的地址为基准。
		d.initialServer = cfg.Server
		d.serverDirty = false
	}
	d.base.Server, d.base.Account, d.base.GamePath = cfg.Server, cfg.Account, cfg.GamePath
	d.lastPersisted = cfg.Server + "\x00" + cfg.Account + "\x00" + cfg.GamePath
	d.saveHint = "已保存"
	logfAsync("已自动保存连接配置: 服务器=%q 账号=%q 游戏目录=%q", cfg.Server, cfg.Account, cfg.GamePath)
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
	return nil
}

func (d *joinDialog) nextEditableField(current, step int) int {
	for i := 1; i <= 3; i++ {
		idx := (current + step*i + 4) % 4
		if d.fieldEditable(idx) {
			return idx
		}
	}
	return current
}

func normalizeGamePath(raw string) (string, error) {
	raw = strings.Trim(strings.TrimSpace(raw), `"`)
	if raw == "" {
		return "", fmt.Errorf("请填写游戏根目录")
	}
	if quickIsGameExe(raw) {
		return raw, nil
	}
	info, ok := quickStat(raw)
	if !ok || !info.IsDir() {
		return "", fmt.Errorf("游戏目录不存在或无法访问（网络盘/离线盘会超时）: %s", raw)
	}
	exe := filepath.Join(raw, "rf4_x64.exe")
	if quickIsGameExe(exe) {
		return exe, nil
	}
	// 防呆兜底：用户选中游戏上级目录（如 steamapps\common）或子目录时自动识别 rf4_x64.exe。
	for _, candidate := range []string{
		filepath.Join(raw, "RussianFishing4", "rf4_x64.exe"),
		filepath.Join(filepath.Dir(raw), "rf4_x64.exe"),
	} {
		if quickIsGameExe(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("目录下没有 rf4_x64.exe: %s", raw)
}

// startInitTask 在窗口已显示后补齐远程签名配置与本地登录缓存。
// 网络请求、DPAPI 解密、证书文件读取都发生在 goroutine 里，UI 线程不做等待。
func (d *joinDialog) startInitTask(account string) {
	hwnd := d.hwnd
	local, overrides, path := d.local, d.overrides, d.path
	previewBase, previewSources := d.base, d.initial.Sources
	go func() {
		started := time.Now()
		resolved, err := newRuntimeResolver().resolve(local, overrides, true)
		if err != nil {
			logf("后台解析运行时配置失败: %v", err)
			resolved = runtimeConfig{Config: previewBase, Path: path, Sources: previewSources}
		} else {
			logRuntimeConfig(resolved)
		}
		res := initTaskResult{Resolved: resolved, Login: account}
		if cached, cacheErr := loadLoginSession(loginCachePath()); cacheErr == nil {
			login := strings.TrimSpace(cached.Login)
			acct := account
			if acct == "" {
				acct = login
			}
			res.Login = acct
			res.Session, res.Config, res.Message, res.AuthRevoked = evaluateInitSession(
				resolved.Config, acct, time.Now(), verifyJoinSession)
		}
		if strings.TrimSpace(resolved.Config.GamePath) == "" || !quickIsGameExe(resolved.Config.GamePath) {
			if found := findGame(); found != "" {
				res.AutoGameExe = found
				res.AutoGameDir = filepath.Dir(found)
				logf("自动识别游戏目录: %s", found)
				if res.Session != nil && res.Message != offlineSessionMessage {
					res.Message = "已自动识别游戏目录并载入登录缓存，可直接启动游戏"
				} else if res.Session == nil && !res.AuthRevoked {
					res.Message = "已自动识别游戏目录：" + res.AutoGameDir
				}
			}
		}
		logf("窗口后台初始化完成（用时 %dms）: 缓存=%v 自动目录=%q", time.Since(started).Milliseconds(), res.Session != nil, res.AutoGameDir)
		d.taskMu.Lock()
		d.initResult = &res
		d.taskMu.Unlock()
		procPostMessage.Call(hwnd, wmAppInitDone, 0, 0)
	}()
}

// applyInitResult 在 UI 线程应用后台初始化结果；用户已经开始登录时不再覆盖。
func (d *joinDialog) applyInitResult() {
	d.initPending = false
	d.taskMu.Lock()
	res := d.initResult
	d.initResult = nil
	d.taskMu.Unlock()
	if res == nil || d.initSuperseded || d.loginBusy || d.session != nil || d.isClosed() {
		return
	}
	resolved := res.Resolved
	// 初始化可能晚于用户编辑或保存。旧账号的缓存和吊销提示均不能落到新账号。
	if d.identityEdited {
		res.Login, res.Session, res.AuthRevoked, res.Message = "", nil, false, ""
		resolved.Config.Account = d.base.Account
		resolved.Config.Host, resolved.Config.Port, resolved.Config.Server = d.base.Host, d.base.Port, d.base.Server
	}
	if d.gameEdited {
		res.AutoGameDir = ""
		resolved.Config.GamePath = d.base.GamePath
	}
	d.base = resolved.Config
	d.base.Language = d.lang
	d.base.SystemLanguage = d.local.SystemLanguage
	d.base.Theme = d.themeID
	d.base.AccentColor = d.accentColor
	d.local.Theme = d.themeID
	d.local.AccentColor = d.accentColor
	resolved.Config.Language = d.lang
	resolved.Config.SystemLanguage = d.local.SystemLanguage
	resolved.Config.Theme = d.themeID
	resolved.Config.AccentColor = d.accentColor
	if chosen := joini18n.Normalize(d.lang); chosen != "" && !d.regionOverrideLocked() {
		region := gameRegionFromLocaleTag(chosen)
		d.base.Region = region
		d.local.Region = region
		resolved.Config.Region = region
	}
	d.initial = resolved
	if canonical := canonicalServer(resolved.Config.Host, resolved.Config.Port); canonical != "" &&
		!d.identityEdited && !d.serverDirty && d.fields[targetServer].value() == d.initialServer {
		d.initialServer = canonical
		d.fields[targetServer] = newInputField(canonical, 260)
		d.syncConnModeFromServer()
	}
	if strings.TrimSpace(d.fields[targetAccount].value()) == "" && res.Login != "" {
		d.fields[targetAccount] = newInputField(res.Login, 128)
	}
	gameAutoApplied := false
	if res.AutoGameDir != "" {
		curGame := strings.TrimSpace(d.fields[targetGame].value())
		if curGame == "" || strings.EqualFold(curGame, filepath.Dir(d.base.GamePath)) || strings.EqualFold(curGame, d.base.GamePath) {
			d.fields[targetGame] = newInputField(res.AutoGameDir, 260)
			resolved.Config.GamePath = res.AutoGameExe
			d.initial.Config.GamePath = res.AutoGameExe
			gameAutoApplied = true
			if d.path != "" {
				cfgCopy := d.base
				cfgCopy.GamePath = res.AutoGameExe
				if err := saveConfig(d.path, cfgCopy); err != nil {
					logfAsync("自动保存识别的游戏目录失败: %v", err)
					d.scheduleUserSave()
				} else {
					d.base.GamePath = res.AutoGameExe
					d.lastPersisted = cfgCopy.Server + "\x00" + cfgCopy.Account + "\x00" + cfgCopy.GamePath
					d.saveHint = "已保存"
				}
			} else {
				d.base.GamePath = res.AutoGameExe
			}
		}
	}
	if gameAutoApplied && strings.TrimSpace(res.Message) == "" && !res.AuthRevoked {
		res.Message = "已自动识别游戏目录：" + res.AutoGameDir
	}
	if !gameAutoApplied && strings.HasPrefix(res.Message, "已自动识别游戏目录") {
		if res.Session != nil {
			res.Message = "已载入有效期内的本地登录缓存，确认游戏目录后可主动启动"
		} else {
			res.Message = ""
		}
	}
	d.result = resolved
	if res.Session != nil {
		d.session, d.cached = res.Session, res.Session
		d.cacheFallback = true
		d.result.Config = res.Config
		d.result.Sources.Cert = sourceCache
	}
	if res.AuthRevoked {
		d.authRevoked = true
		d.invalidateLogin()
		if res.Message != "" {
			d.setError(res.Message, targetPassword)
		}
	} else if res.Message != "" && d.errText == "" {
		if res.Message == offlineSessionMessage {
			d.setInfo(serverUnavailableHint(res.Config, nil))
		} else {
			d.setInfo(res.Message)
		}
	}
	d.refreshStartReady()
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

// 缓存状态沿用已有的消息键，界面根据当前目标显示开服或联系房主的提示。
const offlineSessionMessage = "已载入有效期内的本地登录缓存（暂未连上服务器校验），确认游戏目录后可主动启动"

func evaluateInitSession(cfg config, account string, now time.Time, verifyFn func(config, launcherSession) error) (*launcherSession, config, string, bool) {
	session, cachedCfg, sessionErr := loadCachedLoginSession(cfg, account, now)
	if sessionErr != nil {
		return nil, config{}, "本地登录缓存不可用，请重新登录", false
	}
	if verifyErr := verifyFn(cachedCfg, session); verifyErr != nil {
		if errors.Is(verifyErr, errSessionRevoked) {
			clearLoginSessionCache()
			return nil, config{}, errSessionRevoked.Error(), true
		}
		return &session, cachedCfg, offlineSessionMessage, false
	}
	return &session, cachedCfg, "已载入有效期内的本地登录缓存，确认游戏目录后可主动启动", false
}

func (d *joinDialog) autoDetectAction() {
	if d.busy() {
		return
	}
	logfAsync("点击「浏览…」")
	game := pickGame(d.hwnd)
	if game == "" {
		logfAsync("浏览窗口未选择文件")
		return
	}
	logfAsync("浏览选择: %s", game)
	// 先校验文件再替换输入，选择错误时保留原目录。浏览不依赖账号或服务器是否填好。
	d.browsing = true
	d.refreshStartReady()
	d.setInfo("正在校验并保存游戏目录…")
	hwnd := d.hwnd
	go func() {
		res := browseTaskResult{Dir: filepath.Dir(game), Field: targetGame}
		if !quickIsGameExe(game) {
			res.Err = "选择 rf4_x64.exe"
		}
		d.taskMu.Lock()
		d.browseResult = &res
		d.taskMu.Unlock()
		if !d.isClosed() && hwnd != 0 {
			procPostMessage.Call(hwnd, wmAppBrowseDone, 0, 0)
		}
	}()
}

func (d *joinDialog) finishBrowse() {
	d.browsing = false
	d.taskMu.Lock()
	res := d.browseResult
	d.browseResult = nil
	d.taskMu.Unlock()
	d.refreshStartReady()
	if res == nil || d.isClosed() {
		return
	}
	if res.Err != "" {
		d.setError(res.Err, res.Field)
		return
	}
	d.setFieldText(targetGame, res.Dir)
	if err := d.persistUserInput(); err != nil {
		d.setError("保存配置失败: "+err.Error(), targetGame)
		return
	}
	d.local.GamePath = d.base.GamePath
	d.result.Config.GamePath = d.base.GamePath
	d.setInfo("已选择并保存：" + res.Dir)
}

func (d *joinDialog) restoreAction() {
	if !d.targetEnabled(targetRestore) || !d.confirmRestore() || !d.targetEnabled(targetRestore) {
		return
	}
	d.initSuperseded = true
	d.initPending = false
	logfAsync("点击「一键还原官方配置」")
	d.restoring = true
	d.lastRestoreErr = ""
	d.refreshStartReady()
	d.setInfo("正在还原官方配置，请稍候…")
	hwnd := d.hwnd
	go func() {
		started := time.Now()
		d.closeLoginProxy()
		summary, err := restoreSummary()
		logf("还原完成（用时 %dms）: %v %v", time.Since(started).Milliseconds(), summary, err)
		d.restoreMu.Lock()
		d.restoreInfo = summary
		d.restoreErr = ""
		if err != nil {
			d.restoreErr = err.Error()
		}
		d.restoreMu.Unlock()
		procPostMessage.Call(hwnd, wmAppRestoreDone, 0, 0)
	}()
}

func (d *joinDialog) diagnoseAction() {
	if d.busy() {
		return
	}
	logfAsync("点击「连接诊断」")
	serverText := strings.TrimSpace(d.fields[targetServer].value())
	gameText := strings.TrimSpace(d.fields[targetGame].value())
	mode := d.connMode
	d.diagnosing = true
	d.refreshStartReady()
	d.setInfo("正在执行连接诊断，请稍候…")
	hwnd := d.hwnd
	go func() {
		started := time.Now()
		res := collectDiagnose(diagOptions{
			Args:             os.Args[1:],
			ServerOverride:   serverText,
			GamePathOverride: gameText,
			Mode:             mode,
			ModeExplicit:     true,
		})
		logf("连接诊断完成（用时 %dms）: fails=%d warns=%d", time.Since(started).Milliseconds(), res.Fails, res.Warns)
		d.taskMu.Lock()
		d.diagnoseResult = &res
		d.taskMu.Unlock()
		procPostMessage.Call(hwnd, wmAppDiagnoseDone, 0, 0)
	}()
}

func (d *joinDialog) finishDiagnose() {
	d.diagnosing = false
	d.taskMu.Lock()
	res := d.diagnoseResult
	d.diagnoseResult = nil
	d.taskMu.Unlock()
	d.refreshStartReady()
	if res == nil {
		return
	}
	d.diagSummary = res
	d.activeTab = tabDiagnose
	d.fixStatus = ""
	d.fixStatusErr = false
	status := res.SummaryHeadline()
	if res.ReportPath != "" {
		status += joinText("（报告已保存）")
	}
	if res.CheckFails > 0 {
		d.setError(status, targetNone)
	} else {
		d.setInfo(status)
	}
	procInvalidateRect.Call(d.hwnd, 0, 1)
}

func (d *joinDialog) fixAction() {
	if !d.targetEnabled(targetDiagFix) {
		return
	}
	diagnosis := d.diagSummary
	if !d.confirmFix(diagnosis.FixPlan) || diagnosis != d.diagSummary || !d.targetEnabled(targetDiagFix) {
		return
	}
	logfAsync("点击「一键修复」: count=%d", d.diagSummary.FixPlan.Count())
	plan := d.diagSummary.FixPlan
	opts := diagOptions{
		Args:             os.Args[1:],
		ServerOverride:   strings.TrimSpace(d.fields[targetServer].value()),
		GamePathOverride: strings.TrimSpace(d.fields[targetGame].value()),
		Mode:             d.connMode,
		ModeExplicit:     true,
	}
	d.fixing = true
	d.fixStatus = "正在自动修复可处理的问题，如需修改 Hosts 将弹出管理员授权…"
	d.fixStatusErr = false
	d.refreshStartReady()
	procInvalidateRect.Call(d.hwnd, 0, 0)
	hwnd := d.hwnd
	go func() {
		started := time.Now()
		res := applyDiagnoseFix(plan, opts)
		logf("一键修复完成（用时 %dms）: fixed=%v failed=%v", time.Since(started).Milliseconds(), res.Fixed, res.Failed)
		d.taskMu.Lock()
		d.fixResult = &res
		d.taskMu.Unlock()
		procPostMessage.Call(hwnd, wmAppFixDone, 0, 0)
	}()
}

func (d *joinDialog) finishFix() {
	d.fixing = false
	d.taskMu.Lock()
	res := d.fixResult
	d.fixResult = nil
	d.taskMu.Unlock()
	if res == nil {
		d.refreshStartReady()
		return
	}
	if res.UpdatedGame != "" {
		d.setFieldText(targetGame, res.UpdatedGame)
		d.base.GamePath = filepath.Join(res.UpdatedGame, "rf4_x64.exe")
	}
	refreshed := res.Refreshed
	d.diagSummary = &refreshed
	d.refreshStartReady()

	switch {
	case len(res.Failed) > 0 && len(res.Fixed) > 0:
		d.fixStatus = fmt.Sprintf("已修复 %s；部分失败：%s", strings.Join(res.Fixed, "、"), strings.Join(res.Failed, "；"))
		d.fixStatusErr = true
	case len(res.Failed) > 0:
		d.fixStatus = "修复失败：" + strings.Join(res.Failed, "；")
		d.fixStatusErr = true
	case len(res.Fixed) > 0:
		d.fixStatus = "已自动修复：" + strings.Join(res.Fixed, "、")
		d.fixStatusErr = false
	default:
		d.fixStatus = "未执行任何更改"
		d.fixStatusErr = false
	}
	if d.fixStatusErr || refreshed.CheckFails > 0 {
		d.setError(d.fixStatus, targetNone)
	} else {
		d.setInfo(d.fixStatus)
	}
	procInvalidateRect.Call(d.hwnd, 0, 1)
}

func (d *joinDialog) loginAction() {
	if !d.canLogin() {
		if d.busy() {
			return
		}
		switch {
		case strings.TrimSpace(d.fields[targetServer].value()) == "":
			if d.connMode == connModeLAN {
				d.setError(missingLANAddress(), targetServer)
			} else {
				d.setError("请填写服务器地址（本地一般为 127.0.0.1:443）", targetServer)
			}
		case strings.TrimSpace(d.fields[targetAccount].value()) == "":
			d.setError("请填写登录账号", targetAccount)
		default:
			d.setError("请输入账号密码后再登录", targetPassword)
		}
		return
	}
	cfg, target, err := d.collect(false)
	if err != nil {
		d.setError(err.Error(), target)
		return
	}
	account := cfg.Account
	password := d.fields[targetPassword].value()
	canonical := canonicalServer(cfg.Host, cfg.Port)
	logfAsync("点击「登录」: 服务器=%s 账号=%s", canonical, account)
	input := d.local
	input.Server = cfg.Server
	sources, path, overrides := d.initial.Sources, d.path, d.overrides
	d.loginBusy = true
	d.initSuperseded = true
	d.loginResult = nil
	d.initPending = false
	d.refreshStartReady()
	gameText, checkGame := d.fields[targetGame].value(), d.autoStartAfterLogin
	d.setInfo("正在校验游戏目录与登录状态…")
	hwnd := d.hwnd
	targetIsLocal := isLoopbackHost(cfg.Host)
	serverMgr := d.server
	go func() {
		if d.isClosed() {
			return
		}
		started := time.Now()
		result := loginTaskResult{
			Resolved:  runtimeConfig{Config: cfg, Path: path, Sources: sources},
			Canonical: canonical, Field: targetNone,
		}
		defer func() {
			if d.isClosed() {
				return
			}
			d.loginMu.Lock()
			d.loginResult = &result
			d.loginMu.Unlock()
			if hwnd != 0 {
				procPostMessage.Call(hwnd, wmAppLoginDone, 0, 0)
			}
		}()
		// 先在后台检查游戏目录，再开服登录。正式启动时仍复查一次。
		if checkGame {
			exe, err := normalizeGamePath(gameText)
			if err != nil {
				result.Err, result.Field = err.Error(), targetGame
				return
			}
			if warning := steamAPI64LaunchWarning(exe); warning != "" {
				result.Err, result.Field = warning, targetGame
				return
			}
			if d.isClosed() {
				return
			}
		}
		// 服务器启动前置：目标就是本机时，先把本地服务端拉起来。
		// 连别人开好的服务器（非回环地址）不碰本机进程。
		if targetIsLocal && serverMgr != nil {
			if hwnd != 0 && serverMgr.availableCached() {
				procPostMessage.Call(hwnd, wmAppLoginStage, 1, 0)
			}
			if cfg.Port == 443 {
				d.closeLoginProxy()
			}
			ready, reason := serverMgr.EnsureStarted(75 * time.Second)
			logf("服务器启动前置：ready=%v reason=%q（用时 %dms）", ready, reason, time.Since(started).Milliseconds())
			if !ready && reason != "" {
				// 不可用（不是完整服务端包）时继续尝试登录：用户可能已经
				// 在别处启动了服务，或者服务端就在同机但由 launcher 管理。
				logf("服务器启动前置未就绪，继续尝试登录: %s", reason)
			}
		}
		if d.isClosed() {
			return
		}
		if hwnd != 0 {
			procPostMessage.Call(hwnd, wmAppLoginStage, 2, 0)
		}
		resolved, resolveErr := newRuntimeResolver().resolve(input, overrides, true)
		result = completeLoginAttempt(result, cfg, account, password, resolved, resolveErr, loginToGateway, verifyJoinSession)
		if d.isClosed() {
			return
		}
		if result.Err != "" && targetIsLocal && serverMgr != nil {
			if avail, _ := serverMgr.Available(); !avail {
				low := strings.ToLower(result.Err)
				if strings.Contains(result.Err, "连接") || strings.Contains(low, "refused") || strings.Contains(low, "timeout") {
					result.Err += "（本机未检测到服务端程序：单机请使用完整服务端包，联机请切到顶部「局域网」并填房主 IP）"
				}
			}
		}
		logf("登录：网关认证完成（用时 %dms）: err=%q", time.Since(started).Milliseconds(), result.Err)
	}()
}

func completeLoginAttempt(
	result loginTaskResult,
	cfg config,
	account, password string,
	resolved runtimeConfig,
	resolveErr error,
	loginFn func(config, string, string) (config, launcherSession, string, error),
	verifyFn func(config, launcherSession) error,
) loginTaskResult {
	authRejected := false
	if resolveErr != nil {
		result.Err = "解析服务器配置失败: " + resolveErr.Error()
		result.Field = targetServer
	} else if !strings.EqualFold(canonicalServer(cfg.Host, cfg.Port), canonicalServer(resolved.Config.Host, resolved.Config.Port)) {
		result.Field = targetServer
		result.Err = workflowText("服务器地址已变化，请核对房主 IP 和端口后重试。", "Server changed. Check the host IP and port.",
			"Serveur modifié. Vérifiez l’IP et le port de l’hôte.", "Адрес изменился. Проверьте IP и порт хоста.")
		return result
	} else {
		result.Resolved = resolved
		loggedCfg, session, warning, loginErr := loginFn(resolved.Config, account, password)
		if loginErr != nil {
			result.Err = loginErr.Error()
			var banned *accountBanError
			if errors.As(loginErr, &banned) {
				authRejected = true
				result.Field = targetNone
				result.Err = workflowText("账户已封禁", "Account banned", "Compte bloqué", "Аккаунт заблокирован")
				result.BanNotice = banned.notice
				clearLoginSessionCache()
			} else if errors.Is(loginErr, errInvalidCredentials) {
				authRejected = true
				result.Field = targetPassword
				clearLoginSessionCache()
			} else if gatewayErrorHint(loginErr) != "" {
				result.Field = targetServer
				result.Err = serverUnavailableHint(cfg, loginErr)
				logf("联机网关 %s: %v", result.Canonical, loginErr)
			}
		} else {
			loggedCfg.Account, loggedCfg.Server = account, cfg.Server
			result.Resolved.Config = loggedCfg
			result.Session, result.Warning = session, warning
		}
	}
	if result.Err != "" && !authRejected {
		if cached, cachedCfg, cacheErr := loadCachedLoginSession(result.Resolved.Config, account, time.Now()); cacheErr == nil {
			if verifyErr := verifyFn(cachedCfg, cached); errors.Is(verifyErr, errSessionRevoked) {
				clearLoginSessionCache()
				result.Err = errSessionRevoked.Error()
				result.Field = targetPassword
			} else if verifyErr == nil {
				result.Cached = &cached
				result.Resolved.Config = cachedCfg
				result.Resolved.Sources.Cert = sourceCache
			}
		}
	}
	return result
}

func (d *joinDialog) finishLogin() {
	d.loginBusy = false
	autoStart := d.autoStartAfterLogin
	d.autoStartAfterLogin = false
	d.initPending = false
	d.loginMu.Lock()
	result := d.loginResult
	d.loginResult = nil
	d.loginMu.Unlock()
	if result == nil || d.isClosed() {
		d.refreshStartReady()
		return
	}
	logfAsync("登录结果已回到 UI 线程: err=%q", result.Err)
	d.result = result.Resolved
	d.authRevoked = false
	if result.Err != "" {
		if result.Field == targetPassword || result.Cached != nil {
			d.clearPassword()
		}
		d.authRevoked = result.Err == errSessionRevoked.Error()
		d.invalidateLogin()
		if result.Cached != nil {
			session := *result.Cached
			d.session, d.cached = &session, &session
			d.cacheFallback = true
			d.refreshStartReady()
			d.setError("登录失败："+result.Err+"；已使用有效期内的本地登录缓存，可主动启动游戏", result.Field)
		} else {
			d.setError(result.Err, result.Field)
			// 提示栏最多五行，完整理由用原生窗口显示。
			if result.BanNotice != "" {
				d.showNotice(result.Err, result.BanNotice, true)
			}
		}
		return
	}
	session := result.Session
	d.session, d.cached = &session, &session
	d.cacheFallback = false
	d.fields[targetPassword] = newSecretInputField("", d.fields[targetPassword].maxLen)
	d.refreshStartReady()
	// 登录成功立即落盘一次，避免用户直接关窗时丢掉刚输入的服务器/账号/目录。
	d.persistUserInput()
	message := "登录成功，证书已安装并保存令牌"
	if result.Warning != "" {
		message += "。" + result.Warning
	}
	d.setInfo(message)
	// 由「启动游戏加入服务器」发起的登录：登录一成功就自动继续启动，
	// 用户不需要再点第二次（原来指引「请主动点击启动游戏」）。
	if autoStart && !d.isClosed() {
		d.setInfo("登录成功，正在启动游戏…")
		d.startAction()
	}
}

func (d *joinDialog) isClosed() bool {
	return d != nil && d.closed.Load()
}

func (d *joinDialog) destroyWindow() {
	if d.destroyFn != nil {
		d.destroyFn(d.hwnd)
		return
	}
	if d.hwnd != 0 {
		procDestroyWindow.Call(d.hwnd)
	}
}

// requestManualClose 只在玩家主动点击关闭按钮或触发系统关闭（WM_CLOSE）时调用。
func (d *joinDialog) requestManualClose(source string) {
	if !d.allowClose() {
		return
	}
	logfAsync("玩家手动关闭启动器（来源=%s）", source)
	d.closed.Store(true)
	if d.saveTimer {
		procKillTimer.Call(d.hwnd, idtimerSave)
		d.saveTimer = false
	}
	// 关闭前同步保存一次：只写服务器/账号/游戏目录，文件很小，不会卡住窗口。
	d.persistUserInput()
	d.destroyWindow()
}

func (d *joinDialog) closeLoginProxy() {
	if d == nil {
		return
	}
	d.proxyMu.Lock()
	p := d.loginProxy
	d.loginProxy = nil
	d.loginProxyTarget = ""
	d.proxyMu.Unlock()
	if p != nil {
		p.Close()
	}
}

func (d *joinDialog) ensureLoginProxy(plan connectionPlan, port int, certPath string) error {
	d.proxyMu.Lock()
	defer d.proxyMu.Unlock()
	if !plan.UseProxy {
		if d.loginProxy != nil {
			d.loginProxy.Close()
			d.loginProxy = nil
			d.loginProxyTarget = ""
		}
		return nil
	}
	if d.isClosed() {
		if d.loginProxy != nil {
			d.loginProxy.Close()
			d.loginProxy = nil
			d.loginProxyTarget = ""
		}
		return errors.New("启动器正在关闭")
	}
	target := fmt.Sprintf("%s:%d|%s", plan.ProxyHost, port, certPath)
	if d.loginProxy != nil && d.loginProxyTarget == target {
		return nil
	}
	if d.loginProxy != nil {
		d.loginProxy.Close()
		d.loginProxy = nil
		d.loginProxyTarget = ""
	}
	startFn := d.startProxyFn
	if startFn == nil {
		startFn = startLoginProxy
	}
	p, err := startFn(plan.ProxyHost, port, certPath)
	if err != nil {
		return err
	}
	if d.isClosed() {
		if p != nil {
			p.Close()
		}
		return errors.New("启动器正在关闭")
	}
	d.loginProxy = p
	d.loginProxyTarget = target
	return nil
}

// startAction 只做输入快照并立即返回消息循环；目录探测、证书比对、hosts/Session 准备与启动游戏都在后台。
func (d *joinDialog) startAction() {
	if d.busy() || d.isClosed() || d.guide.open() {
		return
	}
	d.autoStartAfterLogin = false
	if field, msg := d.launchProblem(); msg != "" {
		d.setError(msg, field)
		return
	}
	logfAsync("点击「启动游戏加入服务器」")
	if d.session == nil {
		d.autoStartAfterLogin = true
		d.loginAction()
		return
	}
	d.starting = true
	d.refreshStartReady()
	d.setInfo("正在校验游戏目录与登录状态…")

	launch := d.launchFn
	if launch == nil {
		launch = executeGameLaunch
	}
	serverMgr := d.server
	hwnd := d.hwnd
	var ensureLocalServer func() (bool, string)
	if serverMgr != nil {
		ensureLocalServer = func() (bool, string) {
			ready, reason := serverMgr.EnsureStarted(75 * time.Second)
			logf("本地服务端启动前置：ready=%v reason=%q", ready, reason)
			return ready, reason
		}
	}
	req := launchRequest{
		Locale:            d.launchLocale(),
		Base:              d.base,
		ServerDirty:       d.serverDirty,
		ServerLocked:      d.serverLocked,
		ConfigPath:        d.path,
		ServerText:        d.fields[targetServer].value(),
		AccountText:       d.fields[targetAccount].value(),
		GameText:          d.fields[targetGame].value(),
		SessionBase:       d.result.Config,
		SessionFallback:   d.base,
		Session:           *d.session,
		IsClosed:          d.isClosed,
		EnsureLocalServer: ensureLocalServer,
		EnsureLoginProxy:  d.ensureLoginProxy,
		OnGameStarted: func(int) {
			d.gameActive.Store(true)
		},
		OnGameExit: func(pid int, waitErr error) {
			d.gameActive.Store(false)
			if serverMgr != nil {
				serverMgr.RefreshExternalProcesses()
			}
			if hwnd != 0 && !d.isClosed() {
				procPostMessage.Call(hwnd, wmAppStatusTick, 0, 0)
			}
		},
	}
	go func() {
		started := time.Now()
		res := launch(req)
		logf("启动游戏流程完成（用时 %dms）: 游戏=%q launched=%v pid=%d err=%q",
			time.Since(started).Milliseconds(), res.Config.GamePath, res.Launched, res.GamePID, res.Err)
		d.taskMu.Lock()
		d.startResult = &res
		d.taskMu.Unlock()
		if hwnd != 0 && !d.isClosed() {
			procPostMessage.Call(hwnd, wmAppStartDone, 0, 0)
		}
	}()
}

func evaluateStartSession(session launcherSession, sessionCfg config, account string, now time.Time, verifyFn func(config, launcherSession) error) error {
	if err := sessionMatches(session, sessionCfg, account, now); err != nil {
		return fmt.Errorf("%s，请重新登录", err.Error())
	}
	if err := verifyFn(sessionCfg, session); err != nil {
		if errors.Is(err, errSessionRevoked) {
			clearLoginSessionCache()
			return errSessionRevoked
		}
		return fmt.Errorf("%w: %w", errGatewayUnavailable, err)
	}
	return nil
}

// finishStart 在 UI 线程应用后台校验与游戏启动结果，窗口保持打开直到玩家手动关闭。
func (d *joinDialog) finishStart() {
	d.starting = false
	d.taskMu.Lock()
	res := d.startResult
	d.startResult = nil
	d.taskMu.Unlock()
	if res == nil {
		d.refreshStartReady()
		return
	}
	if d.isClosed() {
		return
	}
	if res.InvalidSession {
		d.authRevoked = res.Err == errSessionRevoked.Error()
		d.clearPassword()
		d.invalidateLogin()
	}
	if res.Err != "" {
		d.gameActive.Store(false)
		d.refreshStartReady()
		logfAsync("启动游戏失败: %s", res.Err)
		d.setError(res.Err, res.Field)
		if res.PopupErr != "" && d.hwnd != 0 {
			d.showNotice(joinText(appTitle), res.PopupErr, true)
		}
		return
	}
	d.result = runtimeConfig{Config: res.Config, Path: d.path, Sources: d.result.Sources}
	if gameRegionFromLocaleTag(d.pendingGameLanguage) == res.Config.Region {
		d.pendingGameLanguage = ""
	}
	if res.Config.GamePath != "" {
		d.base.GamePath = res.Config.GamePath
	}
	d.refreshStartReady()
	if res.RepairedNotice != "" && d.hwnd != 0 {
		d.showNotice(joinText(appTitle), res.RepairedNotice, false)
	}
	logfAsync("游戏已启动 pid=%d，启动器窗口保持运行", res.GamePID)
	d.setInfo("游戏已启动，启动器保持运行（手动关闭启动器时才会停止本地服务）")
	d.refreshServerSnapshotAsync()
}

func (d *joinDialog) setFieldText(idx int, text string) {
	maxLen, secret := d.fields[idx].maxLen, d.fields[idx].secret
	if secret {
		d.fields[idx] = newSecretInputField(text, maxLen)
	} else {
		d.fields[idx] = newInputField(text, maxLen)
	}
	d.focus = idx
	d.caretOn = true
	d.markFieldChanged(idx)
	d.startAnim()
}

// resizeHit 判断鼠标是否落在窗口边缘的缩放热区，返回对应的 HT* 值（0 表示不在热区）。
//
// 窗口是无系统边框的自绘窗，DefWindowProc 不会自己给出缩放热区，必须在
// WM_NCHITTEST 里手工返回 HTLEFT/HTBOTTOMRIGHT 等值，系统才会接管拖动改大小。
// 热区取 6 DIP：太窄用户抓不住，太宽会吃掉顶部栏的按钮点击。
func (d *joinDialog) resizeHit(x, y int32) uintptr {
	var rc winRect
	procGetClientRect.Call(d.hwnd, uintptr(unsafe.Pointer(&rc)))
	return resizeHitForClient(rc.Right, rc.Bottom, x, y, int32(d.dip(6)))
}

// resizeHitForClient 是 resizeHit 的纯几何核心，生产路径与测试共用。
func resizeHitForClient(w, h, x, y, margin int32) uintptr {
	if w <= 0 || h <= 0 {
		return 0
	}
	if margin < 3 {
		margin = 3
	}
	// 窗口太小（例如高 DPI 小屏）时缩窄热区，避免整个窗口都变成缩放区、点不到任何按钮。
	if w < margin*6 {
		margin = w / 6
	}
	if h < margin*6 {
		margin = h / 6
	}
	if margin < 2 {
		margin = 2
	}

	left := x < margin
	right := x >= w-margin
	top := y < margin
	bottom := y >= h-margin

	switch {
	case top && left:
		return htTopLeft
	case top && right:
		return htTopRight
	case bottom && left:
		return htBottomLeft
	case bottom && right:
		return htBottomRight
	case left:
		return htLeft
	case right:
		return htRight
	case top:
		return htTop
	case bottom:
		return htBottom
	}
	return 0
}

// applyShape 让窗口变成圆角：Win11 交给 DWM（带抗锯齿），老系统退回窗口区域裁剪。
//
// 返回 true 表示用 SetWindowRgn 裁剪了窗口形状。窗口一旦被 SetWindowRgn 裁剪，
// 区域就是静态的：用户拖动边框改大小时区域不会跟着变，右侧/底部会被裁掉。
// 因此缩放路径上必须重新调用本函数（见 WM_SIZE）。
func (d *joinDialog) applyShape() bool {
	const dwmwaWindowCornerPreference = 33
	pref := uint32(2) // DWMWCP_ROUND
	status, _, _ := procDwmSetWindowAttribute.Call(d.hwnd,
		dwmwaWindowCornerPreference,
		uintptr(unsafe.Pointer(&pref)),
		uintptr(unsafe.Sizeof(pref)))
	if status == 0 {
		return false
	}
	var rc winRect
	procGetClientRect.Call(d.hwnd, uintptr(unsafe.Pointer(&rc)))
	if rc.Right <= 0 || rc.Bottom <= 0 {
		return false
	}
	rgn, _, _ := procCreateRoundRectRgn.Call(0, 0,
		uintptr(rc.Right+1), uintptr(rc.Bottom+1),
		uintptr(int32(2*d.corner)), uintptr(int32(2*d.corner)))
	if rgn != 0 {
		procSetWindowRgn.Call(d.hwnd, rgn, 1)
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// 消息处理
// ---------------------------------------------------------------------------

func (d *joinDialog) handleMessage(msg, wparam, lparam uintptr) uintptr {
	if d.prompt != nil {
		if result, handled := d.promptInput(msg, wparam, lparam); handled {
			return result
		}
	}
	if d.introInput(msg, wparam) {
		return 0
	}
	switch msg {
	case wmNCCalcSize:
		// 客户区占满整个窗口，系统不要替我们留标题栏/边框。
		//
		// 为了让用户能拖边框改大小，窗口带了 WS_THICKFRAME；而 DefWindowProc 遇到
		// 带边框样式会按原生非客户区扣掉一圈，于是自绘内容会被挤小、四角圆角处
		// 露出一条系统边框，视觉上就是「自绘窗口外面套了个系统窗口」。
		//
		// 这里必须「原样返回 0」：进入本消息时 rgrc[0] 已经是本次改变后的新窗口矩形，
		// 不动它就是「客户区=整窗」。不能把 rgrc[0] 赋成 rgrc[1]——rgrc[1] 是改变
		// 之前的旧窗口矩形，拖大窗口时那样写会让客户区停在旧尺寸，新露出的边缘由
		// 系统原生绘制，表现为拖动时边缘闪烁、切到别的窗口再切回来时整块不刷新。
		return 0

	case wmNCHitTest:
		x := int32(int16(lparam & 0xFFFF))
		y := int32(int16((lparam >> 16) & 0xFFFF))
		var pt struct{ X, Y int32 }
		pt.X, pt.Y = x, y
		procScreenToClient.Call(d.hwnd, uintptr(unsafe.Pointer(&pt)))

		// 边框优先：缩放手柄必须盖过标题栏拖动，否则贴边时抓不到。
		if hit := d.resizeHit(int32(pt.X), int32(pt.Y)); hit != 0 {
			return hit
		}
		if !d.introStart.IsZero() || d.isClientHit(d.currentLayout(), float32(pt.X), float32(pt.Y)) {
			return htClient
		}
		return htCaption

	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(d.hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			d.paint(hdc)
			procEndPaint.Call(d.hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0

	case wmEraseBkgnd:
		return 1

	case wmClose:
		d.requestManualClose("WM_CLOSE")
		return 0

	case wmDestroy:
		d.closed.Store(true)
		if d.animTimer {
			procKillTimer.Call(d.hwnd, idtimerAnim)
		}
		if d.caretTimer {
			procKillTimer.Call(d.hwnd, idtimerCaret)
		}
		if d.saveTimer {
			procKillTimer.Call(d.hwnd, idtimerSave)
			d.saveTimer = false
		}
		if d.statusTimer {
			procKillTimer.Call(d.hwnd, idtimerStatus)
			d.statusTimer = false
		}
		if tid, _, _ := procCurrentThreadID.Call(); d.uiThreadID != 0 && tid != d.uiThreadID {
			logfAsync("警告: 窗口消息线程已变化（%d → %d），消息循环可能已失去窗口", d.uiThreadID, tid)
		}
		d.freeFonts()
		d.brandLogo.dispose()
		d.brandLogo = nil
		d.disposeCreditAvatars()
		procPostQuitMessage.Call(0)
		return 0

	case wmTimer:
		switch wparam {
		case idtimerAnim:
			if !d.stepAnim() {
				procKillTimer.Call(d.hwnd, idtimerAnim)
				d.animTimer = false
			}
			procInvalidateRect.Call(d.hwnd, 0, 0)
			return 0
		case idtimerCaret:
			if !d.guide.open() && d.activeTab == tabLaunch && d.focus >= 0 && d.fieldEditable(d.focus) && !d.fields[d.focus].hasSel() {
				d.caretOn = !d.caretOn
				procInvalidateRect.Call(d.hwnd, 0, 0)
			}
			return 0
		case idtimerSave:
			procKillTimer.Call(d.hwnd, idtimerSave)
			d.saveTimer = false
			d.persistUserInput()
			return 0
		case idtimerStatus:
			d.refreshServerSnapshotAsync()
			return 0
		}
		return 0

	case wmActivate:
		// 继续交给 DefWindowProc 恢复键盘焦点。
		d.inactive = wparam&0xffff == 0
		if d.inactive {
			d.setHover(targetNone)
		}
		d.startAnim()

	case wmSetFocus:
		d.caretOn = true
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return 0

	case wmKeyDown:
		// 长按回车不能连续翻页，尤其不能在最后一步穿透到登录按钮。
		if lparam&(1<<30) != 0 && (d.guide.open() || wparam == vkReturn) {
			return 0
		}
		if d.handleKey(uint32(wparam)) {
			return 0
		}
		return 0

	case wmKeyUp:
		return 0

	case wmChar:
		if d.guide.open() || d.langMenuOpen {
			return 0
		}
		ch := rune(wparam & 0xFFFF)
		if d.activeTab == tabLaunch && ch >= 0x20 && ch != 0x7F && d.focus >= 0 && d.fieldEditable(d.focus) && d.acceptRune(ch) {
			f := &d.fields[d.focus]
			if f.maxLen > 0 && len(f.text) >= f.maxLen && !f.hasSel() {
				return 0
			}
			d.fields[d.focus].insert(string(ch))
			d.caretOn = true
			d.markFieldChanged(d.focus)
			d.clearError()
			procInvalidateRect.Call(d.hwnd, 0, 0)
		}
		return 0

	case wmMouseMove:
		x := float32(int16(lparam & 0xFFFF))
		y := float32(int16((lparam >> 16) & 0xFFFF))
		d.mouseX, d.mouseY = x, y
		if !d.tracking {
			tme := trackMouseEvent{CbSize: uint32(unsafe.Sizeof(trackMouseEvent{})), DwFlags: tmeLeave, HwndTrack: d.hwnd, DwHoverTime: 0}
			procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			d.tracking = true
		}
		if d.dragField >= 0 {
			d.caretFromMouse(d.dragField, x)
			procInvalidateRect.Call(d.hwnd, 0, 0)
			return 0
		}
		target := d.hitTarget(x, y)
		changed := d.setHover(target)
		hoverCard := -1
		if d.activeTab == tabCredits && target == targetNone {
			hoverCard = d.hitCreditCard(d.currentLayout(), x, y)
		}
		if hoverCard != d.creditHoverIdx {
			d.creditHoverIdx = hoverCard
			changed = true
		}
		if changed {
			d.startAnim()
			if d.activeTab == tabCredits {
				procInvalidateRect.Call(d.hwnd, 0, 0)
			}
		}
		return 0

	case wmMouseWheel:
		if d.activeTab == tabCredits {
			delta := int16(wparam >> 16)
			step := -float32(delta) / 120.0 * d.dip(56)
			d.scrollCreditsBy(step)
			return 0
		}

	case wmMouseLeave:
		d.tracking = false
		d.mouseX, d.mouseY = -1, -1
		changed := d.setHover(targetNone)
		if d.creditHoverIdx != -1 {
			d.creditHoverIdx = -1
			changed = true
		}
		if changed {
			d.startAnim()
		}
		return 0

	case wmLButtonDown:
		x := float32(int16(lparam & 0xFFFF))
		y := float32(int16((lparam >> 16) & 0xFFFF))
		d.mouseX, d.mouseY = x, y
		tr := d.hitTarget(x, y)
		if !d.introStart.IsZero() && tr != targetClose && tr != targetMinimize {
			d.dismissIntro()
			return 0
		}
		if d.langMenuOpen && tr != targetLanguage && (tr < targetLangOpt0 || tr > targetLangOpt3) {
			d.langMenuOpen = false
			d.pressBtn = -1
			procInvalidateRect.Call(d.hwnd, 0, 0)
			return 0
		}
		procSetCapture.Call(d.hwnd)
		switch tr {
		case targetClose:
			procReleaseCapture.Call()
			d.requestManualClose("close_button")
		case targetStart:
			if d.targetEnabled(tr) {
				d.pressBtn = tr
				procInvalidateRect.Call(d.hwnd, 0, 0)
			} else if !d.busy() && !d.gameRunning() {
				// 不可启动时仍可点击查看原因、定位到待填写的字段。
				if field, msg := d.launchProblem(); msg != "" {
					d.setError(msg, field)
				}
			}
		default:
			if d.targetEnabled(tr) {
				d.pressBtn = tr
				procInvalidateRect.Call(d.hwnd, 0, 0)
			} else if tr == targetNone && d.activeTab == tabCredits {
				if idx := d.hitCreditCard(d.currentLayout(), x, y); idx >= 0 {
					d.creditPressIdx = idx
					procInvalidateRect.Call(d.hwnd, 0, 0)
				}
			}
			if d.activeTab == tabLaunch && tr >= targetServer && tr <= targetGame && d.fieldEditable(tr) {
				d.setFocus(tr)
				d.caretFromMouse(tr, x)
				d.dragField = tr
				procInvalidateRect.Call(d.hwnd, 0, 0)
			}
		}
		return 0

	case wmLButtonUp:
		x := float32(int16(lparam & 0xFFFF))
		y := float32(int16((lparam >> 16) & 0xFFFF))
		d.mouseX, d.mouseY = x, y
		btn := d.pressBtn
		creditPress := d.creditPressIdx
		d.pressBtn = -1
		d.creditPressIdx = -1
		d.dragField = -1
		procReleaseCapture.Call()
		if btn < 0 && creditPress >= 0 && d.activeTab == tabCredits {
			if idx := d.hitCreditCard(d.currentLayout(), x, y); idx == creditPress {
				entries := d.creditsList()
				if idx >= 0 && idx < len(entries) {
					if u := entries[idx].profileURL(); u != "" {
						logfAsync("打开贡献者主页: %s", u)
						openFileWithShell(u)
					}
				}
			}
			procInvalidateRect.Call(d.hwnd, 0, 0)
			return 0
		}
		if btn >= 0 {
			target := d.hitTarget(x, y)
			if btn == target && d.targetEnabled(btn) {
				switch btn {
				case targetMinimize:
					procSendMessageW.Call(d.hwnd, wmSysCommand, scMinimize, 0)
				case targetGuide, targetGuideSkip, targetGuideBack, targetGuideNext:
					d.guide.action(btn)
				case targetCreditsRefresh:
					d.startCreditsSync(true)
				case targetCreditsRepo:
					logfAsync("打开项目仓库: %s", creditsRepoURL)
					openFileWithShell(creditsRepoURL)
				case targetLanguage:
					d.langMenuOpen = !d.langMenuOpen
				case targetLangOpt0, targetLangOpt1, targetLangOpt2, targetLangOpt3:
					langs := joini18n.Supported()
					idx := btn - targetLangOpt0
					if idx >= 0 && idx < len(langs) {
						d.selectLanguage(langs[idx].Code)
					}
					d.langMenuOpen = false
				case targetTabLaunch, targetAccountGoLaunch:
					d.switchTab(tabLaunch)
				case targetTabServer, targetTopStatus, targetGoServer:
					d.switchTab(tabServer)
				case targetTabDiagnose:
					d.switchTab(tabDiagnose)
				case targetTabRestore:
					d.switchTab(tabRestore)
				case targetTabTheme:
					d.switchTab(tabTheme)
				case targetTabAccount:
					d.switchTab(tabAccount)
				case targetTabMigrate:
					d.switchTab(tabMigrate)
				case targetMigrateBackup:
					d.runDataBackup()
				case targetMigrateOpenDir:
					d.openDataBackupDir()
				case targetMigrateRun:
					d.migrateSelectedSave()
				case targetMigrateNext:
					if len(d.migrateCandidates) > 1 {
						d.migrateSelected = (d.migrateSelected + 1) % len(d.migrateCandidates)
					}
				case targetTabCredits:
					d.switchTab(tabCredits)
				case targetThemePreset0, targetThemePreset1, targetThemePreset2, targetThemePreset3, targetThemePreset4, targetThemePreset5:
					idx := btn - targetThemePreset0
					if idx >= 0 && idx < len(builtinThemes) {
						d.applyAndSaveTheme(builtinThemes[idx].ID, "")
					}
				case targetAccentSwatch0, targetAccentSwatch1, targetAccentSwatch2, targetAccentSwatch3,
					targetAccentSwatch4, targetAccentSwatch5, targetAccentSwatch6, targetAccentSwatch7:
					idx := btn - targetAccentSwatch0
					if idx >= 0 && idx < len(accentSwatches) {
						d.applyAndSaveTheme(d.themeID, accentSwatches[idx].Hex)
					}
				case targetAccentCustom:
					d.customAccentAction()
				case targetThemeReset:
					d.applyAndSaveTheme(defaultThemeID, "")
				case targetAuto:
					d.autoDetectAction()
				case targetRestore:
					d.restoreAction()
				case targetDiagnose, targetDiagRerun:
					d.diagnoseAction()
				case targetDiagReport:
					if d.diagSummary != nil && d.diagSummary.ReportPath != "" {
						openFileWithShell(d.diagSummary.ReportPath)
					}
				case targetDiagFix:
					d.fixAction()
				case targetStart:
					d.startAction()
				case targetServerStart:
					d.serverAction(serverActionStart)
				case targetServerStop:
					d.serverAction(serverActionStop)
				case targetServerRestart:
					d.serverAction(serverActionRestart)
				case targetServerRefresh:
					d.refreshServerSnapshotAsync()
				case targetServerLogs:
					d.openLogsAction()
				case targetOpenAdmin, targetAccountAdmin:
					d.openAdminAction()
				case targetOpenLauncher:
					d.openLauncherAction()
				case targetCompPrimary0:
					d.componentAction("seed", "seed")
				case targetCompPrimary1:
					d.toggleDaemonAction("gameserver")
				case targetCompPrimary2:
					d.toggleDaemonAction("gateway")
				case targetCompPrimary3:
					d.toggleDaemonAction("admin")
				case targetCompPrimary4:
					d.toggleDaemonAction("launcher")
				case targetCompRestart1:
					d.componentAction("gameserver", "restart")
				case targetCompRestart2:
					d.componentAction("gateway", "restart")
				case targetCompRestart3:
					d.componentAction("admin", "restart")
				case targetModeLocal:
					d.setConnMode(connModeLocal)
				case targetModeLAN:
					d.setConnMode(connModeLAN)
				}
			}
			procInvalidateRect.Call(d.hwnd, 0, 0)
		}
		return 0

	case wmGetMinMaxInfo:
		// 限制最小尺寸：布局在 1120x740 下按 DIP 排布，缩得太小会让页脚按钮
		// 与表单卡片互相压叠。上限交给系统（不干预）。
		mmi := (*minMaxInfo)(ptrFromUintptr(lparam))
		if mmi != nil {
			minW := int32(d.dip(minDialogWidth))
			minH := int32(d.dip(minDialogHeight))
			if work, ok := windowWorkArea(d.hwnd); ok {
				minW, minH = fitMinTrackToWorkArea(minW, minH,
					work.Right-work.Left, work.Bottom-work.Top, int32(d.dip(8)))
			}
			mmi.PtMinTrackSize.X = minW
			mmi.PtMinTrackSize.Y = minH
		}
		return 0

	case wmSize:
		if wparam == 1 { // SIZE_MINIMIZED：保留正常尺寸的窗口区域。
			return 0
		}
		// 拖动缩放、从最小化还原、切回屏幕都会走到这里。
		//
		// 老系统上圆角是靠 SetWindowRgn 裁剪窗口实现的，而区域是静态的：
		// 窗口变大后区域仍是旧尺寸，右侧与底部会被裁掉不显示。所以每次尺寸变化
		// 都要按新客户区重算一次形状。Win11 上 applyShape 走 DWM，不产生区域。
		d.applyShape()
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return 0

	case wmCaptureChanged:
		d.pressBtn = -1
		d.dragField = -1
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return 0

	case wmSetCursor:
		if (wparam & 0xFFFF) == htClient {
			cursor, _, _ := procLoadCursorW.Call(0, 32512) // 默认箭头
			target := d.hitTarget(d.mouseX, d.mouseY)
			if d.activeTab == tabLaunch && target >= targetServer && target <= targetGame && d.fieldEditable(target) {
				cursor, _, _ = procLoadCursorW.Call(0, 32513) // IDC_IBEAM
			} else if target >= 0 && d.targetEnabled(target) {
				cursor, _, _ = procLoadCursorW.Call(0, 32649) // IDC_HAND
			} else if target < 0 && d.activeTab == tabCredits &&
				(d.creditHoverIdx >= 0 || d.hitCreditCard(d.currentLayout(), d.mouseX, d.mouseY) >= 0) {
				cursor, _, _ = procLoadCursorW.Call(0, 32649) // IDC_HAND
			}
			procSetCursor.Call(cursor)
			return 1
		}
		if ret, _, _ := procDefWindowProcW.Call(d.hwnd, msg, wparam, lparam); ret != 0 {
			return ret
		}
		return 0

	case wmAppLoginStage:
		if d.loginBusy {
			if wparam == 1 {
				d.setInfo("正在按序初始化并启动本机服务器…")
			} else if d.autoStartAfterLogin {
				d.setInfo("正在登录服务器，登录成功后会自动启动游戏…")
			} else {
				d.setInfo("正在登录服务器并验证证书，请稍候…")
			}
		}
		return 0
	case wmAppLoginDone:
		d.finishLogin()
		return 0

	case wmAppInitDone:
		d.applyInitResult()
		return 0

	case wmAppBrowseDone:
		d.finishBrowse()
		return 0

	case wmAppStartDone:
		d.finishStart()
		return 0

	case wmAppPasteDone:
		d.finishPaste()
		return 0

	case wmAppRestoreDone:
		d.restoring = false
		d.restoreMu.Lock()
		summary, errText := d.restoreInfo, d.restoreErr
		d.restoreInfo, d.restoreErr = nil, ""
		d.restoreMu.Unlock()
		d.lastRestoreSummary = summary
		d.lastRestoreErr = errText
		d.resetDiagnosis()
		d.clearPassword()
		d.invalidateLogin()
		if errText != "" {
			d.setError(errText, targetNone)
		} else {
			d.setInfo(strings.Join(summary, "；"))
		}
		return 0

	case wmAppDiagnoseDone:
		d.finishDiagnose()
		return 0

	case wmAppFixDone:
		d.finishFix()
		return 0

	case wmAppServerDone:
		d.finishServerAction()
		return 0

	case wmAppStatusTick:
		d.statusBusy = false
		if !d.gameRunning() && strings.HasPrefix(d.infoText, "游戏已启动，启动器保持运行") {
			d.infoText = workflowText("游戏已退出，可以重新启动。", "Game closed. You can launch again.", "Jeu fermé. Vous pouvez relancer le jeu.", "Игра закрыта. Можно запустить снова.")
		}
		d.refreshStartReady()
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return 0

	case wmAppCreditsDone:
		d.startAvatarLoaders()
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return 0

	case wmAppMigrateDone:
		d.finishSaveTask()
		return 0

	case wmAppCreditsAvatar:
		d.flushPendingAvatars()
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return 0

	case wmDpiChanged:
		newDPI := float32(int32(wparam & 0xFFFF))
		if newDPI > 0 {
			d.scale = newDPI / 96
		}
		d.corner = d.dip(8)
		if lparam != 0 {
			rc := (*winRect)(ptrFromUintptr(lparam))
			procSetWindowPos.Call(d.hwnd, 0, uintptr(rc.Left), uintptr(rc.Top),
				uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top),
				swpNoZOrder|swpNoActivate)
		}
		d.applyShape()
		procInvalidateRect.Call(d.hwnd, 0, 1)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(d.hwnd, msg, wparam, lparam)
	return ret
}

func (d *joinDialog) setFocus(idx int) {
	if d.focus == idx {
		return
	}
	d.focus = idx
	d.caretOn = true
	d.startAnim()
}

func (d *joinDialog) clearError() {
	if d.errText != "" || d.infoText != "" {
		d.errText = ""
		d.errField = -1
		d.infoText = ""
		d.noteCacheLines = nil
	}
}

func (d *joinDialog) setError(text string, field int) {
	d.errText = text
	d.errField = field
	d.infoText = ""
	d.noteCacheLines = nil
	if field >= 0 {
		d.focus = field
		d.caretOn = true
	}
	d.startAnim()
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

func (d *joinDialog) setInfo(text string) {
	d.errText = ""
	d.errField = -1
	d.infoText = text
	d.noteCacheLines = nil
	d.startAnim()
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

func (d *joinDialog) acceptRune(r rune) bool {
	return r >= 0x20 && r != 0x7F
}

func (d *joinDialog) caretFromMouse(idx int, x float32) {
	f := &d.fields[idx]
	if len(f.glyphX) == 0 {
		return
	}
	target := x - f.textX + f.scroll
	best := 0
	bestD := float32(1e9)
	for i, gx := range f.glyphX {
		if dd := absf(gx - target); dd < bestD {
			bestD, best = dd, i
		}
	}
	f.moveTo(best, false)
	d.caretOn = true
}

func (d *joinDialog) handleKey(vk uint32) bool {
	if d.langMenuOpen && vk != vkEscape {
		return true
	}
	if d.langMenuOpen && vk == vkEscape {
		d.langMenuOpen = false
		if d.hwnd != 0 {
			procInvalidateRect.Call(d.hwnd, 0, 0)
		}
		return true
	}
	if d.guide.open() {
		if d.langMenuOpen {
			return true
		}
		switch vk {
		case vkEscape:
			d.guide.action(targetGuideSkip)
		case vkLeft:
			d.guide.action(targetGuideBack)
		case vkRight, vkReturn:
			d.guide.action(targetGuideNext)
		default:
			return true
		}
		if d.hwnd != 0 {
			procInvalidateRect.Call(d.hwnd, 0, 0)
		}
		return true
	}
	shift := keyDown(vkShift)
	ctrl := keyDown(vkControl)

	switch vk {
	case vkEscape:
		if d.activeTab != tabLaunch {
			if !d.busy() {
				d.activeTab = tabLaunch
				d.fixStatus = ""
				d.fixStatusErr = false
				if d.hwnd != 0 {
					procInvalidateRect.Call(d.hwnd, 0, 1)
				}
			}
			return true
		}
		return true
	case vkReturn:
		if d.activeTab != tabLaunch || d.busy() {
			return true
		}
		switch d.focus {
		case targetPassword, targetGame:
			// 密码框回车等价于点右上角主按钮：登录成功后自动启动游戏。
			d.startAction()
		case targetServer, targetAccount:
			if field, msg := d.launchProblem(); msg != "" && field >= targetServer && field <= d.focus {
				d.setError(msg, field)
				return true
			}
			d.setFocus(d.nextEditableField(d.focus, 1))
			if d.hwnd != 0 {
				procInvalidateRect.Call(d.hwnd, 0, 0)
			}
		}
		return true
	case vkTab:
		if d.activeTab != tabLaunch || d.busy() {
			return true
		}
		step := 1
		if shift {
			step = -1
		}
		d.setFocus(d.nextEditableField(d.focus, step))
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return true
	}

	if d.activeTab != tabLaunch {
		return true
	}

	if d.focus < 0 || !d.fieldEditable(d.focus) {
		return false
	}
	f := &d.fields[d.focus]
	changed, edited := false, false

	switch vk {
	case vkLeft:
		s, e := f.sel()
		if !shift && s != e {
			f.moveTo(s, false)
		} else {
			f.moveTo(f.caret-1, shift)
		}
		changed = true
	case vkRight:
		s, e := f.sel()
		if !shift && s != e {
			f.moveTo(e, false)
		} else {
			f.moveTo(f.caret+1, shift)
		}
		changed = true
	case vkHome:
		f.moveTo(0, shift)
		changed = true
	case vkEnd:
		f.moveTo(len(f.text), shift)
		changed = true
	case vkBack:
		if !f.hasSel() && f.caret == 0 {
			return true
		}
		if !f.deleteSel() && f.caret > 0 {
			f.text = append(f.text[:f.caret-1], f.text[f.caret:]...)
			f.caret--
			f.anchor = f.caret
		}
		changed, edited = true, true
	case vkDelete:
		if !f.hasSel() && f.caret == len(f.text) {
			return true
		}
		if !f.deleteSel() && f.caret < len(f.text) {
			f.text = append(f.text[:f.caret], f.text[f.caret+1:]...)
		}
		changed, edited = true, true
	case vkA:
		if ctrl {
			f.anchor = 0
			f.caret = len(f.text)
			changed = true
		}
	case vkC:
		if ctrl {
			if f.secret {
				return true
			}
			if s, e := f.sel(); s != e {
				d.copyText(string(f.text[s:e]))
			}
		}
	case vkX:
		if ctrl {
			if f.secret {
				return true
			}
			if s, e := f.sel(); s != e {
				d.copyText(string(f.text[s:e]))
				f.deleteSel()
				changed, edited = true, true
			}
		}
	case vkV:
		if ctrl {
			d.startPaste()
			return true
		}
	}

	if edited {
		d.markFieldChanged(d.focus)
		d.clearError()
	}
	if changed {
		d.caretOn = true
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
	return changed || vk == vkLeft || vk == vkRight
}

func keyDown(vk uint32) bool {
	state, _, _ := procGetKeyState.Call(uintptr(int32(vk)))
	return int16(state&0xFFFF) < 0
}

func (d *joinDialog) setHover(target int) bool {
	changed := false
	for i := range d.hoverTarget {
		want := target == i || (d.pressBtn >= 0 && d.pressBtn == i)
		if d.hoverTarget[i] != want {
			d.hoverTarget[i] = want
			changed = true
		}
	}
	return changed
}

func (d *joinDialog) startAnim() {
	if d.animTimer {
		return
	}
	timer, _, _ := procSetTimer.Call(d.hwnd, idtimerAnim, 16, 0)
	d.animTimer = timer != 0
}

func (d *joinDialog) stepAnim() bool {
	active := d.advanceIntro(time.Now())
	move := func(cur *float32, target float32) {
		delta := target - *cur
		if absf(delta) < 0.02 {
			*cur = target
			return
		}
		*cur += delta * 0.28
		active = true
	}
	move(&d.dim, boolT(d.inactive))
	move(&d.tabFade, 0)
	for i := 0; i < targetCount; i++ {
		if i >= targetServer && i <= targetGame {
			continue
		}
		move(&d.hover[i], boolT(d.hoverTarget[i]))
	}
	for i := targetServer; i <= targetGame; i++ {
		move(&d.focusAnim[i], boolT(d.focus == i))
	}
	return active
}

// ---------------------------------------------------------------------------
// 绘制
// ---------------------------------------------------------------------------

func (d *joinDialog) paint(hdc uintptr) {
	var rc winRect
	procGetClientRect.Call(d.hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int32(rc.Right - rc.Left)
	h := int32(rc.Bottom - rc.Top)
	if w <= 0 || h <= 0 {
		return
	}

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		if !paintErrLogged {
			paintErrLogged = true
			logfAsync("CreateCompatibleDC 失败，界面无法绘制")
		}
		return
	}
	bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	old, _, _ := procSelectObject.Call(memDC, bmp)

	if g, err := newGraphics(memDC); err == nil {
		d.draw(g, d.ensureFonts(), float32(w), float32(h))
		g.free()
	} else if !paintErrLogged {
		paintErrLogged = true
		logfAsync("GDI+ 绘图上下文创建失败: %v", err)
	}

	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, srccopy)
	if old != 0 {
		procSelectObject.Call(memDC, old)
	}
	procDeleteObject.Call(bmp)
	procDeleteDC.Call(memDC)
}

func (d *joinDialog) draw(g *gfx, fs *fontSet, w, h float32) {
	l := d.layout(w, h)
	if !d.introStart.IsZero() {
		elapsed := time.Since(d.introStart)
		if elapsed < introReveal {
			d.drawIntro(g, fs, w, h, float32(elapsed.Seconds()))
			d.drawMinimize(g, l.minimize)
			d.drawClose(g, l.close)
			return
		}
		// 先绘制启动台或首次指引，再把徽标收回侧栏。
		defer d.revealHome(g, l, float32(elapsed-introReveal)/float32(introDuration-introReveal))
	}

	// 主背景 + 1px 外描边
	g.fillRoundGrad(rectF{0, 0, w, h}, d.corner, colBgTop, colBgBottom, true)

	// 左侧导航栏 + 顶部状态栏
	d.drawSidebar(g, fs, l, h)
	d.drawTopBar(g, fs, l, w)

	switch d.activeTab {
	case tabServer:
		d.drawServerTab(g, fs, l, w, h)
	case tabDiagnose:
		d.drawDiagnoseTab(g, fs, l, w, h)
	case tabRestore:
		d.drawRestoreTab(g, fs, l, w, h)
	case tabTheme:
		d.drawThemeTab(g, fs, l, w, h)
	case tabAccount:
		d.drawAccountTab(g, fs, l, w, h)
	case tabMigrate:
		d.drawMigrateTab(g, fs, l, w, h)
	case tabCredits:
		d.drawCreditsTab(g, fs, l, w, h)
	default:
		d.drawLaunchTab(g, fs, l, w, h)
	}

	if d.tabFade > 0 {
		g.fillRect(rectF{l.sidebar.W, l.topBar.H, w - l.sidebar.W, h - l.topBar.H}, withAlpha(colBgTop, uint8(128*d.tabFade)))
	}
	if d.guide.open() {
		d.drawGuide(g, fs, l, w, h)
	}
	if d.langMenuOpen {
		d.drawLanguageMenu(g, fs, l)
	}
	if d.prompt != nil {
		d.drawPrompt(g, fs, w, h)
	}
	if d.dim > 0 {
		g.fillRound(rectF{0, 0, w, h}, d.corner, withAlpha(0, uint8(42*d.dim)))
	}

	g.strokeRound(rectF{0.5 * d.scale, 0.5 * d.scale, w - d.scale, h - d.scale}, d.corner, colBorder, d.scale)
}

func (d *joinDialog) switchTab(tab int) {
	if tab < tabLaunch || tab >= tabTotal {
		return
	}
	d.langMenuOpen = false
	if tab != d.activeTab && d.hwnd != 0 {
		d.tabFade = 1
		d.startAnim()
	}
	d.activeTab = tab
	if tab == tabDiagnose && d.diagSummary == nil && !d.busy() {
		d.diagnoseAction()
		return
	}
	if tab == tabServer {
		d.refreshServerSnapshotAsync()
	}
	if tab == tabMigrate && !d.migrateBusy && !d.backupBusy {
		d.migrateCandidates = d.findOldSaveDirectories()
		d.migrateSelected = 0
	}
	if tab == tabCredits {
		d.ensureCreditsLoaded()
	}
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 1)
	}
}

func (d *joinDialog) drawTabIcon(g *gfx, idx int, cx, cy float32, color uint32) {
	w := d.dip(1.5)
	switch idx {
	case tabLaunch: // 播放三角
		d2 := d.dip(4.6)
		g.fillPoly([][2]float32{
			{cx - d.dip(3), cy - d2},
			{cx + d.dip(5), cy},
			{cx - d.dip(3), cy + d2},
		}, color)
	case tabServer: // 三层服务端节点
		for row := -1; row <= 1; row++ {
			y := cy + float32(row)*d.dip(4.4)
			g.line(cx-d.dip(5.5), y, cx+d.dip(5.5), y, color, w)
		}
	case tabDiagnose: // 诊断折线
		g.line(cx-d.dip(6.5), cy+d.dip(1), cx-d.dip(2.5), cy+d.dip(1), color, w)
		g.line(cx-d.dip(2.5), cy+d.dip(1), cx, cy-d.dip(4.5), color, w)
		g.line(cx, cy-d.dip(4.5), cx+d.dip(2.5), cy+d.dip(4.5), color, w)
		g.line(cx+d.dip(2.5), cy+d.dip(4.5), cx+d.dip(4.5), cy, color, w)
		g.line(cx+d.dip(4.5), cy, cx+d.dip(6.5), cy, color, w)
	case tabRestore: // 还原官方配置（回退箭头 + 盾牌弧线）
		g.line(cx-d.dip(5), cy-d.dip(1.5), cx+d.dip(4.5), cy-d.dip(1.5), color, w)
		g.line(cx-d.dip(5), cy-d.dip(1.5), cx-d.dip(1.8), cy-d.dip(4.6), color, w)
		g.line(cx-d.dip(5), cy-d.dip(1.5), cx-d.dip(1.8), cy+d.dip(1.6), color, w)
		g.line(cx+d.dip(4.5), cy-d.dip(1.5), cx+d.dip(4.5), cy+d.dip(4), color, w)
		g.line(cx-d.dip(2), cy+d.dip(4), cx+d.dip(4.5), cy+d.dip(4), color, w)
	case tabTheme: // 主题调色板图标
		r := d.dip(6.2)
		g.strokeRound(rectF{cx - r, cy - r, r * 2, r * 2}, r, color, w)
		dot := d.dip(2.2)
		g.fillRound(rectF{cx - d.dip(3.2), cy - d.dip(2.5), dot, dot}, dot/2, color)
		g.fillRound(rectF{cx + d.dip(1.0), cy - d.dip(2.5), dot, dot}, dot/2, color)
		g.fillRound(rectF{cx - d.dip(1.1), cy + d.dip(1.4), dot, dot}, dot/2, color)
	case tabAccount: // 账号钥匙/人像
		r := d.dip(3)
		g.strokeRound(rectF{cx - r, cy - d.dip(5.5), r * 2, r * 2}, r, color, w)
		g.strokeRound(rectF{cx - d.dip(5.5), cy + d.dip(1), d.dip(11), d.dip(5)}, d.dip(2.5), color, w)
	case tabMigrate: // 数据迁移：一进一出的两条搬运箭头
		g.line(cx-d.dip(5.5), cy-d.dip(3.5), cx+d.dip(5.5), cy-d.dip(3.5), color, w)
		g.line(cx+d.dip(5.5), cy-d.dip(3.5), cx+d.dip(2.8), cy-d.dip(6), color, w)
		g.line(cx-d.dip(5.5), cy+d.dip(3.5), cx+d.dip(5.5), cy+d.dip(3.5), color, w)
		g.line(cx+d.dip(5.5), cy+d.dip(3.5), cx+d.dip(2.8), cy+d.dip(6), color, w)
	case tabCredits: // 贡献者：三颗星的奖章轮廓
		starY := cy - d.dip(1.5)
		for i := -1; i <= 1; i++ {
			sx := cx + float32(i)*d.dip(4.6)
			g.line(sx, starY-d.dip(2.6), sx, starY+d.dip(2.6), color, w)
			g.line(sx-d.dip(2), starY-d.dip(0.8), sx+d.dip(2), starY-d.dip(0.8), color, w)
			g.line(sx-d.dip(1.4), starY+d.dip(2.2), sx+d.dip(1.4), starY+d.dip(2.2), color, w)
		}
	}
}

// drawSidebar 侧栏保持单行，悬停时在品牌下方显示功能说明。
func (d *joinDialog) drawSidebar(g *gfx, fs *fontSet, l dialogLayout, h float32) {
	sb := l.sidebar
	g.fillRect(sb, colSidebarBg)
	g.line(sb.X+sb.W, 0, sb.X+sb.W, h, colDivider, d.scale)

	if d.introStart.IsZero() {
		d.drawBrandMark(g, l.badge)
	}
	g.textRect(d.fitText(g, fs.section, joinText(appTitle), l.title.W), fs.section, colText, l.title, false)
	sub := "本地与联机控制台"

	tabItems := [tabTotal]struct {
		target int
		title  string
		sub    string
	}{
		{targetTabLaunch, "启动台", "登录与启动游戏"},
		{targetTabServer, "服务器管理", "5 项服务端组件"},
		{targetTabDiagnose, "连接诊断", "443 / Hosts / 证书"},
		{targetTabRestore, "还原官方配置", "一键还原官方配置"},
		{targetTabTheme, "主题设置", "配色方案与自定义"},
		{targetTabAccount, "账号与说明", "账号来源与日志"},
		{targetTabMigrate, "数据迁移", "换版本前的存档备份"},
		{targetTabCredits, "贡献者名单", "致谢开源贡献者"},
	}

	// 计算诊断问题数与运行中组件数用于胶囊提示。
	diagIssues := 0
	diagHasFail := false
	if d.diagSummary != nil {
		diagIssues = d.diagSummary.CheckFails + d.diagSummary.CheckWarns
		diagHasFail = d.diagSummary.CheckFails > 0
	}
	runningDaemons := 0
	if d.server != nil {
		for _, st := range d.server.AllComponentStatus() {
			if (st.Name == "gameserver" || st.Name == "gateway" || st.Name == "admin") && st.State == "running" {
				runningDaemons++
			}
		}
	}

	for i, it := range tabItems {
		r := l.tabs[i]
		active := d.activeTab == i
		hover := d.hover[it.target]
		if d.hoverTarget[it.target] {
			sub = it.sub
		}
		if active {
			g.fillRound(r, d.dip(8), withAlpha(colAccent, 24))
			g.fillRound(rectF{r.X, r.Y + d.dip(12), d.dip(3), max(d.scale, r.H-d.dip(24))}, d.dip(1.5), colAccent)
		} else if hover > 0.01 {
			g.fillRound(r, d.dip(8), withAlpha(colHoverBase, uint8(14*hover)))
		}

		iconColor := mixColor(colTextMuted, colText, hover)
		titleColor := mixColor(colTextMuted, colText, hover)
		if active {
			iconColor, titleColor = colAccent, colText
		}
		d.drawTabIcon(g, i, r.X+d.dip(20), r.Y+r.H/2, iconColor)

		badgeW := float32(0)
		if i == tabDiagnose && diagIssues > 0 {
			badgeCol := uint32(colWarn)
			if diagHasFail {
				badgeCol = colError
			}
			label := fmt.Sprintf("%d", diagIssues)
			bw := g.measure(label, fs.small).W + d.dip(12)
			if bw < d.dip(20) {
				bw = d.dip(20)
			}
			br := rectF{r.X + r.W - bw - d.dip(10), r.Y + (r.H-d.dip(18))/2, bw, d.dip(18)}
			g.fillRound(br, d.dip(9), badgeCol)
			g.textRect(label, fs.badge, colOnAccent, br, true)
			badgeW = bw + d.dip(8)
		} else if i == tabServer && runningDaemons > 0 {
			label := fmt.Sprintf("%d/3", runningDaemons)
			bw := g.measure(label, fs.small).W + d.dip(10)
			br := rectF{r.X + r.W - bw - d.dip(10), r.Y + (r.H-d.dip(18))/2, bw, d.dip(18)}
			g.fillRound(br, d.dip(9), withAlpha(colOk, 36))
			g.textRect(label, fs.small, colOk, br, true)
			badgeW = bw + d.dip(8)
		}

		tx := r.X + d.dip(36)
		tw := r.W - d.dip(44) - badgeW
		font := fs.value
		if active {
			font = fs.button
		}
		g.textRect(d.fitText(g, font, joinText(it.title), tw), font, titleColor, rectF{tx, r.Y, tw, r.H}, false)
	}
	g.textRect(d.fitText(g, fs.small, joinText(sub), l.subtitle.W), fs.small, colTextMuted, l.subtitle, false)
	last := l.tabs[len(l.tabs)-1]
	if bottom := h - d.dip(108); bottom-last.Y-last.H > d.dip(70) {
		d.drawFloat(g, sb.W/2, bottom)
	}

	// 底部模式与权限状态
	g.line(d.dip(14), h-d.dip(86), sb.W-d.dip(14), h-d.dip(86), colDivider, d.scale)
	modeText := "本地单机"
	if d.connMode == connModeLAN {
		modeText = "局域网联机"
	}
	g.textRect(joinText("运行模式"), fs.small, colHint, rectF{l.sidebarMode.X, l.sidebarMode.Y, d.dip(62), l.sidebarMode.H}, false)
	g.textRect(d.fitText(g, fs.small, joinText(modeText), l.sidebarMode.W-d.dip(64)), fs.small, colAccent,
		rectF{l.sidebarMode.X + d.dip(64), l.sidebarMode.Y, l.sidebarMode.W - d.dip(64), l.sidebarMode.H}, false)

	permText, permCol := "普通用户", uint32(colTextMuted)
	if d.elevated {
		permText, permCol = "管理员权限", colOk
	}
	g.textRect(joinText("权限状态"), fs.small, colHint, rectF{l.sidebarPerm.X, l.sidebarPerm.Y, d.dip(62), l.sidebarPerm.H}, false)
	g.textRect(d.fitText(g, fs.small, joinText(permText), l.sidebarPerm.W-d.dip(64)), fs.small, permCol,
		rectF{l.sidebarPerm.X + d.dip(64), l.sidebarPerm.Y, l.sidebarPerm.W - d.dip(64), l.sidebarPerm.H}, false)
}

// drawTopBar 画右侧顶部栏：连接模式切换 + 进程实时状态胶囊 + 语言下拉触发 + 关闭键。
func (d *joinDialog) drawTopBar(g *gfx, fs *fontSet, l dialogLayout, w float32) {
	g.fillRect(l.topBar, colTopBarBg)
	g.line(l.topBar.X, l.topBar.Y+l.topBar.H, w, l.topBar.Y+l.topBar.H, colDivider, d.scale)

	d.drawModeSwitch(g, fs, l)
	d.drawTopStatusPills(g, fs, l)

	d.drawLanguageButton(g, fs, l)
	d.drawMinimize(g, l.minimize)
	d.drawClose(g, l.close)
}

func (d *joinDialog) drawLanguageButton(g *gfx, fs *fontSet, l dialogLayout) {
	r := l.language
	hover := d.hover[targetLanguage]
	if d.pressBtn == targetLanguage {
		r.Y += d.dip(1)
	}
	fill := uint32(colInputBg)
	if d.langMenuOpen {
		fill = colSecHover
	} else if hover > 0.01 {
		fill = mixColor(colInputBg, colSecHover, hover)
	}
	border := uint32(colCardBorder)
	if d.langMenuOpen {
		border = colAccent
	} else if hover > 0.01 {
		border = mixColor(colCardBorder, colSecBorder, hover)
	}
	g.fillRound(r, d.dip(5), fill)
	g.strokeRound(rectF{r.X + d.scale/2, r.Y + d.scale/2, r.W - d.scale, r.H - d.scale},
		d.dip(5), border, d.scale)

	flagR := rectF{r.X + d.dip(9), r.Y + (r.H-d.dip(13))/2, d.dip(19), d.dip(13)}
	d.drawCountryFlag(g, d.lang, flagR)

	textX := flagR.X + flagR.W + d.dip(7)
	chevronX := r.X + r.W - d.dip(12)
	textW := chevronX - d.dip(6) - textX
	textCol := mixColor(colTextMuted, colText, hover)
	if d.langMenuOpen {
		textCol = colText
	}
	g.textRect(d.fitText(g, fs.small, joini18n.Native(d.lang), textW), fs.small, textCol,
		rectF{textX, r.Y, textW, r.H}, false)

	cy := r.Y + r.H/2
	if d.langMenuOpen {
		g.line(chevronX-d.dip(3.5), cy+d.dip(1.5), chevronX, cy-d.dip(2), textCol, d.dip(1.3))
		g.line(chevronX, cy-d.dip(2), chevronX+d.dip(3.5), cy+d.dip(1.5), textCol, d.dip(1.3))
	} else {
		g.line(chevronX-d.dip(3.5), cy-d.dip(1.5), chevronX, cy+d.dip(2), textCol, d.dip(1.3))
		g.line(chevronX, cy+d.dip(2), chevronX+d.dip(3.5), cy-d.dip(1.5), textCol, d.dip(1.3))
	}
}

func (d *joinDialog) drawLanguageMenu(g *gfx, fs *fontSet, l dialogLayout) {
	m := l.langMenu
	g.fillRound(rectF{m.X + d.dip(2), m.Y + d.dip(4), m.W, m.H}, d.dip(8), withAlpha(0x000000, 96))
	g.fillRound(m, d.dip(8), colMenuBg)
	g.strokeRound(rectF{m.X + d.scale/2, m.Y + d.scale/2, m.W - d.scale, m.H - d.scale},
		d.dip(8), colCardBorder, d.scale)

	langs := joini18n.Supported()
	for i := 0; i < len(langs) && i < len(l.langOptions); i++ {
		it := langs[i]
		r := l.langOptions[i]
		target := targetLangOpt0 + i
		hover := d.hover[target]
		selected := strings.EqualFold(d.lang, it.Code)
		switch {
		case selected:
			g.fillRound(r, d.dip(5), withAlpha(colAccent, 30))
		case hover > 0.01:
			g.fillRound(r, d.dip(5), withAlpha(colHoverBase, uint8(16*hover)))
		}

		flagR := rectF{r.X + d.dip(10), r.Y + (r.H-d.dip(14))/2, d.dip(21), d.dip(14)}
		d.drawCountryFlag(g, it.Code, flagR)

		textCol := uint32(colText)
		if !selected {
			textCol = mixColor(colTextMuted, colText, hover)
		}
		tx := flagR.X + flagR.W + d.dip(9)
		tw := r.X + r.W - d.dip(24) - tx
		g.textRect(d.fitText(g, fs.small, it.Native, tw), fs.small, textCol,
			rectF{tx, r.Y, tw, r.H}, false)

		if selected {
			d.checkGlyph(g, r.X+r.W-d.dip(13), r.Y+r.H/2, colAccent)
		}
	}
}

func (d *joinDialog) fillStar(g *gfx, cx, cy, rOuter, rInner float32, color uint32) {
	pts := make([][2]float32, 10)
	for i := 0; i < 10; i++ {
		rad := rOuter
		if i%2 == 1 {
			rad = rInner
		}
		angle := -math.Pi/2 + float64(i)*math.Pi/5
		pts[i] = [2]float32{
			cx + rad*float32(math.Cos(angle)),
			cy + rad*float32(math.Sin(angle)),
		}
	}
	g.fillPoly(pts, color)
}

// drawCountryFlag 用 GDI+ 矢量图形绘制清晰的国家国旗，避免 Windows GDI+ 文字引擎把旗帜 Emoji 画成黑白字母。
func (d *joinDialog) drawCountryFlag(g *gfx, code string, r rectF) {
	g.setClip(r)
	switch joini18n.Normalize(code) {
	case "zh": // 中国国旗
		g.fillRect(r, 0xFFDE2910)
		d.fillStar(g, r.X+r.W*0.21, r.Y+r.H*0.33, r.H*0.17, r.H*0.07, 0xFFFFDE00)
		for _, pt := range [4][2]float32{{0.38, 0.16}, {0.45, 0.28}, {0.45, 0.43}, {0.38, 0.55}} {
			d.fillStar(g, r.X+r.W*pt[0], r.Y+r.H*pt[1], r.H*0.06, r.H*0.025, 0xFFFFDE00)
		}
	case "en": // 美国国旗（英文）
		g.fillRect(r, 0xFFFFFFFF)
		stripeH := r.H / 7.0
		for i := 0; i < 7; i += 2 {
			g.fillRect(rectF{r.X, r.Y + float32(i)*stripeH, r.W, stripeH + 0.3}, 0xFFB22234)
		}
		canton := rectF{r.X, r.Y, r.W * 0.45, stripeH * 4}
		g.fillRect(canton, 0xFF3C3B6E)
		dot := d.dip(1.4)
		for row := 0; row < 2; row++ {
			for col := 0; col < 3; col++ {
				sx := canton.X + canton.W*float32(col+1)/4 - dot/2
				sy := canton.Y + canton.H*float32(row+1)/3 - dot/2
				g.fillRect(rectF{sx, sy, dot, dot}, 0xFFFFFFFF)
			}
		}
	case "ja": // 日本国旗
		g.fillRect(r, 0xFFFFFFFF)
		dia := r.H * 0.58
		g.fillRound(rectF{r.X + (r.W-dia)/2, r.Y + (r.H-dia)/2, dia, dia}, dia/2, 0xFFBC002D)
	case "fr": // 法国国旗
		w3 := r.W / 3
		g.fillRect(rectF{r.X, r.Y, w3 + 0.4, r.H}, 0xFF0055A4)
		g.fillRect(rectF{r.X + w3, r.Y, w3 + 0.4, r.H}, 0xFFFFFFFF)
		g.fillRect(rectF{r.X + 2*w3, r.Y, r.W - 2*w3, r.H}, 0xFFEF4135)
	case "ru": // 俄罗斯国旗
		h3 := r.H / 3
		g.fillRect(rectF{r.X, r.Y, r.W, h3 + 0.4}, 0xFFFFFFFF)
		g.fillRect(rectF{r.X, r.Y + h3, r.W, h3 + 0.4}, 0xFF0039A6)
		g.fillRect(rectF{r.X, r.Y + 2*h3, r.W, r.H - 2*h3}, 0xFFD52B1E)
	default:
		g.fillRect(r, colCardBorder)
	}
	g.resetClip()

	// 1px 边框保证浅色与深色主题下国旗边缘清晰
	borderCol := colFlagBorder
	g.line(r.X, r.Y, r.X+r.W, r.Y, borderCol, d.scale)
	g.line(r.X+r.W, r.Y, r.X+r.W, r.Y+r.H, borderCol, d.scale)
	g.line(r.X+r.W, r.Y+r.H, r.X, r.Y+r.H, borderCol, d.scale)
	g.line(r.X, r.Y+r.H, r.X, r.Y, borderCol, d.scale)
}

func (d *joinDialog) drawTopStatusPills(g *gfx, fs *fontSet, l dialogLayout) {
	area := l.topStatusArea
	if area.W <= d.dip(40) {
		d.topStatusActualW = 0
		return
	}
	type pillItem struct {
		label     string
		running   bool
		activeCol uint32
	}
	hasRunningServer := false
	clientRunning := false
	var serverPills [4]pillItem
	serverPills[0] = pillItem{label: "gameserver", activeCol: colOk}
	serverPills[1] = pillItem{label: "gateway", activeCol: colOk}
	serverPills[2] = pillItem{label: "admin", activeCol: colOk}
	serverPills[3] = pillItem{label: "launcher", activeCol: colOk}
	if d.server != nil {
		for _, st := range d.server.AllComponentStatus() {
			running := st.State == "running"
			if running {
				hasRunningServer = true
			}
			switch st.Name {
			case "gameserver":
				serverPills[0].running = running
			case "gateway":
				serverPills[1].running = running
			case "admin":
				serverPills[2].running = running
			case "launcher":
				serverPills[3].running = running
			}
		}
		clientRunning = d.server.GameClientPID() > 0
	}

	var pills []pillItem
	if d.connMode == connModeLAN && !hasRunningServer {
		lanLabel := joinText("局域网客户端")
		lanCol := uint32(colOk)
		if port := currentServerPort(d.fields[targetServer].value()); port != 443 {
			lanLabel = joinText("本机443代理")
			lanCol = colInfo
		}
		pills = []pillItem{
			{label: lanLabel, running: true, activeCol: lanCol},
			{label: "RF4", running: clientRunning, activeCol: colOk},
		}
	} else {
		if d.activeTab != tabLaunch {
			pills = append(pills, serverPills[:]...)
		}
		pills = append(pills, pillItem{label: "RF4", running: clientRunning, activeCol: colOk})
	}

	x := area.X + d.dip(4)
	rightLimit := area.X + area.W - d.dip(4)
	type measuredPill struct {
		pillItem
		rect rectF
	}
	var visible []measuredPill
	for _, p := range pills {
		tw := g.measure(p.label, fs.small).W
		pw := tw + d.dip(22)
		if x+pw > rightLimit {
			break
		}
		visible = append(visible, measuredPill{
			pillItem: p,
			rect:     rectF{x, area.Y + d.dip(3), pw, area.H - d.dip(6)},
		})
		x += pw + d.dip(5)
	}
	if len(visible) == 0 {
		d.topStatusActualW = 0
		return
	}
	last := visible[len(visible)-1].rect
	usedW := last.X + last.W + d.dip(4) - area.X
	if usedW > area.W {
		usedW = area.W
	}
	d.topStatusActualW = usedW

	if hover := d.hover[targetTopStatus]; hover > 0.01 {
		g.fillRound(rectF{area.X, area.Y, usedW, area.H}, d.dip(6), withAlpha(colHoverBase, uint8(10*hover)))
	}

	for _, vp := range visible {
		pr := vp.rect
		dotCol := uint32(colHint)
		textCol := uint32(colTextMuted)
		if vp.running {
			dotCol = vp.activeCol
			textCol = colText
		}
		dotR := d.dip(2.8)
		cx := pr.X + d.dip(9)
		cy := pr.Y + pr.H/2
		g.fillRound(rectF{cx - dotR, cy - dotR, dotR * 2, dotR * 2}, dotR, dotCol)
		g.textRect(vp.label, fs.small, textCol, rectF{pr.X + d.dip(15), pr.Y, pr.W - d.dip(18), pr.H}, false)
	}
}

// drawLaunchTab 画「启动台」页：顶部 Hero 卡 + 左侧连接表单 + 右侧状态与服务概览 + 开源横幅 + 页脚。
func (d *joinDialog) drawLaunchTab(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	hc := l.heroCard
	d.drawLakeBanner(g, rectF{l.topBar.X, l.topBar.H, l.topBar.W, hc.Y + hc.H - l.topBar.H})
	heading := "本地单机"
	if d.connMode == connModeLAN {
		heading = "局域网联机模式"
	}
	title := rectF{hc.X, hc.Y + hc.H*.26, hc.W * .32, hc.H * .25}
	font := fs.title
	if g.measure(joinText(heading), font).W > title.W {
		font = fs.button
	}
	g.textRect(d.fitText(g, font, joinText(heading), title.W), font, colText, title, false)
	d.drawSteps(g, fs, l)

	d.drawButton(g, fs, l.start, joinText(d.startButtonLabel()), btnPrimary, !d.startReady,
		d.hover[targetStart], d.pressBtn == targetStart)

	// 左侧连接表单
	d.drawFieldLabels(g, fs, l)
	d.drawField(g, fs, targetServer, l.serverField)
	d.drawField(g, fs, targetAccount, l.accountField)
	d.drawField(g, fs, targetPassword, l.passwordField)
	d.drawField(g, fs, targetGame, l.gameField)
	d.drawButton(g, fs, l.auto, joinText("浏览…"), btnSecondary, d.busy(),
		d.hover[targetAuto], d.pressBtn == targetAuto)
	d.drawNote(g, fs, l.note)

	// 右侧状态面板
	d.drawStatusPanel(g, fs, l)

	// 开源横幅
	d.drawOpenSourceBanner(g, fs, l.openSource)

	// 页脚
	d.drawLaunchFooter(g, fs, l, w, h)
}

func (d *joinDialog) drawLaunchFooter(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	top := h - d.dip(footerHeight)
	g.line(l.sidebar.W, top, w, top, colDivider, d.scale)
	d.drawButton(g, fs, l.guideButton, guideStrings().name, btnSecondary, d.busy(),
		d.hover[targetGuide], d.pressBtn == targetGuide)

	// 登录已合并进右上角「登录并启动游戏」按钮，底栏不再单独放登录键。
	if hintW := l.formCard.W - d.dip(14); l.openSource.Y < top && hintW > d.dip(40) {
		g.textRect(d.fitText(g, fs.small, joinText("连接诊断、服务器管理与还原官方配置请从左侧菜单进入"), hintW),
			fs.small, colHint, rectF{l.formCard.X, top, hintW, d.dip(footerHeight)}, false)
	}
}

// drawServerTab 画「服务器管理」页：5 个二进制组件（seed / gameserver / gateway / admin / launcher）各自启停与全局启停。
func (d *joinDialog) drawServerTab(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	hc := l.serverHeaderCard
	d.drawCard(g, hc)

	d.serverMu.Lock()
	serverBusy := d.serverBusy
	serverNote := d.serverNote
	serverErr := d.serverErr
	d.serverMu.Unlock()
	busy := d.busy() || d.gameRunning()
	managed := d.localServerManaged()

	headW := l.serverStart.X - d.dip(14) - (hc.X + d.dip(18))
	g.textRect(d.fitText(g, fs.section, joinText("本地服务端组件管理"), headW), fs.section, colText,
		rectF{hc.X + d.dip(18), hc.Y + d.dip(12), headW, d.dip(22)}, false)

	sub := joinText("未检测到完整服务端包或 config.yaml（仅可连接外部服务器）")
	subColor := uint32(colWarn)
	if d.server != nil {
		if ok, reason := d.server.Available(); ok {
			sub = joinTextf("目录：%s · 配置：%s", filepath.Base(d.server.BinDir()), filepath.Base(d.server.ConfigPath()))
			if cfgPath := d.server.ConfigPath(); cfgPath != "" {
				sub = joinTextf("配置：%s · 程序目录：%s", cfgPath, d.server.BinDir())
			}
			subColor = colTextMuted
		} else if reason != "" {
			sub = joinText(reason)
		}
	}
	g.textRect(d.fitText(g, fs.small, sub, headW), fs.small, subColor,
		rectF{hc.X + d.dip(18), hc.Y + d.dip(38), headW, d.dip(18)}, false)

	startAllLabel := "一键启动全部"
	if serverBusy {
		startAllLabel = "处理中…"
	}
	d.drawButton(g, fs, l.serverStart, joinText(startAllLabel), btnPrimary, busy || !managed,
		d.hover[targetServerStart], d.pressBtn == targetServerStart)
	d.drawButton(g, fs, l.serverStop, joinText("全部停止"), btnSecondary, busy || !managed,
		d.hover[targetServerStop], d.pressBtn == targetServerStop)
	d.drawButton(g, fs, l.serverRestart, joinText("全部重启"), btnGhost, busy || !managed,
		d.hover[targetServerRestart], d.pressBtn == targetServerRestart)

	var items []managedBinaryStatus
	if d.server != nil {
		items = d.server.AllComponentStatus()
	}
	for i := 0; i < len(items) && i < len(l.compCards); i++ {
		st := items[i]
		r := l.compCards[i]
		d.drawCard(g, r)

		stateColor, stateLabel := componentDisplayState(st)
		g.fillRound(rectF{r.X, r.Y + d.dip(8), d.dip(3), r.H - d.dip(16)}, d.dip(1.5), stateColor)
		d.statusDot(g, r.X+d.dip(20), r.Y+r.H/2, stateColor)

		var leftMostBtnX float32
		switch i {
		case 0: // seed.exe
			leftMostBtnX = l.compPrimary[0].X
			lbl := "执行初始化"
			if st.State == "running" {
				lbl = "初始化中…"
			}
			d.drawButton(g, fs, l.compPrimary[0], joinText(lbl), btnSecondary, busy || !st.Exists,
				d.hover[targetCompPrimary0], d.pressBtn == targetCompPrimary0)
		case 1, 2: // gameserver, gateway
			leftMostBtnX = l.compPrimary[i].X
			priTarget := targetCompPrimary1
			rstTarget := targetCompRestart1
			if i == 2 {
				priTarget, rstTarget = targetCompPrimary2, targetCompRestart2
			}
			priLabel := "启动"
			priKind := btnSecondary
			if st.State == "running" || st.State == "starting" || st.State == "backoff" {
				priLabel = "停止"
				priKind = btnGhost
			}
			d.drawButton(g, fs, l.compPrimary[i], joinText(priLabel), priKind, busy || !st.Exists,
				d.hover[priTarget], d.pressBtn == priTarget)
			d.drawButton(g, fs, l.compRestart[i], joinText("重启"), btnGhost, busy || !st.Exists,
				d.hover[rstTarget], d.pressBtn == rstTarget)
		case 3: // admin.exe
			leftMostBtnX = l.openAdmin.X
			priLabel := "启动"
			priKind := btnSecondary
			if st.State == "running" || st.State == "starting" || st.State == "backoff" {
				priLabel = "停止"
				priKind = btnGhost
			}
			d.drawButton(g, fs, l.openAdmin, joinText("打开后台"), btnGhost, d.server == nil,
				d.hover[targetOpenAdmin], d.pressBtn == targetOpenAdmin)
			d.drawButton(g, fs, l.compPrimary[3], joinText(priLabel), priKind, busy || !st.Exists,
				d.hover[targetCompPrimary3], d.pressBtn == targetCompPrimary3)
			d.drawButton(g, fs, l.compRestart[3], joinText("重启"), btnGhost, busy || !st.Exists,
				d.hover[targetCompRestart3], d.pressBtn == targetCompRestart3)
		case 4: // launcher.exe
			leftMostBtnX = l.openLauncher.X
			priLabel := "启动"
			priKind := btnSecondary
			if st.State == "running" {
				priLabel = "停止"
				priKind = btnGhost
			}
			d.drawButton(g, fs, l.openLauncher, joinText("打开面板"), btnGhost, d.server == nil,
				d.hover[targetOpenLauncher], d.pressBtn == targetOpenLauncher)
			d.drawButton(g, fs, l.compPrimary[4], joinText(priLabel), priKind, busy || !st.Exists,
				d.hover[targetCompPrimary4], d.pressBtn == targetCompPrimary4)
		}

		// 状态胶囊放在按钮左侧
		pillW := g.measure(stateLabel, fs.small).W + d.dip(16)
		pillRect := rectF{leftMostBtnX - d.dip(12) - pillW, r.Y + (r.H-d.dip(22))/2, pillW, d.dip(22)}
		g.fillRound(pillRect, d.dip(11), withAlpha(stateColor, 28))
		g.textRect(stateLabel, fs.small, stateColor, pillRect, true)

		tx := r.X + d.dip(36)
		tw := pillRect.X - d.dip(12) - tx
		if tw > d.dip(40) {
			titleLine := fmt.Sprintf("%s · %s", joinText(st.Label), st.Exe)
			g.textRect(d.fitText(g, fs.section, titleLine, tw), fs.section, colText,
				rectF{tx, r.Y + d.dip(15), tw, d.dip(22)}, false)
			descLine := fmt.Sprintf("%s · %s", joinText(st.Desc), joinText(st.PortHint))
			g.textRect(d.fitText(g, fs.small, descLine, tw), fs.small, colTextMuted,
				rectF{tx, r.Y + d.dip(41), tw, d.dip(20)}, false)
		}
	}

	// 操作提示条
	nr := l.serverNoteRect
	noteText := "启动顺序：seed.exe → gameserver.exe → gateway.exe → admin.exe → launcher.exe（一键启停同步控制全部组件）"
	noteCol := uint32(colInfo)
	if d.gameRunning() {
		noteText, noteCol = gameInUseHint(), colWarn
	} else if d.busy() && !serverBusy {
		noteText = waitForTaskHint()
	} else if serverNote != "" {
		noteText = serverNote
		if serverErr {
			noteCol = colError
		}
	}
	g.fillRound(nr, d.dip(6), withAlpha(noteCol, 20))
	g.fillRound(rectF{nr.X, nr.Y + d.dip(8), d.dip(3), nr.H - d.dip(16)}, d.dip(1.5), noteCol)
	lines := wrapByWidth(g, fs.small, joinText(noteText), nr.W-d.dip(24), 2)
	lineH := d.dip(18)
	ly := nr.Y + (nr.H-float32(len(lines))*lineH)/2
	tc := mixColor(colText, noteCol, 0.45)
	for i, line := range lines {
		g.textRect(line, fs.small, tc, rectF{nr.X + d.dip(16), ly + float32(i)*lineH, nr.W - d.dip(24), lineH}, false)
	}

	// 页脚
	top := h - d.dip(footerHeight)
	g.line(l.sidebar.W, top, w, top, colDivider, d.scale)
	d.drawButton(g, fs, l.serverRefresh, joinText("刷新状态"), btnGhost, d.server == nil,
		d.hover[targetServerRefresh], d.pressBtn == targetServerRefresh)
	d.drawButton(g, fs, l.serverLogs, joinText("打开日志目录"), btnGhost, d.server == nil,
		d.hover[targetServerLogs], d.pressBtn == targetServerLogs)
	d.drawButton(g, fs, l.serverToDiag, joinText("前往连接诊断"), btnSecondary, d.busy(),
		d.hover[targetDiagnose], d.pressBtn == targetDiagnose)
}

func componentDisplayState(st managedBinaryStatus) (uint32, string) {
	switch st.State {
	case "missing":
		return colError, joinText("未找到")
	case "running":
		if st.PID > 0 {
			if st.External {
				return colOk, fmt.Sprintf("%s · PID %d", joinText("外部运行"), st.PID)
			}
			return colOk, fmt.Sprintf("%s · PID %d", joinText("运行中"), st.PID)
		}
		return colOk, joinText("运行中")
	case "starting":
		return colWarn, joinText("启动中")
	case "backoff":
		return colWarn, joinText("重启中")
	case "failed":
		return colError, joinText("已失败")
	case "done":
		return colOk, joinText("已完成")
	default:
		if st.Name == "seed" {
			return colTextMuted, joinText("待执行")
		}
		return colTextMuted, joinText("未启动")
	}
}

func diagLevelColor(level string) uint32 {
	switch level {
	case "fail":
		return colError
	case "warn":
		return colWarn
	default:
		return colOk
	}
}

func (d *joinDialog) drawDiagIcon(g *gfx, cx, cy float32, level string) {
	color := diagLevelColor(level)
	r := d.dip(9)
	g.fillRound(rectF{cx - r, cy - r, r * 2, r * 2}, r, withAlpha(color, 36))
	switch level {
	case "fail":
		s := d.dip(3.2)
		g.line(cx-s, cy-s, cx+s, cy+s, color, d.dip(1.5))
		g.line(cx+s, cy-s, cx-s, cy+s, color, d.dip(1.5))
	case "warn":
		g.line(cx, cy-d.dip(3.8), cx, cy+d.dip(1.2), color, d.dip(1.7))
		dot := d.dip(2)
		g.fillRound(rectF{cx - dot/2, cy + d.dip(2.6), dot, dot}, dot/2, color)
	default:
		d.checkGlyph(g, cx, cy, color)
	}
}

func (d *joinDialog) drawDiagnoseTab(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	s := d.diagSummary
	sc := l.diagSummaryCard
	d.drawCard(g, sc)

	if s == nil {
		d.statusDot(g, sc.X+d.dip(20), sc.Y+sc.H/2, colInfo)
		msg := "正在执行连接与 443 端口诊断，请稍候…"
		if !d.diagnosing {
			msg = "点击「重新诊断」开始检测服务器连通性、本机 443 占用、Hosts 与证书"
		}
		g.textRect(d.fitText(g, fs.section, joinText(msg), sc.W-d.dip(54)), fs.section, colText,
			rectF{sc.X + d.dip(38), sc.Y, sc.W - d.dip(54), sc.H}, false)

		top := h - d.dip(footerHeight)
		g.line(l.sidebar.W, top, w, top, colDivider, d.scale)
		rerunLabel := "重新诊断"
		if d.diagnosing {
			rerunLabel = "诊断中…"
		}
		d.drawButton(g, fs, l.diagRerun, joinText(rerunLabel), btnPrimary, d.busy(), d.hover[targetDiagRerun], d.pressBtn == targetDiagRerun)
		d.drawButton(g, fs, l.diagReport, joinText("打开报告"), btnGhost, true, 0, false)
		d.drawButton(g, fs, l.diagFix, joinText("无需自动修复"), btnSecondary, true, 0, false)
		return
	}

	headColor := uint32(colOk)
	if s.CheckFails > 0 {
		headColor = colError
	} else if s.CheckWarns > 0 {
		headColor = colWarn
	}
	d.statusDot(g, sc.X+d.dip(20), sc.Y+d.dip(23), headColor)

	// 右侧统计胶囊：失败 / 注意 / 正常
	chipX := sc.X + sc.W - d.dip(16)
	type badge struct {
		label string
		color uint32
	}
	badges := []badge{
		{joinTextf("正常 %d", s.CheckOKs), colOk},
		{joinTextf("注意 %d", s.CheckWarns), colWarn},
		{joinTextf("失败 %d", s.CheckFails), colError},
	}
	for _, b := range badges {
		bw := g.measure(b.label, fs.small).W + d.dip(16)
		chipX -= bw
		chipRect := rectF{chipX, sc.Y + d.dip(13), bw, d.dip(22)}
		g.fillRound(chipRect, d.dip(11), withAlpha(b.color, 32))
		g.textRect(b.label, fs.small, b.color, chipRect, true)
		chipX -= d.dip(6)
	}

	headW := chipX - (sc.X + d.dip(36))
	g.textRect(d.fitText(g, fs.section, joinText(s.SummaryHeadline()), headW), fs.section, colText,
		rectF{sc.X + d.dip(36), sc.Y + d.dip(13), headW, d.dip(22)}, false)

	modeLabel := "本地模式"
	if s.Mode == connModeLAN {
		modeLabel = "局域网模式"
	}
	subText := fmt.Sprintf("%s · %s: %s · %s: %s", joinText(modeLabel), joinText("目标服务器"), s.ServerAddr, joinText("报告"), diagnoseReportName)
	if s.ServerAddr == "" {
		subText = fmt.Sprintf("%s · %s · %s: %s", joinText(modeLabel), joinText("未填写局域网服务器地址（仅检测本机客户端环境）"), joinText("报告"), diagnoseReportName)
	}
	subColor := uint32(colTextMuted)
	if d.gameRunning() && s.FixPlan.Count() > 0 {
		subText = gameInUseHint()
	} else if d.fixStatus != "" {
		subText = joinText(d.fixStatus)
		if d.fixStatusErr {
			subColor = colError
		} else {
			subColor = mixColor(colText, colInfo, 0.45)
		}
	}
	g.textRect(d.fitText(g, fs.small, subText, sc.W-d.dip(52)), fs.small, subColor,
		rectF{sc.X + d.dip(36), sc.Y + d.dip(39), sc.W - d.dip(52), d.dip(20)}, false)

	// 分项检查列表（2 行换行，确保 443 占用进程名、PID 和杀进程命令完整显示）
	maxRows := len(l.diagRows)
	if len(s.Checks) < maxRows {
		maxRows = len(s.Checks)
	}
	for i := 0; i < maxRows; i++ {
		chk := s.Checks[i]
		r := l.diagRows[i]
		accent := diagLevelColor(chk.Level)
		d.drawCard(g, r)
		g.fillRound(rectF{r.X, r.Y + d.dip(6), d.dip(3), r.H - d.dip(12)}, d.dip(1.5), accent)
		d.drawDiagIcon(g, r.X+d.dip(22), r.Y+r.H/2, chk.Level)

		textX := r.X + d.dip(40)
		titleW := d.dip(116)
		detailX := textX + titleW + d.dip(8)
		rightBound := r.X + r.W - d.dip(14)

		if chk.Fixable {
			pillText := joinText("可修复")
			pw := g.measure(pillText, fs.small).W + d.dip(14)
			pill := rectF{rightBound - pw, r.Y + (r.H-d.dip(20))/2, pw, d.dip(20)}
			g.fillRound(pill, d.dip(4), withAlpha(colAccent, 32))
			g.textRect(pillText, fs.small, colAccent, pill, true)
			rightBound = pill.X - d.dip(10)
		}

		g.textRect(d.fitText(g, fs.section, joinText(chk.Title), titleW), fs.section, colText,
			rectF{textX, r.Y, titleW, r.H}, false)
		detailW := rightBound - detailX
		if detailW > d.dip(20) {
			detailColor := uint32(colTextMuted)
			if chk.Level == "fail" {
				detailColor = mixColor(colText, colError, 0.35)
			}
			lines := wrapByWidth(g, fs.small, joinText(chk.Detail), detailW, 2)
			lineH := d.dip(17)
			ly := r.Y + (r.H-float32(len(lines))*lineH)/2
			for li, line := range lines {
				g.textRect(line, fs.small, detailColor,
					rectF{detailX, ly + float32(li)*lineH, detailW, lineH}, false)
			}
		}
	}

	top := h - d.dip(footerHeight)
	g.line(l.sidebar.W, top, w, top, colDivider, d.scale)

	disabled := d.busy()
	rerunLabel := "重新诊断"
	if d.diagnosing {
		rerunLabel = "诊断中…"
	}
	fixCount := s.FixPlan.Count()
	fixLabel := "无需自动修复"
	if d.fixing {
		fixLabel = joinText("正在修复…")
	} else if fixCount > 0 {
		fixLabel = joinTextf("一键修复（%d 项）", fixCount)
	} else {
		fixLabel = joinText(fixLabel)
	}
	rerunLabel = joinText(rerunLabel)
	reportDisabled := disabled || s.ReportPath == ""
	fixDisabled := !d.targetEnabled(targetDiagFix)

	d.drawButton(g, fs, l.diagRerun, rerunLabel, btnGhost, disabled, d.hover[targetDiagRerun], d.pressBtn == targetDiagRerun)
	d.drawButton(g, fs, l.diagReport, joinText("打开报告"), btnGhost, reportDisabled, d.hover[targetDiagReport], d.pressBtn == targetDiagReport)
	d.drawButton(g, fs, l.diagFix, fixLabel, btnPrimary, fixDisabled, d.hover[targetDiagFix], d.pressBtn == targetDiagFix)
}

// drawRestoreTab 画「还原官方配置」页：一键撤销本地服对 Hosts 与根证书的改动。
func (d *joinDialog) drawRestoreTab(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	// 卡片 0：标题说明
	c0 := l.restoreCards[0]
	d.drawCard(g, c0)
	g.fillRound(rectF{c0.X, c0.Y + d.dip(10), d.dip(3), c0.H - d.dip(20)}, d.dip(1.5), colAccent)
	padX := c0.X + d.dip(18)
	innerW := c0.W - d.dip(34)
	g.textRect(d.fitText(g, fs.section, joinText("一键还原官方配置"), innerW), fs.section, colText,
		rectF{padX, c0.Y + d.dip(14), innerW, d.dip(22)}, false)
	g.textRect(d.fitText(g, fs.small, joinText("撤销本地联机对系统 Hosts 与根证书的写入，立即恢复连接官方服务器。"), innerW),
		fs.small, colTextMuted, rectF{padX, c0.Y + d.dip(42), innerW, d.dip(20)}, false)

	// 卡片 1：还原范围说明
	c1 := l.restoreCards[1]
	d.drawCard(g, c1)
	g.fillRound(rectF{c1.X, c1.Y + d.dip(10), d.dip(3), c1.H - d.dip(20)}, d.dip(1.5), colInfo)
	g.textRect(d.fitText(g, fs.section, joinText("还原范围说明"), innerW), fs.section, colText,
		rectF{padX, c1.Y + d.dip(14), innerW, d.dip(22)}, false)
	bullets := []string{
		"1. 系统 Hosts：备份后删除由本工具写入的 api.rf4game.ru / api.rf4game.com 本地映射（需要管理员权限）。",
		"2. 本地 HTTPS 根证书：从当前用户与本机「受信任的根证书颁发机构」移除本服及本地代理签名证书。",
		"3. 客户端安全保留：不删除游戏本体目录与 .rf4-local / .rf4-mod 模组备份，还原后可随时再连回私服。",
	}
	py := c1.Y + d.dip(44)
	lineH := d.dip(19)
	for _, b := range bullets {
		for _, line := range wrapByWidth(g, fs.small, joinText(b), innerW, 2) {
			if py >= c1.Y+c1.H-d.dip(10) {
				break
			}
			g.textRect(line, fs.small, colTextMuted, rectF{padX, py, innerW, lineH}, false)
			py += lineH
		}
		py += d.dip(4)
	}

	// 卡片 2：当前执行状态与结果
	c2 := l.restoreCards[2]
	d.drawCard(g, c2)
	statusCol := uint32(colTextMuted)
	statusTitle := "执行状态"
	statusLines := []string{"点击右下角「一键还原官方配置」开始还原；如需修改系统 Hosts，Windows 会弹出 UAC 授权提示。"}
	switch {
	case d.restoring:
		statusCol = colInfo
		statusTitle = "正在还原…"
		statusLines = []string{"正在清理 Hosts 映射并卸载本地服务端根证书，请在系统提权弹窗中点击允许…"}
	case d.gameRunning():
		statusCol, statusLines = colWarn, []string{gameInUseHint()}
	case d.busy():
		statusLines = []string{waitForTaskHint()}
	case d.lastRestoreErr != "":
		statusCol = colError
		statusTitle = "还原未完成"
		statusLines = []string{d.lastRestoreErr}
	case len(d.lastRestoreSummary) > 0:
		statusCol = colOk
		statusTitle = "还原完成"
		var parts []string
		for _, item := range d.lastRestoreSummary {
			parts = append(parts, joinText(item))
		}
		sep := "；"
		if d.lang != joini18n.Default {
			sep = "; "
		}
		statusLines = []string{strings.Join(parts, sep)}
	}
	g.fillRound(rectF{c2.X, c2.Y + d.dip(10), d.dip(3), c2.H - d.dip(20)}, d.dip(1.5), statusCol)
	g.textRect(d.fitText(g, fs.section, joinText(statusTitle), innerW), fs.section, colText,
		rectF{padX, c2.Y + d.dip(14), innerW, d.dip(22)}, false)
	ry := c2.Y + d.dip(44)
	bodyColor := mixColor(colText, statusCol, 0.35)
	for _, p := range statusLines {
		for _, line := range wrapByWidth(g, fs.small, joinText(p), innerW, 3) {
			if ry >= c2.Y+c2.H-d.dip(10) {
				break
			}
			g.textRect(line, fs.small, bodyColor, rectF{padX, ry, innerW, lineH}, false)
			ry += lineH
		}
	}

	// 页脚
	top := h - d.dip(footerHeight)
	g.line(l.sidebar.W, top, w, top, colDivider, d.scale)
	d.drawButton(g, fs, l.restoreToDiag, joinText("前往连接诊断"), btnGhost, d.busy(),
		d.hover[targetTabDiagnose], d.pressBtn == targetTabDiagnose)
	d.drawButton(g, fs, l.restoreGoLaunch, joinText("返回启动台"), btnSecondary, false,
		d.hover[targetAccountGoLaunch], d.pressBtn == targetAccountGoLaunch)
	btnLabel := "一键还原官方配置"
	if d.restoring {
		btnLabel = "正在还原…"
	}
	d.drawButton(g, fs, l.restoreActionBtn, joinText(btnLabel), btnPrimary, !d.targetEnabled(targetRestore),
		d.hover[targetRestore], d.pressBtn == targetRestore)
}

// drawThemeTab 画「主题设置」页：6 套内置主题方案 + 8 组精选强调色 + 系统调色板 + 实时预览。
func (d *joinDialog) drawThemeTab(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	// 卡片 0：主题方案 2×3 网格
	hc := l.themeHeaderCard
	d.drawCard(g, hc)
	padX := hc.X + d.dip(18)
	innerW := hc.W - d.dip(36)

	curTheme := themeByID(d.themeID)
	badgeText := fmt.Sprintf("%s · %s", joinText(curTheme.Name), formatHexColor(colAccent))
	bw := g.measure(badgeText, fs.small).W + d.dip(18)
	badgeRect := rectF{hc.X + hc.W - d.dip(18) - bw, hc.Y + d.dip(14), bw, d.dip(22)}
	g.fillRound(badgeRect, d.dip(11), withAlpha(colAccent, 30))
	g.textRect(badgeText, fs.small, colAccent, badgeRect, true)

	titleW := badgeRect.X - d.dip(12) - padX
	g.textRect(d.fitText(g, fs.section, joinText("主题配色方案"), titleW), fs.section, colText,
		rectF{padX, hc.Y + d.dip(14), titleW, d.dip(22)}, false)

	for i := 0; i < len(builtinThemes) && i < len(l.themePresets); i++ {
		th := builtinThemes[i]
		r := l.themePresets[i]
		target := targetThemePreset0 + i
		hover := d.hover[target]
		selected := normalizeThemeID(d.themeID) == th.ID

		cardFill := colInputBg
		if selected {
			cardFill = mixColor(colInputBg, colAccent, 0.08)
		} else if hover > 0.01 {
			cardFill = mixColor(colInputBg, colHoverBase, 0.04*hover)
		}
		cardBorder := colCardBorder
		borderW := d.scale
		if selected {
			cardBorder = colAccent
			borderW = d.dip(1.5)
		} else if hover > 0.01 {
			cardBorder = mixColor(colCardBorder, colTextMuted, 0.45*hover)
		}
		g.fillRound(r, d.dip(8), cardFill)
		g.strokeRound(rectF{r.X + d.scale/2, r.Y + d.scale/2, r.W - d.scale, r.H - d.scale},
			d.dip(8), cardBorder, borderW)

		// 左侧缩略界面预览图（侧边栏 + 顶栏 + 主卡 + 强调色点）
		thumb := rectF{r.X + d.dip(12), r.Y + d.dip(14), d.dip(84), r.H - d.dip(28)}
		g.fillRound(thumb, d.dip(5), th.BgTop)
		g.fillRect(rectF{thumb.X + d.dip(2), thumb.Y + d.dip(2), d.dip(22), thumb.H - d.dip(4)}, th.SidebarBg)
		g.fillRect(rectF{thumb.X + d.dip(24), thumb.Y + d.dip(2), thumb.W - d.dip(26), d.dip(10)}, th.TopBarBg)
		g.fillRound(rectF{thumb.X + d.dip(28), thumb.Y + d.dip(16), thumb.W - d.dip(34), thumb.H - d.dip(32)}, d.dip(3), th.CardBg)
		g.fillRound(rectF{thumb.X + d.dip(28), thumb.Y + thumb.H - d.dip(12), d.dip(26), d.dip(7)}, d.dip(3.5), th.Accent)
		g.strokeRound(thumb, d.dip(5), th.CardBorder, d.scale)

		tx := thumb.X + thumb.W + d.dip(12)
		tw := r.X + r.W - d.dip(12) - tx
		if selected {
			dotR := d.dip(8)
			cx := r.X + r.W - d.dip(18)
			cy := r.Y + d.dip(22)
			g.fillRound(rectF{cx - dotR, cy - dotR, dotR * 2, dotR * 2}, dotR, colAccent)
			d.checkGlyph(g, cx, cy, colOnAccent)
			tw -= d.dip(22)
		}
		g.textRect(d.fitText(g, fs.section, joinText(th.Name), tw), fs.section, colText,
			rectF{tx, r.Y + d.dip(18), tw, d.dip(20)}, false)
		g.textRect(d.fitText(g, fs.small, joinText(th.Desc), tw), fs.small, colTextMuted,
			rectF{tx, r.Y + d.dip(44), tw, d.dip(18)}, false)

		// 底部三枚配色圆点（背景 / 卡片 / 强调）
		for ci, c := range []uint32{th.SidebarBg, th.CardBg, th.Accent} {
			dr := d.dip(5)
			dx := tx + float32(ci)*d.dip(14)
			dy := r.Y + r.H - d.dip(20)
			g.fillRound(rectF{dx, dy, dr * 2, dr * 2}, dr, c)
			g.strokeRound(rectF{dx, dy, dr * 2, dr * 2}, dr, colCardBorder, d.scale)
		}
	}

	// 卡片 1：自定义强调色
	ac := l.themeAccentCard
	d.drawCard(g, ac)
	g.fillRound(rectF{ac.X, ac.Y + d.dip(10), d.dip(3), ac.H - d.dip(20)}, d.dip(1.5), colAccent)
	g.textRect(d.fitText(g, fs.section, joinText("自定义强调色"), innerW), fs.section, colText,
		rectF{padX, ac.Y + d.dip(14), innerW, d.dip(22)}, false)
	g.textRect(d.fitText(g, fs.small, joinText("点击预设色块或打开系统调色板，实时定制按钮、焦点边框与高亮强调色，并自动保存到配置。"), innerW),
		fs.small, colTextMuted, rectF{padX, ac.Y + d.dip(40), innerW, d.dip(18)}, false)

	activeHex := formatHexColor(colAccent)
	for i := 0; i < len(accentSwatches) && i < len(l.accentSwatches); i++ {
		sw := accentSwatches[i]
		r := l.accentSwatches[i]
		target := targetAccentSwatch0 + i
		hover := d.hover[target]
		selected := strings.EqualFold(activeHex, sw.Hex)
		if selected || hover > 0.01 {
			ringCol := colTextMuted
			if selected {
				ringCol = colText
			} else {
				ringCol = withAlpha(colText, uint8(160*hover))
			}
			g.strokeRound(rectF{r.X - d.dip(3), r.Y - d.dip(3), r.W + d.dip(6), r.H + d.dip(6)},
				d.dip(9), ringCol, d.dip(1.6))
		}
		g.fillRound(r, d.dip(7), sw.ARGB)
		if selected {
			d.checkGlyph(g, r.X+r.W/2, r.Y+r.H/2, contrastOnColor(sw.ARGB))
		}
	}

	// 色块与「自定义取色…」之间的当前色值预览胶囊
	swEnd := l.accentSwatches[len(l.accentSwatches)-1].X + l.accentSwatches[len(l.accentSwatches)-1].W
	hexZoneW := l.accentCustomBtn.X - d.dip(12) - (swEnd + d.dip(16))
	if hexZoneW > d.dip(90) {
		pillText := joinText("当前") + " · " + activeHex
		pw := g.measure(pillText, fs.small).W + d.dip(24)
		if pw > hexZoneW {
			pw = hexZoneW
		}
		pr := rectF{l.accentCustomBtn.X - d.dip(12) - pw, l.accentCustomBtn.Y + d.dip(5), pw, d.dip(28)}
		g.fillRound(pr, d.dip(14), colInputBg)
		g.strokeRound(pr, d.dip(14), colCardBorder, d.scale)
		dot := d.dip(10)
		g.fillRound(rectF{pr.X + d.dip(8), pr.Y + (pr.H-dot)/2, dot, dot}, dot/2, colAccent)
		g.textRect(d.fitText(g, fs.small, pillText, pr.W-d.dip(24)), fs.small, colText,
			rectF{pr.X + d.dip(22), pr.Y, pr.W - d.dip(26), pr.H}, false)
	}
	d.drawButton(g, fs, l.accentCustomBtn, joinText("自定义取色…"), btnSecondary, false,
		d.hover[targetAccentCustom], d.pressBtn == targetAccentCustom)

	// 卡片 2：实时配色预览
	pc := l.themePreviewCard
	d.drawCard(g, pc)
	g.fillRound(rectF{pc.X, pc.Y + d.dip(10), d.dip(3), pc.H - d.dip(20)}, d.dip(1.5), colInfo)
	g.textRect(d.fitText(g, fs.section, joinText("实时配色预览"), innerW), fs.section, colText,
		rectF{padX, pc.Y + d.dip(14), innerW, d.dip(22)}, false)
	g.textRect(d.fitText(g, fs.small, joinText("下方展示当前配色下的按钮、输入框焦点、状态标签与正文对比效果："), innerW),
		fs.small, colTextMuted, rectF{padX, pc.Y + d.dip(40), innerW, d.dip(18)}, false)

	rowY := pc.Y + d.dip(72)
	rowH := d.dip(40)
	// 1. 聚焦输入框样例
	inputBox := rectF{padX, rowY, d.dip(230), rowH}
	g.fillRound(inputBox, d.dip(6), colInputBg)
	g.strokeRound(inputBox, d.dip(6), colAccent, d.dip(1.5))
	g.line(inputBox.X+d.dip(7), inputBox.Y+inputBox.H-d.dip(1), inputBox.X+inputBox.W-d.dip(7), inputBox.Y+inputBox.H-d.dip(1), colAccent, d.dip(2))
	g.textRect("127.0.0.1:443", fs.body, colText, rectF{inputBox.X + d.dip(12), inputBox.Y, inputBox.W - d.dip(24), inputBox.H}, false)

	// 2. 主按钮与次按钮样例
	priBox := rectF{inputBox.X + inputBox.W + d.dip(14), rowY + d.dip(1), d.dip(132), rowH - d.dip(2)}
	d.drawButton(g, fs, priBox, joinText("主按钮效果"), btnPrimary, false, 0, false)
	secBox := rectF{priBox.X + priBox.W + d.dip(12), rowY + d.dip(1), d.dip(132), rowH - d.dip(2)}
	d.drawButton(g, fs, secBox, joinText("次按钮效果"), btnSecondary, false, 0, false)

	// 3. 语义胶囊样例 + 主题自适应品牌徽标预览
	logoSize := d.dip(38)
	logoBox := rectF{pc.X + pc.W - d.dip(18) - logoSize, rowY + (rowH-logoSize)/2, logoSize, logoSize}
	px := secBox.X + secBox.W + d.dip(14)
	for _, pill := range []struct {
		lbl string
		col uint32
	}{
		{joinText("正常"), colOk},
		{joinText("注意"), colWarn},
		{joinText("失败"), colError},
	} {
		pw := g.measure(pill.lbl, fs.small).W + d.dip(22)
		if px+pw > logoBox.X-d.dip(10) {
			break
		}
		pr := rectF{px, rowY + d.dip(8), pw, d.dip(24)}
		g.fillRound(pr, d.dip(12), withAlpha(pill.col, 30))
		g.textRect(pill.lbl, fs.small, pill.col, pr, true)
		px += pw + d.dip(10)
	}
	d.drawBrandMark(g, logoBox)

	// 页脚
	top := h - d.dip(footerHeight)
	g.line(l.sidebar.W, top, w, top, colDivider, d.scale)
	d.drawButton(g, fs, l.themeResetBtn, joinText("恢复默认配色"), btnGhost, false,
		d.hover[targetThemeReset], d.pressBtn == targetThemeReset)
	d.drawButton(g, fs, l.themeGoLaunch, joinText("返回启动台"), btnPrimary, false,
		d.hover[targetAccountGoLaunch], d.pressBtn == targetAccountGoLaunch)
}

// drawAccountTab 画「账号与说明」页：按真实网关认证业务逻辑讲清楚三种账号边界。
func (d *joinDialog) drawAccountTab(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	var sum serverConfigSummary
	if d.server != nil {
		sum = d.server.ConfigSummary()
	}

	drawInfoCard := func(r rectF, accent uint32, title string, paragraphs []string, bodyTone uint32) {
		d.drawCard(g, r)
		g.fillRound(rectF{r.X, r.Y + d.dip(10), d.dip(3), r.H - d.dip(20)}, d.dip(1.5), accent)
		padX := r.X + d.dip(18)
		innerW := r.W - d.dip(32)
		g.textRect(d.fitText(g, fs.section, joinText(title), innerW), fs.section, colText,
			rectF{padX, r.Y + d.dip(12), innerW, d.dip(20)}, false)
		py := r.Y + d.dip(38)
		lineH := d.dip(19)
		for _, p := range paragraphs {
			if py >= r.Y+r.H-d.dip(10) {
				break
			}
			for _, line := range wrapByWidth(g, fs.small, joinText(p), innerW, 3) {
				if py >= r.Y+r.H-d.dip(10) {
					break
				}
				g.textRect(line, fs.small, bodyTone, rectF{padX, py, innerW, lineH}, false)
				py += lineH
			}
			py += d.dip(3)
		}
	}

	regStatus := "当前默认关闭自助注册（gateway.player_register_enabled: false），需由管理员创建"
	if sum.Loaded && sum.PlayerRegisterEnabled {
		regStatus = "本机已开启个人中心自助注册（gateway.player_register_enabled: true），也可在 /portal/ 注册"
	}
	drawInfoCard(l.accountCards[0], colAccent, "一、玩家游戏账号（推荐 · 每账号独立存档）", []string{
		"1. 玩家账号存放在服务端数据库 gw_account 表，由服主/管理员在管理后台「玩家账号」页创建与重置密码。",
		"2. " + joinText(regStatus) + joinText("；玩家账号仅用于登录游戏与个人中心，不具备管理后台权限。"),
	}, colTextMuted)

	cfgAcctText := "1. 服务端网关在未命中 gw_account 时，会回退校验 config.yaml 的 gateway.login_account 与 gateway.login_password。"
	cfgAcctSub := "2. 模板默认值为 player / player123（按来源 IP 分配或复用存档 UID）；请勿在公网/多人环境沿用弱口令。"
	if sum.Loaded {
		if sum.LoginAccount == "" || !sum.HasLoginPassword {
			cfgAcctText = "1. 本机 config.yaml 未配置 gateway.login_account / login_password（已禁用配置单账号回退）。"
			cfgAcctSub = "2. 请直接由管理员在管理后台「玩家账号」页创建游戏账号后登录。"
		} else if sum.HasDefaultLoginPass {
			cfgAcctText = joinTextf("1. 本机 config.yaml 当前配置单账号：%s，密码仍为默认 player123（来自 gateway.login_password）。", sum.LoginAccount)
		} else {
			cfgAcctText = joinTextf("1. 本机 config.yaml 当前配置单账号：%s，密码已自定义（以本机 config.yaml 为准）。", sum.LoginAccount)
		}
	}
	drawInfoCard(l.accountCards[1], colInfo, "二、配置单账号（本机 config.yaml 兼容回退）", []string{
		cfgAcctText,
		cfgAcctSub,
	}, colTextMuted)

	adminName := "admin"
	adminURL := defaultAdminURL
	if sum.AdminUsername != "" {
		adminName = sum.AdminUsername
	}
	if sum.AdminURL != "" {
		adminURL = sum.AdminURL
	}
	drawInfoCard(l.accountCards[2], colWarn, "三、重要区分：管理后台账号不能直接登录游戏", []string{
		joinTextf("1. 管理后台账号（%s，密码见 config.yaml 的 admin.password）保存在 admin_user 表，仅用于登录管理后台（%s 或控制中心 /admin/）。", adminName, adminURL),
		"2. 游戏登录接口 /api/join-login 不会验证 admin_user 表；用管理后台账号直接登录游戏会提示账号或密码错误。",
	}, mixColor(colText, colWarn, 0.28))

	logLoc := logPath
	if logLoc == "" {
		logLoc = filepath.Join(exeDir(), logFileName)
	}
	card4Accent := uint32(colAccent)
	card4Title := "四、开源声明与排障日志"
	card4Second := joinTextf("启动器日志：%s", logLoc)
	card4Tone := uint32(colTextMuted)
	drawInfoCard(l.accountCards[3], card4Accent, card4Title, []string{
		openSourceNotice,
		card4Second,
	}, card4Tone)

	top := h - d.dip(footerHeight)
	g.line(l.sidebar.W, top, w, top, colDivider, d.scale)
	d.drawButton(g, fs, l.accountAdmin, joinText("打开管理后台"), btnSecondary, d.server == nil, d.hover[targetAccountAdmin], d.pressBtn == targetAccountAdmin)
	d.drawButton(g, fs, l.accountGoLaunch, joinText("返回启动台"), btnPrimary, false, d.hover[targetAccountGoLaunch], d.pressBtn == targetAccountGoLaunch)
}

// drawFieldLabels 画四个字段标签；服务器被启动参数锁定时追加说明 chip。
func (d *joinDialog) drawFieldLabels(g *gfx, fs *fontSet, l dialogLayout) {
	serverLabel := joinText("服务器地址")
	g.textRect(serverLabel, fs.label, colTextMuted, l.serverLabel, false)
	if d.serverLocked {
		x := l.serverLabel.X + g.measure(serverLabel, fs.label).W + d.dip(8)
		text := joinText("由启动参数锁定")
		chip := rectF{x, l.serverLabel.Y - d.dip(2), g.measure(text, fs.small).W + d.dip(16), d.dip(20)}
		g.fillRound(chip, d.dip(4), colChipBg)
		g.textRect(text, fs.small, colTextMuted, chip, true)
	}
	g.textRect(joinText("账号"), fs.label, colTextMuted, l.accountLabel, false)
	g.textRect(joinText("密码"), fs.label, colTextMuted, l.passwordLabel, false)
	g.textRect(joinText("游戏根目录"), fs.label, colTextMuted, l.gameLabel, false)
}

func (d *joinDialog) drawModeSwitch(g *gfx, fs *fontSet, l dialogLayout) {
	r := l.modeSwitch
	g.fillRound(r, d.dip(5), colInputBg)
	g.strokeRound(rectF{r.X + d.scale/2, r.Y + d.scale/2, r.W - d.scale, r.H - d.scale},
		d.dip(5), colFieldBorder, d.scale)

	items := [2]struct {
		mode   int
		target int
		label  string
		rect   rectF
	}{
		{connModeLocal, targetModeLocal, joinText("本地"), l.modeLocal},
		{connModeLAN, targetModeLAN, joinText("局域网"), l.modeLAN},
	}
	locked := d.busy() || d.serverLocked
	for _, it := range items {
		seg := it.rect.inset(d.dip(2))
		active := d.connMode == it.mode
		hover := d.hover[it.target]
		if active {
			fill := withAlpha(colAccent, 42)
			border := withAlpha(colAccent, 120)
			textCol := uint32(colAccent)
			if locked {
				fill = withAlpha(colTextMuted, 32)
				border = colFieldBorder
				textCol = colDisabledText
			}
			g.fillRound(seg, d.dip(4), fill)
			g.strokeRound(seg, d.dip(4), border, d.scale)
			g.textRect(it.label, fs.badge, textCol, seg, true)
		} else {
			if !locked && hover > 0.01 {
				g.fillRound(seg, d.dip(4), withAlpha(colHoverBase, uint8(14*hover)))
			}
			textCol := mixColor(colTextMuted, colText, hover)
			if locked {
				textCol = colDisabledText
			}
			g.textRect(it.label, fs.small, textCol, seg, true)
		}
	}
}

// noteState 决定提示槽位的内容：错误 > 成功/信息 > 初始化中 > 常驻说明。
func (d *joinDialog) noteState() (text string, color uint32, panel bool) {
	switch {
	case d.migrateBusy || d.backupBusy:
		return joinText(d.migrateInfo), colInfo, true
	case d.errText != "":
		return joinText(d.errText), colError, true
	case d.infoText != "":
		col := uint32(colInfo)
		for _, prefix := range []string{
			"已自动识别游戏目录",
			"已选择并保存",
			"登录成功",
			"已载入有效期内的本地登录缓存",
			"已保存",
		} {
			if strings.HasPrefix(d.infoText, prefix) {
				col = colOk
				break
			}
		}
		return joinText(d.infoText), col, true
	case d.initPending:
		return joinText("正在获取服务器配置并检查本地登录缓存…"), colTextMuted, false
	}
	if strings.EqualFold(strings.TrimSpace(d.fields[targetAccount].value()), "admin") {
		return joinText("提示：admin 为管理后台账号，登录游戏请使用玩家账号或默认 player"), colWarn, true
	}
	if rawSrv := strings.TrimSpace(d.fields[targetServer].value()); rawSrv != "" {
		if host, port, _, err := normalizeServerInput(rawSrv, joinInputPort()); err == nil {
			if issue := addressProblem(host); issue != "" {
				return joinText(issue), colWarn, true
			}
			if port != 443 {
				note := joinTextf("自定义端口 %d：启动游戏时将自动启用本机 443 代理转发；密码不落盘。", port)
				if d.connMode == connModeLAN {
					note += " " + joinText(lanUsageDisclaimer)
				}
				return note, colInfo, false
			}
		}
	}
	if d.connMode == connModeLAN {
		note := joinText("局域网模式无需启动本机服务：填房主 IP（支持 192.168.x / 26.x / 100.64.x 及 :26 等端口）；密码不落盘。")
		return strings.Replace(note, ":26", fmt.Sprintf(":%d", joinInputPort()), 1) + " " + joinText(lanUsageDisclaimer), colTextMuted, false
	}
	return joinText("本地模式直连本机服务端（127.0.0.1）；密码只用于本次登录，不落盘。"), colTextMuted, false
}

func (d *joinDialog) drawNote(g *gfx, fs *fontSet, r rectF) {
	text, color, panel := d.noteState()
	if text == "" {
		return
	}
	lineH := d.dip(18.5)
	if panel {
		textW := r.W - d.dip(26)
		lines := d.wrapNote(g, fs.small, text, textW)
		lineH = min(lineH, (r.H-d.dip(6))/float32(max(1, len(lines))))
		panelH := float32(len(lines))*lineH + d.dip(22)
		if panelH < d.dip(46) {
			panelH = d.dip(46)
		}
		if panelH > r.H {
			panelH = r.H
		}
		box := rectF{r.X, r.Y + d.dip(2), r.W, panelH}
		g.fillRound(box, d.dip(6), withAlpha(color, 20))
		g.strokeRound(rectF{box.X + d.scale/2, box.Y + d.scale/2, box.W - d.scale, box.H - d.scale},
			d.dip(6), withAlpha(color, 72), d.scale)
		g.fillRound(rectF{box.X, box.Y + d.dip(7), d.dip(3), box.H - d.dip(14)}, d.dip(1.5), color)
		textX := box.X + d.dip(16)
		y := box.Y + (box.H-float32(len(lines))*lineH)/2
		textColor := mixColor(colText, color, 0.45)
		for i, line := range lines {
			g.textRect(line, fs.small, textColor,
				rectF{textX, y + float32(i)*lineH, box.X + box.W - textX - d.dip(10), lineH}, false)
		}
		return
	}
	lines := d.wrapNote(g, fs.small, text, r.W-d.dip(6))
	lineH = min(lineH, (r.H-d.dip(6))/float32(max(1, len(lines))))
	y := r.Y + d.dip(6)
	for i, line := range lines {
		g.textRect(line, fs.small, color,
			rectF{r.X, y + float32(i)*lineH, r.W, lineH}, false)
	}
}

// wrapNote 缓存换行结果：悬停动画期间窗口每秒重绘数十次，逐字测量会白烧 CPU。
func (d *joinDialog) wrapNote(g *gfx, font uintptr, text string, width float32) []string {
	if d.noteCacheLines != nil && d.noteCacheText == text && absf(d.noteCacheWidth-width) < 0.5 {
		return d.noteCacheLines
	}
	lines := wrapByWidth(g, font, text, width, 5)
	d.noteCacheText, d.noteCacheWidth, d.noteCacheLines = text, width, lines
	return lines
}

// drawOpenSourceBanner 在页脚上方展示开源声明与交流群/Discord 链接，支持完整换行不截断。
func (d *joinDialog) drawOpenSourceBanner(g *gfx, fs *fontSet, r rectF) {
	textColor := colTextMuted
	innerW := r.W
	lines := wrapByWidth(g, fs.small, joinText(openSourceNotice), innerW, 3)
	if len(lines) == 0 {
		return
	}
	lineH := d.dip(17)
	if float32(len(lines))*lineH > r.H-d.dip(6) {
		lineH = (r.H - d.dip(6)) / float32(len(lines))
	}
	y := r.Y + (r.H-float32(len(lines))*lineH)/2
	for i, line := range lines {
		g.textRect(line, fs.small, textColor,
			rectF{r.X, y + float32(i)*lineH, innerW, lineH}, false)
	}
}

// wrapByWidth 基于整行实测宽度换行，优先在空格、URL 前与标点处断行，超过 maxLines 时在末行补省略号。
func wrapByWidth(g *gfx, font uintptr, text string, width float32, maxLines int) []string {
	if text == "" {
		return nil
	}
	if width <= 0 || font == 0 {
		return []string{text}
	}
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		runes := []rune(para)
		if len(runes) == 0 {
			continue
		}
		start := 0
		for start < len(runes) {
			rest := string(runes[start:])
			if g.measure(rest, font).W <= width {
				lines = append(lines, strings.TrimRight(rest, " "))
				break
			}
			// 二分查找当前宽度下能容纳的最大前缀长度。
			lo, hi := start+1, len(runes)
			best := start + 1
			for lo <= hi {
				mid := lo + (hi-lo)/2
				if g.measure(string(runes[start:mid]), font).W <= width {
					best = mid
					lo = mid + 1
				} else {
					hi = mid - 1
				}
			}
			cut := best
			next := best
			// 尽量不在英文单词或 URL 中间硬切：向回寻找空格、http(s):// 起点或标点。
			if best < len(runes) {
				found := false
				// 1. 优先把跨行的 URL（http:// / https://）整体放到下一行，或在空格处断行。
				for k := best; k > start+1; k-- {
					if runes[k-1] == ' ' {
						if g.measure(string(runes[start:k-1]), font).W >= width*0.28 {
							cut = k - 1
							next = k
							found = true
							break
						}
					}
					if k < best && (strings.HasPrefix(string(runes[k:]), "https://") || strings.HasPrefix(string(runes[k:]), "http://")) {
						if g.measure(string(runes[start:k]), font).W >= width*0.25 {
							cut = k
							next = k
							found = true
							break
						}
					}
				}
				// 2. 次选中文/常用标点之后断行。
				if !found {
					for k := best; k > start+1; k-- {
						ch := runes[k-1]
						if ch == '、' || ch == '，' || ch == '；' || ch == '：' || ch == '。' || ch == ')' || ch == '）' {
							if g.measure(string(runes[start:k]), font).W >= width*0.3 {
								cut = k
								next = k
								found = true
								break
							}
						}
					}
				}
				// 3. 若当前行刚好切在斜杠或连字符附近（如超长路径），允许在其后断行。
				if !found {
					for k := best; k > start+1; k-- {
						ch := runes[k-1]
						if (ch == '/' || ch == '\\' || ch == '-') && !(ch == '/' && k >= 2 && runes[k-2] == '/') {
							if g.measure(string(runes[start:k]), font).W >= width*0.3 {
								cut = k
								next = k
								break
							}
						}
					}
				}
			}
			seg := strings.TrimRight(string(runes[start:cut]), " ")
			if seg != "" {
				lines = append(lines, seg)
			}
			for next < len(runes) && runes[next] == ' ' {
				next++
			}
			if next <= start {
				next = start + 1
			}
			start = next
		}
	}
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
		last := []rune(lines[maxLines-1])
		for len(last) > 1 && g.measure(string(last)+"…", font).W > width {
			last = last[:len(last)-1]
		}
		lines[maxLines-1] = string(last) + "…"
	}
	return lines
}

// drawCard 画一张带细边框的卡片，圆角 8（Win11 面板半径）。
func (d *joinDialog) drawCard(g *gfx, r rectF) {
	g.fillRound(r, d.dip(8), colCardBg)
	g.strokeRound(rectF{r.X + d.scale/2, r.Y + d.scale/2, r.W - d.scale, r.H - d.scale},
		d.dip(8), colCardBorder, d.scale)
}

type creditsGridLayout struct {
	cols      int
	rows      int
	cardW     float32
	cardH     float32
	gap       float32
	contentH  float32
	maxScroll float32
}

func (d *joinDialog) creditsList() []creditEntry {
	d.creditsMu.Lock()
	defer d.creditsMu.Unlock()
	if len(d.credits) > 0 {
		out := make([]creditEntry, len(d.credits))
		copy(out, d.credits)
		return out
	}
	out := make([]creditEntry, len(projectCredits))
	copy(out, projectCredits)
	return out
}

func (d *joinDialog) creditsGridMetrics(grid rectF, total int) creditsGridLayout {
	gap := d.dip(8)
	cardH := d.dip(48)
	if cardH <= 0 {
		cardH = 48
	}
	minCardW := d.dip(164)
	if minCardW <= 0 {
		minCardW = 164
	}
	innerW := grid.W - d.dip(12)
	if innerW < minCardW {
		innerW = grid.W
	}
	cols := int((innerW + gap) / (minCardW + gap))
	if cols < 1 {
		cols = 1
	}
	if cols > 4 {
		cols = 4
	}
	cardW := (innerW - float32(cols-1)*gap) / float32(cols)
	if cardW < d.dip(80) {
		cardW = d.dip(80)
	}
	rows := 0
	if total > 0 {
		rows = (total + cols - 1) / cols
	}
	var contentH float32
	if rows > 0 {
		contentH = float32(rows)*cardH + float32(rows-1)*gap
	}
	maxScroll := contentH - grid.H
	if maxScroll < 0 {
		maxScroll = 0
	}
	return creditsGridLayout{
		cols:      cols,
		rows:      rows,
		cardW:     cardW,
		cardH:     cardH,
		gap:       gap,
		contentH:  contentH,
		maxScroll: maxScroll,
	}
}

func (d *joinDialog) creditCardRect(grid rectF, m creditsGridLayout, idx int, scroll float32) rectF {
	if idx < 0 || m.cols <= 0 {
		return rectF{}
	}
	col := idx % m.cols
	row := idx / m.cols
	return rectF{
		X: grid.X + float32(col)*(m.cardW+m.gap),
		Y: grid.Y + float32(row)*(m.cardH+m.gap) - scroll,
		W: m.cardW,
		H: m.cardH,
	}
}

func (d *joinDialog) hitCreditCard(l dialogLayout, x, y float32) int {
	if !l.creditsGrid.contains(x, y) {
		return -1
	}
	entries := d.creditsList()
	m := d.creditsGridMetrics(l.creditsGrid, len(entries))
	scroll := d.creditsScroll
	if scroll < 0 {
		scroll = 0
	}
	if scroll > m.maxScroll {
		scroll = m.maxScroll
	}
	for i := range entries {
		r := d.creditCardRect(l.creditsGrid, m, i, scroll)
		if r.Y+r.H < l.creditsGrid.Y || r.Y > l.creditsGrid.Y+l.creditsGrid.H {
			continue
		}
		if r.contains(x, y) {
			return i
		}
	}
	return -1
}

func (d *joinDialog) scrollCreditsBy(delta float32) {
	entries := d.creditsList()
	l := d.currentLayout()
	m := d.creditsGridMetrics(l.creditsGrid, len(entries))
	next := d.creditsScroll + delta
	if next < 0 {
		next = 0
	}
	if next > m.maxScroll {
		next = m.maxScroll
	}
	if next == d.creditsScroll {
		return
	}
	d.creditsScroll = next
	if d.mouseX >= 0 && d.mouseY >= 0 {
		d.creditHoverIdx = d.hitCreditCard(l, d.mouseX, d.mouseY)
	}
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

func (d *joinDialog) ensureCreditsLoaded() {
	d.creditsMu.Lock()
	shouldSync := !d.creditsFetched && !d.creditsSyncing
	d.creditsMu.Unlock()
	if shouldSync {
		d.startCreditsSync(false)
	}
	d.startAvatarLoaders()
}

func (d *joinDialog) startCreditsSync(force bool) {
	d.creditsMu.Lock()
	if d.creditsSyncing {
		d.creditsMu.Unlock()
		return
	}
	if !force && d.creditsFetched {
		d.creditsMu.Unlock()
		return
	}
	d.creditsSyncing = true
	d.creditsMu.Unlock()
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}

	hwnd := d.hwnd
	cacheDir := runtimeCacheDir()
	go func() {
		res := fetchDynamicCredits(context.Background(), nil, cacheDir, projectCredits, nil)
		d.creditsMu.Lock()
		if len(res.Entries) > 0 {
			d.credits = res.Entries
		}
		d.creditsSource = res.Source
		d.creditsAdded = res.AddedCount
		d.creditsSyncing = false
		d.creditsFetched = true
		d.creditsMu.Unlock()
		if hwnd != 0 {
			procPostMessage.Call(hwnd, wmAppCreditsDone, 0, 0)
		}
	}()
}

func (d *joinDialog) startAvatarLoaders() {
	if d.hwnd == 0 {
		return
	}
	entries := d.creditsList()
	var todo []creditEntry
	d.creditsMu.Lock()
	if d.creditAvatars == nil {
		d.creditAvatars = make(map[string]*gdipMemBitmap)
	}
	if d.creditAvatarInFlight == nil {
		d.creditAvatarInFlight = make(map[string]bool)
	}
	for _, entry := range entries {
		key := strings.ToLower(strings.TrimSpace(entry.Login))
		if key == "" {
			continue
		}
		if d.creditAvatars[key] != nil || d.creditAvatarInFlight[key] {
			continue
		}
		d.creditAvatarInFlight[key] = true
		todo = append(todo, entry)
	}
	d.creditsMu.Unlock()
	if len(todo) == 0 {
		return
	}

	hwnd := d.hwnd
	cacheDir := runtimeCacheDir()
	go func(items []creditEntry) {
		ch := make(chan creditEntry, len(items))
		for _, item := range items {
			ch <- item
		}
		close(ch)

		client := newCreditsHTTPClient()
		workers := 4
		if len(items) < workers {
			workers = len(items)
		}
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for entry := range ch {
					key := strings.ToLower(strings.TrimSpace(entry.Login))
					pngBytes, err := loadOrFetchAvatarPNG(context.Background(), client, cacheDir, entry)
					var rgba *image.RGBA
					if err == nil && len(pngBytes) > 0 {
						if img, decErr := png.Decode(bytes.NewReader(pngBytes)); decErr == nil {
							rgba = circularRGBAFromImage(img, creditsAvatarSize)
						}
					}
					d.creditsMu.Lock()
					delete(d.creditAvatarInFlight, key)
					if rgba != nil {
						d.creditAvatarPending = append(d.creditAvatarPending, creditAvatarPayload{key: key, rgba: rgba})
					}
					d.creditsMu.Unlock()
					if rgba != nil && hwnd != 0 {
						procPostMessage.Call(hwnd, wmAppCreditsAvatar, 0, 0)
					}
				}
			}()
		}
		wg.Wait()
	}(todo)
}

func (d *joinDialog) flushPendingAvatars() {
	d.creditsMu.Lock()
	pending := d.creditAvatarPending
	d.creditAvatarPending = nil
	if d.creditAvatars == nil {
		d.creditAvatars = make(map[string]*gdipMemBitmap)
	}
	d.creditsMu.Unlock()

	for _, item := range pending {
		if item.rgba == nil {
			continue
		}
		bmp, err := newMemBitmapFromRGBA(item.rgba)
		if err != nil {
			continue
		}
		d.creditsMu.Lock()
		if prev := d.creditAvatars[item.key]; prev != nil {
			prev.dispose()
		}
		d.creditAvatars[item.key] = bmp
		d.creditsMu.Unlock()
	}
}

func (d *joinDialog) disposeCreditAvatars() {
	d.creditsMu.Lock()
	defer d.creditsMu.Unlock()
	for k, bmp := range d.creditAvatars {
		if bmp != nil {
			bmp.dispose()
		}
		delete(d.creditAvatars, k)
	}
	d.creditAvatarPending = nil
}

func (d *joinDialog) creditsStatusBadge() (string, uint32) {
	d.creditsMu.Lock()
	syncing := d.creditsSyncing
	source := d.creditsSource
	added := d.creditsAdded
	d.creditsMu.Unlock()

	if syncing {
		return joinText("正在同步最新名单…"), colInfo
	}
	switch source {
	case creditsSourceLive:
		if added > 0 {
			return joinTextf("已发现 %d 位新贡献者", added), colOk
		}
		return joinText("已实时同步"), colOk
	case creditsSourceMirror:
		if added > 0 {
			return joinTextf("已发现 %d 位新贡献者", added), colInfo
		}
		return joinText("镜像同步名单"), colInfo
	case creditsSourceCache:
		return joinText("本地缓存名单"), colTextMuted
	default:
		return joinText("离线内置名单"), colTextMuted
	}
}

// drawCreditsTab 画「贡献者名单」页：标题卡片 + 头像卡片网格（支持滚轮滚动与点击跳转 GitHub 主页）+ 致谢文案。
func (d *joinDialog) drawCreditsTab(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	// 标题卡片 + 同步状态标签 + 手动刷新按钮
	d.drawCard(g, l.creditsHeader)
	hx := l.creditsHeader.X + d.dip(20)
	fullW := l.creditsHeader.W - d.dip(40)
	pillW := d.dip(132)
	pillRect := rectF{l.creditsRefresh.X - pillW - d.dip(8), l.creditsHeader.Y + d.dip(15), pillW, d.dip(24)}
	titleW := pillRect.X - hx - d.dip(8)
	if titleW < d.dip(100) {
		titleW = d.dip(100)
	}
	g.textRect(d.fitText(g, fs.section, joinText("贡献者名单"), titleW), fs.section, colText,
		rectF{hx, l.creditsHeader.Y + d.dip(12), titleW, d.dip(22)}, false)

	statusText, statusColor := d.creditsStatusBadge()
	if pillRect.X >= hx+d.dip(100) {
		g.fillRound(pillRect, d.dip(12), withAlpha(statusColor, 26))
		g.strokeRound(pillRect, d.dip(12), withAlpha(statusColor, 90), d.scale)
		g.textRect(d.fitText(g, fs.small, statusText, pillRect.W-d.dip(12)), fs.small, statusColor, pillRect, true)
	}

	d.creditsMu.Lock()
	syncing := d.creditsSyncing
	d.creditsMu.Unlock()
	d.drawButton(g, fs, l.creditsRefresh, joinText("刷新名单"), btnSecondary, syncing,
		d.hover[targetCreditsRefresh], d.pressBtn == targetCreditsRefresh)

	g.textRect(d.fitText(g, fs.small, joinText(creditsSubtitle), fullW),
		fs.small, colTextMuted, rectF{hx, l.creditsHeader.Y + d.dip(44), fullW, d.dip(18)}, false)
	g.textRect(d.fitText(g, fs.small, joinText(creditsOrderNote), fullW),
		fs.small, colInfo, rectF{hx, l.creditsHeader.Y + d.dip(64), fullW, d.dip(18)}, false)

	// 可滚动头像卡片网格（GDI+ 裁剪防溢出）
	entries := d.creditsList()
	grid := l.creditsGrid
	m := d.creditsGridMetrics(grid, len(entries))
	if d.creditsScroll > m.maxScroll {
		d.creditsScroll = m.maxScroll
	}
	if d.creditsScroll < 0 {
		d.creditsScroll = 0
	}

	g.setClip(grid)
	for i, entry := range entries {
		r := d.creditCardRect(grid, m, i, d.creditsScroll)
		if r.Y+r.H < grid.Y || r.Y > grid.Y+grid.H {
			continue
		}
		hovered := i == d.creditHoverIdx
		pressed := i == d.creditPressIdx

		fill := colCardBg
		border := colCardBorder
		if pressed {
			fill = withAlpha(colAccent, 38)
			border = colAccent
		} else if hovered {
			fill = withAlpha(colAccent, 22)
			border = withAlpha(colAccent, 180)
		}
		g.fillRound(r, d.dip(8), fill)
		g.strokeRound(r, d.dip(8), border, d.scale)

		avSize := d.dip(30)
		avRect := rectF{r.X + d.dip(8), r.Y + (r.H-avSize)/2, avSize, avSize}
		key := strings.ToLower(strings.TrimSpace(entry.Login))
		d.creditsMu.Lock()
		bmp := d.creditAvatars[key]
		d.creditsMu.Unlock()
		if bmp != nil && bmp.handle != 0 {
			procGdipDrawImageRect.Call(g.g, bmp.handle, f32bits(avRect.X), f32bits(avRect.Y), f32bits(avRect.W), f32bits(avRect.H))
		} else {
			// 离线或尚未下载完成时：绘制主题色首字母圆徽。
			g.fillRound(avRect, avSize/2, withAlpha(colAccent, 44))
			g.strokeRound(avRect, avSize/2, withAlpha(colAccent, 120), d.scale)
			initial := "?"
			for _, ch := range entry.Login {
				initial = strings.ToUpper(string(ch))
				break
			}
			g.textRect(initial, fs.small, colAccent, avRect, true)
		}

		textX := avRect.X + avRect.W + d.dip(8)
		textW := r.X + r.W - d.dip(8) - textX
		if textW < d.dip(32) {
			textW = d.dip(32)
		}
		nameColor := uint32(colText)
		subColor := uint32(colTextMuted)
		if hovered || pressed {
			nameColor = colAccent
			subColor = colInfo
		}
		g.textRect(d.fitText(g, fs.small, entry.Login, textW), fs.small, nameColor,
			rectF{textX, r.Y + d.dip(7), textW, d.dip(18)}, false)
		g.textRect(d.fitText(g, fs.small, "github.com/"+entry.Login, textW), fs.small, subColor,
			rectF{textX, r.Y + d.dip(24), textW, d.dip(16)}, false)
	}
	g.resetClip()

	// 右侧轻量滚动条指示
	if m.maxScroll > 0 && m.contentH > 0 {
		trackX := grid.X + grid.W - d.dip(5)
		trackRect := rectF{trackX, grid.Y + d.dip(2), d.dip(4), grid.H - d.dip(4)}
		g.fillRound(trackRect, d.dip(2), withAlpha(colBorder, 120))
		thumbH := trackRect.H * (grid.H / m.contentH)
		if thumbH < d.dip(24) {
			thumbH = d.dip(24)
		}
		ratio := d.creditsScroll / m.maxScroll
		thumbY := trackRect.Y + (trackRect.H-thumbH)*ratio
		g.fillRound(rectF{trackRect.X, thumbY, trackRect.W, thumbH}, d.dip(2), withAlpha(colAccent, 180))
	}

	// 致谢文案 + 可点击的仓库链接
	d.drawCard(g, l.creditsNote)
	nx := l.creditsNote.X + d.dip(18)
	nw := l.creditsNote.W - d.dip(36)
	py := l.creditsNote.Y + d.dip(10)
	lineH := d.dip(17)
	for _, line := range wrapByWidth(g, fs.small, joinText(creditsNote), nw, 2) {
		if py+lineH > l.creditsRepo.Y-d.dip(2) {
			break
		}
		g.textRect(line, fs.small, colTextMuted, rectF{nx, py, nw, lineH}, false)
		py += lineH
	}
	repoColor := uint32(colInfo)
	if d.hover[targetCreditsRepo] > 0.1 || d.pressBtn == targetCreditsRepo {
		repoColor = colAccent
	}
	g.textRect(d.fitText(g, fs.small, creditsRepoURL, l.creditsRepo.W), fs.small, repoColor, l.creditsRepo, false)

	d.drawButton(g, fs, l.creditsGoLaunch, joinText("返回启动台"), btnPrimary, false,
		d.hover[targetAccountGoLaunch], d.pressBtn == targetAccountGoLaunch)
}

func (d *joinDialog) refreshServerSnapshotAsync() {
	if d.server == nil || d.statusBusy || d.hwnd == 0 {
		return
	}
	d.statusBusy = true
	mgr, hwnd := d.server, d.hwnd
	go func() {
		mgr.RefreshExternalProcesses()
		procPostMessage.Call(hwnd, wmAppStatusTick, 0, 0)
	}()
}

// serverAction 是全部受管常驻组件（seed → gameserver → gateway → admin）的一键启停入口。
func (d *joinDialog) serverAction(kind int) {
	if d.server == nil || d.busy() || d.gameRunning() {
		return
	}
	if kind == serverActionStop || kind == serverActionRestart {
		label := "全部停止"
		if kind == serverActionRestart {
			label = "全部重启"
		}
		if !d.confirmServiceChange(joinText(label)) || d.gameRunning() || d.busy() {
			return
		}
	}
	if ok, reason := d.server.Available(); !ok {
		d.serverFeedback(reason, true)
		return
	}
	d.serverMu.Lock()
	d.serverBusy = true
	d.serverErr = false
	label := map[int]string{
		serverActionStart:   "正在按序初始化并启动本机服务器…",
		serverActionStop:    "正在停止本机服务器组件…",
		serverActionRestart: "正在重启本机服务器组件…",
	}[kind]
	d.serverNote = label
	d.serverMu.Unlock()
	d.refreshStartReady()
	d.setInfo(label)
	mgr, hwnd := d.server, d.hwnd
	go func() {
		var ready bool
		var msg string
		started := time.Now()
		switch kind {
		case serverActionStop:
			if err := mgr.Stop(); err != nil {
				msg = err.Error()
			}
		case serverActionRestart:
			d.closeLoginProxy()
			ready, msg = mgr.Restart()
		default:
			d.closeLoginProxy()
			ready, msg = mgr.EnsureStarted(75 * time.Second)
		}
		logf("服务端组件操作 kind=%d ready=%v msg=%q（用时 %dms）", kind, ready, msg, time.Since(started).Milliseconds())
		d.serverMu.Lock()
		switch {
		case msg != "":
			d.serverNote, d.serverErr = msg, true
		case kind == serverActionStop:
			d.serverNote, d.serverErr = "已停止本机服务器组件", false
		case ready:
			d.serverNote, d.serverErr = "本机服务器组件已就绪", false
		default:
			d.serverNote, d.serverErr = "组件还在启动中，稍后会自动刷新状态", false
		}
		d.serverMu.Unlock()
		procPostMessage.Call(hwnd, wmAppServerDone, 0, 0)
	}()
}

func (d *joinDialog) toggleDaemonAction(name string) {
	if d.server == nil {
		return
	}
	running := false
	for _, st := range d.server.AllComponentStatus() {
		if st.Name == name && (st.State == "running" || st.State == "starting" || st.State == "backoff") {
			running = true
			break
		}
	}
	if running {
		d.componentAction(name, "stop")
		return
	}
	d.componentAction(name, "start")
}

func (d *joinDialog) componentAction(name, op string) {
	if d.server == nil || d.busy() || d.gameRunning() {
		return
	}
	if op == "stop" || op == "restart" {
		label := "停止"
		if op == "restart" {
			label = "重启"
		}
		if !d.confirmServiceChange(joinText(label)+" "+name+".exe") || d.busy() || d.gameRunning() {
			return
		}
	}
	if op == "seed" {
		if !d.confirmAction("seed.exe", workflowText("将初始化数据库和静态数据，继续吗？", "Initialize the database and static data?", "Initialiser la base et les données statiques ?", "Инициализировать базу и статические данные?")) || d.busy() || d.gameRunning() {
			return
		}
	}
	d.serverMu.Lock()
	d.serverBusy = true
	d.serverErr = false
	label := fmt.Sprintf("正在执行 %s (%s)…", name, op)
	switch op {
	case "seed":
		label = "正在执行 seed.exe 初始化数据库与静态数据…"
	case "start":
		label = fmt.Sprintf("正在启动 %s.exe…", name)
	case "stop":
		label = fmt.Sprintf("正在停止 %s.exe…", name)
	case "restart":
		label = fmt.Sprintf("正在重启 %s.exe…", name)
	}
	d.serverNote = label
	d.serverMu.Unlock()
	d.refreshStartReady()
	d.setInfo(label)
	mgr, hwnd := d.server, d.hwnd
	go func() {
		var ok bool
		var msg string
		switch op {
		case "seed":
			ok, msg = mgr.RunSeed()
		case "stop":
			ok, msg = mgr.StopComponent(name)
		case "restart":
			if name == "gateway" {
				d.closeLoginProxy()
			}
			ok, msg = mgr.RestartComponent(name)
		default:
			if name == "gateway" {
				d.closeLoginProxy()
			}
			ok, msg = mgr.StartComponent(name)
		}
		d.serverMu.Lock()
		d.serverNote = msg
		d.serverErr = !ok
		d.serverMu.Unlock()
		procPostMessage.Call(hwnd, wmAppServerDone, 0, 0)
	}()
}

func (d *joinDialog) openAdminAction() {
	if d.server == nil {
		return
	}
	sum := d.server.ConfigSummary()
	adminURL := sum.AdminURL
	if adminURL == "" {
		adminURL = defaultAdminURL
	}
	panelURL := sum.LauncherPanelURL
	if panelURL == "" {
		panelURL = defaultLauncherPanelURL
	}
	var adminRunning, launcherRunning bool
	for _, st := range d.server.AllComponentStatus() {
		if st.Name == "admin" && st.State == "running" {
			adminRunning = true
		}
		if st.Name == "launcher" && st.State == "running" {
			launcherRunning = true
		}
	}
	switch {
	case adminRunning:
		openFileWithShell(adminURL)
	case launcherRunning:
		openFileWithShell(panelURL + "#admin")
	default:
		d.activeTab = tabServer
		d.serverFeedback("管理后台尚未启动，请先在「服务器管理」启动 admin.exe 或 launcher.exe", false)
	}
}

func (d *joinDialog) openLauncherAction() {
	if d.server == nil {
		return
	}
	sum := d.server.ConfigSummary()
	panelURL := sum.LauncherPanelURL
	if panelURL == "" {
		panelURL = defaultLauncherPanelURL
	}
	for _, st := range d.server.AllComponentStatus() {
		if st.Name == "launcher" && st.State == "running" {
			openFileWithShell(panelURL)
			return
		}
	}
	d.serverFeedback("launcher.exe 尚未启动，请先点击右侧「启动」按钮", false)
}

func (d *joinDialog) openLogsAction() {
	if d.server == nil {
		return
	}
	dir := d.server.LogsDir()
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		openFileWithShell(dir)
		return
	}
	d.serverFeedback("日志目录尚未生成，请先启动一次服务端组件", false)
}

// finishServerAction 在 UI 线程收尾：把后台结果转成提示条并重绘。
func (d *joinDialog) finishServerAction() {
	d.serverMu.Lock()
	note, isErr := d.serverNote, d.serverErr
	d.serverBusy = false
	d.serverMu.Unlock()
	d.resetDiagnosis()
	d.refreshStartReady()
	d.refreshServerSnapshotAsync()
	if note == "" {
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return
	}
	if isErr {
		d.setError(note, targetNone)
	} else {
		d.setInfo(note)
	}
	procInvalidateRect.Call(d.hwnd, 0, 0)
}

// credentialHint 按照真实网关认证业务逻辑返回「账号密码从哪来」的说明文案。
//
// 真实后端（rf4_server_simulator）两张账号表严格隔离：
// 1) gw_account（玩家游戏账号）：管理员在后台「玩家账号」页创建（或开启 player_register_enabled 后在 /portal/ 注册）。
// 2) config.yaml gateway.login_account / login_password：配置单账号回退（默认 player / player123）。
// 3) admin_user（admin.username / admin.password）：仅用于管理后台，/api/join-login 绝不接受后台管理员账号。
func (d *joinDialog) credentialHint() (text string, tone uint32) {
	user := strings.TrimSpace(d.fields[targetAccount].value())
	var sum serverConfigSummary
	if d.server != nil {
		sum = d.server.ConfigSummary()
	}
	isAdminName := strings.EqualFold(user, "admin") || (sum.Loaded && sum.AdminUsername != "" && strings.EqualFold(user, sum.AdminUsername))
	if user != "" && isAdminName {
		return "admin 是管理后台账号（config.yaml 的 admin 段），仅能登录管理后台，不能直接登录游戏；请改用玩家账号或配置账号", colWarn
	}
	if d.connMode == connModeLocal {
		if sum.Loaded {
			if sum.LoginAccount != "" && sum.HasLoginPassword && strings.EqualFold(user, sum.LoginAccount) {
				if sum.HasDefaultLoginPass {
					return "配置单账号来自本机 config.yaml 的 gateway.login_account / login_password（默认 player / player123）", colInfo
				}
				return "配置单账号来自本机 config.yaml 的 gateway.login_account / login_password（密码以本机 config.yaml 为准）", colInfo
			}
			if user == "" {
				if sum.LoginAccount != "" && sum.HasLoginPassword {
					if sum.HasDefaultLoginPass {
						return fmt.Sprintf("本机默认配置账号 %s / player123（见 config.yaml 的 gateway 段）；多账号请在管理后台「玩家账号」页创建", sum.LoginAccount), colInfo
					}
					return fmt.Sprintf("本机配置账号 %s（密码见 config.yaml 的 gateway.login_password）；多账号请在管理后台「玩家账号」页创建", sum.LoginAccount), colInfo
				}
				return "本机未配置 gateway.login_account，请由管理员登录管理后台（admin）在「玩家账号」页创建游戏账号", colInfo
			}
			if sum.PlayerRegisterEnabled {
				return "玩家账号由管理员在后台「玩家账号」页创建，或通过个人中心 /portal/ 注册；忘记密码请联系管理员重置", colTextMuted
			}
			return "玩家账号由管理员在管理后台「玩家账号」页创建（当前关闭自助注册）；忘记密码请联系管理员重置", colTextMuted
		}
		if !d.localServerManaged() {
			return "本机未检测到完整服务端包；若连本地服务端，默认配置账号见服务端 config.yaml（模板为 player / player123）或由管理员在后台创建", colTextMuted
		}
	}
	return "游戏账号密码由服主在管理后台「玩家账号」页创建并提供（或开启自助注册后在 /portal/ 注册）；admin 账号不能登录游戏", colTextMuted
}

// localServerManaged 报告本窗口是否能管理同目录的完整服务端组件。
func (d *joinDialog) localServerManaged() bool {
	return d.server != nil && d.server.availableCached()
}

func (d *joinDialog) rebuildBrandLogo(p themePalette) {
	d.brandLogo.dispose()
	d.brandLogo = nil
	if bmp, err := buildThemedBrandLogo(p); err == nil {
		d.brandLogo = bmp
	} else {
		logfAsync("构建主题自适应品牌图标失败: %v", err)
	}
}

// drawBrandMark 画品牌标：优先渲染随当前主题着色的六边形渔夫与鲨鱼徽标，失败时退回简笔矢量图标。
func (d *joinDialog) drawBrandMark(g *gfx, r rectF) {
	if d.brandLogo != nil && d.brandLogo.handle != 0 {
		procGdipSetInterpolationMode.Call(g.g, interpolationModeHighQualityBicubic)
		procGdipDrawImageRect.Call(g.g, d.brandLogo.handle, f32bits(r.X), f32bits(r.Y), f32bits(r.W), f32bits(r.H))
		return
	}
	g.fillRound(r, d.dip(10), withAlpha(colAccent, 32))
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	bodyW, bodyH := d.dip(20), d.dip(11)
	body := rectF{cx - bodyW/2 + d.dip(2), cy - bodyH/2, bodyW, bodyH}
	g.fillPoly([][2]float32{
		{body.X + d.dip(1), cy},
		{body.X - d.dip(6), cy - d.dip(5.5)},
		{body.X - d.dip(6), cy + d.dip(5.5)},
	}, colAccent)
	g.fillRound(body, bodyH/2, colAccent)
	dot := d.dip(2.6)
	g.fillRound(rectF{cx + d.dip(4), cy - dot/2, dot, dot}, dot/2, 0xFF10202A)
}

// loginState 把登录状态收敛成一句文案 + 一个语义色，供状态面板首行使用。
func (d *joinDialog) loginState() (string, uint32) {
	account := strings.TrimSpace(d.fields[targetAccount].value())
	switch {
	case d.loginBusy:
		return joinText("正在登录…"), colAccent
	case d.session != nil && account != "":
		return joinText("已登录 · " + account), colOk
	case d.session != nil:
		return joinText("已登录"), colOk
	case d.cached != nil:
		return joinText("本地缓存可用"), colInfo
	}
	return joinText("未登录"), colTextMuted
}

// statusDot 画状态圆点：外圈一层同色薄光，比纯色点更容易在深色底上被看到。
func (d *joinDialog) statusDot(g *gfx, x, y float32, color uint32) {
	r := d.dip(3.5)
	g.fillRound(rectF{x - d.dip(7), y - d.dip(7), d.dip(14), d.dip(14)}, d.dip(7), withAlpha(color, 36))
	g.fillRound(rectF{x - r, y - r, r * 2, r * 2}, r, color)
}

func (d *joinDialog) checkGlyph(g *gfx, cx, cy float32, color uint32) {
	w := d.dip(1.6)
	g.line(cx-d.dip(3.6), cy+d.dip(0.2), cx-d.dip(0.9), cy+d.dip(3), color, w)
	g.line(cx-d.dip(0.9), cy+d.dip(3), cx+d.dip(3.8), cy-d.dip(3), color, w)
}

// drawStatusPanel 右侧状态面板：登录态、三个关键值、本地服务概览。
func (d *joinDialog) drawStatusPanel(g *gfx, fs *fontSet, l dialogLayout) {
	g.fillRound(l.statusCard, d.dip(12), colCardBg)
	g.textRect(joinText("连接状态"), fs.section, colText, l.statusTitle, false)

	loginText, loginColor := d.loginState()
	d.statusDot(g, l.statusRow.X+d.dip(5), l.statusRow.Y+l.statusRow.H/2, loginColor)
	g.textRect(d.fitText(g, fs.value, loginText, l.statusRow.W-d.dip(20)), fs.value, colText,
		rectF{l.statusRow.X + d.dip(18), l.statusRow.Y, l.statusRow.W - d.dip(18), l.statusRow.H}, false)
	g.fillRect(l.statusDivider, colDivider)

	modeLabel := "本地"
	if d.connMode == connModeLAN {
		modeLabel = "局域网"
	}
	serverText := strings.TrimSpace(d.fields[targetServer].value())
	if serverText == "" {
		serverText = joinText(modeLabel) + " · " + joinText("未填写")
	} else if d.connMode == connModeLocal && serverText == "127.0.0.1:443" {
		serverText = joinText("本地直连 · 127.0.0.1")
	}
	gameValue := joinText("未设置")
	if gameText := strings.Trim(strings.TrimSpace(d.fields[targetGame].value()), `"`); gameText != "" {
		clean := strings.TrimRight(gameText, `/\`)
		if base := filepath.Base(clean); base != "" && base != "." {
			gameValue = base
		}
	}
	cfgText := joinText("内置配置 · 自动保存")
	if d.saveHint != "" && d.saveHint != "已保存" {
		cfgText = d.saveHint
	} else if d.saveHint != "" {
		cfgText = joinText("内置配置 · " + d.saveHint)
	}
	labels := [3]string{joinText("服务器"), joinText("游戏目录"), joinText("配置文件")}
	values := [3]string{serverText, gameValue, cfgText}
	colors := [3]uint32{colText, colText, colTextMuted}
	for i, label := range labels {
		lr, vr := l.statusLabels[i], l.statusValues[i]
		width := min(lr.W, max(g.measure(label, fs.label).W+d.dip(10), d.dip(68)))
		vr.X, vr.W = lr.X+width, lr.W+vr.W-width
		if i == 2 && g.measure(values[i], fs.value).W > vr.W {
			// 窄窗的自动保存提示已包含配置来源，单独占满一行。
			vr.X, vr.W = lr.X, vr.W+width
		} else {
			g.textRect(d.fitText(g, fs.label, label, lr.W), fs.label, colTextMuted, lr, false)
		}
		g.textRect(d.fitText(g, fs.value, values[i], vr.W), fs.value, colors[i], vr, false)
	}

	g.fillRect(l.statusDivider2, colDivider)
	var items []managedBinaryStatus
	hasRunningServer := false
	if d.server != nil {
		for _, st := range d.server.AllComponentStatus() {
			if st.Name != "seed" {
				items = append(items, st)
				if st.State == "running" {
					hasRunningServer = true
				}
			}
		}
	}
	serverBtnLabel := "管理服务器 →"
	if d.connMode == connModeLAN && !hasRunningServer {
		serverBtnLabel = "本机开服 / 管理 →"
		if len(l.statusServices) > 0 {
			r0 := l.statusServices[0]
			d.statusDot(g, r0.X+d.dip(5), r0.Y+r0.H/2, colOk)
			g.textRect(d.fitText(g, fs.small, joinText("局域网客户端 · 无需本机开服"), r0.W-d.dip(16)),
				fs.small, colOk, rectF{r0.X + d.dip(16), r0.Y, r0.W - d.dip(16), r0.H}, false)

			tipTop := r0.Y + r0.H + d.dip(4)
			tipBottom := l.goServer.Y - d.dip(8)
			tipLineH := d.dip(17)
			tipW := r0.W - d.dip(4)
			for _, line := range wrapByWidth(g, fs.small, joinText("仅房主电脑需要启动服务端；加入他人房间只需填写房主局域网或虚拟局域网 IP 后登录启动即可。"), tipW, 4) {
				if tipTop+tipLineH > tipBottom {
					break
				}
				g.textRect(line, fs.small, colTextMuted, rectF{r0.X + d.dip(2), tipTop, tipW, tipLineH}, false)
				tipTop += tipLineH
			}
		}
	} else {
		for i := 0; i < len(l.statusServices); i++ {
			row := l.statusServices[i]
			if i >= len(items) {
				break
			}
			st := items[i]
			sc, sl := componentDisplayState(st)
			d.statusDot(g, row.X+d.dip(5), row.Y+row.H/2, sc)
			nameW := d.dip(92)
			g.textRect(d.fitText(g, fs.small, st.Exe, nameW), fs.small, colText,
				rectF{row.X + d.dip(16), row.Y, nameW, row.H}, false)
			valW := row.W - d.dip(16) - nameW
			g.textRect(d.fitText(g, fs.small, sl, valW), fs.small, sc,
				rectF{row.X + d.dip(16) + nameW, row.Y, valW, row.H}, false)
		}
	}

	d.drawButton(g, fs, l.goServer, joinText(serverBtnLabel), btnSecondary, false,
		d.hover[targetGoServer], d.pressBtn == targetGoServer)
}

// drawSteps 水平三步进度条（在 Hero 卡内渲染）。
func (d *joinDialog) drawSteps(g *gfx, fs *fontSet, l dialogLayout) {
	labels := [3]string{joinText("填写连接信息"), joinText("登录服务器"), joinText("启动游戏")}
	step := 0
	if d.session != nil && (d.startReady || d.starting || d.gameRunning()) {
		step = 2
	} else if d.startReady || d.loginBusy {
		step = 1
	}
	for i, c := range l.stepCircles {
		color := colFieldBorder
		if i <= step {
			color = colAccent
		}
		g.fillRound(c, c.H/2, color)
	}
	r := l.stepLabel
	g.textRect(d.fitText(g, fs.value, labels[step], r.W), fs.value, colTextMuted, r, false)
}

// fitText 用实测宽度做单行截断，超宽时以省略号结尾。
func (d *joinDialog) fitText(g *gfx, font uintptr, text string, width float32) string {
	if font == 0 || text == "" || width <= 0 {
		return text
	}
	if g.measure(text, font).W <= width {
		return text
	}
	runes := []rune(text)
	for len(runes) > 1 {
		runes = runes[:len(runes)-1]
		if g.measure(string(runes)+"…", font).W <= width {
			return string(runes) + "…"
		}
	}
	return "…"
}

// drawMinimize 画 Windows 标题栏样式的最小化键：悬停才出底色，图形是一条横线。
// 与关闭键同一套语汇（同一尺寸、同一圆角、同一悬停底色强度），避免两种键风格不一。
func (d *joinDialog) drawMinimize(g *gfx, r rectF) {
	hover := d.hover[targetMinimize]
	if hover > 0.01 {
		fill := uint32(colSecHover)
		if hover > 0.5 {
			fill = colCloseHover
		}
		if d.pressBtn == targetMinimize {
			fill = colClosePress
		}
		g.fillRound(r, d.dip(4), fill)
	}
	color := mixColor(colTextMuted, colText, hover)
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	s := d.dip(4.6)
	g.line(cx-s, cy, cx+s, cy, color, d.dip(1.2))
}

// drawClose 画 Windows 标题栏样式的关闭键：悬停/按下才出现底色，图形是两条线。
// 原先是三颗 macOS 红黄绿圆点——那是另一套系统的窗口语汇，放在 Windows 上必然违和。
func (d *joinDialog) drawClose(g *gfx, r rectF) {
	hover := d.hover[targetClose]
	if hover > 0.01 {
		fill := uint32(colSecHover)
		if hover > 0.5 {
			fill = colCloseHover
		}
		if d.pressBtn == targetClose {
			fill = colClosePress
		}
		g.fillRound(r, d.dip(4), fill)
	}
	color := mixColor(colTextMuted, colText, hover)
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	s, w := d.dip(4.6), d.dip(1.2)
	g.line(cx-s, cy-s, cx+s, cy+s, color, w)
	g.line(cx+s, cy-s, cx-s, cy+s, color, w)
}

// placeholderFor 给空字段一个格式示例，省掉用户对"服务器地址"这类字段的猜测。
func placeholderFor(idx int) string {
	switch idx {
	case targetServer:
		return "127.0.0.1:443"
	case targetAccount:
		return joinText("请输入账号")
	case targetPassword:
		return joinText("请输入密码")
	case targetGame:
		return joinText("自动识别中，也可点右侧「浏览…」手动选择")
	}
	return ""
}

func (d *joinDialog) fieldPlaceholder(idx int) string {
	if idx == targetServer && d.connMode == connModeLAN {
		return lanAddressExamples("请输入局域网 IP，如 192.168.1.100:443 或 26.x.x.x:26")
	}
	return placeholderFor(idx)
}

func (d *joinDialog) drawField(g *gfx, fs *fontSet, idx int, r rectF) {
	s := d.scale
	f := &d.fields[idx]
	editable := d.fieldEditable(idx)
	focused := !d.guide.open() && d.focus == idx && editable
	invalid := d.errText != "" && d.errField == idx
	radius := d.dip(6)

	g.fillRound(r, radius, colInputBg)

	border, borderWidth := uint32(colFieldBorder), d.scale
	switch {
	case invalid:
		border, borderWidth = colError, d.dip(1.5)
	case focused:
		border, borderWidth = colAccent, d.dip(1.5)
	}
	g.strokeRound(rectF{r.X + s/2, r.Y + s/2, r.W - s, r.H - s}, radius, border, borderWidth)

	textX := r.X + d.dip(14)
	innerW := r.W - d.dip(28)
	f.ensureGlyphs(g, fs.body, s)
	caretY := r.Y + (r.H-f.textH)/2
	f.textX = textX

	// 水平滚动只跟随正在编辑的输入框；未聚焦的长路径保持从头显示，
	// 否则刚打开窗口时字段会停在一长串路径的尾部，看不出是哪个目录。
	pad := d.dip(3)
	if focused {
		caretPos := f.glyphX[f.caret]
		if caretPos-f.scroll > innerW-pad {
			f.scroll = caretPos - innerW + pad
		}
		if caretPos-f.scroll < pad/2 {
			f.scroll = caretPos - pad/2
		}
	} else {
		f.scroll = 0
	}
	if f.scroll < 0 {
		f.scroll = 0
	}

	g.setClip(rectF{textX - d.dip(2), r.Y + d.dip(4), innerW + d.dip(4), r.H - d.dip(8)})
	if s0, s1 := f.sel(); s0 != s1 && focused {
		x0 := textX + f.glyphX[s0] - f.scroll
		x1 := textX + f.glyphX[s1] - f.scroll
		g.fillRect(rectF{x0, caretY - d.dip(1), x1 - x0, f.textH + d.dip(2)}, withAlpha(colAccent, 78))
	}
	if len(f.text) == 0 {
		g.textAt(d.fieldPlaceholder(idx), fs.body, colPlaceholder, textX, caretY)
	} else {
		textColor := uint32(colText)
		if !editable {
			textColor = colTextMuted
		}
		g.textAt(f.displayValue(), fs.body, textColor, textX-f.scroll, caretY)
	}
	g.resetClip()

	if focused && d.caretOn && !f.hasSel() {
		cx := textX + f.glyphX[f.caret] - f.scroll
		g.fillRect(rectF{cx, caretY, d.dip(1.6), f.textH}, colAccent)
	}
}

// drawButton 三态按钮：primary 实心强调色（实心按钮全窗只有一个）、secondary 描边、ghost 无边框。
// 全部为纯色填充 + 4px 圆角，不做渐变——渐变按钮在原生 Windows 界面里会立刻显出"网页味"。
func (d *joinDialog) drawButton(g *gfx, fs *fontSet, r rectF, label string, kind int, disabled bool, hover float32, pressed bool) {
	radius := d.dip(4)
	rr := r
	if disabled {
		hover, pressed = 0, false
	}
	if pressed {
		rr.Y += d.dip(1)
	}

	switch kind {
	case btnPrimary:
		fill, textColor := uint32(colAccent), uint32(colOnAccent)
		switch {
		case disabled:
			fill, textColor = colDisabledFill, colDisabledText
		case pressed:
			fill = colAccentLo
		case hover > 0:
			fill = mixColor(colAccent, colAccentHi, hover)
		}
		g.fillRound(rr, radius, fill)
		g.textRect(label, fs.button, textColor, rr, true)
	case btnSecondary:
		if hover > 0.01 {
			g.fillRound(rr, radius, withAlpha(colHoverBase, uint8(14*hover)))
		}
		border, textColor := uint32(colSecBorder), uint32(colSecText)
		if disabled {
			border, textColor = colFieldBorder, colDisabledText
		}
		g.strokeRound(rectF{rr.X + d.scale/2, rr.Y + d.scale/2, rr.W - d.scale, rr.H - d.scale},
			radius, border, d.scale)
		g.textRect(label, fs.button, textColor, rr, true)
	default: // btnGhost
		if hover > 0.01 {
			g.fillRound(rr, radius, withAlpha(colHoverBase, uint8(13*hover)))
		}
		textColor := mixColor(colTextMuted, colText, hover)
		if disabled {
			textColor = colDisabledText
		}
		g.textRect(label, fs.button, textColor, rr, true)
	}
}

// ---------------------------------------------------------------------------
// 剪贴板
// ---------------------------------------------------------------------------

// copyText 在后台写剪贴板：其它进程占用剪贴板时 OpenClipboard 可能阻塞，
// 不能在这个路径上卡住消息循环。
func (d *joinDialog) copyText(text string) {
	if text == "" {
		return
	}
	hwnd := d.hwnd
	go setClipboardText(hwnd, text)
}

// startPaste 在后台读剪贴板，读到后通过 WM_APP 把文本交回 UI 线程插入。
func (d *joinDialog) startPaste() {
	if d.pasting || d.focus < 0 || !d.fieldEditable(d.focus) {
		return
	}
	field := d.focus
	req := pasteTaskResult{Field: field, revision: d.editRevision, caret: d.fields[field].caret, anchor: d.fields[field].anchor}
	d.pasting = true
	hwnd := d.hwnd
	go func() {
		req.Text = clipboardText(hwnd)
		d.taskMu.Lock()
		d.pasteResult = &req
		d.taskMu.Unlock()
		procPostMessage.Call(hwnd, wmAppPasteDone, 0, 0)
	}()
}

func (d *joinDialog) finishPaste() {
	d.pasting = false
	d.taskMu.Lock()
	res := d.pasteResult
	d.pasteResult = nil
	d.taskMu.Unlock()
	if res == nil || res.Text == "" || d.guide.open() || d.activeTab != tabLaunch || d.langMenuOpen {
		return
	}
	if res.Field != d.focus || !d.fieldEditable(res.Field) {
		return
	}
	f := &d.fields[res.Field]
	if res.revision != d.editRevision || f.caret != res.caret || f.anchor != res.anchor {
		return
	}
	raw := strings.Trim(res.Text, "\r\n")
	if strings.ContainsAny(raw, "\r\n\t") {
		d.setError(workflowText("请一次只粘贴一项内容。", "Paste one field at a time.", "Collez un champ à la fois.", "Вставляйте по одному полю."), res.Field)
		return
	}
	var keep []rune
	for _, r := range raw {
		if d.acceptRune(r) {
			keep = append(keep, r)
		}
	}
	if len(keep) == 0 {
		return
	}
	a, b := f.sel()
	if f.maxLen > 0 && len(f.text)-(b-a)+len(keep) > f.maxLen {
		d.setError(workflowText("内容过长，未粘贴。", "Too long. Nothing pasted.", "Texte trop long. Collage annulé.", "Текст слишком длинный. Вставка отменена."), res.Field)
		return
	}
	f.insert(string(keep))
	d.caretOn = true
	d.markFieldChanged(res.Field)
	d.clearError()
	procInvalidateRect.Call(d.hwnd, 0, 0)
}

func setClipboardText(hwnd uintptr, text string) {
	if text == "" {
		return
	}
	u := append(utf16.Encode([]rune(text)), 0)
	if r, _, _ := procOpenClipboard.Call(hwnd); r == 0 {
		return
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(u)*2))
	if h == 0 {
		return
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return
	}
	copy(unsafe.Slice((*uint16)(ptrFromUintptr(p)), len(u)), u)
	procGlobalUnlock.Call(h)
	procSetClipboardData.Call(cfUnicodeText, h)
}

func clipboardText(hwnd uintptr) string {
	if r, _, _ := procOpenClipboard.Call(hwnd); r == 0 {
		return ""
	}
	defer procCloseClipboard.Call()
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(h)
	return windows.UTF16PtrToString((*uint16)(ptrFromUintptr(p)))
}

// drawMigrateTab 画「数据迁移」页：讲清换版本的顺序，并给出备份入口。
//
// 这一页存在的理由：0.1.12→0.1.13 升级时，用户把旧 data 复制进新版却先启动过
// 新版，data 里残留的 rf4server.db-wal 与新主库混合，SQLite 报
// "database disk image is malformed"。正确的顺序是「先复制 data，再启动」。
func (d *joinDialog) drawMigrateTab(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	drawCard := func(r rectF, accent uint32, title string, paragraphs []string) {
		d.drawCard(g, r)
		g.fillRound(rectF{r.X, r.Y + d.dip(10), d.dip(3), r.H - d.dip(20)}, d.dip(1.5), accent)
		padX := r.X + d.dip(18)
		innerW := r.W - d.dip(32)
		g.textRect(d.fitText(g, fs.section, joinText(title), innerW), fs.section, colText,
			rectF{padX, r.Y + d.dip(12), innerW, d.dip(20)}, false)
		py := r.Y + d.dip(40)
		lineH := d.dip(19)
		for _, p := range paragraphs {
			if py >= r.Y+r.H-d.dip(10) {
				break
			}
			for _, line := range wrapByWidth(g, fs.small, joinText(p), innerW, 3) {
				if py >= r.Y+r.H-d.dip(10) {
					break
				}
				g.textRect(line, fs.small, colTextMuted, rectF{padX, py, innerW, lineH}, false)
				py += lineH
			}
			py += d.dip(3)
		}
	}

	drawCard(l.migrateCards[0], colWarn, "一、换版本只搬 data 文件夹", []string{
		"1. data 里是玩家存档与账号；server_data 是静态资料，随新版发布，不要搬旧的。",
		"2. 只搬 data 就能保住角色进度，这是最省事的做法。",
	})

	drawCard(l.migrateCards[1], colAccent, "二、顺序：先复制 data，再启动新版", []string{
		"1. 完全退出旧版，确认没有服务在运行。",
		"2. 解压新版到新目录，先不要启动。",
		"3. 把旧版 data 整个复制进新版目录，覆盖同名文件。",
		"4. 不要手工删 data 里的 -wal / -shm：启动器会先备份，只在迁移报库损坏时才清理并重试。",
		"5. 启动新版，等它自动完成迁移。",
	})

	drawCard(l.migrateCards[2], colInfo, "三、发现旧版本存档", nil)

	// 备份结果反馈：失败红字、成功绿字，画在按钮上方。
	msg := d.migrateErr
	if d.gameRunning() {
		msg = gameInUseHint()
	} else if d.busy() && !d.migrateBusy && !d.backupBusy {
		msg = waitForTaskHint()
	}
	if msg != "" {
		g.textRect(d.fitText(g, fs.small, msg, l.migrateCards[2].W-d.dip(36)),
			fs.small, colWarn, rectF{l.migrateCards[2].X + d.dip(18),
				l.migrateCards[2].Y + l.migrateCards[2].H - d.dip(26),
				l.migrateCards[2].W - d.dip(36), d.dip(18)}, false)
	} else if d.migrateInfo != "" {
		g.textRect(d.fitText(g, fs.small, joinText(d.migrateInfo), l.migrateCards[2].W-d.dip(36)),
			fs.small, colAccent, rectF{l.migrateCards[2].X + d.dip(18),
				l.migrateCards[2].Y + l.migrateCards[2].H - d.dip(26),
				l.migrateCards[2].W - d.dip(36), d.dip(18)}, false)
	}
	if len(d.migrateCandidates) == 0 {
		g.textRect(joinText("未发现同级旧版本存档。请确认旧版本目录与当前版本目录放在同一父目录下。"),
			fs.small, colTextMuted, rectF{l.migrateCards[2].X + d.dip(18), l.migrateCards[2].Y + d.dip(42), l.migrateCards[2].W - d.dip(36), d.dip(38)}, false)
	} else {
		candidate := d.migrateCandidates[d.migrateSelected%len(d.migrateCandidates)]
		g.textRect(d.fitText(g, fs.small, joinTextf("检测到旧版本：%s（%s）", candidate.Name, candidate.Version), l.migrateCards[2].W-d.dip(36)),
			fs.small, colAccent, rectF{l.migrateCards[2].X + d.dip(18), l.migrateCards[2].Y + d.dip(42), l.migrateCards[2].W - d.dip(36), d.dip(18)}, false)
		g.textRect(d.fitText(g, fs.small, candidate.Path, l.migrateCards[2].W-d.dip(36)),
			fs.small, colTextMuted, rectF{l.migrateCards[2].X + d.dip(18), l.migrateCards[2].Y + d.dip(64), l.migrateCards[2].W - d.dip(36), d.dip(18)}, false)
		if len(d.migrateCandidates) > 1 {
			d.drawButton(g, fs, l.migrateNext, joinTextf("下一个（%d/%d）", d.migrateSelected+1, len(d.migrateCandidates)), btnSecondary, !d.targetEnabled(targetMigrateNext),
				d.hover[targetMigrateNext], d.pressBtn == targetMigrateNext)
		}
	}

	d.drawButton(g, fs, l.migrateBackup, joinText("立即备份 data"), btnSecondary, !d.targetEnabled(targetMigrateBackup),
		d.hover[targetMigrateBackup], d.pressBtn == targetMigrateBackup)
	d.drawButton(g, fs, l.migrateOpenDir, joinText("打开备份目录"), btnSecondary, false,
		d.hover[targetMigrateOpenDir], d.pressBtn == targetMigrateOpenDir)
	drawRunLabel := "迁移此存档"
	if d.migrateBusy {
		drawRunLabel = "正在迁移…"
	}
	d.drawButton(g, fs, l.migrateRun, joinText(drawRunLabel), btnPrimary, !d.targetEnabled(targetMigrateRun),
		d.hover[targetMigrateRun], d.pressBtn == targetMigrateRun)
	d.drawButton(g, fs, l.migrateGoLaunch, joinText("返回启动台"), btnPrimary, false,
		d.hover[targetAccountGoLaunch], d.pressBtn == targetAccountGoLaunch)
}

// joinDataGuard 按服务端当前工作目录推出 data 目录，构造统一的数据保护句柄。
// 与 launcher 用同一套 internal/dataguard，避免两边对「该备份什么」理解不一致。
func (d *joinDialog) joinDataGuard() *dataguard.Guard {
	dbPath := filepath.Join("data", "rf4server.db")
	if d.server != nil {
		d.server.mu.Lock()
		dbPath = d.server.dbPathLocked()
		d.server.mu.Unlock()
	}
	dir := filepath.Dir(dbPath)
	guard, err := dataguard.New(dir, filepath.Base(dbPath), filepath.Join(dir, "backups"))
	if err != nil {
		d.migrateErr = "数据目录不可用：" + err.Error()
		return nil
	}
	return guard
}

type saveMigrationCandidate struct {
	Path    string
	Name    string
	Version string
}

func (d *joinDialog) findOldSaveDirectories() []saveMigrationCandidate {
	if d.server == nil {
		return nil
	}
	d.server.mu.Lock()
	current := filepath.Clean(d.server.workDir)
	dbName := filepath.Base(d.server.dbPathLocked())
	d.server.mu.Unlock()
	if current == "." || current == "" {
		current = filepath.Dir(d.server.BinDir())
	}
	parent := filepath.Dir(current)
	entries, err := os.ReadDir(parent)
	if err != nil {
		return nil
	}
	var out []saveMigrationCandidate
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(parent, entry.Name())
		if filepath.Clean(path) == current {
			continue
		}
		if !fileExists(filepath.Join(path, "config.yaml")) ||
			(!fileExists(filepath.Join(path, "seed.exe")) && !fileExists(filepath.Join(path, "bin", "seed.exe"))) {
			continue
		}
		info, err := os.Stat(filepath.Join(path, "data", dbName))
		if err != nil || info.IsDir() {
			continue
		}
		version := "旧版本"
		for _, name := range []string{"version.json", "build-manifest.json"} {
			b, err := os.ReadFile(filepath.Join(path, name))
			if err != nil {
				continue
			}
			var meta struct {
				Version string `json:"version"`
			}
			if json.Unmarshal(b, &meta) == nil && meta.Version != "" {
				version = meta.Version
				break
			}
		}
		out = append(out, saveMigrationCandidate{Path: path, Name: entry.Name(), Version: version})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (d *joinDialog) migrateSelectedSave() {
	if !d.targetEnabled(targetMigrateRun) {
		return
	}
	candidate := d.migrateCandidates[d.migrateSelected%len(d.migrateCandidates)]
	if reason := d.server.migrationBusy(); reason != "" {
		d.migrateErr = reason + "，请先停止服务端后再迁移"
		d.migrateInfo = ""
		return
	}
	body := joinTextf("将先备份当前 data，再用「%s」的存档替换并执行新版迁移。是否继续？", candidate.Name)
	guard := d.joinDataGuard()
	if guard == nil {
		return
	}
	source := filepath.Join(candidate.Path, "data")
	body += "\n\n" + source + "\n↓\n" + guard.DataDir
	if !d.confirmAction(joinText("迁移旧版本存档"), body) || !d.targetEnabled(targetMigrateRun) {
		return
	}
	mgr := d.server
	d.migrateBusy = true
	d.initSuperseded = true
	d.initPending = false
	d.migrateInfo = "正在备份、导入并迁移存档，请稍候…"
	d.startSaveTask(func() (bool, string) { return mgr.MigrateSave(source) })
}

func (d *joinDialog) runDataBackup() {
	if !d.targetEnabled(targetMigrateBackup) {
		return
	}
	guard := d.joinDataGuard()
	if guard == nil {
		return
	}
	mgr := d.server
	d.backupBusy = true
	d.migrateInfo = workflowText("正在备份存档，请稍候…", "Backing up saves…", "Sauvegarde en cours…", "Создание резервной копии…")
	d.startSaveTask(func() (bool, string) {
		if !guard.Status().DBExists {
			return true, "还没有 data 目录，首次启动服务端后才会生成存档。"
		}
		if mgr != nil && mgr.migrationBusy() != "" {
			return false, workflowText("请先停止服务端，再备份存档。", "Stop the server before backing up.", "Arrêtez le serveur avant la sauvegarde.", "Остановите сервер перед копированием.")
		}
		snap, err := guard.Backup()
		if err != nil {
			return false, err.Error()
		}
		return true, fmt.Sprintf("已备份到 %s（%d 个文件，%d 字节）", snap.Dir, snap.Files, snap.Bytes)
	})
}

// 备份与迁移互斥，所有窗口状态只由消息循环修改。
func (d *joinDialog) startSaveTask(run func() (bool, string)) {
	d.migrateErr = ""
	d.refreshStartReady()
	hwnd := d.hwnd
	if hwnd != 0 {
		procInvalidateRect.Call(hwnd, 0, 0)
	}
	go func() {
		ok, msg := run()
		d.taskMu.Lock()
		d.migrateResult = &saveMigrationTaskResult{ok: ok, msg: msg}
		d.taskMu.Unlock()
		if hwnd != 0 && !d.isClosed() {
			procPostMessage.Call(hwnd, wmAppMigrateDone, 0, 0)
		}
	}()
}

func (d *joinDialog) finishSaveTask() {
	d.taskMu.Lock()
	result := d.migrateResult
	d.migrateResult = nil
	d.taskMu.Unlock()
	if result == nil {
		return
	}
	migration := d.migrateBusy
	d.migrateBusy, d.backupBusy = false, false
	d.migrateInfo, d.migrateErr = "", ""
	if result.ok {
		d.migrateInfo = result.msg
		if migration {
			d.migrateCandidates = d.findOldSaveDirectories()
			d.migrateSelected = 0
		}
	} else if migration {
		d.migrateErr = "迁移失败：" + result.msg
	} else {
		d.migrateErr = "备份失败：" + result.msg
	}
	if migration {
		d.resetDiagnosis()
		d.clearPassword()
		d.invalidateLogin()
	}
	d.refreshStartReady()
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

// openDataBackupDir 打开备份目录，便于用户手工取回旧存档。
func (d *joinDialog) openDataBackupDir() {
	guard := d.joinDataGuard()
	if guard == nil {
		return
	}
	if err := os.MkdirAll(guard.BackupRoot, 0o755); err != nil {
		d.migrateErr = "创建备份目录失败：" + err.Error()
		return
	}
	openFileWithShell(guard.BackupRoot)
}

// ---------------------------------------------------------------------------
// 校验（保持原有语义，供测试使用）
// ---------------------------------------------------------------------------
