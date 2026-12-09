//go:build windows

package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"sync"
	"unsafe"
)

//go:embed brand_logo_mask.png
var brandLogoMaskPNG []byte

const (
	pixelFormat32bppPARGB               = 0x000E200B
	interpolationModeHighQualityBicubic = 7
)

var (
	procGdipCreateBitmapFromScan0 = modGdiplus.NewProc("GdipCreateBitmapFromScan0")
	procGdipSetInterpolationMode  = modGdiplus.NewProc("GdipSetInterpolationMode")

	brandMaskOnce sync.Once
	brandMaskImg  *image.NRGBA
	brandMaskErr  error
)

// gdipMemBitmap 封装基于 Go 切片的 GDI+ 预乘 BGRA 位图；pixels 必须在 handle 销毁前保持存活。
type gdipMemBitmap struct {
	handle uintptr
	pixels []byte
	width  int
	height int
}

func (b *gdipMemBitmap) dispose() {
	if b == nil {
		return
	}
	if b.handle != 0 {
		procGdipDisposeImage.Call(b.handle)
		b.handle = 0
	}
	b.pixels = nil
}

func newMemBitmapFromPremulBGRA(w, h int, pixels []byte) (*gdipMemBitmap, error) {
	if w <= 0 || h <= 0 || len(pixels) < w*h*4 {
		return nil, fmt.Errorf("invalid bitmap buffer (%dx%d, len=%d)", w, h, len(pixels))
	}
	if err := initGdiplus(); err != nil {
		return nil, err
	}
	var handle uintptr
	st, _, _ := procGdipCreateBitmapFromScan0.Call(
		uintptr(w),
		uintptr(h),
		uintptr(w*4),
		uintptr(pixelFormat32bppPARGB),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&handle)),
	)
	if st != 0 || handle == 0 {
		return nil, fmt.Errorf("GdipCreateBitmapFromScan0 failed (status %d)", st)
	}
	return &gdipMemBitmap{
		handle: handle,
		pixels: pixels,
		width:  w,
		height: h,
	}, nil
}

func newMemBitmapFromRGBA(img *image.RGBA) (*gdipMemBitmap, error) {
	if img == nil {
		return nil, fmt.Errorf("nil RGBA image")
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	pixels := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(b.Min.X+x, b.Min.Y+y)
			off := (y*w + x) * 4
			pixels[off+0] = c.B
			pixels[off+1] = c.G
			pixels[off+2] = c.R
			pixels[off+3] = c.A
		}
	}
	return newMemBitmapFromPremulBGRA(w, h, pixels)
}

func decodeBrandLogoMask() (*image.NRGBA, error) {
	brandMaskOnce.Do(func() {
		decoded, err := png.Decode(bytes.NewReader(brandLogoMaskPNG))
		if err != nil {
			brandMaskErr = err
			return
		}
		b := decoded.Bounds()
		nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				r, g, bl, a := decoded.At(b.Min.X+x, b.Min.Y+y).RGBA()
				// png.Decode 对非预乘 RGBA 可能返回 NRGBA 或 RGBA；直接转为 NRGBA。
				if a == 0 {
					continue
				}
				// 对 NRGBA 直接读取原始字节；其他类型通过预乘值反算。
				if src, ok := decoded.(*image.NRGBA); ok {
					nrgba.SetNRGBA(x, y, src.NRGBAAt(b.Min.X+x, b.Min.Y+y))
				} else {
					nrgba.SetNRGBA(x, y, color.NRGBA{
						R: uint8((r * 255) / a),
						G: uint8((g * 255) / a),
						B: uint8((bl * 255) / a),
						A: uint8(a >> 8),
					})
				}
			}
		}
		brandMaskImg = nrgba
	})
	return brandMaskImg, brandMaskErr
}

func argbLuminance(argb uint32) float64 {
	r := float64((argb >> 16) & 0xFF)
	g := float64((argb >> 8) & 0xFF)
	b := float64(argb & 0xFF)
	return 0.299*r + 0.587*g + 0.114*b
}

// brandLogoColors 根据当前主题调色板计算徽标顶部/底部渐变色与镂空图案墨色，确保对比度充足。
func brandLogoColors(p themePalette) (topCol, botCol, inkCol uint32) {
	ar := int((p.Accent >> 16) & 0xFF)
	ag := int((p.Accent >> 8) & 0xFF)
	ab := int(p.Accent & 0xFF)
	maxC, minC := ar, ar
	if ag > maxC {
		maxC = ag
	} else if ag < minC {
		minC = ag
	}
	if ab > maxC {
		maxC = ab
	} else if ab < minC {
		minC = ab
	}
	isMono := (maxC - minC) <= 24

	switch {
	case isMono && p.IsLight:
		topCol = 0xFF222226
		botCol = 0xFF09090B
		inkCol = 0xFFFFFFFF
	case isMono:
		topCol = 0xFFFFFFFF
		botCol = 0xFFDCDCE0
		inkCol = 0xFF0E0E10
	case p.IsLight:
		topCol = mixColor(p.Accent, p.Text, 0.22)
		botCol = mixColor(p.AccentLo, p.Text, 0.38)
		inkCol = 0xFFFFFFFF
	default:
		topCol = mixColor(p.Text, p.AccentHi, 0.35)
		botCol = mixColor(p.Accent, p.Text, 0.25)
		inkCol = mixColor(p.SidebarBg, 0xFF000000, 0.25)
	}
	midCol := mixColor(topCol, botCol, 0.5)
	delta := argbLuminance(midCol) - argbLuminance(inkCol)
	if delta < 0 {
		delta = -delta
	}
	if delta < 90 {
		inkCol = contrastOnColor(midCol)
	}
	return topCol, botCol, inkCol
}

// buildThemedBrandLogo 根据主题配色实时生成 256x256 自适应品牌徽标位图。
func buildThemedBrandLogo(p themePalette) (*gdipMemBitmap, error) {
	mask, err := decodeBrandLogoMask()
	if err != nil {
		return nil, err
	}
	w, h := mask.Bounds().Dx(), mask.Bounds().Dy()
	topCol, botCol, inkCol := brandLogoColors(p)

	inkR := float32((inkCol >> 16) & 0xFF)
	inkG := float32((inkCol >> 8) & 0xFF)
	inkB := float32(inkCol & 0xFF)

	pixels := make([]byte, w*h*4)
	denom := float32(h - 1)
	if denom <= 0 {
		denom = 1
	}
	for y := 0; y < h; y++ {
		grad := mixColor(topCol, botCol, float32(y)/denom)
		gradR := float32((grad >> 16) & 0xFF)
		gradG := float32((grad >> 8) & 0xFF)
		gradB := float32(grad & 0xFF)
		for x := 0; x < w; x++ {
			c := mask.NRGBAAt(x, y)
			if c.A == 0 {
				continue
			}
			f := float32(c.R) / 255.0
			a := float32(c.A) / 255.0
			r := (inkR + (gradR-inkR)*f) * a
			g := (inkG + (gradG-inkG)*f) * a
			b := (inkB + (gradB-inkB)*f) * a
			off := (y*w + x) * 4
			pixels[off+0] = uint8(b + 0.5)
			pixels[off+1] = uint8(g + 0.5)
			pixels[off+2] = uint8(r + 0.5)
			pixels[off+3] = c.A
		}
	}
	return newMemBitmapFromPremulBGRA(w, h, pixels)
}
