package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/launchercfg"
	"github.com/OpenFisherCommunity/OFCL/internal/supervisor"
)

func TestHandleAdminNotReady(t *testing.T) {
	a := &app{sup: supervisor.New(t.TempDir(), "config.yaml", "")}
	rr := httptest.NewRecorder()
	a.handleAdmin(rr, httptest.NewRequest(http.MethodGet, "/admin/", nil))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("code=%d, want %d", rr.Code, http.StatusServiceUnavailable)
	}
	if !strings.Contains(rr.Body.String(), "管理后台尚未就绪") {
		t.Fatalf("unexpected body: %q", rr.Body.String())
	}
}

func TestAdminProxyStripsPrefix(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/me" {
			t.Fatalf("backend path=%q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer backend.Close()
	target, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg := launchercfg.Defaults()
	cfg.Admin.HTTPAddr = target.Host
	proxy, err := newAdminProxy(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: cfg, admin: proxy, sup: supervisor.New(t.TempDir(), "config.yaml", "")}
	rr := httptest.NewRecorder()
	a.admin.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/admin/api/me", nil))
	if rr.Code != http.StatusOK || strings.TrimSpace(rr.Body.String()) != `{"ok":true}` {
		t.Fatalf("proxy code=%d body=%q", rr.Code, rr.Body.String())
	}
}

func TestUpdateTrayIconBeforeTrayReady(t *testing.T) {
	a := &app{sup: supervisor.New(t.TempDir(), "config.yaml", "")}
	updateTrayIcon(a)
	if a.trayColor != 2 {
		t.Fatalf("trayColor=%d, want 2（已停止）", a.trayColor)
	}
	if a.trayReady {
		t.Fatal("trayReady 不应在 systray.Run 之前被置位")
	}
}

func TestOverviewReportsProviderIdentity(t *testing.T) {
	a := &app{cfg: launchercfg.Defaults(), sup: supervisor.New(t.TempDir(), "config.yaml", "")}
	req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	req.Host = "127.0.0.1:9500"
	rr := httptest.NewRecorder()
	a.handleOverview(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("code=%d, want %d", rr.Code, http.StatusOK)
	}
	var out struct {
		Admin     string `json:"admin"`
		AdminUser string `json:"admin_user"`
		Host      string `json:"host"`
		Ready     bool   `json:"ready"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v body=%s", err, rr.Body.String())
	}
	if out.Admin != "/admin/" || out.AdminUser != launchercfg.DefaultAdminUsername || out.Host != "127.0.0.1:9500" {
		t.Fatalf("unexpected identity fields: %+v", out)
	}
	if out.Ready {
		t.Fatal("未启动 admin 时应报 ready=false")
	}
}

func TestHandleAdminAllowsExternalManagedMode(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users" {
			t.Fatalf("unexpected backend path=%q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer backend.Close()
	target, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg := launchercfg.Defaults()
	cfg.Admin.HTTPAddr = target.Host
	proxy, err := newAdminProxy(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{
		cfg:             cfg,
		admin:           proxy,
		sup:             supervisor.New(t.TempDir(), "config.yaml", ""),
		externalManaged: true,
	}
	rr := httptest.NewRecorder()
	a.handleAdmin(rr, httptest.NewRequest(http.MethodGet, "/admin/users", nil))
	if rr.Code != http.StatusOK || strings.TrimSpace(rr.Body.String()) != `{"ok":true}` {
		t.Fatalf("externalManaged handleAdmin code=%d body=%q", rr.Code, rr.Body.String())
	}
}
