//go:build windows

package main

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/OpenFisherCommunity/OFCL/internal/joinconfig"
)

const (
	joinLoginPath        = "/api/join-login"
	joinSessionPath      = "/api/join-session"
	maxJoinLoginResponse = 256 << 10
	loginSessionSafety   = 30 * time.Second
	clientVersionBase    = "4.0.25034"
)

var (
	errGatewayUnavailable = errors.New("服务器未通过在线校验")
	errInvalidCredentials = errors.New("账号或密码错误")
	errSessionRevoked     = errors.New("登录状态已失效（密码可能已修改或账号已停用），请重新登录")
)

// 封禁说明可包含期限和管理员填写的理由，不能当成密码错误。
type accountBanError struct{ notice string }

func (e *accountBanError) Error() string { return e.notice }

type joinLoginResponse struct {
	joinconfig.Config
	Userid     int64  `json:"userid"`
	Token      string `json:"token"`
	Logintoken string `json:"logintoken"`
	ExpiresAt  int64  `json:"expires_at"`
}

// launcherSession 只保存当前用户的登录凭据；密码从不落盘。
type launcherSession struct {
	Version    int    `json:"version"`
	Server     string `json:"server"`
	Login      string `json:"login"`
	Userid     int64  `json:"userid"`
	Token      string `json:"token"`
	Logintoken string `json:"logintoken"`
	ExpiresAt  int64  `json:"expires_at"`
	CertSHA256 string `json:"cert_sha256"`
}

func normalizeServerInput(raw string, defaultPort int) (string, int, string, error) {
	// 保留地址内部的分隔符检查，只移除复制时首尾带入的不可见字符。
	raw = strings.TrimSpace(strings.Trim(strings.TrimSpace(raw), "\u200b\ufeff\u200e\u200f"))
	raw = strings.Map(func(r rune) rune {
		switch r {
		case '。', '．':
			return '.'
		case '：', '［', '］', '／':
			return r - '！' + '!'
		}
		if r >= '０' && r <= '９' {
			return r - '０' + '0'
		}
		return r
	}, raw)
	lowerRaw := strings.ToLower(raw)
	for _, prefix := range []string{"https://", "http://"} {
		if strings.HasPrefix(lowerRaw, prefix) {
			raw = raw[len(prefix):]
			break
		}
	}
	if slash := strings.IndexAny(raw, "/?#"); slash >= 0 {
		raw = raw[:slash]
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", 0, "", fmt.Errorf("请填写服务器 IP/地址")
	}
	if defaultPort < 1 || defaultPort > 65535 {
		defaultPort = 443
	}
	host, port := raw, defaultPort
	if strings.HasPrefix(raw, "[") {
		if strings.HasSuffix(raw, "]") && net.ParseIP(strings.Trim(raw, "[]")) != nil {
			host = strings.Trim(raw, "[]")
		} else {
			var err error
			host, port, err = parseServerOverride(raw)
			if err != nil {
				return "", 0, "", err
			}
		}
	} else if strings.Count(raw, ":") == 1 {
		var err error
		host, port, err = parseServerOverride(raw)
		if err != nil {
			return "", 0, "", err
		}
	} else if strings.Count(raw, ":") > 1 {
		if net.ParseIP(raw) == nil {
			return "", 0, "", fmt.Errorf("IPv6 地址请写成 [地址]:端口，或直接填写 IPv6 地址")
		}
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\?#@") {
		return "", 0, "", fmt.Errorf("服务器地址无效: %q", raw)
	}
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	} else {
		host = strings.ToLower(host)
	}
	return host, port, net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func canonicalServer(host string, port int) string {
	return net.JoinHostPort(strings.ToLower(strings.Trim(host, "[]")), strconv.Itoa(port))
}

func passwordSHA1(password string) string {
	sum := sha1.Sum([]byte(password))
	return hex.EncodeToString(sum[:])
}

func loginTLSConfig(cfg config) (*tls.Config, error) {
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	serverName := strings.Trim(cfg.Host, "[]")
	cert, certErr := configCertificate(cfg)
	if certErr == nil {
		roots.AddCert(cert)
		if net.ParseIP(serverName) != nil && len(cert.DNSNames) > 0 {
			serverName = cert.DNSNames[0]
		}
	} else if len(cfg.certPEM) > 0 {
		return nil, fmt.Errorf("现有运行时证书不可用: %w", certErr)
	}
	return &tls.Config{
		RootCAs:    roots,
		ServerName: serverName,
		MinVersion: tls.VersionTLS12,
	}, nil
}

func newJoinGatewayHTTPClient(cfg config, timeout time.Duration) (*http.Client, error) {
	if err := validateLocalOrLANHost(cfg.Host); err != nil {
		return nil, err
	}
	ip, err := resolveHostIP(cfg.Host)
	if err != nil {
		return nil, err
	}
	if err := validateLocalOrLANResolvedIP(cfg.Host, ip); err != nil {
		return nil, err
	}
	tlsConfig, err := loginTLSConfig(cfg)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		DisableKeepAlives:     true,
		TLSClientConfig:       tlsConfig,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

func requestJoinLogin(cfg config, account, password string) (joinLoginResponse, error) {
	account = strings.TrimSpace(account)
	if account == "" || password == "" {
		return joinLoginResponse{}, fmt.Errorf("请填写账号和密码")
	}
	client, err := newJoinGatewayHTTPClient(cfg, 12*time.Second)
	if err != nil {
		return joinLoginResponse{}, err
	}
	form := url.Values{"login": {account}, "password": {passwordSHA1(password)}}
	endpoint := "https://" + net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)) + joinLoginPath
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return joinLoginResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "RF4Join/2")
	resp, err := client.Do(req)
	if err != nil {
		var unknownAuthority x509.UnknownAuthorityError
		if errors.As(err, &unknownAuthority) || errors.As(err, &x509.HostnameError{}) {
			return joinLoginResponse{}, fmt.Errorf("证书不可信或服务器地址不匹配: %w", err)
		}
		return joinLoginResponse{}, fmt.Errorf("无法连接登录接口: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		message := joinLoginError(resp.StatusCode)
		var body struct {
			Code  string `json:"code"`
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body)
		if resp.StatusCode == http.StatusForbidden && body.Code == "account_banned" && strings.TrimSpace(body.Error) != "" {
			return joinLoginResponse{}, &accountBanError{notice: body.Error}
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			if body.Error != "" {
				return joinLoginResponse{}, fmt.Errorf("%w: %s", errInvalidCredentials, body.Error)
			}
			return joinLoginResponse{}, errInvalidCredentials
		}
		if body.Error != "" {
			message += ": " + body.Error
		}
		return joinLoginResponse{}, errors.New(message)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxJoinLoginResponse+1))
	if err != nil {
		return joinLoginResponse{}, fmt.Errorf("读取登录响应失败: %w", err)
	}
	if len(data) > maxJoinLoginResponse {
		return joinLoginResponse{}, fmt.Errorf("登录响应超出大小限制")
	}
	var got joinLoginResponse
	if err := json.Unmarshal(data, &got); err != nil {
		return joinLoginResponse{}, fmt.Errorf("登录响应不是有效 JSON: %w", err)
	}
	now := time.Now()
	if err := got.Config.Validate(now); err != nil {
		return joinLoginResponse{}, fmt.Errorf("登录响应配置无效: %w", err)
	}
	if err := validateLocalOrLANHost(got.Config.Host); err != nil {
		return joinLoginResponse{}, fmt.Errorf("登录响应包含非法服务器地址: %w", err)
	}
	certPEM, err := got.CertificatePEM()
	if err != nil {
		return joinLoginResponse{}, err
	}
	cert, err := joinconfig.ParseCertificate(certPEM)
	if err != nil {
		return joinLoginResponse{}, err
	}
	if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 || !strings.EqualFold(certSHA1(cert), certSHA1(resp.TLS.PeerCertificates[0])) {
		return joinLoginResponse{}, fmt.Errorf("登录响应证书与 TLS 对端证书不一致")
	}
	if got.Userid <= 0 || got.Token == "" || got.Logintoken == "" || got.ExpiresAt <= now.Add(loginSessionSafety).Unix() {
		return joinLoginResponse{}, fmt.Errorf("登录响应缺少有效令牌或到期时间")
	}
	return got, nil
}

func joinLoginError(status int) string {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errInvalidCredentials.Error()
	case http.StatusTooManyRequests:
		return "登录尝试过于频繁，请稍后重试"
	case http.StatusBadRequest:
		return "登录请求被网关拒绝"
	case http.StatusServiceUnavailable:
		return "网关登录或证书服务暂不可用"
	default:
		return fmt.Sprintf("登录接口返回 HTTP %d", status)
	}
}

func verifyJoinSession(cfg config, session launcherSession) error {
	return (&launchLocale{}).verify(cfg, session)
}

type launchLocale struct {
	language string
	region   string
	resolved string
}

func (p *launchLocale) verify(cfg config, session launcherSession) error {
	if strings.TrimSpace(session.Login) == "" || session.Token == "" || session.Logintoken == "" {
		return fmt.Errorf("登录缓存不完整")
	}
	client, err := newJoinGatewayHTTPClient(cfg, 6*time.Second)
	if err != nil {
		return err
	}
	form := url.Values{
		"login":      {strings.TrimSpace(session.Login)},
		"token":      {session.Token},
		"logintoken": {session.Logintoken},
	}
	if p.region != "" {
		form.Set("game_region", p.region)
	} else if p.language != "" {
		form.Set("game_locale", p.language)
	}
	endpoint := "https://" + net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)) + joinSessionPath
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "RF4Join/2")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errSessionRevoked
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("会话校验接口返回 HTTP %d", resp.StatusCode)
	}
	var body struct {
		Ok     *bool  `json:"ok"`
		Region string `json:"game_region"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body); err != nil {
		return fmt.Errorf("解析会话校验响应失败: %w", err)
	}
	if body.Ok == nil {
		return errors.New("会话校验响应缺少 ok 字段")
	}
	if !*body.Ok {
		return errSessionRevoked
	}
	switch body.Region {
	case "GL", "RU", "DE", "EN", "CN", "FR", "PL", "US", "JP", "KR", "ES", "IT", "ID":
		p.resolved = body.Region
	case "": // 旧网关或账号尚未选择语言，继续使用本次本地配置。
	default:
		return errors.New("无效的游戏区域")
	}
	return nil
}

func clearLoginSessionCache() {
	_ = os.Remove(loginCachePath())
}

func installLoginCertificate(cfg *config, certPEM []byte, hash string) error {
	cert, err := joinconfig.ParseCertificate(certPEM)
	if err != nil {
		return err
	}
	fileName := "login-cert-" + strings.ToLower(hash[:16]) + ".crt"
	path, err := writeRuntimeFileWithFallback(fileName, certPEM, filepath.Join(resolveSecretCacheDir(), fileName))
	if err != nil {
		return fmt.Errorf("保存服务器证书失败: %w", err)
	}
	cfg.Cert, cfg.certPEM, cfg.certFromLocal = path, certPEM, false
	if !certInStore(certSHA1(cert)) {
		if err := ensureCert(path); err != nil {
			return err
		}
	}
	return nil
}

func loginToGateway(cfg config, account, password string) (config, launcherSession, string, error) {
	resp, err := requestJoinLogin(cfg, account, password)
	if err != nil {
		return cfg, launcherSession{}, "", err
	}
	certPEM, err := resp.CertificatePEM()
	if err != nil {
		return cfg, launcherSession{}, "", err
	}
	if err := installLoginCertificate(&cfg, certPEM, resp.CertSHA256); err != nil {
		return cfg, launcherSession{}, "", fmt.Errorf("安装服务器证书失败: %w", err)
	}
	session := launcherSession{
		Version:    1,
		Server:     canonicalServer(cfg.Host, cfg.Port),
		Login:      strings.TrimSpace(account),
		Userid:     resp.Userid,
		Token:      resp.Token,
		Logintoken: resp.Logintoken,
		ExpiresAt:  resp.ExpiresAt,
		CertSHA256: strings.ToLower(resp.CertSHA256),
	}
	warning := ""
	if err := saveLoginSession(loginCachePath(), session); err != nil {
		warning = "登录成功，但令牌缓存保存失败，本次运行仍可使用: " + err.Error()
	}
	return cfg, session, warning, nil
}

// loginCachePath 是登录令牌缓存位置。
//
// 用 resolveSecretCacheDir（永不含 exe 目录）：可执行文件目录会被整体打包分发，
// 登录态写在那里等于把凭据随包送人。
func loginCachePath() string {
	return filepath.Join(resolveSecretCacheDir(), "login.bin")
}

func protectLoginData(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("待加密数据为空")
	}
	entropy := []byte("RF4Join/login-cache/v1")
	input := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	optionalEntropy := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var output windows.DataBlob
	if err := windows.CryptProtectData(&input, nil, &optionalEntropy, 0, nil, 0x1, &output); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	if output.Data == nil || output.Size == 0 {
		return nil, fmt.Errorf("DPAPI 返回空数据")
	}
	protected := append([]byte(nil), unsafe.Slice(output.Data, output.Size)...)
	runtime.KeepAlive(data)
	runtime.KeepAlive(entropy)
	return protected, nil
}

func unprotectLoginData(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("登录缓存为空")
	}
	entropy := []byte("RF4Join/login-cache/v1")
	input := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	optionalEntropy := windows.DataBlob{Size: uint32(len(entropy)), Data: &entropy[0]}
	var output windows.DataBlob
	if err := windows.CryptUnprotectData(&input, nil, &optionalEntropy, 0, nil, 0x1, &output); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	if output.Data == nil || output.Size == 0 {
		return nil, fmt.Errorf("DPAPI 返回空数据")
	}
	plain := append([]byte(nil), unsafe.Slice(output.Data, output.Size)...)
	runtime.KeepAlive(data)
	runtime.KeepAlive(entropy)
	return plain, nil
}

func saveLoginSession(path string, session launcherSession) error {
	data, err := json.Marshal(session)
	if err != nil {
		return err
	}
	protected, err := protectLoginData(data)
	if err != nil {
		return fmt.Errorf("加密登录缓存失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, protected, 0o600)
}

func loadLoginSession(path string) (launcherSession, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return launcherSession{}, err
	}
	if len(data) > 64<<10 {
		return launcherSession{}, fmt.Errorf("登录缓存超出大小限制")
	}
	plain, err := unprotectLoginData(data)
	if err != nil {
		return launcherSession{}, fmt.Errorf("解密登录缓存失败（可能已更换 Windows 用户）: %w", err)
	}
	var session launcherSession
	if err := json.Unmarshal(plain, &session); err != nil {
		return launcherSession{}, fmt.Errorf("解析登录缓存失败: %w", err)
	}
	return session, nil
}

func certificatePEM(cfg config) ([]byte, error) {
	if len(cfg.certPEM) > 0 {
		return cfg.certPEM, nil
	}
	return os.ReadFile(cfg.Cert)
}

func sessionMatches(session launcherSession, cfg config, account string, now time.Time) error {
	if session.Version != 1 || session.Token == "" || session.Logintoken == "" || session.Userid <= 0 {
		return fmt.Errorf("登录缓存不完整")
	}
	if !strings.EqualFold(session.Server, canonicalServer(cfg.Host, cfg.Port)) {
		return fmt.Errorf("登录缓存属于其他服务器")
	}
	if !strings.EqualFold(strings.TrimSpace(session.Login), strings.TrimSpace(account)) {
		return fmt.Errorf("登录缓存属于其他账号")
	}
	if session.ExpiresAt <= now.Add(loginSessionSafety).Unix() {
		return fmt.Errorf("登录令牌已过期，请重新登录")
	}
	certPEM, err := certificatePEM(cfg)
	if err != nil {
		return fmt.Errorf("无法读取缓存证书: %w", err)
	}
	sum := sha256.Sum256(certPEM)
	if !strings.EqualFold(session.CertSHA256, hex.EncodeToString(sum[:])) {
		return fmt.Errorf("服务器证书已变化，请重新登录")
	}
	return nil
}

// loadCachedLoginSession 只接受绑定当前服务器、账号、证书且未过期的缓存。
// 当前运行时证书已轮换时，允许回退到上次登录时保存的证书文件。
func loadCachedLoginSession(cfg config, account string, now time.Time) (launcherSession, config, error) {
	session, err := loadLoginSession(loginCachePath())
	if err != nil {
		return launcherSession{}, cfg, err
	}
	if err := sessionMatches(session, cfg, account, now); err == nil {
		return session, cfg, nil
	} else if len(session.CertSHA256) != sha256.Size*2 {
		return launcherSession{}, cfg, err
	}
	if _, err := hex.DecodeString(session.CertSHA256); err != nil {
		return launcherSession{}, cfg, fmt.Errorf("登录缓存证书指纹无效")
	}
	path := filepath.Join(resolveSecretCacheDir(), "login-cert-"+strings.ToLower(session.CertSHA256[:16])+".crt")
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return launcherSession{}, cfg, err
	}
	if _, parseErr := joinconfig.ParseCertificate(data); parseErr != nil {
		return launcherSession{}, cfg, fmt.Errorf("登录缓存证书不可用: %w", parseErr)
	}
	cachedCfg := cfg
	cachedCfg.Cert, cachedCfg.certPEM, cachedCfg.certFromLocal = path, data, false
	if err := sessionMatches(session, cachedCfg, account, now); err != nil {
		return launcherSession{}, cfg, err
	}
	return session, cachedCfg, nil
}

func gameSessionPath(region, appData string) string {
	folder := "RussianFishing4Steam"
	if strings.EqualFold(strings.TrimSpace(region), "CN") {
		folder = "RussianFishing4CN"
	}
	return filepath.Join(appData, "RussianFishingLLC", folder, "Session.dat")
}

func clearFileReadOnly(path string) {
	if p, err := windows.UTF16PtrFromString(path); err == nil {
		if attrs, err := windows.GetFileAttributes(p); err == nil {
			mask := uint32(windows.FILE_ATTRIBUTE_READONLY | windows.FILE_ATTRIBUTE_HIDDEN | windows.FILE_ATTRIBUTE_SYSTEM)
			if attrs&mask != 0 {
				_ = windows.SetFileAttributes(p, attrs&^mask)
			}
		}
	}
	_ = os.Chmod(path, 0o644)
}

func isAllowedSessionTarget(path string) bool {
	clean := filepath.Clean(path)
	if !strings.EqualFold(filepath.Base(clean), "Session.dat") {
		return false
	}
	parent := filepath.Dir(clean)
	grandparent := filepath.Base(filepath.Dir(parent))
	return strings.EqualFold(grandparent, "RussianFishingLLC")
}

func applyGameSessionFile(dst, src string) error {
	defer func() { _ = os.Remove(src) }()
	if !isAllowedSessionTarget(dst) {
		return fmt.Errorf("拒绝写入非游戏会话路径: %s", dst)
	}
	payload, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("读取临时会话文件失败: %w", err)
	}
	clearFileReadOnly(dst)
	if err := writeRuntimeFile(dst, payload); err != nil {
		return fmt.Errorf("写入游戏 Session.dat 失败: %w", err)
	}
	return nil
}

func writeGameSession(region string, session launcherSession, now time.Time) error {
	if session.Login == "" || session.Logintoken == "" || session.ExpiresAt <= now.Unix() {
		return fmt.Errorf("登录令牌已过期或为空，请重新登录")
	}
	appData := os.Getenv("APPDATA")
	if strings.TrimSpace(appData) == "" {
		return fmt.Errorf("无法确定 APPDATA，不能写入游戏登录会话")
	}
	path := gameSessionPath(region, appData)
	fields := map[string]json.RawMessage{}
	hadBOM := false
	var existingRaw []byte
	if data, err := os.ReadFile(path); err == nil {
		if len(data) > 1<<20 {
			return fmt.Errorf("游戏 Session.dat 超出大小限制")
		}
		existingRaw = data
		// 游戏可能写出带 UTF-8 BOM 的 Session.dat；Go JSON 解码器不接受 BOM。
		// 解析前去掉，写回时保留原有编码前缀，避免改变客户端期望的文件格式。
		hadBOM = bytes.HasPrefix(data, []byte("\xef\xbb\xbf"))
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		if err := json.Unmarshal(data, &fields); err != nil {
			return fmt.Errorf("游戏 Session.dat 格式损坏: %w", err)
		}
		if fields == nil {
			fields = map[string]json.RawMessage{}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("读取游戏 Session.dat 失败: %w", err)
	}
	set := func(key string, value any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		fields[key] = data
		return nil
	}
	if _, ok := fields["version"]; !ok {
		if err := set("version", clientVersionBase); err != nil {
			return err
		}
	}
	for key, value := range map[string]any{
		"login":           session.Login,
		"login_token":     session.Logintoken,
		"token_timestamp": session.ExpiresAt,
	} {
		if err := set(key, value); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return err
	}
	if hadBOM {
		data = append([]byte("\xef\xbb\xbf"), data...)
	}
	payload := append(data, '\n')
	if len(existingRaw) > 0 && bytes.Equal(existingRaw, payload) {
		return nil
	}
	clearFileReadOnly(path)
	if err := writeRuntimeFile(path, payload); err == nil {
		return nil
	} else if (errors.Is(err, os.ErrPermission) || errors.Is(err, windows.ERROR_ACCESS_DENIED)) &&
		!windows.GetCurrentProcessToken().IsElevated() {
		staging, stageErr := writeRuntimeFileWithFallback(
			fmt.Sprintf("session-staging-%d.dat", os.Getpid()), payload, "")
		if stageErr == nil {
			if elevErr := runElevatedArgs(fmt.Sprintf(`--apply-session "%s" "%s"`, path, staging)); elevErr == nil {
				for i := 0; i < 150; i++ {
					if _, statErr := os.Stat(staging); os.IsNotExist(statErr) {
						if disk, rErr := os.ReadFile(path); rErr == nil && bytes.Equal(disk, payload) {
							return nil
						}
						return fmt.Errorf("管理员写入游戏 Session.dat 未成功（权限被拒绝或被安全软件拦截）")
					}
					time.Sleep(100 * time.Millisecond)
				}
				_ = os.Remove(staging)
				return fmt.Errorf("等待管理员写入游戏 Session.dat 超时（权限被拒绝，可能被安全软件/受控文件夹访问拦截）")
			} else {
				_ = os.Remove(staging)
				return fmt.Errorf("写入游戏 Session.dat 失败（权限被拒绝，可能被设为只读、管理员权限锁定或被安全软件/受控文件夹访问拦截；提权写入也失败: %v）: %w", elevErr, err)
			}
		}
		return fmt.Errorf("写入游戏 Session.dat 失败（权限被拒绝，可能被设为只读、管理员权限锁定或被安全软件/受控文件夹访问拦截）: %w", err)
	} else {
		return fmt.Errorf("写入游戏 Session.dat 失败: %w", err)
	}
}
