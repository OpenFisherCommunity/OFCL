package launchercfg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadReadsLauncherAndAdminFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	data := []byte(`
launcher:
  game_path: "C:/RF4/rf4_x64.exe"
  game_region: "EU"
  hosts_switch: true
gateway:
  login_domain: "login.example.test"
  login_addr: ":8443"
  realtime_addr: ":9341"
admin:
  http_addr: "0.0.0.0:18080"
  username: "boss"
  password: "secret"
`)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Launcher.GamePath != "C:/RF4/rf4_x64.exe" || cfg.Launcher.GameRegion != "EU" || !cfg.Launcher.HostsSwitch {
		t.Fatalf("launcher fields: %+v", cfg.Launcher)
	}
	if got := cfg.LoginDomains(); len(got) != 2 || got[0] != "login.example.test" || got[1] != "api.rf4game.com" {
		t.Fatalf("login domains: %#v", got)
	}
	target, err := cfg.AdminURL()
	if err != nil {
		t.Fatal(err)
	}
	if target != "http://127.0.0.1:18080" {
		t.Fatalf("admin target=%q", target)
	}
	user, pass := cfg.EffectiveAdminCredentials()
	if user != "boss" || pass != "secret" {
		t.Fatalf("credentials=%q/%q", user, pass)
	}
}

func TestEffectiveAdminCredentialsFallsBackTogether(t *testing.T) {
	cfg := Defaults()
	cfg.Admin.Username = ""
	cfg.Admin.Password = "ignored"
	user, pass := cfg.EffectiveAdminCredentials()
	if user != DefaultAdminUsername || pass != DefaultAdminPassword {
		t.Fatalf("credentials=%q/%q", user, pass)
	}
}
