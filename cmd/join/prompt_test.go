//go:build windows

package main

import (
	"strings"
	"testing"
)

func TestPromptBlocksBackgroundAndDefaultsToCancel(t *testing.T) {
	d := newDialogStateForTest(t)
	for _, key := range []uintptr{vkReturn, vkEscape, 0x20} {
		p := &joinPrompt{confirm: true, focus: promptCancel}
		d.prompt = p
		d.handleMessage(wmChar, 'X', 0)
		d.handleMessage(wmKeyDown, key, 0)
		if !p.done || p.accepted || d.fields[targetAccount].value() != "angler" {
			t.Fatalf("unsafe default key %d", key)
		}
	}
	p := &joinPrompt{confirm: true, focus: promptCancel}
	d.prompt = p
	d.handleMessage(wmKeyDown, vkTab, 0)
	d.handleMessage(wmKeyDown, vkReturn, 1<<30)
	if p.done {
		t.Fatal("held Enter accepted confirmation")
	}
	d.handleMessage(wmKeyDown, vkReturn, 0)
	if !p.accepted {
		t.Fatal("explicit confirmation ignored")
	}
	p = &joinPrompt{confirm: true, focus: promptCancel}
	d.prompt = p
	p.buttons[promptAccept] = rectF{10, 10, 100, 32}
	d.handleMessage(wmLButtonDown, 0, 20<<16|20)
	d.handleMessage(wmLButtonUp, 0, 0)
	if p.done {
		t.Fatal("release outside accepted confirmation")
	}
	d.handleMessage(wmClose, 0, 0)
	if !p.done || p.accepted || d.isClosed() {
		t.Fatal("close must dismiss only the prompt")
	}
}

func checkPromptRendering(t *testing.T, d *joinDialog, g *gfx, fs *fontSet) {
	t.Helper()
	defer func() { d.prompt = nil; applyTheme("light", "#38BDF8") }()
	for _, theme := range []string{"mono", "light"} {
		applyTheme(theme, "#38BDF8")
		for _, confirm := range []bool{false, true} {
			p := &joinPrompt{title: "测试", body: strings.Repeat("Long message 测试长文本\n", 70) + "END", confirm: confirm, failed: !confirm}
			d.prompt = p
			d.draw(g, fs, minDialogWidth, minDialogHeight)
			if p.card.Y < 0 || p.visible >= len(p.lines) || p.lines[len(p.lines)-1] != "END" {
				t.Fatal("long message truncated or out of bounds")
			}
			d.handleMessage(wmKeyDown, vkEnd, 0)
			if p.first+p.visible != len(p.lines) {
				t.Fatal("last line unreachable")
			}
			d.draw(g, fs, minDialogWidth, minDialogHeight)
			for id, r := range p.buttons {
				if r.W > 0 && (!p.card.contains(r.X, r.Y) || !p.card.contains(r.X+r.W, r.Y+r.H) || p.hit(r.X+r.W/2, r.Y+r.H/2) != id) {
					t.Fatalf("button %d outside card or overlapped", id)
				}
			}
		}
	}
}
