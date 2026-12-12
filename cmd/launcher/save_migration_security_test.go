package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/dataguard"
	"github.com/OpenFisherCommunity/OFCL/internal/portscan"
)

func TestSaveMigrationSourceMustBeStopped(t *testing.T) {
	root := t.TempDir()
	a := &app{saveMigrationListenersFn: func() (map[int][]portscan.Occupant, error) {
		return map[int][]portscan.Occupant{
			443: {{PID: 51, Name: "gateway.exe", Path: filepath.Join(root, "bin", "gateway.exe")}},
		}, nil
	}}
	if err := a.checkSaveMigrationSource(root); err == nil || !strings.Contains(err.Error(), "PID 51") {
		t.Fatalf("old server should block migration, got %v", err)
	}
	a.saveMigrationListenersFn = func() (map[int][]portscan.Occupant, error) { return nil, errors.New("access denied") }
	if err := a.checkSaveMigrationSource(root); err == nil || !strings.Contains(err.Error(), "access denied") {
		t.Fatalf("unknown process state should fail closed, got %v", err)
	}
}

func TestSaveMigrationPOSTRequiresSameOriginAndJSON(t *testing.T) {
	for _, tc := range []struct {
		name, origin, contentType, want string
	}{
		{name: "cross origin", origin: "https://attacker.invalid", contentType: "application/json", want: "拒绝跨站"},
		{name: "cross scheme", origin: "https://localhost:9500", contentType: "application/json", want: "拒绝跨站"},
		{name: "origin suffix spoof", origin: "https://evil.invalid//localhost:9500", contentType: "application/json", want: "拒绝跨站"},
		{name: "missing content type", origin: "http://localhost:9500", want: "application/json"},
		{name: "wrong content type", origin: "http://localhost:9500", contentType: "text/plain", want: "application/json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/save-migrations", strings.NewReader(`{"path":"/tmp/old"}`))
			r.Host = "localhost:9500"
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.contentType != "" {
				r.Header.Set("Content-Type", tc.contentType)
			}
			rr := httptest.NewRecorder()
			(&app{}).handleSaveMigrations(rr, r)
			if rr.Code < 400 || !strings.Contains(rr.Body.String(), tc.want) {
				t.Fatalf("request should be rejected, status=%d body=%s", rr.Code, rr.Body.String())
			}
		})
	}
}

func TestSaveMigrationReportsRestoreFailureAndBackupPath(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	a, log := guardTestApp(t, dataDir)
	guard := a.dataGuard()
	snap, err := guard.Backup()
	if err != nil {
		t.Fatal(err)
	}
	restoreErr := errors.New("injected restore failure")
	a.restoreSaveMigrationFn = func(*dataguard.Guard, *dataguard.Snapshot) error { return restoreErr }
	rr := httptest.NewRecorder()
	a.reportSaveMigrationFailure(rr, guard, snap, errors.New("injected import failure"))
	var response struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"injected import failure", restoreErr.Error(), "当前存档可能不完整", snap.Dir} {
		if !strings.Contains(response.Error, want) {
			t.Fatalf("response missing %q: %s", want, response.Error)
		}
	}
	if !log.contains(restoreErr.Error()) {
		t.Fatalf("restore failure should be logged: %v", log.lines)
	}
}
