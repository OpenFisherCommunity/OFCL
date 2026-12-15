//go:build windows

package main

import (
	"strings"
	"unsafe"
)

const (
	promptNone = iota
	promptCancel
	promptAccept
	promptClose
	promptCopy
	promptCount
)

type joinPrompt struct {
	title, body           string
	confirm, failed       bool
	done, accepted        bool
	hover, pressed, focus int
	card                  rectF
	buttons               [promptCount]rectF
	lines                 []string
	width, scale          float32
	first, visible        int
	logLine               int
}

func (d *joinDialog) showNotice(title, body string, failed bool) {
	logfAsync("弹窗[%s] %s", title, body)
	body = strings.ReplaceAll(joinText(body), "\r\n", "\n")
	if first, rest, ok := strings.Cut(body, "\n"); ok && (first == title || first == "账户已封禁" && failed && title != joinText(appTitle)) {
		body = strings.TrimSpace(rest)
	}
	if failed && logPath != "" {
		body += "\n\n" + joinText("日志文件：") + logPath
	}
	d.showPrompt(&joinPrompt{title: title, body: body, failed: failed, focus: promptAccept})
}

// 确认操作保留同步返回值。继续派发绘制、定时器和后台结果，输入只交给最上层弹窗。
func (d *joinDialog) showPrompt(p *joinPrompt) bool {
	if d.hwnd == 0 || d.isClosed() {
		return false
	}
	previous := d.prompt
	d.prompt = p
	d.langMenuOpen = false
	d.pressBtn, d.dragField, d.creditPressIdx = -1, -1, -1
	d.setHover(targetNone)
	procReleaseCapture.Call()
	procInvalidateRect.Call(d.hwnd, 0, 0)
	var msg winMsg
	for !p.done && !d.isClosed() {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			if ret == 0 {
				procPostQuitMessage.Call(msg.WParam)
			}
			break
		}
		// 防止空格确认后，排队的 WM_CHAR 落入底层输入框。
		if msg.Hwnd != d.hwnd || msg.Message != wmKeyDown {
			procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	d.prompt = previous
	if !d.isClosed() {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
	return p.accepted && !d.isClosed()
}

func (p *joinPrompt) hit(x, y float32) int {
	for id, r := range p.buttons {
		if r.W > 0 && r.contains(x, y) {
			return id
		}
	}
	return promptNone
}

func (p *joinPrompt) scroll(delta int) {
	p.first = max(0, min(p.first+delta, len(p.lines)-p.visible))
}

func (d *joinDialog) promptInput(msg, wp, lp uintptr) (uintptr, bool) {
	p := d.prompt
	activate := func(id int) {
		switch id {
		case promptCancel, promptClose, promptAccept:
			p.done, p.accepted = true, id == promptAccept
		case promptCopy:
			d.copyText(p.title + "\r\n" + p.body)
		}
	}
	switch msg {
	case wmNCHitTest:
		return htClient, true
	case wmSetCursor:
		id := uintptr(32512)
		if p.hover != promptNone {
			id = 32649
		}
		cursor, _, _ := procLoadCursorW.Call(0, id)
		procSetCursor.Call(cursor)
		return 1, true
	case wmClose:
		activate(promptCancel)
	case wmChar, wmKeyUp:
		return 0, true
	case wmKeyDown:
		switch wp {
		case vkEscape:
			activate(promptCancel)
		case vkTab, vkLeft, vkRight:
			if p.confirm {
				if p.focus == promptAccept {
					p.focus = promptCancel
				} else {
					p.focus = promptAccept
				}
			}
		case vkReturn, 0x20:
			if lp&(1<<30) == 0 {
				activate(p.focus)
			}
		case vkC:
			if keyDown(vkControl) {
				activate(promptCopy)
			}
		case vkUp:
			p.scroll(-1)
		case vkDown:
			p.scroll(1)
		case 0x21:
			p.scroll(-p.visible)
		case 0x22:
			p.scroll(p.visible)
		case vkHome:
			p.first = 0
		case vkEnd:
			p.scroll(len(p.lines))
		}
	case wmMouseWheel:
		p.scroll(-3 * int(int16(wp>>16)) / 120)
	case wmMouseLeave:
		p.hover = promptNone
		d.tracking = false
	case wmMouseMove, wmLButtonDown, wmLButtonUp:
		hit := p.hit(float32(int16(lp)), float32(int16(lp>>16)))
		if msg == wmMouseMove && hit == p.hover {
			return 0, true
		}
		p.hover = hit
		if msg == wmLButtonDown {
			p.pressed = hit
			if hit != promptNone && d.hwnd != 0 {
				procSetCapture.Call(d.hwnd)
			}
		} else if msg == wmLButtonUp {
			pressed := p.pressed
			p.pressed = promptNone
			if d.hwnd != 0 {
				procReleaseCapture.Call()
			}
			if hit == pressed {
				activate(hit)
			}
		}
	case wmActivate:
		if wp&0xffff == 0 {
			p.pressed = promptNone
		}
		return 0, false
	default:
		return 0, false
	}
	if d.hwnd != 0 {
		procInvalidateRect.Call(d.hwnd, 0, 0)
	}
	return 0, true
}

func (d *joinDialog) drawPrompt(g *gfx, fs *fontSet, w, h float32) {
	p, u := d.prompt, d.dip
	width := min(u(512), w-u(32))
	line := u(23)
	if width != p.width || p.scale != d.scale {
		p.width, p.scale = width, d.scale
		p.lines = nil
		p.logLine = -1
		for i, para := range strings.Split(p.body, "\n\n") {
			if i > 0 {
				p.lines = append(p.lines, "")
			}
			font := fs.body
			if p.failed && strings.HasPrefix(para, joinText("日志文件：")) {
				p.logLine = len(p.lines)
				font = fs.small
			}
			p.lines = append(p.lines, wrapByWidth(g, font, para, width-u(64), 0)...)
		}
	}
	p.visible = max(1, min(len(p.lines), int((h-u(186))/line)))
	p.scroll(0)
	height := u(150) + line*float32(p.visible)
	c := rectF{(w - width) / 2, (h - height) / 2, width, height}
	p.card = c
	g.fillRound(rectF{0, 0, w, h}, d.corner, 0x95000000)
	for i := 8; i >= 1; i-- {
		shadow := c.inset(-u(float32(i) * 1.5))
		shadow.Y += u(4)
		g.fillRound(shadow, u(8+float32(i)*1.5), 0x08000000)
	}
	d.drawCard(g, c)
	x, right := c.X+u(24), c.X+c.W-u(24)
	cy := c.Y + u(36)
	color := colInfo
	if p.confirm {
		color = colWarn
	} else if p.failed {
		color = colError
	}
	cx := x + u(17)
	g.fillRound(rectF{x, cy - u(17), u(34), u(34)}, u(17), withAlpha(color, 32))
	if p.failed {
		g.strokeRound(rectF{cx - u(9), cy - u(9), u(18), u(18)}, u(9), color, u(1.7))
		g.line(cx-u(6), cy+u(6), cx+u(6), cy-u(6), color, u(1.7))
	} else {
		sign := float32(1)
		if !p.confirm {
			sign = -1
		}
		g.line(cx, cy-sign*u(7), cx, cy+sign*u(2), color, u(2.3))
		g.fillRound(rectF{cx - u(1.4), cy + sign*u(7) - u(1.4), u(2.8), u(2.8)}, u(1.4), color)
	}
	g.textRect(d.fitText(g, fs.title, p.title, width-u(136)), fs.title, colText, rectF{x + u(46), cy - u(16), width - u(136), u(32)}, false)
	close := rectF{right - u(20), cy - u(16), u(32), u(32)}
	p.buttons[promptClose] = close
	if p.hover == promptClose {
		g.fillRound(close, u(5), colCloseHover)
	}
	for _, s := range []float32{-1, 1} {
		g.line(close.X+u(11), cy+s*u(5), close.X+u(21), cy-s*u(5), colTextMuted, u(1.4))
	}
	y := c.Y + u(70)
	for i := 0; i < p.visible && p.first+i < len(p.lines); i++ {
		text := p.lines[p.first+i]
		font, ink := fs.body, mixColor(colText, colTextMuted, 0.28)
		if p.logLine >= 0 && p.first+i >= p.logLine {
			font, ink = fs.small, colTextMuted
		}
		g.textRect(text, font, ink, rectF{x, y + float32(i)*line, width - u(58), line}, false)
	}
	if len(p.lines) > p.visible {
		track := rectF{right + u(7), y, u(3), line * float32(p.visible)}
		g.fillRound(track, u(1.5), colDivider)
		thumb := track
		thumb.H = max(u(14), track.H*float32(p.visible)/float32(len(p.lines)))
		thumb.Y += (track.H - thumb.H) * float32(p.first) / float32(len(p.lines)-p.visible)
		g.fillRound(thumb, u(1.5), colTextMuted)
	}
	bottom := c.Y + c.H
	g.fillRect(rectF{x, bottom - u(66), width - u(48), u(1)}, colDivider)
	button := func(id int, bx, bw float32, label string, kind int) {
		r := rectF{bx, bottom - u(50), bw, u(34)}
		p.buttons[id] = r
		hover := float32(0)
		if p.hover == id {
			hover = 1
		}
		d.drawButton(g, fs, r, label, kind, false, hover, p.pressed == id)
		if p.confirm && p.focus == id {
			g.strokeRound(r.inset(-u(3)), u(6), withAlpha(colAccent, 165), u(1))
		}
	}
	label := workflowText("知道了", "OK", "Fermer", "Понятно")
	if p.confirm {
		label = workflowText("确认", "Confirm", "Confirmer", "Подтвердить")
		button(promptCancel, right-u(238), u(108), workflowText("取消", "Cancel", "Annuler", "Отмена"), btnSecondary)
	} else {
		button(promptCopy, x-u(10), u(108), workflowText("复制详情", "Copy details", "Copier", "Копировать"), btnGhost)
	}
	button(promptAccept, right-u(118), u(118), label, btnPrimary)
}
