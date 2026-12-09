package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed credits_builtin.json
var creditsBuiltinJSON []byte

// creditEntry 描述一位参与开源项目的 GitHub 贡献者。
type creditEntry struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url,omitempty"`
	HTMLURL   string `json:"html_url,omitempty"`
	Note      string `json:"note,omitempty"`
}

// projectCredits 保存最新发行包内置的开发者名单（由 credits_builtin.json 嵌入生成），
// 作为离线或网络受限时的兜底数据。
var projectCredits []creditEntry

func init() {
	var parsed []creditEntry
	if err := json.Unmarshal(creditsBuiltinJSON, &parsed); err != nil {
		panic(fmt.Sprintf("invalid embedded credits_builtin.json: %v", err))
	}
	merged, _ := mergeCredits(nil, parsed)
	projectCredits = merged
}

const (
	creditsRepoURL   = "https://github.com/OpenFisherCommunity/rf4_server_simulator"
	creditsNote      = "感谢以上所有在 GitHub 提交记录中做出贡献的朋友，以及社区内协助测试、翻译、反馈问题的每一位成员。"
	creditsSubtitle  = "开源项目凝聚了众多开发者的贡献；点击卡片可跳转其 GitHub 主页。"
	creditsOrderNote = "以下名单排名不分先后"

	creditsCacheFileName = "credits_cache.json"
	creditsAvatarSize    = 64
	maxAvatarDownload    = 2 << 20 // 2 MiB
	maxCreditsJSON       = 2 << 20
)

const (
	creditsSourceBuiltin = "builtin"
	creditsSourceCache   = "cache"
	creditsSourceMirror  = "mirror"
	creditsSourceLive    = "live"
)

var defaultCreditsRepoAPIs = []string{
	"https://api.github.com/repos/OpenFisherCommunity/rf4_server_simulator/contributors?per_page=100",
	"https://api.github.com/repos/OpenFisherCommunity/OFCL/contributors?per_page=100",
}

var defaultCreditsMirrorURLs = []string{
	"https://gh-proxy.com/https://raw.githubusercontent.com/OpenFisherCommunity/OFCL/main/cmd/join/credits_builtin.json",
	"https://fastly.jsdelivr.net/gh/OpenFisherCommunity/OFCL@main/cmd/join/credits_builtin.json",
	"https://raw.githubusercontent.com/OpenFisherCommunity/OFCL/main/cmd/join/credits_builtin.json",
}

// creditsFetchConfig 允许测试注入本地 httptest URL，生产环境为空则使用默认列表。
type creditsFetchConfig struct {
	RepoAPIURLs []string
	MirrorURLs  []string
}

type creditsLoadResult struct {
	Entries    []creditEntry
	Source     string
	AddedCount int
}

// isValidGitHubLogin 校验登录名是否符合 GitHub 用户名格式且非机器人账号。
func isValidGitHubLogin(login string) bool {
	login = strings.TrimSpace(login)
	if login == "" || len(login) > 39 {
		return false
	}
	lower := strings.ToLower(login)
	if strings.HasSuffix(lower, "[bot]") {
		return false
	}
	if login[0] == '-' || login[len(login)-1] == '-' {
		return false
	}
	for i := 0; i < len(login); i++ {
		c := login[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' {
			continue
		}
		return false
	}
	return true
}

func isBotType(typ string) bool {
	return strings.EqualFold(strings.TrimSpace(typ), "bot")
}

// profileURL 返回安全的 GitHub 主页链接；非法条目返回空串。
func (c creditEntry) profileURL() string {
	login := strings.TrimSpace(c.Login)
	if !isValidGitHubLogin(login) {
		return ""
	}
	raw := strings.TrimSpace(c.HTMLURL)
	if strings.HasPrefix(raw, "https://github.com/") {
		return raw
	}
	return "https://github.com/" + login
}

// avatarDownloadURLs 按优先级返回头像抓取候选项（直连 GitHub -> 主页 PNG -> CDN 镜像）。
func (c creditEntry) avatarDownloadURLs() []string {
	var urls []string
	seen := make(map[string]struct{}, 4)
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || (!strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://")) {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		urls = append(urls, u)
	}

	if raw := strings.TrimSpace(c.AvatarURL); raw != "" {
		sized := raw
		if strings.Contains(raw, "avatars.githubusercontent.com") && !strings.Contains(raw, "s=") && !strings.Contains(raw, "size=") {
			if strings.Contains(raw, "?") {
				sized = raw + "&s=96"
			} else {
				sized = raw + "?s=96"
			}
		}
		add(sized)
	}
	if isValidGitHubLogin(c.Login) {
		directPNG := "https://github.com/" + strings.TrimSpace(c.Login) + ".png?size=96"
		add(directPNG)
		add("https://gh-proxy.com/" + directPNG)
	}
	if raw := strings.TrimSpace(c.AvatarURL); strings.HasPrefix(raw, "https://") {
		add("https://gh-proxy.com/" + raw)
	}
	return urls
}

func normalizeCreditEntry(in creditEntry) (creditEntry, bool) {
	login := strings.TrimSpace(in.Login)
	if !isValidGitHubLogin(login) {
		return creditEntry{}, false
	}
	avatar := strings.TrimSpace(in.AvatarURL)
	html := strings.TrimSpace(in.HTMLURL)
	if !strings.HasPrefix(html, "https://github.com/") {
		html = "https://github.com/" + login
	}
	return creditEntry{
		Login:     login,
		AvatarURL: avatar,
		HTMLURL:   html,
		Note:      strings.TrimSpace(in.Note),
	}, true
}

// mergeCredits 合并 base 与 incoming：按小写 login 去重，保留 base 顺序并补齐缺失字段，
// 新增开发者追加在末尾，返回合并列表以及新增数量。
func mergeCredits(base, incoming []creditEntry) ([]creditEntry, int) {
	out := make([]creditEntry, 0, len(base)+len(incoming))
	idxByKey := make(map[string]int, len(base)+len(incoming))

	for _, raw := range base {
		entry, ok := normalizeCreditEntry(raw)
		if !ok {
			continue
		}
		key := strings.ToLower(entry.Login)
		if _, exists := idxByKey[key]; exists {
			continue
		}
		idxByKey[key] = len(out)
		out = append(out, entry)
	}

	added := 0
	for _, raw := range incoming {
		entry, ok := normalizeCreditEntry(raw)
		if !ok {
			continue
		}
		key := strings.ToLower(entry.Login)
		if idx, exists := idxByKey[key]; exists {
			if out[idx].AvatarURL == "" && entry.AvatarURL != "" {
				out[idx].AvatarURL = entry.AvatarURL
			}
			if out[idx].HTMLURL == "" && entry.HTMLURL != "" {
				out[idx].HTMLURL = entry.HTMLURL
			}
			if out[idx].Note == "" && entry.Note != "" {
				out[idx].Note = entry.Note
			}
			continue
		}
		idxByKey[key] = len(out)
		out = append(out, entry)
		added++
	}
	return out, added
}

func creditsCachePath(cacheDir string) string {
	cacheDir = strings.TrimSpace(cacheDir)
	if cacheDir == "" {
		return ""
	}
	return filepath.Join(cacheDir, creditsCacheFileName)
}

func loadCachedCredits(cacheDir string) []creditEntry {
	path := creditsCachePath(cacheDir)
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var raw []creditEntry
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	merged, _ := mergeCredits(nil, raw)
	return merged
}

func saveCachedCredits(cacheDir string, entries []creditEntry) error {
	path := creditsCachePath(cacheDir)
	if path == "" || len(entries) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func decodeGitHubContributorJSON(data []byte) ([]creditEntry, error) {
	var raw []struct {
		Login     string `json:"login"`
		Type      string `json:"type"`
		AvatarURL string `json:"avatar_url"`
		HTMLURL   string `json:"html_url"`
		Note      string `json:"note"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	var out []creditEntry
	for _, item := range raw {
		if isBotType(item.Type) {
			continue
		}
		entry, ok := normalizeCreditEntry(creditEntry{
			Login:     item.Login,
			AvatarURL: item.AvatarURL,
			HTMLURL:   item.HTMLURL,
			Note:      item.Note,
		})
		if !ok {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

func fetchJSONFromURL(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OFCL-Launcher/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("http %d from %s", resp.StatusCode, url)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxCreditsJSON))
}

func newCreditsHTTPClient() *http.Client {
	return &http.Client{Timeout: 8 * time.Second}
}

// fetchDynamicCredits 动态拉取贡献者名单（GitHub API 优先，其次国内镜像，最后兜底本地缓存 + 内置包）。
func fetchDynamicCredits(ctx context.Context, client *http.Client, cacheDir string, builtin []creditEntry, cfg *creditsFetchConfig) creditsLoadResult {
	if client == nil {
		client = newCreditsHTTPClient()
	}
	if len(builtin) == 0 {
		builtin = projectCredits
	}
	cached := loadCachedCredits(cacheDir)
	base, _ := mergeCredits(builtin, cached)

	apiURLs := defaultCreditsRepoAPIs
	mirrorURLs := defaultCreditsMirrorURLs
	if cfg != nil {
		if len(cfg.RepoAPIURLs) > 0 {
			apiURLs = cfg.RepoAPIURLs
		}
		if len(cfg.MirrorURLs) > 0 {
			mirrorURLs = cfg.MirrorURLs
		}
	}

	var liveEntries []creditEntry
	liveOK := false
	for _, u := range apiURLs {
		reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		data, err := fetchJSONFromURL(reqCtx, client, u)
		cancel()
		if err != nil {
			continue
		}
		parsed, err := decodeGitHubContributorJSON(data)
		if err != nil || len(parsed) == 0 {
			continue
		}
		liveOK = true
		liveEntries, _ = mergeCredits(liveEntries, parsed)
	}
	if liveOK && len(liveEntries) > 0 {
		merged, added := mergeCredits(base, liveEntries)
		_ = saveCachedCredits(cacheDir, merged)
		return creditsLoadResult{
			Entries:    merged,
			Source:     creditsSourceLive,
			AddedCount: added,
		}
	}

	for _, u := range mirrorURLs {
		reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		data, err := fetchJSONFromURL(reqCtx, client, u)
		cancel()
		if err != nil {
			continue
		}
		parsed, err := decodeGitHubContributorJSON(data)
		if err != nil || len(parsed) == 0 {
			continue
		}
		merged, added := mergeCredits(base, parsed)
		_ = saveCachedCredits(cacheDir, merged)
		return creditsLoadResult{
			Entries:    merged,
			Source:     creditsSourceMirror,
			AddedCount: added,
		}
	}

	if len(cached) > len(builtin) {
		return creditsLoadResult{
			Entries: base,
			Source:  creditsSourceCache,
		}
	}
	if len(cached) > 0 {
		return creditsLoadResult{
			Entries: base,
			Source:  creditsSourceCache,
		}
	}
	return creditsLoadResult{
		Entries: base,
		Source:  creditsSourceBuiltin,
	}
}

func avatarCachePath(cacheDir, login string) string {
	cacheDir = strings.TrimSpace(cacheDir)
	if cacheDir == "" || !isValidGitHubLogin(login) {
		return ""
	}
	return filepath.Join(cacheDir, "avatars", strings.ToLower(strings.TrimSpace(login))+".png")
}

// circularRGBAFromImage 将任意尺寸源图像居中裁剪为正方形、双线性缩放到 size×size 并切出平滑圆形头像。
func circularRGBAFromImage(src image.Image, size int) *image.RGBA {
	if size <= 0 {
		size = creditsAvatarSize
	}
	bounds := src.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	if srcW <= 0 || srcH <= 0 {
		return dst
	}

	rgbaSrc, ok := src.(*image.RGBA)
	if !ok {
		rgbaSrc = image.NewRGBA(bounds)
		draw.Draw(rgbaSrc, bounds, src, bounds.Min, draw.Src)
	}

	cropSide := srcW
	if srcH < cropSide {
		cropSide = srcH
	}
	cropX0 := float64(bounds.Min.X) + float64(srcW-cropSide)*0.5
	cropY0 := float64(bounds.Min.Y) + float64(srcH-cropSide)*0.5
	scale := float64(cropSide) / float64(size)

	cx := float64(size) * 0.5
	cy := float64(size) * 0.5
	radius := float64(size)*0.5 - 0.75

	sampleRGBA := func(fx, fy float64) (r, g, b, a float64) {
		if fx < float64(bounds.Min.X) {
			fx = float64(bounds.Min.X)
		}
		if fy < float64(bounds.Min.Y) {
			fy = float64(bounds.Min.Y)
		}
		maxX := float64(bounds.Max.X - 1)
		maxY := float64(bounds.Max.Y - 1)
		if fx > maxX {
			fx = maxX
		}
		if fy > maxY {
			fy = maxY
		}
		x0 := int(math.Floor(fx))
		y0 := int(math.Floor(fy))
		x1 := x0 + 1
		y1 := y0 + 1
		if x1 >= bounds.Max.X {
			x1 = bounds.Max.X - 1
		}
		if y1 >= bounds.Max.Y {
			y1 = bounds.Max.Y - 1
		}
		tx := fx - float64(x0)
		ty := fy - float64(y0)

		off00 := rgbaSrc.PixOffset(x0, y0)
		off10 := rgbaSrc.PixOffset(x1, y0)
		off01 := rgbaSrc.PixOffset(x0, y1)
		off11 := rgbaSrc.PixOffset(x1, y1)

		lerp := func(c00, c10, c01, c11 byte) float64 {
			top := float64(c00)*(1-tx) + float64(c10)*tx
			bot := float64(c01)*(1-tx) + float64(c11)*tx
			return top*(1-ty) + bot*ty
		}
		return lerp(rgbaSrc.Pix[off00], rgbaSrc.Pix[off10], rgbaSrc.Pix[off01], rgbaSrc.Pix[off11]),
			lerp(rgbaSrc.Pix[off00+1], rgbaSrc.Pix[off10+1], rgbaSrc.Pix[off01+1], rgbaSrc.Pix[off11+1]),
			lerp(rgbaSrc.Pix[off00+2], rgbaSrc.Pix[off10+2], rgbaSrc.Pix[off01+2], rgbaSrc.Pix[off11+2]),
			lerp(rgbaSrc.Pix[off00+3], rgbaSrc.Pix[off10+3], rgbaSrc.Pix[off01+3], rgbaSrc.Pix[off11+3])
	}

	for y := 0; y < size; y++ {
		dy := float64(y) + 0.5 - cy
		sy := cropY0 + (float64(y)+0.5)*scale - 0.5
		for x := 0; x < size; x++ {
			dx := float64(x) + 0.5 - cx
			dist := math.Hypot(dx, dy)
			mask := 1.0
			if dist > radius+0.75 {
				continue
			} else if dist > radius-0.75 {
				mask = (radius + 0.75 - dist) / 1.5
			}
			sx := cropX0 + (float64(x)+0.5)*scale - 0.5
			r, g, b, a := sampleRGBA(sx, sy)
			outA := a * mask
			// image.RGBA 使用预乘 alpha，按 mask 等比例缩放 RGB 与 A。
			off := dst.PixOffset(x, y)
			dst.Pix[off] = uint8(math.Round(r * mask))
			dst.Pix[off+1] = uint8(math.Round(g * mask))
			dst.Pix[off+2] = uint8(math.Round(b * mask))
			dst.Pix[off+3] = uint8(math.Round(outA))
		}
	}
	return dst
}

// processAvatarToCircularPNG 将下载的 PNG/JPEG 头像转换为 size×size 抗锯齿圆形透明 PNG 字节流。
func processAvatarToCircularPNG(raw []byte, size int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	circ := circularRGBAFromImage(img, size)
	var buf bytes.Buffer
	if err := png.Encode(&buf, circ); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// loadOrFetchAvatarPNG 优先从本地磁盘读取圆形头像缓存，未命中时从 GitHub/镜像下载并写入缓存。
func loadOrFetchAvatarPNG(ctx context.Context, client *http.Client, cacheDir string, entry creditEntry) ([]byte, error) {
	cacheFile := avatarCachePath(cacheDir, entry.Login)
	if cacheFile != "" {
		if cached, err := os.ReadFile(cacheFile); err == nil && len(cached) > 0 {
			if _, err := png.DecodeConfig(bytes.NewReader(cached)); err == nil {
				return cached, nil
			}
		}
	}
	if client == nil {
		client = newCreditsHTTPClient()
	}
	var lastErr error
	for _, u := range entry.avatarDownloadURLs() {
		reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		req.Header.Set("User-Agent", "OFCL-Launcher/1.0")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxAvatarDownload))
		resp.Body.Close()
		cancel()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("http %d", resp.StatusCode)
			continue
		}
		circPNG, err := processAvatarToCircularPNG(raw, creditsAvatarSize)
		if err != nil {
			lastErr = err
			continue
		}
		if cacheFile != "" {
			if err := os.MkdirAll(filepath.Dir(cacheFile), 0o755); err == nil {
				tmp := cacheFile + ".tmp"
				if err := os.WriteFile(tmp, circPNG, 0o644); err == nil {
					_ = os.Rename(tmp, cacheFile)
				}
			}
		}
		return circPNG, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no valid avatar url for %s", entry.Login)
	}
	return nil, lastErr
}
