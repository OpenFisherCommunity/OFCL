//go:build windows

package main

import (
	"crypto/ed25519"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/OpenFisherCommunity/OFCL/internal/joinconfig"
	"golang.org/x/sys/windows"
)

func TestLANPortIsIndependentOfPreviousHost(t *testing.T) {
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	prev := config{Host: "10.8.0.1", Port: 8443, Server: "10.8.0.1:8443"}
	for _, tc := range []struct{ input, want string }{
		{"\u200b２６．１．２．３\ufeff", "26.1.2.3:443"},
		{"25.20.30.40/8", "25.20.30.40:443"},
		{"100.100.15.5/32", "100.100.15.5:443"},
		{"198.19.1.2：２６", "198.19.1.2:26"},
		{"10.10.1.2:8443", "10.10.1.2:8443"},
		{"[fd7a:1234::2]:9443", "[fd7a:1234::2]:9443"},
		{"fd00::22/64", "[fd00::22]:443"},
	} {
		cfg, _, err := collectConfigFrom(prev, true, false, tc.input, "player", "", false)
		saved, changed := mergePersistableInput(prev, true, false, tc.input, "player", "")
		if err != nil || !changed || cfg.Server != tc.want || saved.Server != tc.want || currentServerPort(tc.input) != cfg.Port || detectConnMode(tc.input) != connModeLAN {
			t.Errorf("%q login=%q saved=%q err=%v", tc.input, cfg.Server, saved.Server, err)
		}
	}
	packagedPort = "7443"
	if currentServerPort("26.1.2.3") != 7443 || currentServerPort("26.1.2.3:443") != 443 || !strings.Contains(missingLANAddress(), "26.1.2.3:7443") {
		t.Fatal("packaged port or explicit override lost")
	}
	d := &joinDialog{connMode: connModeLAN}
	note, _, _ := d.noteState()
	if !strings.Contains(note, ":7443") || strings.Contains(note, ":8443") {
		t.Fatalf("LAN note did not use packaged default port: %q", note)
	}
}

func TestLANAddressSurvivesSignedGatewayConfig(t *testing.T) {
	clearRuntimeEnv(t)
	setPackagedConfigForTest(t, "127.0.0.1", 443, "CN")
	server, key, _, _ := newSignedJoinServer(t, "127.0.0.1", 443, "CN")
	resolver := runtimeResolver{exeDir: t.TempDir(), cacheDir: t.TempDir(), client: server.Client()}
	cli := runtimeOverrides{ConfigKey: joinconfig.EncodePublicKey(key.Public().(ed25519.PublicKey)), ConfigURL: server.URL + joinconfig.EndpointPath}
	cfg, _, err := collectConfigFrom(packagedDefaults(), true, false, "26.1.2.3:8443", "player", "", false)
	if err != nil {
		t.Fatal(err)
	}
	res, err := resolver.resolve(cfg, cli, false)
	if err != nil || res.Sources.Cert != sourceRemote || res.Config.Host != "26.1.2.3" || res.Config.Port != 8443 {
		t.Fatalf("lost virtual gateway: %s:%d, %v", res.Config.Host, res.Config.Port, err)
	}
	conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := checkGatewayTLS(conn, res.Config); err != nil {
		t.Fatal(err)
	}
}

func TestLANGatewayRejectsWrongCertAndPlainHTTP(t *testing.T) {
	for _, plain := range []bool{false, true} {
		var server *httptest.Server
		if plain {
			server = httptest.NewServer(http.NotFoundHandler())
		} else {
			server = httptest.NewTLSServer(http.NotFoundHandler())
		}
		conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		err = checkGatewayTLS(conn, config{Host: "100.80.1.2", certPEM: newDistinctTestCert(t)})
		conn.Close()
		server.Close()
		if err == nil || gatewayErrorHint(err) == "" {
			t.Errorf("plain=%v, unexpected result %v", plain, err)
		}
	}
}

func TestLANLoginCannotSilentlyChangeTarget(t *testing.T) {
	cfg := config{Host: "100.80.1.2", Port: 443}
	res := completeLoginAttempt(loginTaskResult{}, cfg, "player", "", runtimeConfig{Config: config{Host: "127.0.0.1", Port: 443}}, nil,
		func(config, string, string) (config, launcherSession, string, error) {
			t.Fatal("unexpected login")
			return config{}, launcherSession{}, "", nil
		}, nil)
	if res.Err == "" || res.Field != targetServer {
		t.Fatal("unexpected endpoint accepted")
	}
}

func TestLANDiagnoseInvalidTargetNeverFallsBack(t *testing.T) {
	clearRuntimeEnv(t)
	s := collectDiagnose(diagOptions{Mode: connModeLAN, ModeExplicit: true, ServerOverride: "26.2.3.4:70000"})
	if s.ServerAddr != "" || s.FixPlan.FixHosts || s.FixPlan.FixCert {
		t.Fatal("invalid input selected a previous endpoint")
	}
	for _, c := range s.Checks {
		if c.Key == "server" && c.Level == "fail" {
			return
		}
	}
	t.Fatal("invalid input wasn't surfaced")
}

func TestLANFailureHintsAndHostListeners(t *testing.T) {
	seen := map[string]bool{}
	for _, err := range []error{windows.WSAECONNREFUSED, windows.WSAEHOSTUNREACH, os.ErrDeadlineExceeded, &net.DNSError{Err: "lookup"}} {
		hint := gatewayErrorHint(fmt.Errorf("login: %w", err))
		if hint == "" || seen[hint] {
			t.Fatalf("missing or ambiguous hint: %v", err)
		}
		seen[hint] = true
	}
	var report strings.Builder
	hostLANNotes(serverConfigSummary{Loaded: true, LoginAddr: "127.0.0.1:8443", RealtimeAddr: ":9341"}, func(level, format string, args ...any) {
		report.WriteString(level + " " + fmt.Sprintf(format, args...) + "\n")
	})
	if !strings.Contains(report.String(), "warn 房主登录端口 8443") || !strings.Contains(report.String(), "实时端口配置为 9341") {
		t.Fatal(report.String())
	}
}
