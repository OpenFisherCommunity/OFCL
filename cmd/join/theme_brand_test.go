package main

import "testing"

func TestBuildThemedBrandLogoAllThemesAndContrast(t *testing.T) {
	if err := initGdiplus(); err != nil {
		t.Fatalf("initGdiplus failed: %v", err)
	}

	cases := make([]themePalette, 0, len(builtinThemes)+3)
	for _, spec := range builtinThemes {
		cases = append(cases, resolveThemePalette(spec.ID, ""))
	}
	// 覆盖极端高亮度 / 低亮度自定义强调色（含浅色和深色主题）。
	cases = append(cases,
		resolveThemePalette("emerald", "#FFFFFF"),
		resolveThemePalette("emerald", "#000000"),
		resolveThemePalette("light", "#FDE047"),
	)

	for i, p := range cases {
		topCol, botCol, inkCol := brandLogoColors(p)
		midLum := (argbLuminance(topCol) + argbLuminance(botCol)) / 2
		inkLum := argbLuminance(inkCol)
		diff := midLum - inkLum
		if diff < 0 {
			diff = -diff
		}
		if diff < 90 {
			t.Fatalf("case %d (%s/#%06X): insufficient contrast between badge (%v) and ink (%v)",
				i, p.ID, p.Accent&0xFFFFFF, midLum, inkLum)
		}

		bmp, err := buildThemedBrandLogo(p)
		if err != nil {
			t.Fatalf("case %d (%s): buildThemedBrandLogo failed: %v", i, p.ID, err)
		}
		if bmp == nil || bmp.handle == 0 || bmp.width <= 0 || bmp.height <= 0 {
			t.Fatalf("case %d (%s): invalid brand logo bitmap: %+v", i, p.ID, bmp)
		}
		bmp.dispose()
	}
}
