//go:build windows

package main

import (
	"time"
	"unsafe"
)

const (
	introReveal   = 1970 * time.Millisecond
	introDuration = 2320 * time.Millisecond
)

// 与悬停动画共用窗口定时器。尊重 Windows 的“动画效果”设置，
// 不等待网络初始化，也不因掉帧、窗口最小化或计时器失败而延迟进入启动台。
func (d *joinDialog) beginIntro() {
	const spiGetClientAreaAnimation = 0x1042
	var enabled int32
	if ok, _, _ := procSystemParametersInfo.Call(spiGetClientAreaAnimation, 0, uintptr(unsafe.Pointer(&enabled)), 0); ok != 0 && enabled == 0 {
		return
	}
	d.startAnim()
	if d.animTimer {
		d.introStart = time.Now()
	}
}

func (d *joinDialog) advanceIntro(now time.Time) bool {
	if d.introStart.IsZero() {
		return false
	}
	if now.Sub(d.introStart) >= introDuration {
		d.introStart = time.Time{}
		return false
	}
	return true
}

// 只消费跳过动画的输入，避免同一次按键触发登录、写入账号或跳过首次指引。
func (d *joinDialog) introInput(msg, key uintptr) bool {
	if d.introKey != 0 {
		switch msg {
		case wmKeyUp, wmKeyDown:
			if key == d.introKey {
				if msg == wmKeyUp {
					d.introKey = 0
				}
				return true
			}
		case wmChar:
			return key == d.introKey
		case wmActivate:
			d.introKey = 0
		}
	}
	if d.introStart.IsZero() {
		return false
	}
	switch msg {
	case wmKeyDown:
		if key != vkEscape && key != vkReturn && key != ' ' {
			return true
		}
		d.introKey = key
	case wmChar, wmMouseWheel:
		return true
	default:
		return false
	}
	d.dismissIntro()
	return true
}

func (d *joinDialog) dismissIntro() {
	d.introStart = time.Time{}
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
}

func easeInOut(t float32) float32 {
	t = max(0, min(1, t))
	return t * t * (3 - 2*t)
}

func (d *joinDialog) drawIntro(g *gfx, fs *fontSet, w, h, seconds float32) {
	r := rectF{0, 0, w, h}
	fade := easeInOut((seconds - 1.38) / 0.35)
	if fade < 1 {
		drawLake(g, r, w/2, min(w/600, h/330), seconds)
		g.fillRect(r, withAlpha(colBgTop, uint8(255*fade)))
	} else {
		g.fillRect(r, colBgTop)
	}
	if seconds > 1.55 {
		show := easeInOut((seconds - 1.55) / 0.23)
		logo := d.introLogo(w, h)
		d.drawBrandMark(g, logo.inset(logo.W*.07*(1-show)))
		titleColor := mixColor(colText, colBgTop, easeInOut((seconds-1.87)/.1))
		g.textRect(joinText(appTitle), fs.title, titleColor, rectF{0, logo.Y + logo.H + d.dip(14), w, d.dip(32)}, true)
		g.fillRect(r, withAlpha(colBgTop, uint8(255*(1-show))))
	}
}

func (d *joinDialog) introLogo(w, h float32) rectF {
	size := min(d.dip(168), h*0.32)
	return rectF{(w - size) / 2, (h-size)/2 - d.dip(22), size, size}
}

func (d *joinDialog) revealHome(g *gfx, l dialogLayout, t float32) {
	w, h := l.topBar.X+l.topBar.W, l.sidebar.H
	p := easeInOut(t)
	g.fillRect(rectF{0, 0, w, h}, withAlpha(colBgTop, uint8(255*(1-p))))
	from, to := d.introLogo(w, h), l.badge
	size := from.W + (to.W-from.W)*p
	d.drawBrandMark(g, rectF{from.X + (to.X-from.X)*p, from.Y + (to.Y-from.Y)*p, size, size})
}
