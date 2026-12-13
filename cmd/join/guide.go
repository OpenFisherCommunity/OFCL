//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	guideMode = iota + 1
	guideServer
	guideAccount
	guideGame
	guideStart
	guideHelp
	guideTotal = guideHelp
)

// step 为 0 时关闭。关闭窗口不算读完，只有完成或主动跳过才记录。
type usageGuide struct {
	step   int
	marker string
}

func loadUsageGuide(dir string) usageGuide {
	var u usageGuide
	if dir != "" {
		u.marker = filepath.Join(dir, "guide.seen")
		if _, err := os.Stat(u.marker); err == nil {
			return u
		}
	}
	u.step = guideMode
	return u
}

func (u usageGuide) open() bool { return u.step != 0 }

func (u *usageGuide) action(target int) {
	switch target {
	case targetGuide:
		u.step = guideMode
	case targetGuideBack:
		if u.step > guideMode {
			u.step--
		}
	case targetGuideNext, targetGuideSkip:
		if !u.open() {
			return
		}
		if target == targetGuideNext && u.step < guideTotal {
			u.step++
			return
		}
		u.step = 0
		if u.marker != "" {
			if err := os.WriteFile(u.marker, []byte("1\n"), 0600); err != nil {
				logfAsync("保存使用指引状态失败: %v", err)
			}
		}
	}
}

type guideLayout struct {
	spot, card       rectF
	skip, back, next rectF
}

func (d *joinDialog) guideLayout(l dialogLayout) guideLayout {
	span := func(a, b rectF) rectF {
		return rectF{a.X, a.Y, b.X + b.W - a.X, b.Y + b.H - a.Y}
	}
	var spot rectF
	switch d.guide.step {
	case guideMode:
		spot = l.modeSwitch
	case guideServer:
		spot = span(l.serverLabel, l.serverField)
	case guideAccount:
		spot = span(l.accountLabel, l.passwordField)
	case guideGame:
		spot = span(l.gameLabel, l.auto)
	case guideStart:
		spot = l.start
	case guideHelp:
		spot = span(l.tabs[tabDiagnose], l.tabs[tabRestore])
	}
	spot = spot.inset(-d.dip(6))
	// 与真实控件共用缩放后的坐标。下方不足时把说明放到控件上方。
	w, h := l.topBar.X+l.topBar.W, l.sidebar.H
	margin := d.dip(12)
	cw, ch := min(d.dip(492), w-2*margin), d.dip(220)
	if h < d.dip(550) {
		// 高 DPI 小屏把进度并入标题，给高亮区域留出空间。
		margin, ch = d.dip(8), d.dip(180)
	}
	x := min(spot.X, w-cw-margin)
	y := spot.Y + spot.H + margin
	if d.guide.step == guideHelp {
		x, y = spot.X+spot.W+margin, spot.Y
	} else if y+ch+margin > h {
		y = spot.Y - ch - margin
	}
	card := rectF{max(margin, min(x, w-cw-margin)), max(margin, min(y, h-ch-margin)), cw, ch}
	right := card.X + cw - d.dip(22)
	btnY := card.Y + ch - d.dip(54)
	gl := guideLayout{
		spot: spot, card: card,
		back: rectF{right - d.dip(216), btnY, d.dip(100), d.dip(34)},
		next: rectF{right - d.dip(106), btnY, d.dip(106), d.dip(34)},
	}
	if d.guide.step < guideTotal {
		gl.skip = rectF{card.X + d.dip(14), btnY, d.dip(100), d.dip(34)}
	}
	return gl
}

func (l guideLayout) hit(x, y float32) int {
	switch {
	case l.skip.W > 0 && l.skip.contains(x, y):
		return targetGuideSkip
	case l.back.contains(x, y):
		return targetGuideBack
	case l.next.contains(x, y):
		return targetGuideNext
	}
	return targetNone
}

func (d *joinDialog) drawGuide(g *gfx, fs *fontSet, l dialogLayout, w, h float32) {
	gl := d.guideLayout(l)
	r := gl.spot
	const shade = 0xAD000000
	g.fillRect(rectF{0, 0, w, r.Y}, shade)
	g.fillRect(rectF{0, r.Y, r.X, r.H}, shade)
	g.fillRect(rectF{r.X + r.W, r.Y, w - r.X - r.W, r.H}, shade)
	g.fillRect(rectF{0, r.Y + r.H, w, h - r.Y - r.H}, shade)
	g.strokeRound(r, d.dip(9), colAccent, d.dip(2))

	// 语言菜单和窗口操作始终可用。
	g.fillRect(rectF{l.language.X - d.dip(6), 0, w - l.language.X + d.dip(6), l.topBar.H}, colTopBarBg)
	d.drawLanguageButton(g, fs, l)
	d.drawMinimize(g, l.minimize)
	d.drawClose(g, l.close)

	s := guideStrings()
	step := d.guide.step
	page := s.pages[step-1]
	if d.serverLocked && step == guideMode {
		page = s.locked
	}
	c := gl.card
	g.fillRound(c.inset(-d.dip(4)), d.dip(12), 0x38000000)
	d.drawCard(g, c)
	x, width := c.X+d.dip(22), c.W-d.dip(44)
	titleY := c.Y + c.H - d.dip(179)
	if c.H < d.dip(220) {
		page.title = fmt.Sprintf("%d/%d   %s", step, guideTotal, page.title)
	} else {
		g.textRect(fmt.Sprintf("%s   %d / %d", s.name, step, guideTotal), fs.badge, colAccent,
			rectF{x, c.Y + d.dip(16), width, d.dip(18)}, false)
		for i := 0; i < guideTotal; i++ {
			color := colSecBorder
			if i < step {
				color = colAccent
			}
			g.fillRound(rectF{x + width - float32(guideTotal-i)*d.dip(20), c.Y + d.dip(23), d.dip(16), d.dip(4)}, d.dip(2), color)
		}
	}
	g.textRect(page.title, fs.title, colText, rectF{x, titleY, width, d.dip(30)}, false)
	for i, line := range wrapByWidth(g, fs.body, page.body, width, 4) {
		g.textRect(line, fs.body, colTextMuted, rectF{x, titleY + d.dip(35+21*float32(i)), width, d.dip(21)}, false)
	}
	button := func(target int, rect rectF, label string, kind int) {
		d.drawButton(g, fs, rect, label, kind, !d.targetEnabled(target), d.hover[target], d.pressBtn == target)
	}
	if gl.skip.W > 0 {
		button(targetGuideSkip, gl.skip, s.skip, btnGhost)
	}
	button(targetGuideBack, gl.back, s.back, btnSecondary)
	next := s.next
	if step == guideTotal {
		next = s.done
	}
	button(targetGuideNext, gl.next, next, btnPrimary)
}
