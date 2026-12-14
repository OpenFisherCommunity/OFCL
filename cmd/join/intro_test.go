//go:build windows

package main

import (
	"testing"
	"time"
)

func TestIntroEndsByElapsedTimeAndKeepsGuide(t *testing.T) {
	start := time.Now()
	d := &joinDialog{scale: 1, introStart: start, guide: usageGuide{step: guideMode}}
	l := d.layout(dialogWidth, dialogHeight)
	hit := func(r rectF) int { return d.hitTargetInLayout(l, r.X+r.W/2, r.Y+r.H/2) }
	if !d.advanceIntro(start.Add(introDuration-time.Millisecond)) || hit(l.close) != targetClose || hit(l.minimize) != targetMinimize || hit(l.language) != targetNone {
		t.Fatal("intro must only expose the window controls")
	}
	if d.advanceIntro(start.Add(introDuration)) || !d.introStart.IsZero() || d.guide.step != guideMode || hit(d.guideLayout(l).next) != targetGuideNext {
		t.Fatal("first-run guide did not take over immediately after the intro")
	}
	if d.advanceIntro(start.Add(time.Minute)) {
		t.Fatal("a later timer tick restarted the intro")
	}
}

func TestLakeHeaderAndCompactLaunchLayout(t *testing.T) {
	for _, size := range [][2]float32{{1120, 740}, {940, 620}, {860, 460}, {880, 556}, {1500, 920}} {
		for _, scale := range []float32{1, 1.25, 1.5, 2} {
			d := &joinDialog{scale: scale}
			l := d.layout(d.dip(size[0]), d.dip(size[1]))
			if l.stepLabel.X+l.stepLabel.W > l.start.X || l.heroCard.Y+l.heroCard.H > l.serverLabel.Y || l.start.Y+l.start.H > l.heroCard.Y+l.heroCard.H {
				t.Fatalf("banner overlaps controls at %v × %v", size, scale)
			}
			if l.note.Y+l.note.H > l.openSource.Y+.5 || (l.openSource.Y+l.openSource.H > l.guideButton.Y && l.openSource.X+l.openSource.W > l.guideButton.X) {
				t.Fatalf("footer overlaps at %v × %v", size, scale)
			}
		}
	}
}

func TestIntroSkipDoesNotActivateControls(t *testing.T) {
	for _, key := range []uintptr{vkReturn, vkEscape, ' '} {
		d := &joinDialog{introStart: time.Now(), guide: usageGuide{step: guideMode}}
		if !d.introInput(wmKeyDown, key) || !d.introStart.IsZero() || !d.introInput(wmChar, key) || !d.introInput(wmKeyDown, key) {
			t.Fatalf("skip key %d or its repeat reached the guide", key)
		}
		if !d.introInput(wmKeyUp, key) || d.introInput(wmKeyDown, key) || d.guide.step != guideMode {
			t.Fatalf("input was not restored after releasing %d", key)
		}
	}
	d := newDialogStateForTest(t)
	d.scale = 1
	d.introStart = time.Now()
	l := d.layout(dialogWidth, dialogHeight)
	x, y := l.start.X+l.start.W/2, l.start.Y+l.start.H/2
	if d.hitTargetInLayout(l, x, y) != targetNone {
		t.Fatal("start exposed behind intro")
	}
	d.handleMessage(wmLButtonDown, 0, uintptr(x)|uintptr(y)<<16)
	if !d.introStart.IsZero() || d.pressBtn != targetNone || d.hitTargetInLayout(l, x, y) != targetStart {
		t.Fatal("skipping by click must leave the launch button unpressed")
	}
}
