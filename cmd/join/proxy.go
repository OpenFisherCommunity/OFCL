package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 本机 TLS 代理：客户端固定连 443，而大陆云厂商会按 api.rf4game.* 域名
// 在所有端口重置 TLS 1.2 握手。代理在本机终止 TLS 1.2，再用 TLS 1.3
// 访问服务器，绕过按域名 + TLS 1.2 的拦截。

const proxyCertDir = "rf4-join"

type localProxy struct {
	servers []*http.Server
	lns     []net.Listener
}

func proxyCertPaths() (crt, key string, err error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", "", err
	}
	dir = filepath.Join(dir, proxyCertDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	return filepath.Join(dir, "proxy.crt"), filepath.Join(dir, "proxy.key"), nil
}

func proxyCertUsable(cert *x509.Certificate) bool {
	if time.Now().After(cert.NotAfter.Add(-24 * time.Hour)) {
		return false
	}
	has := func(name string) bool {
		for _, d := range cert.DNSNames {
			if strings.EqualFold(d, name) {
				return true
			}
		}
		return false
	}
	return has("api.rf4game.ru") && has("api.rf4game.com")
}

// ensureProxyCert 生成本机代理证书（含 ru/com 两个 SAN），并安装到当前用户根证书。
func ensureProxyCert() (string, string, error) {
	crtPath, keyPath, err := proxyCertPaths()
	if err != nil {
		return "", "", err
	}
	if cert, err := readCertificate(crtPath); err == nil && proxyCertUsable(cert) {
		if _, err := os.Stat(keyPath); err == nil {
			return crtPath, keyPath, nil
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return "", "", err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "api.rf4game.ru"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:              []string{"api.rf4game.ru", "api.rf4game.com", "localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(crtPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return "", "", err
	}
	return crtPath, keyPath, nil
}

// installProxyCert 只在证书尚未安装时调用 certutil，避免每次启动都写入重复证书。
func installProxyCert(crtPath string) error {
	cert, err := readCertificate(crtPath)
	if err != nil {
		return err
	}
	if certInStore(certSHA1(cert)) {
		return nil
	}
	return ensureCert(crtPath)
}

// proxyUpstreamTLSMinVersion 决定本地反代访问上游服务端时的最低 TLS 版本：
// 本机/局域网及虚拟局域网（如 26.x / 100.64.x）转发或兼容隧道放宽到 TLS 1.2，公网仍强制 TLS 1.3。
func proxyUpstreamTLSMinVersion(host string) uint16 {
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(host), "[]"))
	if isAllowedLocalOrLANIP(ip) {
		return tls.VersionTLS12
	}
	return tls.VersionTLS13
}

// startLoginProxy 在 127.0.0.1:443 终止 TLS，并同时监听 80（部分请求走明文 HTTP），
// 统一转发到 https://<upstream>:<port>。
func startLoginProxy(host string, port int, upstreamCA string) (*localProxy, error) {
	crtPath, keyPath, err := ensureProxyCert()
	if err != nil {
		return nil, err
	}
	if err := installProxyCert(crtPath); err != nil {
		return nil, err
	}
	if dir, err := os.UserCacheDir(); err == nil {
		logPath := filepath.Join(dir, proxyCertDir, "proxy.log")
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			log.SetOutput(f)
			log.Printf("=== 启动登录代理 %s -> %s:%d ===", time.Now().Format("2006-01-02 15:04:05"), host, port)
		}
	}
	localCert, err := tls.LoadX509KeyPair(crtPath, keyPath)
	if err != nil {
		return nil, err
	}

	serverName := "api.rf4game.ru"
	roots := x509.NewCertPool()
	if b, err := os.ReadFile(upstreamCA); err == nil {
		roots.AppendCertsFromPEM(b)
		if cert, err := readCertificate(upstreamCA); err == nil && len(cert.DNSNames) > 0 {
			serverName = cert.DNSNames[0]
		}
	}
	upstreamAddr := net.JoinHostPort(host, strconv.Itoa(port))
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		TLSClientConfig: &tls.Config{
			RootCAs:    roots,
			ServerName: serverName,
			MinVersion: proxyUpstreamTLSMinVersion(host),
		},
	}
	handler := newLoginProxyHandler(&url.URL{Scheme: "https", Host: upstreamAddr}, transport)

	p := &localProxy{}
	tlsLn, err := net.Listen("tcp", "127.0.0.1:443")
	if err != nil {
		return nil, err
	}
	p.lns = append(p.lns, tlsLn)
	p.servers = append(p.servers, &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{localCert},
			MinVersion:   tls.VersionTLS12,
			NextProtos:   []string{"http/1.1"},
		},
	})
	go func() { _ = p.servers[0].ServeTLS(tlsLn, "", "") }()

	// 部分登录请求走 http://api.rf4game.ru:80；80 被占用时只记录警告，不影响 443。
	if httpLn, err := net.Listen("tcp", "127.0.0.1:80"); err == nil {
		p.lns = append(p.lns, httpLn)
		p.servers = append(p.servers, &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 15 * time.Second,
		})
		go func() { _ = p.servers[1].Serve(httpLn) }()
	} else {
		log.Printf("本机 80 端口不可用（%v），仅使用 443", err)
	}
	return p, nil
}

func newLoginProxyHandler(upstream *url.URL, transport http.RoundTripper) http.Handler {
	return &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = upstream.Scheme
			req.URL.Host = upstream.Host
			// 保留原始 Host（api.rf4game.ru），网关按它区分域名。
			log.Printf("-> %s %s host=%s tls=%v ua=%q", req.Method, req.URL.RequestURI(), req.Host, req.TLS != nil, req.UserAgent())
			// 上游一定是 HTTPS，网关看不到客户端的原始协议；用头还原，
			// 否则旧版 CN 客户端会拿到 <logon> 而不是它要求的 <response>。
			scheme := "https"
			if req.TLS == nil {
				scheme = "http"
			}
			req.Header.Set("X-RF4-Client-Scheme", scheme)
		},
		Transport:     transport,
		FlushInterval: 100 * time.Millisecond,
		ModifyResponse: func(resp *http.Response) error {
			log.Printf("<- %d %s %s", resp.StatusCode, resp.Request.Host, resp.Request.URL.RequestURI())
			if resp.Body != nil {
				buf, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
				if len(buf) > 0 {
					log.Printf("   body=%.400q", buf)
					resp.Body = io.NopCloser(io.MultiReader(bytes.NewReader(buf), resp.Body))
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("登录代理失败 %s: %v", r.URL.Path, err)
			w.WriteHeader(http.StatusBadGateway)
		},
	}
}

func (p *localProxy) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, srv := range p.servers {
		_ = srv.Shutdown(ctx)
	}
	for _, ln := range p.lns {
		_ = ln.Close()
	}
}
