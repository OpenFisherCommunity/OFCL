//go:build windows

package main

import (
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/joini18n"
)

func TestGuideFirstRunAndReplay(t *testing.T) {
	for _, skip := range []bool{true, false} {
		dir := t.TempDir()
		u := loadUsageGuide(dir)
		if u.step != guideMode {
			t.Fatal("first run should show the guide")
		}
		u.action(targetGuideNext)
		if !loadUsageGuide(dir).open() {
			t.Fatal("closing midway should not mark the guide as read")
		}
		if skip {
			u.action(targetGuideSkip)
		} else {
			for i := guideServer; i <= guideTotal; i++ {
				if u.step != i {
					t.Fatalf("got step %d, want %d", u.step, i)
				}
				u.action(targetGuideNext)
			}
		}
		if u.open() || loadUsageGuide(dir).open() {
			t.Fatalf("guide was not dismissed (skip=%v)", skip)
		}
		u.action(targetGuide)
		if u.step != guideMode {
			t.Fatal("replay did not start from the beginning")
		}
	}
}

func TestGuideCapturesInput(t *testing.T) {
	d := newDialogStateForTest(t)
	d.scale = 1
	d.guide = loadUsageGuide(t.TempDir())
	d.focus = targetPassword
	d.refreshStartReady()
	l := d.currentLayout()
	hit := func(r rectF) int { return d.hitTargetInLayout(l, r.X+r.W/2, r.Y+r.H/2) }
	if !d.startReady || d.targetEnabled(targetStart) || hit(l.start) == targetStart || hit(l.tabs[tabServer]) == targetTabServer {
		t.Fatal("underlying launch controls should be blocked")
	}
	if hit(l.language) != targetLanguage || hit(l.close) != targetClose || hit(l.minimize) != targetMinimize {
		t.Fatal("window controls should remain available")
	}
	password := d.fields[targetPassword].value()
	d.handleMessage(wmChar, 'x', 0)
	d.handleKey(vkTab)
	d.handleKey(vkReturn)
	d.handleMessage(wmKeyDown, vkReturn, 1<<30)
	if d.guide.step != guideServer || d.busy() || d.focus != targetPassword || d.fields[targetPassword].value() != password {
		t.Fatal("guide keys must not edit fields, repeat or start the game")
	}
	d.handleKey(vkLeft)
	if d.guide.step != guideMode || d.targetEnabled(targetGuideBack) {
		t.Fatal("back did not stop at first step")
	}
	d.langMenuOpen = true
	d.handleKey(vkEscape)
	if d.langMenuOpen || !d.guide.open() {
		t.Fatal("Escape should close the language menu first")
	}
	d.handleKey(vkEscape)
	if d.guide.open() || hit(l.guideButton) != targetGuide || !d.targetEnabled(targetGuide) || hit(l.start) != targetStart || !d.targetEnabled(targetStart) {
		t.Fatal("normal hit testing did not resume")
	}
}

func TestGuideLayout(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		d := &joinDialog{scale: scale}
		for _, size := range [][2]float32{{dialogWidth, dialogHeight}, {minDialogWidth, minDialogHeight}, {880, 556}, {860, 460}, {1500, 920}} {
			w, h := size[0]*scale, size[1]*scale
			l := d.layout(w, h)
			for step := guideMode; step <= guideTotal; step++ {
				d.guide.step = step
				gl := d.guideLayout(l)
				c, r := gl.card, gl.spot
				if c.X < 0 || c.Y < 0 || c.X+c.W > w || c.Y+c.H > h ||
					(c.X < r.X+r.W && r.X < c.X+c.W && c.Y < r.Y+r.H && r.Y < c.Y+c.H) {
					t.Errorf("step %d at %v scale %v invalid card or overlap: %+v", step, size, scale, gl)
				}
				for target, b := range map[int]rectF{targetGuideNext: gl.next, targetGuideBack: gl.back, targetGuideSkip: gl.skip} {
					if target == targetGuideSkip && step == guideTotal {
						continue
					}
					if got := d.hitTargetInLayout(l, b.X+b.W/2, b.Y+b.H/2); got != target {
						t.Errorf("step %d at %v hit %d, want %d", step, size, got, target)
					}
				}
			}
		}
	}
}

// 在现有 Win32 离屏绘制测试中使用真实字体检查每种语言的换行和按钮宽度。
func checkGuideRendering(t *testing.T, d *joinDialog, g *gfx, fs *fontSet) {
	t.Helper()
	old := currentJoinLanguage()
	defer setJoinLanguage(old)
	for _, lang := range joini18n.Supported() {
		setJoinLanguage(lang.Code)
		s := guideTranslations[lang.Code]
		if s == nil {
			t.Fatalf("no guide for %s", lang.Code)
		}
		for i, p := range append(s.pages[:], s.locked) {
			d.guide.step = i%guideTotal + 1
			d.serverLocked = i == guideTotal
			l := d.layout(minDialogWidth, minDialogHeight)
			gl := d.guideLayout(l)
			width := gl.card.W - d.dip(44)
			if p.title == "" || p.body == "" || g.measure(p.title, fs.title).W > width || len(wrapByWidth(g, fs.body, p.body, width, 0)) > 4 {
				t.Errorf("%s page %d does not fit: %q", lang.Code, i+1, p.title)
			}
			for label, w := range map[string]float32{s.skip: gl.back.W, s.back: gl.back.W, s.next: gl.next.W, s.done: gl.next.W, s.name: l.guideButton.W} {
				if label == "" || g.measure(label, fs.button).W > w {
					t.Errorf("%s button %q does not fit", lang.Code, label)
				}
			}
			d.draw(g, fs, minDialogWidth, minDialogHeight)
		}
	}
}
