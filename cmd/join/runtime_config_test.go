//go:build windows

package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OpenFisherCommunity/OFCL/internal/joinconfig"
)

func clearRuntimeEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"RF4_JOIN_SERVER",
		"RF4_JOIN_CONFIG_URL",
		"RF4_JOIN_CONFIG_KEY",
		"RF4_JOIN_REGION",
		"RF4_JOIN_CERT",
		"RF4_JOIN_LANG",
		"RF4_LANG",
	} {
		t.Setenv(key, "")
	}
}

func setPackagedConfigForTest(t *testing.T, host string, port int, region string) {
	t.Helper()
	oldHost, oldPort, oldRegion := packagedHost, packagedPort, packagedRegion
	oldCert, oldURL, oldKey := packagedCertB64, packagedConfigURL, packagedJoinPublicKey
	t.Cleanup(func() {
		packagedHost, packagedPort, packagedRegion = oldHost, oldPort, oldRegion
		packagedCertB64, packagedConfigURL, packagedJoinPublicKey = oldCert, oldURL, oldKey
	})
	packagedHost, packagedPort, packagedRegion = host, strconv.Itoa(port), region
	packagedCertB64, packagedConfigURL, packagedJoinPublicKey = "", "", ""
}

func newSignedJoinServer(t *testing.T, host string, port int, region string) (*httptest.Server, ed25519.PrivateKey, []byte, []byte) {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var envelope []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != joinconfig.EndpointPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(envelope)
	}))
	t.Cleanup(server.Close)
	certDER := server.TLS.Certificates[0].Certificate[0]
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	cfg, err := joinconfig.NewConfig(host, port, region, "RF4_TEST", certPEM, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	envelope, err = joinconfig.Seal(cfg, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	return server, privateKey, certPEM, envelope
}

func TestRuntimeResolverRemotePrecedenceAndCacheFallback(t *testing.T) {
	clearRuntimeEnv(t)
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	server, privateKey, certPEM, _ := newSignedJoinServer(t, "192.0.2.10", 8443, "US")
	publicKey := joinconfig.EncodePublicKey(privateKey.Public().(ed25519.PublicKey))
	configURL := server.URL + joinconfig.EndpointPath
	exe := t.TempDir()
	resolver := runtimeResolver{exeDir: exe, cacheDir: t.TempDir(), client: server.Client()}
	local := packagedDefaults()
	local.Cert = filepath.Join(exe, "server.crt")
	local.Region, local.localRegion, local.regionFromLocal = "EU", "EU", true
	cli := runtimeOverrides{ConfigURL: configURL, ConfigKey: publicKey}

	resolved, err := resolver.resolve(local, cli, true)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Config.Host != "192.0.2.10" || resolved.Config.Port != 8443 || resolved.Config.Region != "US" {
		t.Fatalf("远程配置未覆盖本地/内置值: %+v", resolved.Config)
	}
	if resolved.Sources.Host != sourceRemote || resolved.Sources.Cert != sourceRemote || resolved.Sources.KeyID == "" {
		t.Fatalf("远程来源记录不完整: %+v", resolved.Sources)
	}
	if !bytes.Equal(resolved.Config.certPEM, certPEM) {
		t.Fatal("运行时证书与签名配置不一致")
	}
	if _, err := configCertificate(resolved.Config); err != nil {
		t.Fatalf("已验证内存证书不可用: %v", err)
	}
	envelopePath, certPath := resolver.cachePaths(configURL, publicKey)
	if _, err := os.Stat(envelopePath); err != nil {
		t.Fatalf("签名配置未缓存: %v", err)
	}
	if _, err := os.Stat(certPath); err != nil {
		t.Fatalf("动态证书未缓存: %v", err)
	}

	offline := runtimeResolver{
		exeDir:   exe,
		cacheDir: resolver.cacheDir,
		client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("offline")
		})},
	}
	cached, err := offline.resolve(local, cli, false)
	if err != nil {
		t.Fatal(err)
	}
	if cached.Config.Host != "192.0.2.10" || cached.Sources.Host != sourceCache {
		t.Fatalf("离线时未使用已验证缓存: config=%+v sources=%+v", cached.Config, cached.Sources)
	}
	if !bytes.Equal(cached.Config.certPEM, certPEM) {
		t.Fatal("缓存回退丢失证书")
	}

	if err := os.WriteFile(envelopePath, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	fallback, err := offline.resolve(local, cli, false)
	if err != nil {
		t.Fatal(err)
	}
	if fallback.Config.Host != "127.0.0.1" || fallback.Sources.Host != sourceBuiltin {
		t.Fatalf("损坏缓存应回退内置值: config=%+v sources=%+v", fallback.Config, fallback.Sources)
	}
	if !strings.Contains(fallback.Sources.Warning, "配置缓存验证失败") {
		t.Fatalf("缺少缓存回退原因: %q", fallback.Sources.Warning)
	}
}

func TestRuntimeResolverLocalSkipsRemoteFetch(t *testing.T) {
	clearRuntimeEnv(t)
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var hits int
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer server.Close()
	publicKey := joinconfig.EncodePublicKey(privateKey.Public().(ed25519.PublicKey))
	resolver := runtimeResolver{exeDir: t.TempDir(), cacheDir: t.TempDir(), client: server.Client()}
	local := packagedDefaults()
	local.Cert = filepath.Join(resolver.exeDir, "server.crt")
	cli := runtimeOverrides{ConfigURL: server.URL + joinconfig.EndpointPath, ConfigKey: publicKey}

	resolved, err := resolver.resolveLocal(local, cli)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 0 {
		t.Fatalf("窗口预览配置不应访问网络，实际请求 %d 次", hits)
	}
	if resolved.Config.Host != "127.0.0.1" || resolved.Config.Port != 443 {
		t.Fatalf("预览应使用本地/内置值: %+v", resolved.Config)
	}
	if resolved.Sources.Host != sourceBuiltin || resolved.Sources.KeyID == "" {
		t.Fatalf("预览来源或公钥指纹不完整: %+v", resolved.Sources)
	}
}

func TestRuntimeResolverPreviewSkipsNetworkAndCertificateIO(t *testing.T) {
	clearRuntimeEnv(t)
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicKey := joinconfig.EncodePublicKey(privateKey.Public().(ed25519.PublicKey))
	var networkHits, certHits int
	resolver := runtimeResolver{
		exeDir:   t.TempDir(),
		cacheDir: t.TempDir(),
		client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			networkHits++
			return nil, errors.New("unexpected network request")
		})},
		certReader: func(string) (*x509.Certificate, error) {
			certHits++
			return nil, errors.New("unexpected certificate read")
		},
	}
	local := packagedDefaults()
	local.Cert = filepath.Join(resolver.exeDir, "missing.crt")
	resolved, err := resolver.resolvePreview(local, runtimeOverrides{
		ConfigURL: "https://config.example.test" + joinconfig.EndpointPath,
		ConfigKey: publicKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if networkHits != 0 || certHits != 0 {
		t.Fatalf("窗口预览不应发生 I/O: network=%d cert=%d", networkHits, certHits)
	}
	if resolved.Config.Host != "127.0.0.1" || resolved.Config.Port != 443 || len(resolved.Config.certPEM) != 0 {
		t.Fatalf("窗口预览应只使用内存中的内置值: %+v", resolved.Config)
	}
}

func TestRuntimeResolverOverridePriority(t *testing.T) {
	clearRuntimeEnv(t)
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	server, privateKey, _, _ := newSignedJoinServer(t, "192.0.2.10", 8443, "US")
	publicKey := joinconfig.EncodePublicKey(privateKey.Public().(ed25519.PublicKey))
	configURL := server.URL + joinconfig.EndpointPath
	t.Setenv("RF4_JOIN_SERVER", "198.51.100.20:9443")
	t.Setenv("RF4_JOIN_REGION", "gb")
	t.Setenv("RF4_JOIN_CERT", "env.crt")
	t.Setenv("RF4_JOIN_CONFIG_URL", "https://invalid.example/"+joinconfig.EndpointPath)
	t.Setenv("RF4_JOIN_CONFIG_KEY", "invalid")
	exe := t.TempDir()
	resolver := runtimeResolver{exeDir: exe, cacheDir: t.TempDir(), client: server.Client()}
	local := packagedDefaults()
	local.Cert = filepath.Join(exe, "server.crt")
	cli := runtimeOverrides{ConfigURL: configURL, ConfigKey: publicKey}

	fromEnv, err := resolver.resolve(local, cli, false)
	if err != nil {
		t.Fatal(err)
	}
	if fromEnv.Config.Host != "198.51.100.20" || fromEnv.Config.Port != 9443 || fromEnv.Config.Region != "GB" {
		t.Fatalf("环境变量未覆盖远程值: %+v", fromEnv.Config)
	}
	if fromEnv.Config.Cert != filepath.Join(exe, "env.crt") || fromEnv.Sources.Cert != sourceEnv {
		t.Fatalf("环境变量证书未生效: cert=%q sources=%+v", fromEnv.Config.Cert, fromEnv.Sources)
	}

	cli.Server = "203.0.113.30:9555"
	cli.Region = "cn"
	cli.Cert = "cli.crt"
	fromCLI, err := resolver.resolve(local, cli, false)
	if err != nil {
		t.Fatal(err)
	}
	if fromCLI.Config.Host != "203.0.113.30" || fromCLI.Config.Port != 9555 || fromCLI.Config.Region != "CN" {
		t.Fatalf("命令行未覆盖环境变量: %+v", fromCLI.Config)
	}
	if fromCLI.Config.Cert != filepath.Join(exe, "cli.crt") || fromCLI.Sources.Host != sourceCLI || fromCLI.Sources.Cert != sourceCLI {
		t.Fatalf("命令行来源记录不正确: cert=%q sources=%+v", fromCLI.Config.Cert, fromCLI.Sources)
	}
}

func TestRuntimeResolverUIServerPriority(t *testing.T) {
	clearRuntimeEnv(t)
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	exe, cache := t.TempDir(), t.TempDir()
	resolver := runtimeResolver{exeDir: exe, cacheDir: cache}
	local := packagedDefaults()
	local.Cert = filepath.Join(exe, "server.crt")
	local.Server = "192.0.2.50:8443"

	fromUI, err := resolver.resolve(local, runtimeOverrides{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if fromUI.Config.Host != "192.0.2.50" || fromUI.Config.Port != 8443 || fromUI.Sources.Host != sourceUI {
		t.Fatalf("窗口地址未覆盖内置值: config=%+v sources=%+v", fromUI.Config, fromUI.Sources)
	}

	t.Setenv("RF4_JOIN_SERVER", "198.51.100.20:9443")
	fromEnv, err := resolver.resolve(local, runtimeOverrides{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if fromEnv.Config.Host != "198.51.100.20" || fromEnv.Sources.Host != sourceEnv {
		t.Fatalf("环境变量应覆盖窗口地址: config=%+v sources=%+v", fromEnv.Config, fromEnv.Sources)
	}

	fromCLI, err := resolver.resolve(local, runtimeOverrides{Server: "203.0.113.30:9555"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if fromCLI.Config.Host != "203.0.113.30" || fromCLI.Sources.Host != sourceCLI {
		t.Fatalf("命令行应覆盖环境变量和窗口地址: config=%+v sources=%+v", fromCLI.Config, fromCLI.Sources)
	}
}

func TestRuntimeResolverRejectsTamperedConfigWithoutCache(t *testing.T) {
	clearRuntimeEnv(t)
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	_, privateKey, _, valid := newSignedJoinServer(t, "192.0.2.10", 8443, "US")
	var envelope joinconfig.Envelope
	if err := json.Unmarshal(valid, &envelope); err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(envelope.Config, &payload); err != nil {
		t.Fatal(err)
	}
	payload["host"] = "203.0.113.99"
	envelope.Config, _ = json.Marshal(payload)
	tampered, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(tampered)
	}))
	defer server.Close()
	publicKey := joinconfig.EncodePublicKey(privateKey.Public().(ed25519.PublicKey))
	exe, cache := t.TempDir(), t.TempDir()
	resolver := runtimeResolver{exeDir: exe, cacheDir: cache, client: server.Client()}
	local := packagedDefaults()
	local.Cert = filepath.Join(exe, "server.crt")
	resolved, err := resolver.resolve(local, runtimeOverrides{
		ConfigURL: server.URL + joinconfig.EndpointPath,
		ConfigKey: publicKey,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Config.Host != "127.0.0.1" || resolved.Sources.Host != sourceBuiltin {
		t.Fatalf("篡改配置被接受: config=%+v sources=%+v", resolved.Config, resolved.Sources)
	}
	if !strings.Contains(resolved.Sources.Warning, "签名验证失败") {
		t.Fatalf("缺少签名失败原因: %q", resolved.Sources.Warning)
	}
	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("签名失败不应写入缓存: %v", entries)
	}
}

func TestRuntimeResolverRejectsRedirectAndPlainHTTP(t *testing.T) {
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer target.Close()
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+joinconfig.EndpointPath, http.StatusFound)
	}))
	defer redirect.Close()
	resolver := runtimeResolver{}
	if _, err := resolver.fetch(redirect.URL + joinconfig.EndpointPath); err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("重定向未被拒绝: %v", err)
	}
	if _, err := validateJoinConfigURL(strings.Replace(redirect.URL, "https://", "http://", 1)); err == nil {
		t.Fatal("明文 HTTP 配置地址应被拒绝")
	}
}

func TestSaveConfigKeepsRuntimeValuesTransient(t *testing.T) {
	clearRuntimeEnv(t)
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	server, privateKey, _, _ := newSignedJoinServer(t, "192.0.2.10", 8443, "US")
	publicKey := joinconfig.EncodePublicKey(privateKey.Public().(ed25519.PublicKey))
	configURL := server.URL + joinconfig.EndpointPath
	exe := t.TempDir()
	resolver := runtimeResolver{exeDir: exe, cacheDir: t.TempDir(), client: server.Client()}
	local := packagedDefaults()
	local.ConfigURL, local.configURLFromLocal = configURL, true
	local.ConfigKey, local.configKeyFromLocal = publicKey, true
	local.Cert, local.localCert, local.certFromLocal = "custom.crt", "custom.crt", true
	local.Region, local.localRegion, local.regionFromLocal = "EU", "EU", true
	local.GamePath = filepath.Join(exe, "rf4_x64.exe")
	resolved, err := resolver.resolve(local, runtimeOverrides{}, false)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(exe, "join.json")
	if err := saveConfigAt(path, resolved.Config, exe); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if _, ok := stored["host"]; ok {
		t.Fatal("动态服务器地址不应写入 join.json")
	}
	if _, ok := stored["port"]; ok {
		t.Fatal("动态端口不应写入 join.json")
	}
	if stored["cert"] != "custom.crt" || stored["region"] != "EU" {
		t.Fatalf("本地证书/区域设置未被保留: %s", data)
	}
	if stored["config_url"] != configURL || stored["config_key"] != publicKey {
		t.Fatalf("本地引导配置未被保留: %s", data)
	}
	if strings.Contains(string(data), resolver.cacheDir) {
		t.Fatalf("动态缓存路径泄漏到 join.json: %s", data)
	}
}

func TestLoadConfigAtIgnoresLegacyHostAndPort(t *testing.T) {
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	exe := t.TempDir()
	path := filepath.Join(exe, "join.json")
	body := `{"host":"203.0.113.99","port":1234,"server":"192.0.2.50:8443","account":"angler","config_url":"https://example.test/.well-known/rf4-join.json","config_key":"key","cert":"custom.crt","game_path":"game.exe","region":"EU"}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, gotPath := loadConfigAt(path, exe)
	if gotPath != path || cfg.Host != "127.0.0.1" || cfg.Port != 443 {
		t.Fatalf("旧 join.json 的地址/端口应继续忽略: path=%q config=%+v", gotPath, cfg)
	}
	if !cfg.configURLFromLocal || !cfg.configKeyFromLocal || !cfg.certFromLocal || !cfg.regionFromLocal {
		t.Fatalf("本地字段来源标记不完整: %+v", cfg)
	}
	if cfg.Cert != filepath.Join(exe, "custom.crt") || cfg.GamePath != "game.exe" || cfg.Region != "EU" {
		t.Fatalf("旧本地字段未正确加载: %+v", cfg)
	}
	if cfg.Server != "192.0.2.50:8443" || cfg.Account != "angler" {
		t.Fatalf("窗口服务器/账号未正确加载: %+v", cfg)
	}
}

func TestParseRuntimeOverrides(t *testing.T) {
	got, err := parseRuntimeOverrides([]string{
		"--unknown", "ignored",
		"--server=192.0.2.10:8443",
		"--config-url", "https://example.test/.well-known/rf4-join.json",
		"--config-key=key",
		"--region", "cn",
		"--cert", "server.crt",
		"--lang=ja",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Server != "192.0.2.10:8443" || got.ConfigKey != "key" || got.Region != "cn" || got.Cert != "server.crt" || got.Language != "ja" {
		t.Fatalf("参数解析不完整: %+v", got)
	}
	if _, err := parseRuntimeOverrides([]string{"--server"}); err == nil {
		t.Fatal("缺少参数值时应报错")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

var _ http.RoundTripper = roundTripFunc(nil)
