package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreditsBuiltinJSONHasNewDevelopers(t *testing.T) {
	if len(projectCredits) < 49 {
		t.Fatalf("expected at least 49 built-in contributors, got %d", len(projectCredits))
	}
	wantLogins := map[string]bool{
		"KayakCz":    false,
		"2201558688": false,
		"Quunn815":   false,
	}
	for _, entry := range projectCredits {
		if !isValidGitHubLogin(entry.Login) {
			t.Fatalf("invalid login in built-in credits: %q", entry.Login)
		}
		if strings.HasSuffix(strings.ToLower(entry.Login), "[bot]") {
			t.Fatalf("bot account should not be included: %q", entry.Login)
		}
		if !strings.HasPrefix(entry.AvatarURL, "https://") {
			t.Fatalf("expected HTTPS avatar URL for %s, got %q", entry.Login, entry.AvatarURL)
		}
		if !strings.HasPrefix(entry.profileURL(), "https://github.com/") {
			t.Fatalf("expected GitHub profile URL for %s, got %q", entry.Login, entry.profileURL())
		}
		if _, tracked := wantLogins[entry.Login]; tracked {
			wantLogins[entry.Login] = true
		}
	}
	for login, found := range wantLogins {
		if !found {
			t.Fatalf("expected contributor %q in embedded credits_builtin.json", login)
		}
	}
}

func TestMergeCreditsDedupAndAppend(t *testing.T) {
	base := []creditEntry{
		{Login: "AliceDev", HTMLURL: "https://github.com/AliceDev"},
		{Login: "BobDev"},
	}
	incoming := []creditEntry{
		{Login: "alicedev", AvatarURL: "https://avatars.githubusercontent.com/u/1?v=4"},
		{Login: "github-actions[bot]", AvatarURL: "https://avatars.githubusercontent.com/u/2?v=4"},
		{Login: "bad user!"},
		{Login: "CharlieNew", AvatarURL: "https://avatars.githubusercontent.com/u/3?v=4"},
	}

	merged, added := mergeCredits(base, incoming)
	if added != 1 {
		t.Fatalf("added = %d, want 1", added)
	}
	if len(merged) != 3 {
		t.Fatalf("len(merged) = %d, want 3: %+v", len(merged), merged)
	}
	if merged[0].Login != "AliceDev" || merged[0].AvatarURL == "" {
		t.Fatalf("expected AliceDev avatar to be filled while preserving case/order: %+v", merged[0])
	}
	if merged[2].Login != "CharlieNew" {
		t.Fatalf("expected CharlieNew appended last, got %+v", merged[2])
	}
}

func TestCreditEntryProfileURLValidation(t *testing.T) {
	if got := (creditEntry{Login: "KayakCz", HTMLURL: "https://evil.example/phish"}).profileURL(); got != "https://github.com/KayakCz" {
		t.Fatalf("expected non-github HTMLURL to fall back to github.com, got %q", got)
	}
	if got := (creditEntry{Login: "KayakCz", HTMLURL: "https://github.com/KayakCz"}).profileURL(); got != "https://github.com/KayakCz" {
		t.Fatalf("unexpected github URL: %q", got)
	}
	if got := (creditEntry{Login: "dependabot[bot]"}).profileURL(); got != "" {
		t.Fatalf("expected empty profile URL for bot, got %q", got)
	}
	if got := (creditEntry{Login: "../bad"}).profileURL(); got != "" {
		t.Fatalf("expected empty profile URL for malformed login, got %q", got)
	}
}

func TestFetchDynamicCreditsLiveMirrorAndOfflineFallback(t *testing.T) {
	builtin := []creditEntry{
		{Login: "BaseDev", AvatarURL: "https://avatars.githubusercontent.com/u/10?v=4", HTMLURL: "https://github.com/BaseDev"},
	}

	t.Run("LiveGitHubAndCache", func(t *testing.T) {
		cacheDir := t.TempDir()
		srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[
				{"login":"BaseDev","type":"User","avatar_url":"https://avatars.githubusercontent.com/u/10?v=4","html_url":"https://github.com/BaseDev"},
				{"login":"github-actions[bot]","type":"Bot","avatar_url":"https://avatars.githubusercontent.com/u/99?v=4","html_url":"https://github.com/apps/github-actions"},
				{"login":"LiveDevOne","type":"User","avatar_url":"https://avatars.githubusercontent.com/u/11?v=4","html_url":"https://github.com/LiveDevOne"}
			]`)
		}))
		defer srv1.Close()
		srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[
				{"login":"LiveDevTwo","type":"User","avatar_url":"https://avatars.githubusercontent.com/u/12?v=4","html_url":"https://github.com/LiveDevTwo"}
			]`)
		}))
		defer srv2.Close()

		res := fetchDynamicCredits(context.Background(), srv1.Client(), cacheDir, builtin, &creditsFetchConfig{
			RepoAPIURLs: []string{srv1.URL, srv2.URL},
			MirrorURLs:  []string{srv1.URL + "/unused"},
		})
		if res.Source != creditsSourceLive {
			t.Fatalf("Source = %q, want %q", res.Source, creditsSourceLive)
		}
		if res.AddedCount != 2 || len(res.Entries) != 3 {
			t.Fatalf("unexpected live result: added=%d entries=%+v", res.AddedCount, res.Entries)
		}

		// 验证缓存已落盘并在断网后仍能展示新增开发者。
		if _, err := os.Stat(filepath.Join(cacheDir, creditsCacheFileName)); err != nil {
			t.Fatalf("expected cache file written: %v", err)
		}
		failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "offline", http.StatusServiceUnavailable)
		}))
		defer failSrv.Close()

		offlineRes := fetchDynamicCredits(context.Background(), failSrv.Client(), cacheDir, builtin, &creditsFetchConfig{
			RepoAPIURLs: []string{failSrv.URL},
			MirrorURLs:  []string{failSrv.URL},
		})
		if offlineRes.Source != creditsSourceCache || len(offlineRes.Entries) != 3 {
			t.Fatalf("expected cache fallback with 3 entries, got source=%q len=%d", offlineRes.Source, len(offlineRes.Entries))
		}
	})

	t.Run("MirrorFallbackAndBuiltinOffline", func(t *testing.T) {
		cacheDir := t.TempDir()
		failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "rate limited", http.StatusForbidden)
		}))
		defer failSrv.Close()
		mirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `[{"login":"MirrorDev","avatar_url":"https://avatars.githubusercontent.com/u/21?v=4","html_url":"https://github.com/MirrorDev"}]`)
		}))
		defer mirrorSrv.Close()

		res := fetchDynamicCredits(context.Background(), mirrorSrv.Client(), cacheDir, builtin, &creditsFetchConfig{
			RepoAPIURLs: []string{failSrv.URL},
			MirrorURLs:  []string{failSrv.URL, mirrorSrv.URL},
		})
		if res.Source != creditsSourceMirror || len(res.Entries) != 2 || res.Entries[1].Login != "MirrorDev" {
			t.Fatalf("unexpected mirror fallback result: %+v", res)
		}

		// 全新无缓存目录且网络均失败 -> 返回内置发行包数据。
		emptyCache := t.TempDir()
		builtinOnly := fetchDynamicCredits(context.Background(), failSrv.Client(), emptyCache, builtin, &creditsFetchConfig{
			RepoAPIURLs: []string{failSrv.URL},
			MirrorURLs:  []string{failSrv.URL},
		})
		if builtinOnly.Source != creditsSourceBuiltin || len(builtinOnly.Entries) != 1 {
			t.Fatalf("expected builtin fallback, got %+v", builtinOnly)
		}
	})
}

func TestProcessAvatarToCircularPNG(t *testing.T) {
	// 构造 120x80 非正方形纯红图片。
	src := image.NewRGBA(image.Rect(0, 0, 120, 80))
	red := color.RGBA{R: 220, G: 40, B: 40, A: 255}
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			src.SetRGBA(x, y, red)
		}
	}
	var inBuf bytes.Buffer
	if err := png.Encode(&inBuf, src); err != nil {
		t.Fatalf("encode test png: %v", err)
	}

	outPNG, err := processAvatarToCircularPNG(inBuf.Bytes(), creditsAvatarSize)
	if err != nil {
		t.Fatalf("processAvatarToCircularPNG failed: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(outPNG))
	if err != nil {
		t.Fatalf("decode circular png: %v", err)
	}
	b := decoded.Bounds()
	if b.Dx() != creditsAvatarSize || b.Dy() != creditsAvatarSize {
		t.Fatalf("unexpected avatar size: %dx%d", b.Dx(), b.Dy())
	}
	_, _, _, cornerA := decoded.At(0, 0).RGBA()
	if cornerA != 0 {
		t.Fatalf("expected transparent corner outside circle, got alpha=%d", cornerA)
	}
	r, g, bl, centerA := decoded.At(creditsAvatarSize/2, creditsAvatarSize/2).RGBA()
	if centerA>>8 < 250 || r>>8 < 200 || g>>8 > 60 || bl>>8 > 60 {
		t.Fatalf("unexpected center pixel RGBA=(%d,%d,%d,%d)", r>>8, g>>8, bl>>8, centerA>>8)
	}
}

func TestCreditsScrollAndCardHitTesting(t *testing.T) {
	d := &joinDialog{
		scale:         1.0,
		activeTab:     tabCredits,
		credits:       append([]creditEntry(nil), projectCredits...),
		creditsSource: creditsSourceBuiltin,
	}
	l := d.layout(dialogWidth, dialogHeight)
	m := d.creditsGridMetrics(l.creditsGrid, len(d.credits))
	if m.cols < 2 || m.maxScroll <= 0 {
		t.Fatalf("expected multi-column scrollable grid for %d entries, got %+v", len(d.credits), m)
	}

	// 向下滚动超过最大值应被截断到 maxScroll；向上滚动不超过 0。
	d.scrollCreditsBy(99999)
	if d.creditsScroll != m.maxScroll {
		t.Fatalf("creditsScroll = %v, want maxScroll %v", d.creditsScroll, m.maxScroll)
	}
	d.scrollCreditsBy(-99999)
	if d.creditsScroll != 0 {
		t.Fatalf("creditsScroll = %v, want 0", d.creditsScroll)
	}

	// 首张卡片命中索引 0；滚动一行后原位置命中下一行首卡片。
	firstCard := d.creditCardRect(l.creditsGrid, m, 0, 0)
	if got := d.hitCreditCard(l, firstCard.X+firstCard.W/2, firstCard.Y+firstCard.H/2); got != 0 {
		t.Fatalf("hitCreditCard before scroll = %d, want 0", got)
	}
	d.scrollCreditsBy(m.cardH + m.gap)
	if got := d.hitCreditCard(l, firstCard.X+firstCard.W/2, firstCard.Y+firstCard.H/2); got != m.cols {
		t.Fatalf("hitCreditCard after 1-row scroll = %d, want %d", got, m.cols)
	}

	// 验证刷新按钮、仓库链接与返回按钮的命中目标。
	if got := d.hitTargetInLayout(l, l.creditsRefresh.X+4, l.creditsRefresh.Y+4); got != targetCreditsRefresh {
		t.Fatalf("creditsRefresh hit = %d, want %d", got, targetCreditsRefresh)
	}
	if got := d.hitTargetInLayout(l, l.creditsRepo.X+4, l.creditsRepo.Y+4); got != targetCreditsRepo {
		t.Fatalf("creditsRepo hit = %d, want %d", got, targetCreditsRepo)
	}
	if got := d.hitTargetInLayout(l, l.creditsGoLaunch.X+4, l.creditsGoLaunch.Y+4); got != targetAccountGoLaunch {
		t.Fatalf("creditsGoLaunch hit = %d, want %d", got, targetAccountGoLaunch)
	}
}

func TestCreditsGridIsClientHitForClicksAndScroll(t *testing.T) {
	d := &joinDialog{
		scale:         1.0,
		activeTab:     tabCredits,
		credits:       append([]creditEntry(nil), projectCredits...),
		creditsSource: creditsSourceBuiltin,
	}
	l := d.layout(dialogWidth, dialogHeight)
	m := d.creditsGridMetrics(l.creditsGrid, len(d.credits))
	firstCard := d.creditCardRect(l.creditsGrid, m, 0, 0)

	// WM_NCHITTEST 必须把贡献者卡片网格识别为 HTCLIENT，否则 Windows 会把它当成标题栏拖拽，导致点击无法触发。
	if !d.isClientHit(l, firstCard.X+firstCard.W/2, firstCard.Y+firstCard.H/2) {
		t.Fatalf("expected credit card inside creditsGrid to be client hit")
	}
	if !d.isClientHit(l, l.creditsGrid.X+l.creditsGrid.W-4, l.creditsGrid.Y+l.creditsGrid.H/2) {
		t.Fatalf("expected creditsGrid area to be client hit for wheel/clicks")
	}
	// 顶栏空白拖拽区仍应返回 false（HTCAPTION）。
	if d.isClientHit(l, l.topBar.X+l.topBar.W/2, l.topBar.Y+4) {
		t.Fatalf("expected topBar drag strip to remain caption (non-client hit)")
	}
}

func TestOpenFileWithShellRoutesGitHubURLToBrowserOpener(t *testing.T) {
	if !isHTTPURL("https://github.com/Quunn815") || !isHTTPURL("HTTP://example.com") {
		t.Fatal("expected HTTP(S) URLs recognized by isHTTPURL")
	}
	if isHTTPURL(`C:\Games\RF4\report.txt`) {
		t.Fatal("local file path should not be treated as HTTP URL")
	}

	prev := launchBrowserURL
	t.Cleanup(func() { launchBrowserURL = prev })

	var got string
	launchBrowserURL = func(u string) {
		got = u
	}
	openFileWithShell("  https://github.com/Quunn815  ")
	if got != "https://github.com/Quunn815" {
		t.Fatalf("launchBrowserURL got %q, want %q", got, "https://github.com/Quunn815")
	}
}
