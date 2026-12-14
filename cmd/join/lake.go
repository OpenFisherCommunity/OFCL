//go:build windows

package main

import (
	"math"
	"unsafe"
)

// 启动动画和启动台横幅共用一套矢量场景。坐标原点在画面中轴上，
// 水平线 y=180，近处水面 y=230。不同宽高比只扩展两侧与上下的景物。
type lakeScene struct {
	g             *gfx
	x, y, scale   float32
	ink, sky, sun uint32
}

var (
	procLakePoly  = modGdiplus.NewProc("GdipFillPolygon2")
	procLakeCurve = modGdiplus.NewProc("GdipDrawBezier")
	procLakeBlend = modGdiplus.NewProc("GdipSetLinePresetBlend")
)

func (s lakeScene) px(x float32) float32 { return s.x + x*s.scale }
func (s lakeScene) py(y float32) float32 { return s.y + y*s.scale }

func (s lakeScene) poly(color uint32, xy ...float32) {
	for i := 0; i < len(xy); i += 2 {
		xy[i], xy[i+1] = s.px(xy[i]), s.py(xy[i+1])
	}
	if b := s.g.solid(color); b != 0 {
		procLakePoly.Call(s.g.g, b, uintptr(unsafe.Pointer(&xy[0])), uintptr(len(xy)/2))
		procGdipDeleteBrush.Call(b)
	}
}

func (s lakeScene) line(c uint32, width, x1, y1, x2, y2 float32) {
	s.g.line(s.px(x1), s.py(y1), s.px(x2), s.py(y2), c, max(.7, width*s.scale))
}

func (s lakeScene) curve(c uint32, width, x0, y0, x1, y1, x2, y2, x3, y3 float32) {
	var pen uintptr
	procGdipCreatePen.Call(uintptr(c), f32bits(max(.7, width*s.scale)), unitPixel, uintptr(unsafe.Pointer(&pen)))
	if pen == 0 {
		return
	}
	procLakeCurve.Call(s.g.g, pen, f32bits(s.px(x0)), f32bits(s.py(y0)), f32bits(s.px(x1)), f32bits(s.py(y1)),
		f32bits(s.px(x2)), f32bits(s.py(y2)), f32bits(s.px(x3)), f32bits(s.py(y3)))
	procGdipDeletePen.Call(pen)
}

func (s lakeScene) dot(c uint32, x, y, r float32) {
	size := r * 2 * s.scale
	s.g.fillRound(rectF{s.px(x - r), s.py(y - r), size, size}, size/2, c)
}

func wave(t float32) float32 { return float32(math.Sin(float64(t))) }

// 横幅定格在鱼出水的瞬间，两端淡入背景，为标题与主操作留白。
func (d *joinDialog) drawLakeBanner(g *gfx, r rectF) {
	center := r.X + r.W*.49
	scale := min(r.H/280, r.W/1550)
	drawLake(g, r, center, scale, .78)
	// 一次绘制整条蒙版，避免非整数缩放时渐变边缘出现竖线。
	tint := withAlpha(colBgTop, 235)
	clear := withAlpha(colBgTop, 0)
	colors := [...]uint32{tint, tint, clear, clear, tint, tint}
	stops := [...]float32{0, .28, .405, .58, .72, 1}
	var brush uintptr
	procGdipCreateGrad.Call(uintptr(unsafe.Pointer(&r)), uintptr(tint), uintptr(tint), 0, 0, uintptr(unsafe.Pointer(&brush)))
	if brush == 0 {
		g.fillRect(r, tint)
		return
	}
	defer procGdipDeleteBrush.Call(brush)
	procLakeBlend.Call(brush, uintptr(unsafe.Pointer(&colors[0])), uintptr(unsafe.Pointer(&stops[0])), uintptr(len(colors)))
	procGdipFillRect.Call(g.g, brush, f32bits(r.X), f32bits(r.Y), f32bits(r.W), f32bits(r.H))
}

// 侧栏底部的小浮漂和水纹。
func (d *joinDialog) drawFloat(g *gfx, x, y float32) {
	s := lakeScene{g: g, x: x, y: y, scale: d.scale}
	for i := 1; i <= 3; i++ {
		w := float32(i) * 19
		c := withAlpha(colTextMuted, uint8(110-i*22))
		s.curve(c, 1, -w, 0, -w, w*.18, w, w*.18, w, 0)
		s.curve(c, 1, -w, 0, -w, -w*.18, w, -w*.18, w, 0)
	}
	s.line(colTextMuted, 1.4, 0, 0, 8, -48)
	s.line(colAccent, 3, 7, -42, 8, -49)
	s.line(colTextMuted, 2.5, 6, -35, 6.5, -38)
	s.poly(colTextMuted, 0, 0, -4, -14, -3, -21, 4, -28, 9, -19, 8, -12, 2, 0)
	s.line(colSidebarBg, 2, -3, -17, 9, -15)
}

func drawLake(g *gfx, r rectF, center, scale, t float32) {
	if scale <= 0 {
		return
	}
	s := lakeScene{g: g, x: center, y: r.Y + r.H/2 - 150*scale, scale: scale,
		ink: 0xFF0B1B24, sky: mixColor(0xFF80A8AF, colAccent, .17), sun: 0xFFFFE5BA}
	g.setClip(r)
	defer g.resetClip()
	s.landscape(r, t)
	s.catch(r, t)
}

func (s lakeScene) landscape(r rectF, t float32) {
	g := s.g
	horizon := s.py(180)
	g.fillRoundGrad(rectF{r.X, r.Y, r.W, horizon - r.Y + 1}, 1, 0xFF294957, s.sky, true)
	s.dot(withAlpha(s.sun, 26), 0, 127, 106)
	s.dot(withAlpha(s.sun, 38), 0, 127, 94)
	s.dot(s.sun, 0, 127, 83)
	for _, b := range [][3]float32{{-156, 80, 7}, {-136, 68, 5}, {-131, 88, 4}, {126, 44, 6}, {140, 58, 4}} {
		x, y, k := b[0]+t*4, b[1], b[2]
		s.curve(s.ink, 1, x-k, y-k*.3, x-k*.6, y-k*.4, x-1, y, x, y+k*.35)
		s.curve(s.ink, 1, x, y+k*.35, x+1, y, x+k*.6, y-k*.6, x+k, y-k*.6)
	}

	// 山脊与云杉林，倒影从远岸向近处逐渐破碎。
	far := mixColor(s.sky, s.ink, .24)
	near := mixColor(s.sky, s.ink, .42)
	forest := mixColor(s.sky, s.ink, .66)
	s.poly(far, -1200, 180, -1200, 96, -286, 96, -240, 124, -189, 89, -180, 95, -165, 92, -133, 119, -116, 115, -70, 139, -49, 133, -12, 151, 16, 134, 35, 138, 94, 94, 104, 98, 135, 76, 207, 119, 248, 85, 300, 111, 1200, 100, 1200, 180)
	s.poly(near, -1200, 180, -1200, 115, -290, 115, -258, 137, -199, 108, -160, 132, -128, 137, -42, 169, 15, 160, 45, 150, 103, 144, 163, 111, 199, 129, 262, 104, 1200, 112, 1200, 180)
	for _, side := range []float32{-1, 1} {
		s.poly(forest, side*48, 180, side*196, 153, side*300, 128, side*1200, 130, side*1200, 181)
		for i := 0; i < 60; i++ {
			x := float32(66 + 4*i)
			k := float32(5+(i*17)%13) * (x - 22) / 104
			y := 181 - (x-48)*.18
			s.poly(forest, side*(x-k*.24), y, side*(x-k*.1), y-k*.43, side*(x-k*.16), y-k*.37, side*x, y-k,
				side*(x+k*.16), y-k*.37, side*(x+k*.1), y-k*.43, side*(x+k*.24), y)
		}
	}
	g.fillRoundGrad(rectF{r.X, horizon, r.W, r.Y + r.H - horizon + 2}, 1, s.sky, s.ink, true)
	for i := 0; i < 76; i++ {
		z := float32(i) / 75
		x := float32(i*97%67-33)*(1+z) + 3*wave(float32(i)+4*t)
		y := 181 + z*z*115
		s.line(withAlpha(s.sun, uint8(190-158*z)), 1+z, x-7, y, x+float32(6+i%23), y)
	}
	for i := 0; i < 72; i++ {
		x := float32(i*73%541 - 275)
		y := float32(185 + i*37%107)
		s.line(withAlpha(s.sky, 110), 1.2, x, y, x+float32(i%22+3), y)
	}
	s.poly(forest, -1200, 180, -175, 180, -67, 181, -171, 191, -133, 194, -240, 207, -218, 210, -1200, 230)
	s.poly(forest, 1200, 180, 100, 180, 199, 190, 143, 194, 213, 199, 174, 207, 278, 219, 1200, 226)
	s.poly(s.ink, -1200, 199, -292, 199, -181, 214, -148, 209, -116, 216, -87, 213, -62, 216, -45, 227, -85, 229, -66, 235, -140, 241, -107, 247, -178, 251, -210, 267, -1200, 263)
	for _, side := range []float32{-1, 1} {
		for i := 0; i < 20; i++ {
			x := side * float32(189+i*7)
			y := float32(241 + i*3)
			k := float32(12 + i*31%52)
			s.poly(s.ink, x-2*side, y, x-4*side, y-k*.61, x-14*side, y-k, x+side, y-k*.55, x+2*side, y)
			s.line(s.ink, 1.4, x, y, x+side*11, y-k)
			s.line(s.ink, 4, x+side*10, y-k*.9, x+side*12, y-k*1.1)
		}
		s.poly(s.ink, side*1200, 228, side*230, 229, side*148, 262, side*212, 264, side*98, 301, side*174, 310, side*1200, 440)
	}
}

// 收竿、鱼跃出水、空中甩头和落水。鱼嘴同时决定鱼线的终点，避免甩头时脱钩。
func (s lakeScene) catch(r rectF, t float32) {
	lift := easeInOut((t-.07)/.34) - easeInOut((t-1.10)/.38)
	u := (t - .26) / 1.12
	flight := max(float32(0), min(1, u))
	shaking := wave(36*t) * wave(math.Pi*flight)
	mouthX := 112 - 91*flight + shaking*6
	mouthY := 230 - 4*u*(1-u)*150 + shaking*6
	s.angler(lift, shaking, mouthX, min(mouthY, 230))
	if u > 0 && u < 1.16 {
		// 与横幅裁剪区求交，入水时让鱼身和尾鳍依次沉入水下。
		s.g.setClip(rectF{r.X, r.Y, r.W, s.py(230) - r.Y})
		s.fish(mouthX, mouthY, 1.46-1.65*u-.7*easeInOut((u-.72)/.36)+shaking*.17, wave(t*30)*13)
		if u > .18 && u < .85 {
			for i := 0; i < 10; i++ {
				age := float32(math.Mod(float64(t*3+float32(i)*.13), 1))
				dx := float32(i*13%23 - 11)
				s.dot(withAlpha(s.sun, uint8(230*(1-age))), mouthX+19+age*dx*5, mouthY+20-90*age+116*age*age, 1.6-age)
			}
		}
		s.g.resetClip()
		s.g.setClip(r)
	}
	s.spray(112, t-.25)
	s.spray(26, t-1.30)
}

func (s lakeScene) angler(lift, shake, mouthX, mouthY float32) {
	c := s.ink
	// 防水靴、分腿站姿、上身向后发力，前臂随竿尖上抬。
	s.poly(c, -112, 164, -98, 170, -111, 197, -117, 212, -108, 215, -107, 218, -128, 218, -126, 210, -124, 194)
	s.poly(c, -108, 163, -94, 161, -80, 178, -77, 207, -67, 212, -68, 216, -86, 215, -93, 188, -108, 182)
	x := -101 - lift*10
	y := 121 - lift*6
	s.poly(c, -115, 174, x-11, y+19, x-7, y+8, x+5, y+5, x+13, y+22, -90, 169, -97, 176)
	s.dot(c, x, y, 9)
	s.poly(c, x-7, y-5, x+9, y-6, x+17, y-3, x+8, y-1, x+10, y+2, x+6, y+3, x+6, y+10, x-6, y+12)
	s.line(s.sky, 1, x-7, y+11, x+4, y+10)
	hx, hy := -61-lift*8, 149-30*lift+shake*2
	s.line(c, 9, x+4, y+17, x+15, y+30)
	s.line(c, 7, x+15, y+30, hx, hy)
	s.line(c, 7, x+8, y+15, hx+4, hy-6)
	s.line(c, 4, hx-13, hy+17, hx+7, hy-9)
	s.dot(c, hx+2, hy+8, 5)
	s.dot(s.sky, hx+2, hy+8, 2.4)
	s.line(c, 1.5, hx+1, hy+8, hx+9, hy+11)
	tipX, tipY := 79-63*lift+shake*3, 152-95*lift+shake*4
	s.curve(c, 2.2, hx, hy, hx+32, hy-48-34*lift, tipX-37, tipY-47, tipX, tipY)
	s.curve(c, .95, tipX, tipY, tipX+7, tipY+9, mouthX-9, mouthY-19, mouthX, mouthY)
}

func (s lakeScene) fish(x, y, angle, tail float32) {
	sn, cs := math.Sincos(float64(angle))
	point := func(a, b float32) (float32, float32) {
		return x + a*float32(cs) - b*float32(sn), y + a*float32(sn) + b*float32(cs)
	}
	body := func(c uint32, xy ...float32) {
		for i := 0; i < len(xy); i += 2 {
			xy[i], xy[i+1] = point(xy[i], xy[i+1])
		}
		s.poly(c, xy...)
	}
	c := s.ink
	// 背鳍、叉尾、胸鳍和张开的上下颌。
	body(c, 35, -16, 58, -38, 66, -39, 63, -26, 65, -13)
	body(c, 74, -9, 98, tail-8, 124, tail-26, 119, tail-9, 114, tail, 121, tail+25, 99, tail+8, 74, 10)
	body(c, 0, 0, 11, -10, 26, -17, 45, -20, 62, -18, 84, -9, 101, tail-5, 104, tail+5, 82, 10, 58, 18, 36, 20, 17, 17, 5, 11, 1, 7, 20, 6)
	body(c, 32, 12, 62, 34, 54, 15)
	body(c, 69, 9, 89, 19, 86, 5)
	body(s.sky, 26, -10, 30, -5, 31, 3, 27, 13, 34, 6, 34, -3)
	body(s.sky, 36, 12, 55, 13, 77, 6, 59, 15, 48, 16)
	ex, ey := point(14, -5)
	s.dot(s.sun, ex, ey, 2.5)
	s.dot(c, ex, ey, 1)
	for i := 0; i < 6; i++ {
		a, b := point(float32(36+i*6), float32(-10+i%2*4))
		s.dot(s.sky, a, b, 1.3)
	}
}

func (s lakeScene) spray(x, t float32) {
	if t < 0 || t > .64 {
		return
	}
	k := t / .64
	w := 18 + 90*k
	col := withAlpha(s.sun, uint8(255*(1-k)))
	s.curve(col, 1.6, x-w, 230, x-w, 230+17*k, x+w, 230+17*k, x+w, 230)
	s.curve(col, 1.2, x-w*.65, 230, x-w*.6, 230-12*k, x+w*.6, 230-12*k, x+w*.65, 230)
	for i := 0; i < 36; i++ {
		v := float32(i*29%71 - 35)
		dx := v * (.45 + 3*k)
		y := 231 - 4*k*(1-k)*float32(10+i*31%70) + 30*k*k
		if y > 232 {
			continue
		}
		if i%3 == 0 {
			s.curve(col, 2.2, x+dx*.4, 231, x+dx*.6, y+12, x+dx*.76, y+7, x+dx, y)
		}
		s.dot(col, x+dx, y, float32(2+i%5)*.46)
	}
}
