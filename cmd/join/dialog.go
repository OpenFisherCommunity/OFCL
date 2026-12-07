//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/OpenFisherCommunity/OFCL/internal/joini18n"
	"golang.org/x/sys/windows"
)

// 一个自绘的现代风格 Win32 弹窗，用于在启动时填写服务器地址。
// 不引入 GUI 依赖：所有绘制通过 gdiplus.dll 完成，文字为 GDI+ 抗锯齿渲染，
// 窗口本身是无系统边框的 WS_POPUP（圆角 + 阴影），按 DPI 缩放布局。

const (
	wsPopup      = 0x80000000
	wsVisible    = 0x10000000
	csDropShadow = 0x00020000

	// 普通窗口扩展样式 + 任务栏按钮：不强制置顶，避免遮挡其他应用窗口，同时在任务栏/Alt+Tab 中可见。
	wsExAppWindow = 0x00040000
	dialogExStyle = wsExAppWindow

	wmDestroy         = 0x0002
	wmSize            = 0x0005
	wmSetFocus        = 0x0007
	wmPaint           = 0x000F
	wmClose           = 0x0010
	wmEraseBkgnd      = 0x0014
	wmSetCursor       = 0x0020
	wmNCHitTest       = 0x0084
	wmDpiChanged      = 0x02E0
	wmAppRestoreDone  = 0x8001 // WM_APP+1：后台还原完成
	wmAppLoginDone    = 0x8002 // WM_APP+2：后台登录完成
	wmAppInitDone     = 0x8003 // WM_APP+3：后台初始化（远程配置 + 登录缓存）完成
	wmAppBrowseDone   = 0x8004 // WM_APP+4：后台校验并保存游戏目录完成
	wmAppStartDone    = 0x8005 // WM_APP+5：后台启动前校验完成
	wmAppPasteDone    = 0x8006 // WM_APP+6：后台读取剪贴板完成
	wmAppDiagnoseDone = 0x8007 // WM_APP+7：后台连接诊断完成
	wmAppFixDone      = 0x8008 // WM_APP+8：后台一键修复完成
	wmAppServerDone   = 0x8009 // WM_APP+9：后台服务端组件操作完成
	wmKeyDown         = 0x0100
	wmKeyUp           = 0x0101
	wmChar            = 0x0102
	wmTimer           = 0x0113
	wmMouseMove       = 0x0200
	wmLButtonDown     = 0x0201
	wmLButtonUp       = 0x0202
	wmMouseLeave      = 0x02A3
	wmCaptureChanged  = 0x0215
	wmSetIcon         = 0x0080

	iconSmall  = 0
	iconBig    = 1
	imageIcon  = 1
	smCxIcon   = 11
	smCyIcon   = 12
	smCxSmIcon = 49
	smCySmIcon = 50

	swShow           = 5
	swpNoZOrder      = 0x0004
	swpNoActivate    = 0x0010
	swpNoOwnerZOrder = 0x0200

	htClient  = 1
	htCaption = 2

	srccopy      = 0x00CC0020
	idtimerAnim  = 1
	idtimerCaret = 2
	// idtimerSave 是输入防抖保存：用户停手约 1 秒后把服务器/账号/目录写回 join.json。
	idtimerSave = 3

	tmeLeave = 0x00000002

	spiGetWorkArea = 0x0030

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

	targetNone       = -1
	targetServer     = 0
	targetAccount    = 1
	targetPassword   = 2
	targetGame       = 3
	targetLogin      = 4
	targetClose      = 5
	targetAuto       = 6
	targetRestore    = 7
	targetStart      = 8
	targetDiagnose   = 9
	targetDiagBack   = 10
	targetDiagRerun  = 11
	targetDiagReport = 12
	targetDiagFix    = 13
	targetModeLocal  = 14
	targetModeLAN    = 15
	targetLanguage   = 16
	// 本机服务端组件操作（卡片内的三个按钮）。
	targetServerStart   = 17
	targetServerStop    = 18
	targetServerRestart = 19
	// targetCount 是 hover/press 数组的长度，新增 target 必须同步加一。
	targetCount = 20

	connModeLocal = 0
	connModeLAN   = 1

	dialogWidth = 880
	// 两套高度：有无服务端组件卡片。只装 join.exe 连别人服务器时，
	// 用带卡片的高度会在底部空出一大块。
	dialogHeight           = 580 // 无服务端卡片
	dialogHeightWithServer = 696 // 有服务端卡片

	openSourceNotice = "本项目免费开源，作者未收取任何费用，谨防被骗，三个QQ交流群：1128152596、1134665746、1135201674"

	unitPixel              = 2
	smoothingHighQuality   = 4
	textHintClearType      = 5
	pixelOffsetHighQuality = 2
)

// preferredHeight 返回当前内容实际需要的窗口高度（DIP 逻辑值）。
//
// 高度不再写死：只装 join.exe 连别人服务器时没有服务端组件卡片，
// 用带卡片的高度会在底部留出一大块空白。窗口创建时就按这个值定尺寸，
// 避免"先画大再缩"的跳动。
func (d *joinDialog) preferredHeight() int32 {
	if d.localServerManaged() {
		return dialogHeightWithServer
	}
	return dialogHeight
}

// 配色（ARGB）：深藏青底 + 翡翠绿强调，参考 OFCM Desk 控制台的暗色卡片风格。
// 层级靠"色阶"而不是投影表达——界面里没有一处 CSS 式阴影。
const (
	colBgTop      = 0xFF0F1319 // 窗口底：略亮的藏青，给下方留出层次
	colBgBottom   = 0xFF0A0D12
	colBorder     = 0xFF1E2630 // 窗口外描边（1px）
	colCardBg     = 0xFF141A22 // 卡片/面板底
	colCardBorder = 0xFF222C38
	colDivider    = 0xFF1D2530

	// 强调色取截图的翡翠绿（主行动按钮），蓝色降为信息/链接的次强调。
	colAccent   = 0xFF2FD48A
	colAccentHi = 0xFF5FE5AC
	colAccentLo = 0xFF22B573
	colOnAccent = 0xFF04150D // 强调色上的文字/图标：深色而非白色

	colText      = 0xFFE7ECF2
	colTextMuted = 0xFF96A2B2
	colHint      = 0xFF6C7A8C

	colInputBg     = 0xFF0E141B // 比卡片再暗一档，读作"可输入"
	colFieldBorder = 0xFF2A3542
	colPlaceholder = 0xFF5F6D7E

	colSecText   = 0xFFE7ECF2
	colSecBorder = 0xFF2A3542
	colSecHover  = 0xFF1A222C

	colError        = 0xFFFF6E7A // 暗底上的错误色，比纯红更耐看
	colWarn         = 0xFFE0A743
	colOk           = 0xFF2FD48A
	colInfo         = 0xFF4CB3D4
	colDisabledFill = 0xFF1A222C
	colDisabledText = 0xFF5F6D7E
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
	badge, title, subtitle, close rectF
	language                      rectF

	serverLabel, serverField     rectF
	modeSwitch                   rectF
	modeLocal, modeLAN           rectF
	accountLabel, accountField   rectF
	passwordLabel, passwordField rectF
	gameLabel, gameField         rectF
	auto                         rectF
	note                         rectF

	statusCard     rectF
	statusTitle    rectF
	statusRow      rectF
	statusDivider  rectF
	statusLabels   [3]rectF
	statusValues   [3]rectF
	statusDivider2 rectF
	stepCircles    [3]rectF
	stepLabels     [3]rectF

	openSource rectF

	// credentialHint 是账号/密码下方的「密码从哪来」说明行。
	credentialHint rectF
	// serverPanel 是本机服务端组件状态卡片（仅完整服务端包显示）。
	serverPanel                   rectF
	serverStart, serverStop, serverRestart rectF

	restore, diagnose, login, start rectF

	diagSummaryCard rectF
	diagRows        [7]rectF
	diagBack        rectF
	diagRerun       rectF
	diagReport      rectF
	diagFix         rectF
}

type dialogResult struct {
	Resolved runtimeConfig
	Session  launcherSession
}

type loginTaskResult struct {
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
	Field          int
	InvalidSession bool
}

type pasteTaskResult struct {
	Text  string
	Field int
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

	hoverTarget [targetCount]bool
	pressBtn    int
	lang        string

	caretOn bool

	mouseX, mouseY float32
	tracking       bool
	dragField      int

	animTimer  bool
	caretTimer bool

	ok     bool
	result runtimeConfig

	initial       runtimeConfig
	base          config
	path          string
	local         config
	overrides     runtimeOverrides
	serverLocked  bool
	initialServer string
	serverDirty   bool
	connMode      int
	lastLANServer string

	loginBusy     bool
	loginMu       sync.Mutex
	loginResult   *loginTaskResult
	session       *launcherSession
	cached        *launcherSession
	cacheFallback bool

	// 启动按钮可用状态由输入/登录状态变化驱动，绘制时不再读证书文件：
	// WM_PAINT 里做磁盘 I/O 会让窗口在慢盘或网络盘上整块变白、无法点击。
	startReady  bool
	browsing    bool
	starting    bool
	pasting     bool
	diagnosing  bool
	fixing      bool
	diagView    bool
	initPending bool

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
	fonts       *fontSet
	fontScale   float32
	brandBitmap uintptr

	// 一键还原需要提权（UAC）和写 hosts，放到后台执行，避免阻塞窗口消息循环。
	restoring   bool
	restoreMu   sync.Mutex
	restoreInfo []string
	restoreErr  string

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

// layout 用 DIP 计算全部命中区域。整窗固定尺寸，分三段：
// 标题栏（品牌标 + 标题 + 关闭）、主体（左侧单列连接表单 / 右侧状态面板）、页脚（操作）。
func (d *joinDialog) layout(w, h float32) dialogLayout {
	var l dialogLayout
	margin := d.dip(28)

	l.badge = rectF{margin, d.dip(14), d.dip(40), d.dip(40)}
	l.title = rectF{margin + d.dip(54), d.dip(11), w - margin - d.dip(286), d.dip(30)}
	l.subtitle = rectF{margin + d.dip(54), d.dip(42), w - margin - d.dip(286), d.dip(18)}
	l.language = rectF{w - margin - d.dip(172), d.dip(10), d.dip(122), d.dip(32)}
	l.close = rectF{w - d.dip(50), d.dip(10), d.dip(40), d.dip(32)}

	bodyTop := d.dip(96)
	statusW := d.dip(268)
	leftW := w - margin*2 - statusW - d.dip(24)

	// 左侧：服务器独占一行，账号/密码并排，游戏目录带"浏览…"。
	modeW, modeH := d.dip(148), d.dip(22)
	l.serverLabel = rectF{margin, bodyTop, leftW - modeW - d.dip(12), d.dip(16)}
	l.modeSwitch = rectF{margin + leftW - modeW, bodyTop - d.dip(6), modeW, modeH}
	halfMode := modeW / 2
	l.modeLocal = rectF{l.modeSwitch.X, l.modeSwitch.Y, halfMode, modeH}
	l.modeLAN = rectF{l.modeSwitch.X + halfMode, l.modeSwitch.Y, modeW - halfMode, modeH}
	l.serverField = rectF{margin, bodyTop + d.dip(20), leftW, d.dip(46)}

	half := (leftW - d.dip(16)) / 2
	l.accountLabel = rectF{margin, bodyTop + d.dip(92), half, d.dip(16)}
	l.accountField = rectF{margin, bodyTop + d.dip(112), half, d.dip(46)}
	l.passwordLabel = rectF{margin + half + d.dip(16), bodyTop + d.dip(92), half, d.dip(16)}
	l.passwordField = rectF{margin + half + d.dip(16), bodyTop + d.dip(112), half, d.dip(46)}

	browseW := d.dip(112)
	l.gameLabel = rectF{margin, bodyTop + d.dip(192), leftW, d.dip(16)}
	l.gameField = rectF{margin, bodyTop + d.dip(212), leftW - browseW - d.dip(12), d.dip(46)}
	l.auto = rectF{margin + leftW - browseW, bodyTop + d.dip(212), browseW, d.dip(46)}

	// 账号密码来源说明：夹在密码字段与游戏目录之间，始终占位，
	// 出现/消失不推动布局。上下各留 6/20px，避免正文与下面的标签挤在一起
	// （提示行字号比字段标签大，留 4px 会在视觉上贴住）。
	l.credentialHint = rectF{margin, bodyTop + d.dip(162), leftW, d.dip(18)}

	// 本机服务端组件卡片：只有完整服务端包存在时才占位。
	// 不占位时提示槽直接跟在游戏目录下方，否则中部会留出一大块空白
	// （只装 join.exe 连别人服务器的常见情形）。
	nextY := bodyTop + d.dip(266)
	if d.localServerManaged() {
		l.serverPanel = rectF{margin, nextY, leftW, d.dip(118)}
		// 卡片内三个操作按钮：贴底右对齐，尺寸与 footer 的次要按钮一致。
		btnH := d.dip(30)
		btnRight := l.serverPanel.X + l.serverPanel.W - d.dip(14)
		l.serverRestart = rectF{btnRight - d.dip(92), l.serverPanel.Y + l.serverPanel.H - btnH - d.dip(12), d.dip(92), btnH}
		l.serverStop = rectF{l.serverRestart.X - d.dip(8) - d.dip(76), l.serverRestart.Y, d.dip(76), btnH}
		l.serverStart = rectF{l.serverStop.X - d.dip(8) - d.dip(76), l.serverRestart.Y, d.dip(76), btnH}
		nextY += d.dip(118) + d.dip(8)
	}

	// 提示/错误槽位：始终占位，出现文案时布局不跳动。
	l.note = rectF{margin, nextY, leftW, d.dip(52)}

	// 右侧状态面板：与左侧提示槽底部对齐。
	l.statusCard = rectF{w - margin - statusW, bodyTop, statusW, d.dip(320)}
	cx := l.statusCard.X + d.dip(20)
	innerW := l.statusCard.W - d.dip(40)
	cy := l.statusCard.Y
	l.statusTitle = rectF{cx, cy + d.dip(18), innerW, d.dip(18)}
	l.statusRow = rectF{cx, cy + d.dip(46), innerW, d.dip(22)}
	l.statusDivider = rectF{cx, cy + d.dip(80), innerW, d.scale}
	for i := 0; i < 3; i++ {
		l.statusLabels[i] = rectF{cx, cy + d.dip(90) + float32(i)*d.dip(44), innerW, d.dip(14)}
		l.statusValues[i] = rectF{cx, cy + d.dip(106) + float32(i)*d.dip(44), innerW, d.dip(22)}
	}
	l.statusDivider2 = rectF{cx, cy + d.dip(226), innerW, d.scale}
	for i := 0; i < 3; i++ {
		l.stepCircles[i] = rectF{cx, cy + d.dip(240) + float32(i)*d.dip(24), d.dip(16), d.dip(16)}
		l.stepLabels[i] = rectF{cx + d.dip(26), cy + d.dip(238) + float32(i)*d.dip(24), innerW - d.dip(26), d.dip(20)}
	}

	// 开源横幅放在左侧内容与右侧状态卡的共同底边之下。
	// 两侧高度随「有没有服务端卡片」变化，横幅必须同时让开，
	// 否则会压到其中一侧（dialog_window_test.go 会直接报错）。
	contentBottom := l.note.Y + l.note.H
	if statusBottom := l.statusCard.Y + l.statusCard.H; statusBottom > contentBottom {
		contentBottom = statusBottom
	}
	l.openSource = rectF{margin, contentBottom + d.dip(6), w - margin*2, d.dip(36)}

	footerBtn := h - d.dip(57)
	l.restore = rectF{margin, footerBtn, d.dip(190), d.dip(40)}
	l.diagnose = rectF{l.restore.X + l.restore.W + d.dip(10), footerBtn, d.dip(108), d.dip(40)}
	l.start = rectF{w - margin - d.dip(216), footerBtn, d.dip(216), d.dip(40)}
	l.login = rectF{l.start.X - d.dip(12) - d.dip(104), footerBtn, d.dip(104), d.dip(40)}

	l.diagSummaryCard = rectF{margin, d.dip(86), w - margin*2, d.dip(72)}
	diagRowCount := 6
	if d.diagSummary != nil && len(d.diagSummary.Checks) > 6 {
		diagRowCount = 7
	}
	rowH, rowGap := d.dip(44), d.dip(6)
	if diagRowCount > 6 {
		rowH, rowGap = d.dip(38), d.dip(5)
	}
	rowY := d.dip(170)
	for i := 0; i < len(l.diagRows); i++ {
		l.diagRows[i] = rectF{margin, rowY + float32(i)*(rowH+rowGap), w - margin*2, rowH}
	}
	l.diagBack = rectF{margin, footerBtn, d.dip(92), d.dip(40)}
	l.diagRerun = rectF{l.diagBack.X + l.diagBack.W + d.dip(10), footerBtn, d.dip(108), d.dip(40)}
	l.diagReport = rectF{l.diagRerun.X + l.diagRerun.W + d.dip(10), footerBtn, d.dip(108), d.dip(40)}
	l.diagFix = rectF{w - margin - d.dip(216), footerBtn, d.dip(216), d.dip(40)}
	return l
}

func (d *joinDialog) currentLayout() dialogLayout {
	var rc winRect
	procGetClientRect.Call(d.hwnd, uintptr(unsafe.Pointer(&rc)))
	w := float32(rc.Right - rc.Left)
	h := float32(rc.Bottom - rc.Top)
	return d.layout(w, h)
}

func (d *joinDialog) hitTarget(x, y float32) int {
	l := d.currentLayout()
	if d.diagView {
		switch {
		case l.close.contains(x, y):
			return targetClose
		case l.language.contains(x, y):
			return targetLanguage
		case l.diagBack.contains(x, y):
			return targetDiagBack
		case l.diagRerun.contains(x, y):
			return targetDiagRerun
		case l.diagReport.contains(x, y):
			return targetDiagReport
		case l.diagFix.contains(x, y):
			return targetDiagFix
		}
		return targetNone
	}
	switch {
	case l.close.contains(x, y):
		return targetClose
	case l.language.contains(x, y):
		return targetLanguage
	case l.login.contains(x, y):
		return targetLogin
	case l.auto.contains(x, y):
		return targetAuto
	// 服务端组件按钮只在卡片真正画出来时参与命中，否则会命中不可见区域。
	case d.localServerManaged() && l.serverStart.contains(x, y):
		return targetServerStart
	case d.localServerManaged() && l.serverStop.contains(x, y):
		return targetServerStop
	case d.localServerManaged() && l.serverRestart.contains(x, y):
		return targetServerRestart
	case l.restore.contains(x, y):
		return targetRestore
	case l.diagnose.contains(x, y):
		return targetDiagnose
	case l.start.contains(x, y):
		return targetStart
	case l.modeLocal.contains(x, y):
		return targetModeLocal
	case l.modeLAN.contains(x, y):
		return targetModeLAN
	case l.serverField.contains(x, y):
		return targetServer
	case l.accountField.contains(x, y):
		return targetAccount
	case l.passwordField.contains(x, y):
		return targetPassword
	case l.gameField.contains(x, y):
		return targetGame
	}
	return targetNone
}

// ---------------------------------------------------------------------------
// 窗口生命周期
// ---------------------------------------------------------------------------

type winRect struct{ Left, Top, Right, Bottom int32 }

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

// promptConfig 弹出启动窗口，在同一处完成服务器登录与启动确认。
// 返回 ok=false 表示用户直接关闭窗口；登录成功不会自动启动游戏。
func promptConfig(initial runtimeConfig, local config, overrides runtimeOverrides) (dialogResult, bool) {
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
		return dialogResult{}, false
	}

	d := &joinDialog{
		focus: targetAccount, errField: -1, pressBtn: -1, dragField: -1, caretOn: true,
		initial: initial, base: base, path: initial.Path, local: local, overrides: overrides, result: initial,
		serverLocked: strings.TrimSpace(overrides.Server) != "" || strings.TrimSpace(runtimeOverridesFromEnv().Server) != "",
		initPending:  true,
		lang:         currentJoinLanguage(),
		// 服务端组件与 join.exe 同目录（完整 rf4ss 包）；config.yaml 优先用
		// join.json 同目录的那份，回落到可执行文件目录。
		server: newServerManager(exeDir(), pickServerConfigPath(initial.Path)),
	}
	defer d.server.Close()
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
	if badgeIcon := loadAppIcon(inst, 128, 128); badgeIcon != 0 {
		var bmp uintptr
		if st, _, _ := procGdipCreateBitmapFromHICON.Call(uintptr(badgeIcon), uintptr(unsafe.Pointer(&bmp))); st == 0 && bmp != 0 {
			d.brandBitmap = bmp
		}
		procDestroyIcon.Call(uintptr(badgeIcon))
	}
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	wc := wndClassExW{
		Style:         csDropShadow,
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
		return dialogResult{}, false
	}

	title, _ := windows.UTF16PtrFromString(joinText(appTitle))
	prefH := float32(d.preferredHeight())
	h, _, createErr := procCreateWindowExW.Call(
		dialogExStyle,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		0, 0, uintptr(dialogWidth), uintptr(prefH),
		0, 0, inst, 0,
	)
	if h == 0 {
		logfAsync("CreateWindowExW 失败: %v", createErr)
		messageBox("创建服务器配置窗口失败: "+createErr.Error(), appTitle, mbOK|mbIconError)
		return dialogResult{}, false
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
	var work winRect
	procSystemParametersInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0)
	if work.Right <= work.Left || work.Bottom <= work.Top {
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
	procShowWindow.Call(h, swShow)
	procUpdateWindow.Call(h)
	fg, _, _ := procSetForegroundWindow.Call(h)
	procSetFocus.Call(h)
	procSetTimer.Call(h, idtimerCaret, 530, 0)
	d.caretTimer = true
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
	logfAsync("配置窗口关闭: 用户确认=%v", d.ok)

	if !d.ok || d.session == nil {
		return dialogResult{}, false
	}
	return dialogResult{Resolved: d.result, Session: *d.session}, true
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
	host, port, canonical, err := normalizeServerInput(serverText, cfg.Port)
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
	if idx < targetServer || idx > targetGame || d.loginBusy || d.restoring || d.starting || d.diagnosing || d.fixing {
		return false
	}
	return idx != targetServer || !d.serverLocked
}

// busy 表示有后台任务在跑，按钮与输入需要暂时禁用。
func (d *joinDialog) busy() bool {
	return d.loginBusy || d.restoring || d.browsing || d.starting || d.diagnosing || d.fixing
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

func (d *joinDialog) canStart() bool {
	if d.busy() || d.session == nil || strings.TrimSpace(d.fields[targetGame].value()) == "" {
		return false
	}
	cfg, _, err := d.collect(false)
	if err != nil {
		return false
	}
	return d.sessionReady(*d.session, cfg)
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
	d.startReady = d.canStart()
}

func (d *joinDialog) targetEnabled(target int) bool {
	switch target {
	case targetClose:
		return true
	case targetLanguage:
		return true
	case targetServer, targetAccount, targetPassword, targetGame:
		return d.fieldEditable(target)
	case targetLogin:
		return d.canLogin()
	case targetStart:
		return d.startReady
	case targetAuto, targetRestore, targetDiagnose, targetDiagBack, targetDiagRerun:
		return !d.busy()
	case targetModeLocal, targetModeLAN:
		return !d.busy() && !d.serverLocked
	case targetDiagReport:
		return !d.busy() && d.diagSummary != nil && d.diagSummary.ReportPath != ""
	case targetDiagFix:
		return !d.busy() && d.diagSummary != nil && d.diagSummary.FixPlan.Count() > 0
	default:
		return false
	}
}

func (d *joinDialog) invalidateLogin() {
	d.session, d.cached = nil, nil
	d.cacheFallback = false
	d.refreshStartReady()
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

func currentServerPort(serverText string, fallback int) int {
	if _, port, _, err := normalizeServerInput(serverText, fallback); err == nil && port >= 1 && port <= 65535 {
		return port
	}
	if fallback >= 1 && fallback <= 65535 {
		return fallback
	}
	return 443
}

func (d *joinDialog) syncConnModeFromServer() {
	raw := strings.TrimSpace(d.fields[targetServer].value())
	if raw == "" {
		return
	}
	if host, _, _, err := normalizeServerInput(raw, d.base.Port); err == nil {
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
	cur := strings.TrimSpace(d.fields[targetServer].value())
	port := currentServerPort(cur, d.base.Port)
	if mode == connModeLocal {
		if cur != "" && detectConnMode(cur) == connModeLAN {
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
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

func (d *joinDialog) markFieldChanged(idx int) {
	if idx == targetServer && !d.serverLocked {
		d.serverDirty = strings.TrimSpace(d.fields[targetServer].value()) != d.initialServer
		d.syncConnModeFromServer()
	}
	if idx == targetServer || idx == targetAccount {
		d.invalidateLogin()
		d.infoText = ""
	}
	if idx != targetPassword {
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
		if host, port, canonical, err := normalizeServerInput(serverText, cfg.Port); err == nil {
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

func (d *joinDialog) cycleLanguage() {
	d.lang = joini18n.Next(d.lang)
	setJoinLanguage(d.lang)

	cfg := d.base
	cfg.Language = d.lang
	if err := saveConfig(d.path, cfg); err != nil {
		logfAsync("保存界面语言失败: %v", err)
		d.setError("保存配置失败: "+err.Error(), targetNone)
	} else {
		d.base.Language = d.lang
		d.local.Language = d.lang
		d.result.Config.Language = d.lang
		d.saveHint = "已保存"
		d.clearError()
	}
	d.noteCacheLines = nil
	if d.hwnd != 0 {
		title, _ := windows.UTF16PtrFromString(joinText(appTitle))
		procSetWindowTextW.Call(d.hwnd, uintptr(unsafe.Pointer(title)))
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

// persistUserInput 把当前输入写回 join.json；只写服务器/账号/游戏目录。
// 失败只记日志，不打断登录或启动流程。
func (d *joinDialog) persistUserInput() {
	cfg, changed := mergePersistableInput(d.base, d.serverDirty, d.serverLocked,
		d.fields[targetServer].value(), d.fields[targetAccount].value(), d.fields[targetGame].value())
	if !changed {
		return
	}
	snap := cfg.Server + "\x00" + cfg.Account + "\x00" + cfg.GamePath
	if snap == d.lastPersisted {
		return
	}
	if err := saveConfig(d.path, cfg); err != nil {
		logfAsync("自动保存连接配置失败: %v", err)
		return
	}
	d.lastPersisted = snap
	d.base.Server, d.base.Account, d.base.GamePath = cfg.Server, cfg.Account, cfg.GamePath
	d.saveHint = "已保存"
	logfAsync("已自动保存连接配置: 服务器=%q 账号=%q 游戏目录=%q", cfg.Server, cfg.Account, cfg.GamePath)
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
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
	if !quickIsGameExe(exe) {
		return "", fmt.Errorf("目录下没有 rf4_x64.exe: %s", raw)
	}
	return exe, nil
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
				if res.Session != nil {
					res.Message = "已自动识别游戏目录并载入登录缓存，可直接启动游戏"
				} else if res.Message == "" {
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
	if res == nil || d.loginBusy || d.session != nil {
		return
	}
	resolved := res.Resolved
	d.base = resolved.Config
	d.initial = resolved
	if canonical := canonicalServer(resolved.Config.Host, resolved.Config.Port); canonical != "" &&
		!d.serverDirty && d.fields[targetServer].value() == d.initialServer {
		d.initialServer = canonical
		d.fields[targetServer] = newInputField(canonical, 260)
		d.syncConnModeFromServer()
	}
	if strings.TrimSpace(d.fields[targetAccount].value()) == "" && res.Login != "" {
		d.fields[targetAccount] = newInputField(res.Login, 128)
	}
	if res.AutoGameDir != "" {
		curGame := strings.TrimSpace(d.fields[targetGame].value())
		if curGame == "" || strings.EqualFold(curGame, filepath.Dir(d.base.GamePath)) || strings.EqualFold(curGame, d.base.GamePath) {
			d.setFieldText(targetGame, res.AutoGameDir)
			d.base.GamePath = res.AutoGameExe
			resolved.Config.GamePath = res.AutoGameExe
			d.initial.Config.GamePath = res.AutoGameExe
			d.scheduleUserSave()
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
		d.invalidateLogin()
		if res.Message != "" {
			d.setError(res.Message, targetPassword)
		}
	} else if res.Message != "" && d.errText == "" {
		d.setInfo(res.Message)
	}
	d.refreshStartReady()
	procInvalidateRect.Call(d.hwnd, 0, 0)
}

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
		return &session, cachedCfg, "已载入有效期内的本地登录缓存（暂未连上服务器校验），确认游戏目录后可主动启动", false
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
	dir := filepath.Dir(game)
	d.setFieldText(targetGame, dir)
	d.browsing = true
	d.refreshStartReady()
	d.setInfo("正在校验并保存游戏目录…")

	serverText := d.fields[targetServer].value()
	accountText := d.fields[targetAccount].value()
	base, dirty, locked, path := d.base, d.serverDirty, d.serverLocked, d.path
	hwnd := d.hwnd
	go func() {
		started := time.Now()
		res := browseTaskResult{Dir: dir, Field: targetNone}
		cfg, field, err := collectConfigFrom(base, dirty, locked, serverText, accountText, dir, true)
		if err != nil {
			res.Err, res.Field = err.Error(), field
		} else if err := saveConfig(path, cfg); err != nil {
			res.Err = "保存配置失败: " + err.Error()
		}
		logf("浏览校验完成（用时 %dms）: dir=%s err=%q", time.Since(started).Milliseconds(), dir, res.Err)
		d.taskMu.Lock()
		d.browseResult = &res
		d.taskMu.Unlock()
		procPostMessage.Call(hwnd, wmAppBrowseDone, 0, 0)
	}()
}

func (d *joinDialog) finishBrowse() {
	d.browsing = false
	d.taskMu.Lock()
	res := d.browseResult
	d.browseResult = nil
	d.taskMu.Unlock()
	d.refreshStartReady()
	if res == nil {
		return
	}
	if res.Err != "" {
		logfAsync("校验目录失败: %s", res.Err)
		d.setError(res.Err, res.Field)
		return
	}
	logfAsync("已保存游戏目录: %s", res.Dir)
	d.setInfo("已选择并保存：" + res.Dir)
}

func (d *joinDialog) restoreAction() {
	if d.busy() {
		return
	}
	logfAsync("点击「一键还原官方配置」")
	d.restoring = true
	d.refreshStartReady()
	d.setInfo("正在还原官方配置，请稍候…")
	hwnd := d.hwnd
	go func() {
		started := time.Now()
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
	d.diagView = true
	d.fixStatus = ""
	d.fixStatusErr = false
	status := res.SummaryHeadline()
	if res.ReportPath != "" {
		status += "（报告已保存）"
	}
	if res.CheckFails > 0 {
		d.setError(status, targetNone)
	} else {
		d.setInfo(status)
	}
	procInvalidateRect.Call(d.hwnd, 0, 1)
}

func (d *joinDialog) fixAction() {
	if d.busy() || d.diagSummary == nil || d.diagSummary.FixPlan.Count() == 0 {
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
		d.setError("请填写服务器、账号和密码", targetNone)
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
	d.loginResult = nil
	d.initPending = false
	d.refreshStartReady()
	d.setInfo("正在登录服务器并验证证书，请稍候…")
	hwnd := d.hwnd
	targetIsLocal := isLoopbackHost(cfg.Host)
	serverMgr := d.server
	go func() {
		started := time.Now()
		result := loginTaskResult{
			Resolved:  runtimeConfig{Config: cfg, Path: path, Sources: sources},
			Canonical: canonical, Field: targetNone,
		}
		// 服务器启动前置：目标就是本机时，先把本地服务端拉起来。
		// 连别人开好的服务器（非回环地址）不碰本机进程。
		if targetIsLocal && serverMgr != nil {
			ready, reason := serverMgr.EnsureStarted(75 * time.Second)
			logf("服务器启动前置：ready=%v reason=%q（用时 %dms）", ready, reason, time.Since(started).Milliseconds())
			if !ready && reason != "" {
				// 不可用（不是完整服务端包）时继续尝试登录：用户可能已经
				// 在别处启动了服务，或者服务端就在同机但由 launcher 管理。
				logf("服务器启动前置未就绪，继续尝试登录: %s", reason)
			}
		}
		resolved, resolveErr := newRuntimeResolver().resolve(input, overrides, true)
		result = completeLoginAttempt(result, cfg, account, password, resolved, resolveErr, loginToGateway, verifyJoinSession)
		logf("登录：网关认证完成（用时 %dms）: err=%q", time.Since(started).Milliseconds(), result.Err)
		d.loginMu.Lock()
		d.loginResult = &result
		d.loginMu.Unlock()
		procPostMessage.Call(hwnd, wmAppLoginDone, 0, 0)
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
	} else {
		result.Resolved = resolved
		loggedCfg, session, warning, loginErr := loginFn(resolved.Config, account, password)
		if loginErr != nil {
			result.Err = loginErr.Error()
			if errors.Is(loginErr, errInvalidCredentials) {
				authRejected = true
				result.Field = targetPassword
				clearLoginSessionCache()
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
			} else {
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
	d.initPending = false
	d.loginMu.Lock()
	result := d.loginResult
	d.loginResult = nil
	d.loginMu.Unlock()
	if result == nil {
		d.refreshStartReady()
		return
	}
	logfAsync("登录结果已回到 UI 线程: err=%q", result.Err)
	d.result = result.Resolved
	if result.Err != "" {
		d.invalidateLogin()
		if result.Cached != nil {
			session := *result.Cached
			d.session, d.cached = &session, &session
			d.cacheFallback = true
			d.refreshStartReady()
			d.setError("登录失败："+result.Err+"；已使用有效期内的本地登录缓存，可主动启动游戏", result.Field)
		} else {
			d.setError(result.Err, result.Field)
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
	message := "登录成功，证书已安装并保存令牌；请主动点击「启动游戏加入服务器」"
	if result.Warning != "" {
		message += "。" + result.Warning
	}
	d.setInfo(message)
}

// startAction 只做输入快照并立即返回消息循环；目录探测、证书比对与落盘都在后台。
func (d *joinDialog) startAction() {
	if d.loginBusy {
		d.setError("正在登录，请稍候…", targetNone)
		return
	}
	if d.restoring {
		d.setError("正在还原官方配置，请稍候…", targetNone)
		return
	}
	if d.browsing || d.starting {
		return
	}
	logfAsync("点击「启动游戏加入服务器」")
	if d.session == nil {
		d.setError("请先登录服务器", targetPassword)
		return
	}
	d.starting = true
	d.refreshStartReady()
	d.setInfo("正在校验游戏目录与登录状态…")

	serverText := d.fields[targetServer].value()
	accountText := d.fields[targetAccount].value()
	gameText := d.fields[targetGame].value()
	base, dirty, locked, path := d.base, d.serverDirty, d.serverLocked, d.path
	sessionBase, sessionFallback := d.result.Config, d.base
	session := *d.session
	hwnd := d.hwnd
	go func() {
		started := time.Now()
		res := startTaskResult{Field: targetNone}
		cfg, field, err := collectConfigFrom(base, dirty, locked, serverText, accountText, gameText, true)
		if err != nil {
			res.Err, res.Field = err.Error(), field
		}
		if res.Err == "" {
			sessionCfg := sessionConfigFrom(sessionBase, sessionFallback, cfg)
			if err := evaluateStartSession(session, sessionCfg, cfg.Account, time.Now(), verifyJoinSession); err != nil {
				res.Err, res.Field, res.InvalidSession = err.Error(), targetPassword, true
			} else {
				cfg.Cert, cfg.certPEM, cfg.certFromLocal = sessionCfg.Cert, sessionCfg.certPEM, false
				cfg.Region = sessionCfg.Region
				if err := saveConfig(path, cfg); err != nil {
					res.Err = "保存配置失败: " + err.Error()
				} else {
					res.Config = cfg
				}
			}
		}
		logf("启动前校验完成（用时 %dms）: 游戏=%q err=%q", time.Since(started).Milliseconds(), res.Config.GamePath, res.Err)
		d.taskMu.Lock()
		d.startResult = &res
		d.taskMu.Unlock()
		procPostMessage.Call(hwnd, wmAppStartDone, 0, 0)
	}()
}

func evaluateStartSession(session launcherSession, sessionCfg config, account string, now time.Time, verifyFn func(config, launcherSession) error) error {
	if err := sessionMatches(session, sessionCfg, account, now); err != nil {
		return fmt.Errorf("%s，请重新登录", err.Error())
	}
	if verifyErr := verifyFn(sessionCfg, session); errors.Is(verifyErr, errSessionRevoked) {
		clearLoginSessionCache()
		return errSessionRevoked
	}
	return nil
}

// finishStart 在 UI 线程应用后台校验结果，通过后销毁窗口并返回主流程。
func (d *joinDialog) finishStart() {
	d.starting = false
	d.taskMu.Lock()
	res := d.startResult
	d.startResult = nil
	d.taskMu.Unlock()
	d.refreshStartReady()
	if res == nil {
		return
	}
	if res.InvalidSession {
		d.invalidateLogin()
	}
	if res.Err != "" {
		logfAsync("启动前校验失败: %s", res.Err)
		d.setError(res.Err, res.Field)
		return
	}
	d.result = runtimeConfig{Config: res.Config, Path: d.path, Sources: d.result.Sources}
	logfAsync("确认游戏路径: %s", res.Config.GamePath)
	d.ok = true
	procDestroyWindow.Call(d.hwnd)
	logfAsync("配置窗口已销毁，返回主流程")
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

// applyShape 让窗口变成圆角：Win11 交给 DWM（带抗锯齿），老系统退回窗口区域裁剪。
func (d *joinDialog) applyShape() {
	const dwmwaWindowCornerPreference = 33
	pref := uint32(2) // DWMWCP_ROUND
	status, _, _ := procDwmSetWindowAttribute.Call(d.hwnd,
		dwmwaWindowCornerPreference,
		uintptr(unsafe.Pointer(&pref)),
		uintptr(unsafe.Sizeof(pref)))
	if status == 0 {
		return
	}
	var rc winRect
	procGetClientRect.Call(d.hwnd, uintptr(unsafe.Pointer(&rc)))
	rgn, _, _ := procCreateRoundRectRgn.Call(0, 0,
		uintptr(rc.Right+1), uintptr(rc.Bottom+1),
		uintptr(int32(2*d.corner)), uintptr(int32(2*d.corner)))
	if rgn != 0 {
		procSetWindowRgn.Call(d.hwnd, rgn, 1)
	}
}

// ---------------------------------------------------------------------------
// 消息处理
// ---------------------------------------------------------------------------

func (d *joinDialog) handleMessage(msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmNCHitTest:
		x := int32(int16(lparam & 0xFFFF))
		y := int32(int16((lparam >> 16) & 0xFFFF))
		var pt struct{ X, Y int32 }
		pt.X, pt.Y = x, y
		procScreenToClient.Call(d.hwnd, uintptr(unsafe.Pointer(&pt)))
		if d.hitTarget(float32(pt.X), float32(pt.Y)) != targetNone {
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
		logfAsync("窗口收到关闭请求")
		if d.saveTimer {
			procKillTimer.Call(d.hwnd, idtimerSave)
			d.saveTimer = false
		}
		// 关闭前同步保存一次：只写服务器/账号/游戏目录，文件很小，不会卡住窗口。
		d.persistUserInput()
		procDestroyWindow.Call(d.hwnd)
		return 0

	case wmDestroy:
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
		if tid, _, _ := procCurrentThreadID.Call(); d.uiThreadID != 0 && tid != d.uiThreadID {
			logfAsync("警告: 窗口消息线程已变化（%d → %d），消息循环可能已失去窗口", d.uiThreadID, tid)
		}
		d.freeFonts()
		if d.brandBitmap != 0 {
			procGdipDisposeImage.Call(d.brandBitmap)
			d.brandBitmap = 0
		}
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
			if d.focus >= 0 && d.fieldEditable(d.focus) && !d.fields[d.focus].hasSel() {
				d.caretOn = !d.caretOn
				procInvalidateRect.Call(d.hwnd, 0, 0)
			}
			return 0
		case idtimerSave:
			procKillTimer.Call(d.hwnd, idtimerSave)
			d.saveTimer = false
			d.persistUserInput()
			return 0
		}
		return 0

	case wmSetFocus:
		d.caretOn = true
		procInvalidateRect.Call(d.hwnd, 0, 0)
		return 0

	case wmKeyDown:
		if d.handleKey(uint32(wparam)) {
			return 0
		}
		return 0

	case wmKeyUp:
		return 0

	case wmChar:
		ch := rune(wparam & 0xFFFF)
		if ch >= 0x20 && ch != 0x7F && d.focus >= 0 && d.fieldEditable(d.focus) && d.acceptRune(ch) {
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
		if changed {
			d.startAnim()
		}
		return 0

	case wmMouseLeave:
		d.tracking = false
		d.mouseX, d.mouseY = -1, -1
		if d.setHover(targetNone) {
			d.startAnim()
		}
		return 0

	case wmLButtonDown:
		x := float32(int16(lparam & 0xFFFF))
		y := float32(int16((lparam >> 16) & 0xFFFF))
		d.mouseX, d.mouseY = x, y
		procSetCapture.Call(d.hwnd)
		tr := d.hitTarget(x, y)
		switch tr {
		case targetClose:
			procDestroyWindow.Call(d.hwnd)
		default:
			if d.targetEnabled(tr) {
				d.pressBtn = tr
				procInvalidateRect.Call(d.hwnd, 0, 0)
			}
			if tr >= targetServer && tr <= targetGame && d.fieldEditable(tr) {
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
		d.pressBtn = -1
		d.dragField = -1
		procReleaseCapture.Call()
		if btn >= 0 {
			target := d.hitTarget(x, y)
			if btn == target {
				switch btn {
				case targetLanguage:
					d.cycleLanguage()
				case targetAuto:
					d.autoDetectAction()
				case targetRestore:
					d.restoreAction()
				case targetDiagnose:
					d.diagnoseAction()
				case targetDiagBack:
					if !d.busy() {
						d.diagView = false
						d.fixStatus = ""
						d.fixStatusErr = false
						procInvalidateRect.Call(d.hwnd, 0, 1)
					}
				case targetDiagRerun:
					d.diagnoseAction()
				case targetDiagReport:
					if d.diagSummary != nil && d.diagSummary.ReportPath != "" {
						openFileWithShell(d.diagSummary.ReportPath)
					}
				case targetDiagFix:
					d.fixAction()
				case targetLogin:
					d.loginAction()
				case targetStart:
					d.startAction()
				case targetServerStart:
					d.serverAction(serverActionStart)
				case targetServerStop:
					d.serverAction(serverActionStop)
				case targetServerRestart:
					d.serverAction(serverActionRestart)
				case targetModeLocal:
					d.setConnMode(connModeLocal)
				case targetModeLAN:
					d.setConnMode(connModeLAN)
				}
			}
			procInvalidateRect.Call(d.hwnd, 0, 0)
		}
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
			if target >= targetServer && target <= targetGame && d.fieldEditable(target) {
				cursor, _, _ = procLoadCursorW.Call(0, 32513) // IDC_IBEAM
			} else if target == targetClose || target == targetLanguage || target == targetAuto || target == targetRestore || target == targetDiagnose || target == targetDiagBack || target == targetDiagRerun || target == targetDiagReport || target == targetDiagFix || target == targetLogin || target == targetStart || ((target == targetModeLocal || target == targetModeLAN) && d.targetEnabled(target)) {
				cursor, _, _ = procLoadCursorW.Call(0, 32649) // IDC_HAND
			}
			procSetCursor.Call(cursor)
			return 1
		}
		if ret, _, _ := procDefWindowProcW.Call(d.hwnd, msg, wparam, lparam); ret != 0 {
			return ret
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
		d.refreshStartReady()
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
	}
}

func (d *joinDialog) setError(text string, field int) {
	d.errText = text
	d.errField = field
	d.infoText = ""
	if field >= 0 {
		d.focus = field
		d.caretOn = true
	}
	d.startAnim()
	procInvalidateRect.Call(d.hwnd, 0, 0)
}

func (d *joinDialog) setInfo(text string) {
	d.errText = ""
	d.errField = -1
	d.infoText = text
	d.startAnim()
	procInvalidateRect.Call(d.hwnd, 0, 0)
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
	shift := keyDown(vkShift)
	ctrl := keyDown(vkControl)

	switch vk {
	case vkEscape:
		if d.diagView {
			if !d.busy() {
				d.diagView = false
				d.fixStatus = ""
				d.fixStatusErr = false
				procInvalidateRect.Call(d.hwnd, 0, 1)
			}
			return true
		}
		procDestroyWindow.Call(d.hwnd)
		return true
	case vkReturn:
		if d.diagView {
			return true
		}
		switch d.focus {
		case targetPassword:
			d.loginAction()
		case targetServer, targetAccount:
			d.setFocus(d.nextEditableField(d.focus, 1))
			procInvalidateRect.Call(d.hwnd, 0, 0)
		}
		return true
	case vkTab:
		if d.diagView {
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

	if d.diagView {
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
		if !f.deleteSel() && f.caret > 0 {
			f.text = append(f.text[:f.caret-1], f.text[f.caret:]...)
			f.caret--
			f.anchor = f.caret
		}
		changed, edited = true, true
	case vkDelete:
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
	d.animTimer = true
	procSetTimer.Call(d.hwnd, idtimerAnim, 16, 0)
}

func (d *joinDialog) stepAnim() bool {
	active := false
	move := func(cur *float32, target float32) {
		delta := target - *cur
		if absf(delta) < 0.02 {
			*cur = target
			return
		}
		*cur += delta * 0.28
		active = true
	}
	move(&d.hover[targetClose], boolT(d.hoverTarget[targetClose]))
	move(&d.hover[targetLanguage], boolT(d.hoverTarget[targetLanguage]))
	move(&d.hover[targetAuto], boolT(d.hoverTarget[targetAuto]))
	move(&d.hover[targetRestore], boolT(d.hoverTarget[targetRestore]))
	move(&d.hover[targetDiagnose], boolT(d.hoverTarget[targetDiagnose]))
	move(&d.hover[targetDiagBack], boolT(d.hoverTarget[targetDiagBack]))
	move(&d.hover[targetDiagRerun], boolT(d.hoverTarget[targetDiagRerun]))
	move(&d.hover[targetDiagReport], boolT(d.hoverTarget[targetDiagReport]))
	move(&d.hover[targetDiagFix], boolT(d.hoverTarget[targetDiagFix]))
	move(&d.hover[targetLogin], boolT(d.hoverTarget[targetLogin]))
	move(&d.hover[targetStart], boolT(d.hoverTarget[targetStart]))
	move(&d.hover[targetModeLocal], boolT(d.hoverTarget[targetModeLocal]))
	move(&d.hover[targetModeLAN], boolT(d.hoverTarget[targetModeLAN]))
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

	// 窗口底：上下一点点色阶差，层次完全由明度表达，没有投影也没有渐变按钮。
	g.fillRoundGrad(rectF{0, 0, w, h}, d.corner, colBgTop, colBgBottom, true)
	g.strokeRound(rectF{0.5 * d.scale, 0.5 * d.scale, w - d.scale, h - d.scale}, d.corner, colBorder, d.scale)

	d.drawHeader(g, fs, l)
	if d.diagView && d.diagSummary != nil {
		d.drawDiagnoseView(g, fs, l, w, h)
		return
	}
	d.drawFieldLabels(g, fs, l)
	d.drawField(g, fs, targetServer, l.serverField)
	d.drawField(g, fs, targetAccount, l.accountField)
	d.drawField(g, fs, targetPassword, l.passwordField)
	d.drawField(g, fs, targetGame, l.gameField)
	d.drawCredentialHint(g, fs, l.credentialHint)
	if d.localServerManaged() {
		d.drawServerPanel(g, fs, l)
	}
	d.drawNote(g, fs, l.note)
	d.drawStatusPanel(g, fs, l)
	d.drawOpenSourceBanner(g, fs, l.openSource)
	d.drawFooter(g, fs, l, w, h)
}

// drawHeader 标题栏：品牌标 + 标题 + 副标题，右侧是语言切换和 Windows 风格关闭键。
func (d *joinDialog) drawHeader(g *gfx, fs *fontSet, l dialogLayout) {
	d.drawBrandMark(g, l.badge)
	title := joinText(appTitle)
	g.textRect(d.fitText(g, fs.title, title, l.title.W), fs.title, colText, l.title, false)
	subtitle := "支持本机、局域网与公网服务器；服务器、账号与目录会自动保存"
	if d.diagView {
		subtitle = "连接诊断结果与自动修复 · 按 Esc 或「返回」回到连接设置"
	}
	subtitle = joinText(subtitle)
	g.textRect(d.fitText(g, fs.subtitle, subtitle, l.subtitle.W), fs.subtitle, colTextMuted, l.subtitle, false)
	d.drawButton(g, fs, l.language, joini18n.Native(d.lang), btnGhost, false,
		d.hover[targetLanguage], d.pressBtn == targetLanguage)
	d.drawClose(g, l.close)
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

func (d *joinDialog) drawDiagnoseView(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	s := d.diagSummary
	// 顶部诊断摘要卡
	sc := l.diagSummaryCard
	d.drawCard(g, sc)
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
	if d.fixStatus != "" {
		subText = joinText(d.fixStatus)
		if d.fixStatusErr {
			subColor = colError
		} else {
			subColor = mixColor(colText, colInfo, 0.45)
		}
	}
	g.textRect(d.fitText(g, fs.small, subText, sc.W-d.dip(52)), fs.small, subColor,
		rectF{sc.X + d.dip(36), sc.Y + d.dip(40), sc.W - d.dip(52), d.dip(20)}, false)

	// 分项检查列表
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
		titleW := d.dip(132)
		detailX := textX + titleW + d.dip(10)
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
			g.textRect(d.fitText(g, fs.small, joinText(chk.Detail), detailW), fs.small, colTextMuted,
				rectF{detailX, r.Y, detailW, r.H}, false)
		}
	}

	// 诊断页脚操作栏
	top := h - d.dip(74)
	g.line(0, top, w, top, colDivider, d.scale)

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
	fixDisabled := disabled || fixCount == 0

	d.drawButton(g, fs, l.diagBack, joinText("返回"), btnSecondary, disabled, d.hover[targetDiagBack], d.pressBtn == targetDiagBack)
	d.drawButton(g, fs, l.diagRerun, rerunLabel, btnGhost, disabled, d.hover[targetDiagRerun], d.pressBtn == targetDiagRerun)
	d.drawButton(g, fs, l.diagReport, joinText("打开报告"), btnGhost, reportDisabled, d.hover[targetDiagReport], d.pressBtn == targetDiagReport)
	d.drawButton(g, fs, l.diagFix, fixLabel, btnPrimary, fixDisabled, d.hover[targetDiagFix], d.pressBtn == targetDiagFix)
}

// drawFieldLabels 画四个字段标签；服务器被启动参数锁定时追加说明 chip，并在右侧提供 本地 / 局域网 模式切换。
func (d *joinDialog) drawFieldLabels(g *gfx, fs *fontSet, l dialogLayout) {
	serverLabel := joinText("服务器地址")
	g.textRect(serverLabel, fs.label, colTextMuted, l.serverLabel, false)
	if d.serverLocked {
		x := l.serverLabel.X + g.measure(serverLabel, fs.label).W + d.dip(8)
		text := joinText("由启动参数锁定")
		chip := rectF{x, l.serverLabel.Y - d.dip(2), g.measure(text, fs.small).W + d.dip(16), d.dip(20)}
		g.fillRound(chip, d.dip(4), 0x1FFFFFFF)
		g.textRect(text, fs.small, colTextMuted, chip, true)
	}
	d.drawModeSwitch(g, fs, l)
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
				g.fillRound(seg, d.dip(4), withAlpha(0xFFFFFF, uint8(14*hover)))
			}
			textCol := mixColor(colTextMuted, colText, hover)
			if locked {
				textCol = colDisabledText
			}
			g.textRect(it.label, fs.small, textCol, seg, true)
		}
	}
}

func (d *joinDialog) drawFooter(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	top := h - d.dip(74)
	g.line(0, top, w, top, colDivider, d.scale)

	restoreLabel := "一键还原官方配置"
	if d.restoring {
		restoreLabel = "正在还原…"
	}
	diagnoseLabel := "连接诊断"
	if d.diagnosing {
		diagnoseLabel = "诊断中…"
	}
	loginLabel := "登录"
	if d.loginBusy {
		loginLabel = "登录中…"
	}
	startLabel := "启动游戏加入服务器"
	if d.starting {
		startLabel = "正在校验…"
	}
	// 只读缓存值：WM_PAINT 里不做磁盘 I/O 或网络探测。
	loginEnabled, startEnabled, disabled := d.canLogin(), d.startReady, d.busy()
	d.drawButton(g, fs, l.restore, joinText(restoreLabel), btnGhost, disabled, d.hover[targetRestore], d.pressBtn == targetRestore)
	d.drawButton(g, fs, l.diagnose, joinText(diagnoseLabel), btnGhost, disabled, d.hover[targetDiagnose], d.pressBtn == targetDiagnose)
	d.drawButton(g, fs, l.login, joinText(loginLabel), btnSecondary, !loginEnabled, d.hover[targetLogin], d.pressBtn == targetLogin)
	d.drawButton(g, fs, l.start, joinText(startLabel), btnPrimary, !startEnabled, d.hover[targetStart], d.pressBtn == targetStart)
	d.drawButton(g, fs, l.auto, joinText("浏览…"), btnSecondary, disabled, d.hover[targetAuto], d.pressBtn == targetAuto)
}

// noteState 决定提示槽位的内容：错误 > 成功/信息 > 初始化中 > 常驻说明。
// panel=true 时渲染成 InfoBar（带左侧色条），false 时只是安静的一行说明文字。
func (d *joinDialog) noteState() (text string, color uint32, panel bool) {
	switch {
	case d.errText != "":
		return joinText(d.errText), colError, true
	case d.infoText != "":
		return joinText(d.infoText), colInfo, true
	case d.initPending:
		return joinText("正在获取服务器配置并检查本地登录缓存…"), colTextMuted, false
	}
	return joinText("服务器地址可填本机、局域网或公网；密码只用于本次登录，不落盘。"), colTextMuted, false
}

func (d *joinDialog) drawNote(g *gfx, fs *fontSet, r rectF) {
	text, color, panel := d.noteState()
	if text == "" {
		return
	}
	textX := r.X
	if panel {
		g.fillRound(r, d.dip(6), withAlpha(color, 20))
		g.fillRound(rectF{r.X, r.Y + d.dip(8), d.dip(3), r.H - d.dip(16)}, d.dip(1.5), color)
		textX = r.X + d.dip(16)
	}
	lines := d.wrapNote(g, fs.small, text, r.W-(textX-r.X)-d.dip(6))
	lineH := d.dip(19)
	y := r.Y + (r.H-float32(len(lines))*lineH)/2
	textColor := color
	if panel {
		textColor = mixColor(colText, color, 0.45)
	}
	for i, line := range lines {
		g.textRect(line, fs.small, textColor,
			rectF{textX, y + float32(i)*lineH, r.X + r.W - textX, lineH}, false)
	}
}

// wrapNote 缓存换行结果：悬停动画期间窗口每秒重绘数十次，逐字测量会白烧 CPU。
func (d *joinDialog) wrapNote(g *gfx, font uintptr, text string, width float32) []string {
	if d.noteCacheLines != nil && d.noteCacheText == text && absf(d.noteCacheWidth-width) < 0.5 {
		return d.noteCacheLines
	}
	lines := wrapByWidth(g, font, text, width, 2)
	d.noteCacheText, d.noteCacheWidth, d.noteCacheLines = text, width, lines
	return lines
}

// drawOpenSourceBanner 在页脚上方单行展示开源声明与 QQ 交流群信息。
func (d *joinDialog) drawOpenSourceBanner(g *gfx, fs *fontSet, r rectF) {
	g.fillRound(r, d.dip(6), colCardBg)
	g.strokeRound(rectF{r.X + d.scale/2, r.Y + d.scale/2, r.W - d.scale, r.H - d.scale},
		d.dip(6), colCardBorder, d.scale)
	g.fillRound(rectF{r.X, r.Y + d.dip(7), d.dip(3), r.H - d.dip(14)}, d.dip(1.5), colAccent)

	textColor := mixColor(colText, colTextMuted, 0.2)
	g.textRect(joinText(openSourceNotice), fs.small, textColor,
		rectF{r.X + d.dip(14), r.Y, r.W - d.dip(24), r.H}, false)
}

// wrapByWidth 按实测字宽换行，超过 maxLines 时在末行补省略号。
func wrapByWidth(g *gfx, font uintptr, text string, width float32, maxLines int) []string {
	var lines []string
	var cur []rune
	var curW float32
	for _, ch := range []rune(text) {
		w := g.measure(string(ch), font).W
		if curW+w > width && len(cur) > 0 {
			lines = append(lines, string(cur))
			cur, curW = cur[:0], 0
		}
		cur = append(cur, ch)
		curW += w
	}
	if len(cur) > 0 {
		lines = append(lines, string(cur))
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

// serverAction 是本机服务端组件卡片上三个按钮的入口。
//
// 启动/停止/重启都会阻塞到子进程就绪或停止完成，必须放后台 goroutine，
// 否则 Win32 消息循环卡住、窗口整块不响应。
func (d *joinDialog) serverAction(kind int) {
	d.serverMu.Lock()
	busy := d.serverBusy
	d.serverMu.Unlock()
	if d.server == nil || busy || d.busy() {
		return
	}
	if ok, reason := d.server.Available(); !ok {
		d.setError(reason, targetNone)
		return
	}
	d.serverMu.Lock()
	d.serverBusy = true
	d.serverErr = false
	label := map[int]string{
		serverActionStart:   "正在启动本机服务器…",
		serverActionStop:    "正在停止本机服务器…",
		serverActionRestart: "正在重启本机服务器…",
	}[kind]
	d.serverNote = label
	d.serverMu.Unlock()
	d.setInfo(label)
	mgr, hwnd := d.server, d.hwnd
	go func() {
		var ready bool
		var msg string
		started := time.Now()
		switch kind {
		case serverActionStop:
			mgr.Stop()
			ready, msg = false, ""
		case serverActionRestart:
			ready, msg = mgr.Restart()
		default:
			ready, msg = mgr.EnsureStarted(75 * time.Second)
		}
		logf("服务端组件操作 kind=%d ready=%v msg=%q（用时 %dms）", kind, ready, msg, time.Since(started).Milliseconds())
		d.serverMu.Lock()
		d.serverBusy = false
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

// finishServerAction 在 UI 线程收尾：把后台结果转成提示条并重绘。
func (d *joinDialog) finishServerAction() {
	d.serverMu.Lock()
	note, isErr := d.serverNote, d.serverErr
	d.serverMu.Unlock()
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

// credentialHint 返回「账号密码从哪来」的说明文案。
//
// 本地单机模式下玩家根本没地方查这个密码：它既不是玩家自己注册的，
// 也不是从后台「玩家账号」页读出来的，而是 config.yaml 里的配置账号。
// 不写清楚，用户第一次用必然卡在这一步。
func (d *joinDialog) credentialHint() (text string, tone uint32) {
	if !d.localServerManaged() {
		// 连别人的服务器：凭据由对方管理员提供，本地无从推断。
		return "账号密码由服务器管理员提供；本机不是完整服务端包，无法读取默认值", colTextMuted
	}
	user := strings.TrimSpace(d.fields[targetAccount].value())
	switch {
	case user == "":
		return "本机服务端默认账号 player / player123（来自 config.yaml 的 gateway.login_account / login_password），也可用管理后台账号登录", colInfo
	case strings.EqualFold(user, "admin"):
		return "admin 是管理后台账号（config.yaml 的 admin.username / admin.password），已支持直接登录游戏并落到默认档案", colInfo
	case strings.EqualFold(user, "player"):
		return "player 是本机配置账号（config.yaml 的 gateway.login_account / login_password），首次开服即为 player123", colInfo
	default:
		return "该账号由管理员在后台「玩家账号」页创建；忘记密码请让管理员重置", colTextMuted
	}
}

// localServerManaged 报告本窗口是否能管理同目录的服务端组件。
func (d *joinDialog) localServerManaged() bool {
	return d.server != nil && d.server.availableCached()
}

// drawCredentialHint 在账号/密码字段下方画一行来源说明。
func (d *joinDialog) drawCredentialHint(g *gfx, fs *fontSet, r rectF) {
	text, tone := d.credentialHint()
	g.textRect(d.fitText(g, fs.small, joinText(text), r.W), fs.small, tone, r, false)
}

// drawServerPanel 画服务端组件状态卡片：每行一个组件 + 状态点，
// 底部是启动/停止/重启按钮。仅当本机具备完整服务端包时显示。
func (d *joinDialog) drawServerPanel(g *gfx, fs *fontSet, l dialogLayout) {
	r := l.serverPanel
	d.drawCard(g, r)
	pad := d.dip(16)
	title := rectF{r.X + pad, r.Y + d.dip(12), r.W - pad*2, d.dip(18)}
	g.textRect(joinText("本机服务器组件"), fs.section, colText, title, false)

	statuses := d.server.Status()
	rowY := r.Y + d.dip(36)
	rowH := d.dip(22)
	for i, st := range statuses {
		row := rectF{r.X + pad, rowY + float32(i)*rowH, r.W - pad*2, rowH}
		color := uint32(colTextMuted)
		stateText := "未启动"
		switch st.State {
		case "running":
			color, stateText = colOk, "运行中"
		case "starting":
			color, stateText = colWarn, "启动中"
		case "backoff":
			color, stateText = colWarn, "重启中"
		case "failed":
			color, stateText = colError, "已失败"
		}
		d.statusDot(g, row.X+d.dip(4), row.Y+row.H/2, color)
		labelW := float32(d.dip(78))
		g.textRect(joinText(st.Label), fs.small, colText, rectF{row.X + d.dip(16), row.Y, labelW, row.H}, false)
		g.textRect(joinText(stateText), fs.small, color,
			rectF{row.X + d.dip(16) + labelW, row.Y, row.W - d.dip(16) - labelW, row.H}, false)
	}

	// 操作按钮：忙碌时全部禁用，避免连点重复拉起子进程。
	// serverBusy 由后台 goroutine 写，必须持锁读，否则是数据竞争。
	d.serverMu.Lock()
	serverBusy := d.serverBusy
	d.serverMu.Unlock()
	busy := serverBusy || d.busy()
	startLabel, stopLabel, restartLabel := "启动", "停止", "重启"
	if serverBusy {
		startLabel = "处理中…"
	}
	d.drawButton(g, fs, l.serverStart, joinText(startLabel), btnSecondary, busy,
		d.hover[targetServerStart], d.pressBtn == targetServerStart)
	d.drawButton(g, fs, l.serverStop, joinText(stopLabel), btnGhost, busy,
		d.hover[targetServerStop], d.pressBtn == targetServerStop)
	d.drawButton(g, fs, l.serverRestart, joinText(restartLabel), btnGhost, busy,
		d.hover[targetServerRestart], d.pressBtn == targetServerRestart)
}

// drawBrandMark 画品牌标：优先渲染内嵌的俄罗斯钓鱼4应用图标，找不到资源时退回简笔鱼矢量图标。
func (d *joinDialog) drawBrandMark(g *gfx, r rectF) {
	if d.brandBitmap != 0 {
		procGdipDrawImageRect.Call(g.g, d.brandBitmap, f32bits(r.X), f32bits(r.Y), f32bits(r.W), f32bits(r.H))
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

// drawStatusPanel 右侧状态面板：登录态、三个关键值、三步进度。
// 进度条替代了原来面板底部的整片空白，同时告诉用户"下一步该做什么"。
func (d *joinDialog) drawStatusPanel(g *gfx, fs *fontSet, l dialogLayout) {
	d.drawCard(g, l.statusCard)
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
	} else {
		serverText = joinText(modeLabel) + " · " + serverText
	}
	gameValue := joinText("未设置")
	if gameText := strings.Trim(strings.TrimSpace(d.fields[targetGame].value()), `"`); gameText != "" {
		clean := strings.TrimRight(gameText, `/\`)
		if base := filepath.Base(clean); base != "" && base != "." {
			gameValue = base
		}
	}
	cfgText := joinText("内置配置 · 自动保存")
	if d.saveHint != "" {
		cfgText = joinText("内置配置 · " + d.saveHint)
	}
	labels := [3]string{joinText("服务器"), joinText("游戏目录"), joinText("配置文件")}
	values := [3]string{serverText, gameValue, cfgText}
	colors := [3]uint32{colText, colText, colTextMuted}
	for i := 0; i < 3; i++ {
		g.textRect(labels[i], fs.label, colHint, l.statusLabels[i], false)
		g.textRect(d.fitText(g, fs.value, values[i], l.statusValues[i].W), fs.value, colors[i], l.statusValues[i], false)
	}

	g.fillRect(l.statusDivider2, colDivider)
	d.drawSteps(g, fs, l)
}

// drawSteps 三步进度：已完成的打勾，当前步骤高亮，其余留白。
func (d *joinDialog) drawSteps(g *gfx, fs *fontSet, l dialogLayout) {
	labels := [3]string{joinText("填写连接信息"), joinText("登录服务器"), joinText("启动游戏")}
	numbers := [3]string{"1", "2", "3"}
	// 步骤是串行的：前一步没完成时，后面即使已有登录缓存也不打勾，
	// 否则会出现"第 1 步高亮、第 2 步已打勾"这种自相矛盾的进度。
	step1 := strings.TrimSpace(d.fields[targetServer].value()) != "" &&
		strings.TrimSpace(d.fields[targetAccount].value()) != "" &&
		d.fields[targetPassword].value() != ""
	done := [3]bool{step1, step1 && d.session != nil, false}
	active := 0
	for i := 0; i < 3; i++ {
		if !done[i] {
			active = i
			break
		}
	}

	for i := 0; i < 3; i++ {
		c := l.stepCircles[i]
		cx, cy := c.X+c.W/2, c.Y+c.H/2
		if i < 2 {
			color := uint32(colFieldBorder)
			if done[i] {
				color = withAlpha(colOk, 120)
			}
			g.line(cx, c.Y+c.H, cx, l.stepCircles[i+1].Y, color, d.scale)
		}
		switch {
		case done[i]:
			g.fillRound(c, c.H/2, withAlpha(colOk, 46))
			d.checkGlyph(g, cx, cy, colOk)
		case i == active:
			g.fillRound(c, c.H/2, colAccent)
			g.textRect(numbers[i], fs.badge, colOnAccent, c, true)
		default:
			g.strokeRound(rectF{c.X + d.scale/2, c.Y + d.scale/2, c.W - d.scale, c.H - d.scale},
				c.H/2, colFieldBorder, d.scale)
			g.textRect(numbers[i], fs.badge, colHint, c, true)
		}
		labelColor := uint32(colHint)
		switch {
		case i == active:
			labelColor = colText
		case done[i]:
			labelColor = colTextMuted
		}
		g.textRect(labels[i], fs.small, labelColor, l.stepLabels[i], false)
	}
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

// drawClose 画 Windows 标题栏样式的关闭键：悬停/按下才出现底色，图形是两条线。
// 原先是三颗 macOS 红黄绿圆点——那是另一套系统的窗口语汇，放在 Windows 上必然违和。
func (d *joinDialog) drawClose(g *gfx, r rectF) {
	hover := d.hover[targetClose]
	if hover > 0.01 {
		fill := uint32(colSecHover)
		if hover > 0.5 {
			fill = 0xFF3A3C42
		}
		if d.pressBtn == targetClose {
			fill = 0xFF45484F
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
		return joinText("请输入局域网 IP，如 192.168.1.100:443")
	}
	return placeholderFor(idx)
}

func (d *joinDialog) drawField(g *gfx, fs *fontSet, idx int, r rectF) {
	s := d.scale
	f := &d.fields[idx]
	editable := d.fieldEditable(idx)
	focused := d.focus == idx && editable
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

	// 聚焦时补一条强调色下划线（Fluent 输入框的原生做法），比整体外发光克制得多。
	if focused || invalid {
		bar := uint32(colAccent)
		if invalid {
			bar = colError
		}
		y := r.Y + r.H - d.dip(1)
		g.line(r.X+radius+d.dip(1), y, r.X+r.W-radius-d.dip(1), y, bar, d.dip(2))
	}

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
			g.fillRound(rr, radius, withAlpha(0xFFFFFF, uint8(14*hover)))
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
			g.fillRound(rr, radius, withAlpha(0xFFFFFF, uint8(13*hover)))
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
	d.pasting = true
	hwnd := d.hwnd
	go func() {
		text := clipboardText(hwnd)
		d.taskMu.Lock()
		d.pasteResult = &pasteTaskResult{Text: text, Field: field}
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
	if res == nil || res.Text == "" {
		return
	}
	if res.Field != d.focus || !d.fieldEditable(res.Field) {
		return
	}
	var keep []rune
	for _, r := range res.Text {
		if d.acceptRune(r) {
			keep = append(keep, r)
		}
	}
	if len(keep) == 0 {
		return
	}
	d.fields[res.Field].insert(string(keep))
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

// ---------------------------------------------------------------------------
// 校验（保持原有语义，供测试使用）
// ---------------------------------------------------------------------------
