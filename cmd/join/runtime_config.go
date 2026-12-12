//go:build windows

package main

// 运行时配置解析：命令行/环境变量覆盖远程签名配置，远程失败依次回退
// 已验证缓存和内置值。远程 TLS 证书不参与首次信任，完整性由 Ed25519
// 签名保证；签名验证通过前不写缓存、不安装证书。

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OpenFisherCommunity/OFCL/internal/joinconfig"
	"github.com/OpenFisherCommunity/OFCL/internal/joini18n"
)

const (
	sourceCLI     = "cli"
	sourceEnv     = "env"
	sourceUI      = "ui"
	sourceRemote  = "remote"
	sourceCache   = "cache"
	sourceLocal   = "local"
	sourceBuiltin = "builtin"
)

type runtimeOverrides struct {
	Server    string
	ConfigURL string
	ConfigKey string
	Region    string
	Cert      string
	Language  string
}

type configSources struct {
	Host, Port, Region, Cert string
	Bootstrap, Key           string
	RemoteURL, KeyID         string
	Warning                  string
}

type runtimeConfig struct {
	Config  config
	Path    string
	Sources configSources
}

type runtimeResolver struct {
	exeDir     string
	cacheDir   string
	client     *http.Client
	certReader func(string) (*x509.Certificate, error)
}

type runtimeCacheCache struct {
	mu         sync.Mutex
	key        string
	selected   string
	primary    string
	primaryErr error
	writable   bool
}

var procRuntimeCache runtimeCacheCache

func checkDirWritable(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("缓存目录为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".rf4-write-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

func runtimeCacheCandidates(exe, userCache, tempDir string) []string {
	var raw []string
	if uc := strings.TrimSpace(userCache); uc != "" {
		raw = append(raw,
			filepath.Join(uc, "rf4-join"),
			filepath.Join(uc, "rf4-join-user"),
		)
	}
	if td := strings.TrimSpace(tempDir); td != "" {
		raw = append(raw, filepath.Join(td, "rf4-join"))
	}
	if ed := strings.TrimSpace(exe); ed != "" {
		raw = append(raw, filepath.Join(ed, ".rf4-join"))
	}
	return dedupePaths(raw)
}

// secretCacheCandidates 是**登录凭据**（token、证书、join.json）的落点候选。
//
// 刻意不包含 exe/.rf4-join：可执行文件所在目录会被整体打包分发，一旦把
// login.bin 写在那里，收到分包的人运行后就会免密登进打包者的账号——这正是
// 「本地跑完打个联机包，别人登录乱登」的成因。凭据只能待在本机用户目录。
func secretCacheCandidates(userCache, tempDir string) []string {
	var raw []string
	if uc := strings.TrimSpace(userCache); uc != "" {
		raw = append(raw,
			filepath.Join(uc, "rf4-join"),
			filepath.Join(uc, "rf4-join-user"),
		)
	}
	if td := strings.TrimSpace(tempDir); td != "" {
		raw = append(raw, filepath.Join(td, "rf4-join"))
	}
	return dedupePaths(raw)
}

func dedupePaths(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		clean := filepath.Clean(p)
		k := strings.ToLower(clean)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, clean)
	}
	return out
}

// resolveSecretCacheDir 选出登录凭据（token/证书/join.json）的落点。
//
// 与 runtimeCacheDir 的区别只有一条，但很关键：**永不含 exe 目录**。
// 打包分发时 exe 目录会整体被复制，凭据落在那里就会把打包者的登录态送给别人。
// 全部候选都不可写时返回空串，调用方应按「没有可用凭据目录」处理（不落盘），
// 也不能退回到 exe 目录。
func resolveSecretCacheDir() string {
	userCache, _ := os.UserCacheDir()
	tempDir := os.TempDir()

	secretCacheMu.Lock()
	defer secretCacheMu.Unlock()
	key := userCache + "\x00" + tempDir
	if secretCacheState.key == key {
		return secretCacheState.selected
	}
	selected := ""
	for _, cand := range secretCacheCandidates(userCache, tempDir) {
		if err := checkDirWritable(cand); err == nil {
			selected = cand
			break
		}
	}
	secretCacheState.key = key
	secretCacheState.selected = selected
	return selected
}

var (
	secretCacheMu    sync.Mutex
	secretCacheState struct {
		key      string
		selected string
	}
)

func selectWritableCacheDir(exe, userCache, tempDir string) (selected, primary string, primaryErr error, writable bool) {
	candidates := runtimeCacheCandidates(exe, userCache, tempDir)
	if len(candidates) == 0 {
		return "", "", errors.New("没有可用的缓存目录"), false
	}
	primary = candidates[0]
	for i, cand := range candidates {
		err := checkDirWritable(cand)
		if i == 0 {
			primaryErr = err
		}
		if err == nil {
			return cand, primary, primaryErr, true
		}
	}
	return primary, primary, primaryErr, false
}

func resolveRuntimeCacheInfo() (selected, primary string, primaryErr error, writable bool) {
	exe := exeDir()
	userCache, _ := os.UserCacheDir()
	tempDir := os.TempDir()
	key := exe + "\x00" + userCache + "\x00" + tempDir

	procRuntimeCache.mu.Lock()
	defer procRuntimeCache.mu.Unlock()
	if procRuntimeCache.key == key && procRuntimeCache.writable {
		return procRuntimeCache.selected, procRuntimeCache.primary, procRuntimeCache.primaryErr, procRuntimeCache.writable
	}
	selected, primary, primaryErr, writable = selectWritableCacheDir(exe, userCache, tempDir)
	procRuntimeCache.key = key
	procRuntimeCache.selected = selected
	procRuntimeCache.primary = primary
	procRuntimeCache.primaryErr = primaryErr
	procRuntimeCache.writable = writable
	return selected, primary, primaryErr, writable
}

func newRuntimeResolver() runtimeResolver {
	return runtimeResolver{exeDir: exeDir(), cacheDir: runtimeCacheDir()}
}

func runtimeCacheDir() string {
	selected, _, _, _ := resolveRuntimeCacheInfo()
	return selected
}

// parseRuntimeOverrides 只识别本启动器新增参数，未知参数沿用旧行为忽略。
func parseRuntimeOverrides(args []string) (runtimeOverrides, error) {
	var out runtimeOverrides
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(args[i], "=")
		var target *string
		switch name {
		case "--server":
			target = &out.Server
		case "--config-url":
			target = &out.ConfigURL
		case "--config-key":
			target = &out.ConfigKey
		case "--region":
			target = &out.Region
		case "--cert":
			target = &out.Cert
		case "--lang":
			target = &out.Language
		default:
			continue
		}
		if !inline {
			if i+1 >= len(args) {
				return out, fmt.Errorf("参数 %s 缺少值", name)
			}
			i++
			value = args[i]
		}
		*target = strings.TrimSpace(value)
	}
	return out, nil
}

func runtimeOverridesFromEnv() runtimeOverrides {
	return runtimeOverrides{
		Server:    strings.TrimSpace(os.Getenv("RF4_JOIN_SERVER")),
		ConfigURL: strings.TrimSpace(os.Getenv("RF4_JOIN_CONFIG_URL")),
		ConfigKey: strings.TrimSpace(os.Getenv("RF4_JOIN_CONFIG_KEY")),
		Region:    strings.TrimSpace(os.Getenv("RF4_JOIN_REGION")),
		Cert:      strings.TrimSpace(os.Getenv("RF4_JOIN_CERT")),
		Language:  joinLanguageFromEnv(),
	}
}

func firstOverride(cli, env string) (string, string) {
	if cli != "" {
		return cli, sourceCLI
	}
	if env != "" {
		return env, sourceEnv
	}
	return "", ""
}

func parseServerOverride(text string) (string, int, error) {
	host, portText, err := net.SplitHostPort(strings.TrimSpace(text))
	if err != nil {
		return "", 0, fmt.Errorf("服务器覆盖值应为 host:port: %w", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 || strings.TrimSpace(host) == "" {
		return "", 0, fmt.Errorf("服务器覆盖值无效: %q", text)
	}
	return strings.TrimSpace(host), port, nil
}

func defaultJoinConfigURL(host string, port int) string {
	return (&url.URL{
		Scheme: "https",
		Host:   net.JoinHostPort(host, strconv.Itoa(port)),
		Path:   joinconfig.EndpointPath,
	}).String()
}

func validateJoinConfigURL(text string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(text))
	if err != nil {
		return nil, fmt.Errorf("远程配置 URL 无效: %w", err)
	}
	if u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("远程配置只允许无重定向的 HTTPS 绝对地址")
	}
	return u, nil
}

func (r runtimeResolver) cachePaths(configURL, publicKey string) (envelopePath, certPath string) {
	sum := sha256.Sum256([]byte(configURL + "\n" + publicKey))
	name := "join-" + hex.EncodeToString(sum[:16])
	return filepath.Join(r.cacheDir, name+".json"), filepath.Join(r.cacheDir, name+".crt")
}

func (r runtimeResolver) fetch(configURL string) ([]byte, error) {
	u, err := validateJoinConfigURL(configURL)
	if err != nil {
		return nil, err
	}
	if err := validateLocalOrLANHost(u.Hostname()); err != nil {
		return nil, err
	}
	ip, err := resolveHostIP(u.Hostname())
	if err != nil {
		return nil, err
	}
	if err := validateLocalOrLANResolvedIP(u.Hostname(), ip); err != nil {
		return nil, err
	}
	client := r.client
	if client == nil {
		transport := &http.Transport{
			Proxy:                 nil,
			DialContext:           (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			TLSHandshakeTimeout:   3 * time.Second,
			ResponseHeaderTimeout: 3 * time.Second,
			DisableKeepAlives:     true,
			TLSClientConfig: &tls.Config{
				MinVersion:         tls.VersionTLS12,
				InsecureSkipVerify: true, // 首次无信任证书；响应必须通过预置 Ed25519 公钥验签。
			},
		}
		client = &http.Client{
			Transport: transport,
			Timeout:   4 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "RF4Join/1")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("远程配置 HTTP 状态 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 1<<20 {
		return nil, errors.New("远程配置超出 1 MiB 限制")
	}
	return data, nil
}

func writeRuntimeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err == nil {
		return nil
	} else {
		_ = os.Chmod(path, 0o644)
		if err2 := os.WriteFile(path, data, 0o644); err2 == nil {
			return nil
		}
		tmp, tmpErr := os.CreateTemp(dir, ".rf4-tmp-*")
		if tmpErr != nil {
			return err
		}
		tmpName := tmp.Name()
		_, wErr := tmp.Write(data)
		cErr := tmp.Close()
		if wErr != nil || cErr != nil {
			_ = os.Remove(tmpName)
			return err
		}
		_ = os.Remove(path)
		if rErr := os.Rename(tmpName, path); rErr != nil {
			_ = os.Remove(tmpName)
			return err
		}
		return nil
	}
}

func writeRuntimeFileWithFallback(fileName string, data []byte, preferredPath string) (string, error) {
	userCache, _ := os.UserCacheDir()
	var paths []string
	if strings.TrimSpace(preferredPath) != "" {
		paths = append(paths, preferredPath)
	}
	for _, dir := range runtimeCacheCandidates(exeDir(), userCache, os.TempDir()) {
		paths = append(paths, filepath.Join(dir, fileName))
	}
	seen := make(map[string]struct{}, len(paths))
	var lastErr error
	for _, p := range paths {
		clean := filepath.Clean(p)
		key := strings.ToLower(clean)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		if existing, err := os.ReadFile(clean); err == nil && bytes.Equal(existing, data) {
			return clean, nil
		}
		if err := writeRuntimeFile(clean, data); err == nil {
			return clean, nil
		} else {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的写入路径")
	}
	return "", lastErr
}

func (r runtimeResolver) applySignedConfig(cfg *config, sources *configSources, data []byte, publicKey ed25519.PublicKey, source string) error {
	remote, err := joinconfig.Open(data, publicKey)
	if err != nil {
		return err
	}
	certPEM, err := remote.CertificatePEM()
	if err != nil {
		return err
	}
	sources.KeyID = joinconfig.KeyID(publicKey)
	cfg.Host, cfg.Port, cfg.Region = remote.Host, remote.Port, remote.Region
	cfg.certPEM = certPEM
	cfg.certFromLocal, cfg.regionFromLocal = false, false
	sources.Host, sources.Port, sources.Region, sources.Cert = source, source, source, source
	return nil
}

func (r runtimeResolver) persistSignedConfig(data, certPEM []byte, publicKey ed25519.PublicKey, configURL string, cfg *config) error {
	envelopePath, certPath := r.cachePaths(configURL, joinconfig.EncodePublicKey(publicKey))
	cfg.Cert, cfg.certFromLocal = certPath, false
	if err := writeRuntimeFile(certPath, certPEM); err != nil {
		return fmt.Errorf("写入动态证书失败: %w", err)
	}
	if err := writeRuntimeFile(envelopePath, data); err != nil {
		return fmt.Errorf("写入配置缓存失败: %w", err)
	}
	cfg.Cert = certPath
	return nil
}

func (r runtimeResolver) readCert(path string) (*x509.Certificate, error) {
	if r.certReader != nil {
		return r.certReader(path)
	}
	return readCertificate(path)
}

func (r runtimeResolver) fallbackCert(cfg *config, sources *configSources, persist bool) {
	// 远程/缓存证书已在内存中验证，不能再被本地静态证书覆盖。
	if len(cfg.certPEM) > 0 {
		return
	}
	// 启动器优先使用本地/旧包已有证书；不存在时再还原内置副本。
	if _, err := r.readCert(cfg.Cert); err == nil {
		return
	}
	var data []byte
	if strings.TrimSpace(packagedCertB64) != "" {
		if decoded, err := decodePackagedCert(); err == nil {
			data = decoded
		}
	}
	if len(data) == 0 {
		for _, candidate := range []string{
			filepath.Join(r.exeDir, "server.crt"),
			filepath.Join(r.exeDir, "certs", "server.crt"),
			filepath.Join(r.exeDir, "..", "certs", "server.crt"),
		} {
			if b, err := os.ReadFile(candidate); err == nil {
				if _, err := joinconfig.ParseCertificate(b); err == nil {
					data = b
					cfg.Cert = candidate
					break
				}
			}
		}
	}
	if len(data) == 0 {
		return
	}
	path := filepath.Join(r.cacheDir, "builtin.crt")
	if persist {
		if err := writeRuntimeFile(path, data); err != nil {
			sources.Warning = appendWarning(sources.Warning, "内置证书写入缓存失败: "+err.Error())
			return
		}
	}
	cfg.Cert, cfg.certPEM = path, data
	cfg.certFromLocal = false
	sources.Cert = sourceBuiltin
}

func appendWarning(current, extra string) string {
	if current == "" {
		return extra
	}
	return current + "；" + extra
}

func decodePackagedCert() ([]byte, error) {
	if strings.TrimSpace(packagedCertB64) == "" {
		return nil, errors.New("安装包未内置证书")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(packagedCertB64))
	if err != nil {
		return nil, err
	}
	if _, err := joinconfig.ParseCertificate(data); err != nil {
		return nil, err
	}
	return data, nil
}

func (r runtimeResolver) resolve(local config, cli runtimeOverrides, persist bool) (runtimeConfig, error) {
	return r.resolveWith(local, cli, persist, true, true)
}

// resolveLocal 不访问网络，但允许读取本地/内置证书，供离线解析与测试使用。
func (r runtimeResolver) resolveLocal(local config, cli runtimeOverrides) (runtimeConfig, error) {
	return r.resolveWith(local, cli, false, false, true)
}

// resolvePreview 只做字符串与内存校验，不访问网络、证书文件或配置缓存。
// 窗口必须先以该结果出现，所有磁盘 I/O 随后在后台初始化任务中执行。
func (r runtimeResolver) resolvePreview(local config, cli runtimeOverrides) (runtimeConfig, error) {
	return r.resolveWith(local, cli, false, false, false)
}

func (r runtimeResolver) resolveWith(local config, cli runtimeOverrides, persist, allowRemote, allowCertIO bool) (runtimeConfig, error) {
	env := runtimeOverridesFromEnv()
	cfg := local
	sources := configSources{Host: sourceBuiltin, Port: sourceBuiltin, Region: sourceBuiltin, Cert: sourceBuiltin}
	if local.regionFromLocal {
		sources.Region = sourceLocal
	}
	if local.certFromLocal {
		sources.Cert = sourceLocal
	}

	server, serverSource := firstOverride(cli.Server, env.Server)
	if server == "" && strings.TrimSpace(local.Server) != "" {
		server, serverSource = strings.TrimSpace(local.Server), sourceUI
	}
	serverHost, serverPort := "", 0
	if server != "" {
		var err error
		serverHost, serverPort, err = parseServerOverride(server)
		if err != nil {
			return runtimeConfig{}, err
		}
		cfg.Host, cfg.Port = serverHost, serverPort
		sources.Host, sources.Port = serverSource, serverSource
	}
	region, regionSource := firstOverride(cli.Region, env.Region)
	if region != "" {
		region = strings.ToUpper(region)
		if len(region) != 2 {
			return runtimeConfig{}, fmt.Errorf("区域覆盖值无效: %q", region)
		}
		cfg.Region = region
		cfg.regionFromLocal = false
		sources.Region = regionSource
	}
	explicitLang, langSource := firstOverride(cli.Language, env.Language)
	if explicitLang == "" && strings.TrimSpace(local.Language) != "" {
		explicitLang, langSource = strings.TrimSpace(local.Language), sourceUI
	}
	chosenLang := joini18n.Normalize(explicitLang)
	if region == "" && chosenLang != "" {
		cfg.Region = gameRegionFromLocaleTag(chosenLang)
		cfg.regionFromLocal = false
		sources.Region = langSource
	}
	certOverride, certSource := firstOverride(cli.Cert, env.Cert)
	if certOverride != "" {
		cfg.Cert = certOverride
		if !filepath.IsAbs(cfg.Cert) {
			cfg.Cert = filepath.Join(r.exeDir, cfg.Cert)
		}
		cfg.certPEM = nil
		cfg.certFromLocal = false
		sources.Cert = certSource
	}

	explicitURL, urlSource := firstOverride(cli.ConfigURL, env.ConfigURL)
	configURL := explicitURL
	if configURL == "" {
		switch {
		case server != "":
			configURL = defaultJoinConfigURL(cfg.Host, cfg.Port)
			sources.Bootstrap = serverSource + "-derived"
		case local.configURLFromLocal:
			configURL = local.ConfigURL
			sources.Bootstrap = sourceLocal
		case strings.TrimSpace(packagedConfigURL) != "":
			configURL = packagedConfigURL
			sources.Bootstrap = sourceBuiltin
		default:
			configURL = defaultJoinConfigURL(cfg.Host, cfg.Port)
			sources.Bootstrap = sourceBuiltin + "-derived"
		}
	} else {
		sources.Bootstrap = urlSource
	}

	configKey, keySource := firstOverride(cli.ConfigKey, env.ConfigKey)
	if configKey == "" {
		if local.configKeyFromLocal {
			configKey, keySource = local.ConfigKey, sourceLocal
		} else {
			configKey, keySource = packagedJoinPublicKey, sourceBuiltin
		}
	}
	sources.Key = keySource
	sources.RemoteURL = configURL

	if strings.TrimSpace(configKey) == "" {
		sources.Warning = appendWarning(sources.Warning, "未配置远程配置签名公钥，已跳过远程获取")
	} else {
		publicKey, err := joinconfig.DecodePublicKey(configKey)
		if err != nil {
			sources.Warning = appendWarning(sources.Warning, "远程配置公钥无效: "+err.Error())
		} else {
			sources.KeyID = joinconfig.KeyID(publicKey)
		}
		if err == nil {
			if _, err := validateJoinConfigURL(configURL); err != nil {
				sources.Warning = appendWarning(sources.Warning, err.Error())
			} else if allowRemote {
				remoteApplied := false
				data, fetchErr := r.fetch(configURL)
				if fetchErr == nil {
					candidate := cfg
					candidateSources := sources
					if err := r.applySignedConfig(&candidate, &candidateSources, data, publicKey, sourceRemote); err == nil {
						if persist {
							if err := r.persistSignedConfig(data, candidate.certPEM, publicKey, configURL, &candidate); err != nil {
								candidateSources.Warning = appendWarning(candidateSources.Warning, "远程配置验证通过但缓存失败: "+err.Error())
							}
						}
						// 缓存写入失败只影响离线回退，不应否定已经验签成功的远程配置。
						cfg, sources = candidate, candidateSources
						remoteApplied = true
					} else {
						sources.Warning = appendWarning(sources.Warning, "远程配置验证失败: "+err.Error())
					}
				} else {
					sources.Warning = appendWarning(sources.Warning, "远程配置获取失败: "+fetchErr.Error())
				}

				if !remoteApplied {
					envelopePath, _ := r.cachePaths(configURL, joinconfig.EncodePublicKey(publicKey))
					if cached, err := os.ReadFile(envelopePath); err == nil {
						candidate := cfg
						candidateSources := sources
						if err := r.applySignedConfig(&candidate, &candidateSources, cached, publicKey, sourceCache); err == nil {
							if persist {
								if err := r.persistSignedConfig(cached, candidate.certPEM, publicKey, configURL, &candidate); err != nil {
									candidateSources.Warning = appendWarning(candidateSources.Warning, "配置缓存证书恢复失败: "+err.Error())
								}
							}
							cfg, sources = candidate, candidateSources
						} else {
							sources.Warning = appendWarning(sources.Warning, "配置缓存验证失败: "+err.Error())
						}
					}
				}
			}
		}
	}

	if certOverride == "" && allowCertIO {
		r.fallbackCert(&cfg, &sources, persist)
	}
	// 远程/缓存只提供默认值；最后重新应用高优先级覆盖，避免缓存覆盖命令行或环境变量。
	if server != "" {
		cfg.Host, cfg.Port = serverHost, serverPort
		sources.Host, sources.Port = serverSource, serverSource
	}
	if region != "" {
		cfg.Region = region
		cfg.regionFromLocal = false
		sources.Region = regionSource
	} else if chosenLang != "" {
		cfg.Region = gameRegionFromLocaleTag(chosenLang)
		cfg.regionFromLocal = false
		sources.Region = langSource
	}
	if certOverride != "" {
		cfg.Cert = certOverride
		if !filepath.IsAbs(cfg.Cert) {
			cfg.Cert = filepath.Join(r.exeDir, cfg.Cert)
		}
		cfg.certPEM = nil
		cfg.certFromLocal = false
		sources.Cert = certSource
	}
	return runtimeConfig{Config: cfg, Path: configPathFor(r.exeDir, r.cacheDir), Sources: sources}, nil
}

func configPathFor(exe, cacheDir string) string {
	local := filepath.Join(exe, "join.json")
	if _, err := os.Stat(local); err == nil {
		return local
	}
	if strings.TrimSpace(cacheDir) != "" {
		return filepath.Join(cacheDir, "join.json")
	}
	return local
}

func logRuntimeConfig(resolved runtimeConfig) {
	s := resolved.Sources
	cfg := resolved.Config
	logf("运行时配置来源: host=%s/%s port=%d/%s region=%s/%s cert=%s/%s",
		cfg.Host, s.Host, cfg.Port, s.Port, cfg.Region, s.Region, cfg.Cert, s.Cert)
	logf("运行时配置引导: source=%s key_source=%s url=%s key_id=%s", s.Bootstrap, s.Key, s.RemoteURL, s.KeyID)
	if s.Warning != "" {
		logf("运行时配置回退: %s", s.Warning)
	}
}

// materializeRuntimeCertificate 确保已验签的内存证书有可供 certutil/代理读取的文件。
// 只写启动器缓存，不覆盖玩家在 join.json 中指定的本地证书。
func materializeRuntimeCertificate(cfg *config) error {
	if len(cfg.certPEM) == 0 {
		return nil
	}
	cacheDir := runtimeCacheDir()
	sum := sha256.Sum256(cfg.certPEM)
	fileName := "join-active-" + hex.EncodeToString(sum[:16]) + ".crt"
	preferred := filepath.Join(cacheDir, fileName)
	if cfg.Cert != "" && pathWithinDir(cacheDir, cfg.Cert) {
		preferred = cfg.Cert
	}
	written, err := writeRuntimeFileWithFallback(fileName, cfg.certPEM, preferred)
	if err != nil {
		return fmt.Errorf("写入运行时证书失败: %w", err)
	}
	cfg.Cert = written
	return nil
}

func pathWithinDir(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

func configCertificate(cfg config) (*x509.Certificate, error) {
	data := cfg.certPEM
	if len(data) == 0 {
		var err error
		data, err = os.ReadFile(cfg.Cert)
		if err != nil {
			return nil, err
		}
	}
	return joinconfig.ParseCertificate(data)
}
