//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLaunchChecksAreSharedByButtonAndEnter(t *testing.T) {
	for _, tc := range []struct {
		field int
		value string
	}{
		{targetServer, ""}, {targetServer, "0.0.0.0:443"}, {targetServer, "[::]:443"}, {targetServer, "192.168.1.999"},
		{targetServer, "192.168.1.20:65536"}, {targetServer, "224.0.0.1"}, {targetServer, "255.255.255.255"},
		{targetAccount, "   "}, {targetPassword, "   "}, {targetGame, ""}, {targetGame, "D:/game/join.exe"},
	} {
		d := newDialogStateForTest(t)
		d.session, d.cached = nil, nil
		d.fields[tc.field] = newInputField(tc.value, 260)
		d.refreshStartReady()
		if d.canStart() || d.startReady || d.targetEnabled(targetStart) || d.startField != tc.field || d.startButtonLabel() == "" {
			t.Fatalf("field %d %q was not identified", tc.field, tc.value)
		}
		d.focus = targetPassword
		d.handleKey(vkReturn)
		if d.errField != tc.field || d.focus != tc.field || d.errText == "" || d.autoStartAfterLogin || d.loginBusy || d.starting {
			t.Fatalf("Enter bypassed guard for field %d %q", tc.field, tc.value)
		}
	}
	for _, host := range []string{"localhost", "127.0.0.1", "::1", "home.lan", "26.1.2.3", "192.168.1.20"} {
		if addressProblem(host) != "" {
			t.Errorf("rejected %s", host)
		}
	}
	if isLoopbackHost("127.example.com") {
		t.Error("hostname must not trigger local server startup")
	}
}

func TestBadGameDirectoryStopsBeforeLogin(t *testing.T) {
	d := newDialogStateForTest(t)
	d.session, d.cached = nil, nil
	d.setFieldText(targetGame, filepath.Join(t.TempDir(), "missing", "game"))
	d.startAction()
	deadline := time.Now().Add(5 * time.Second)
	for {
		d.loginMu.Lock()
		ready := d.loginResult != nil
		d.loginMu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("game path validation timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
	d.finishLogin()
	if d.autoStartAfterLogin || d.busy() || d.errField != targetGame || d.errText == "" || d.session != nil {
		t.Fatal("bad game path should focus the directory and clear the pending launch")
	}
}

func TestLateInitCannotOverridePlayerSelection(t *testing.T) {
	d := newDialogStateForTest(t)
	cached := *d.session
	d.initPending = true
	d.setFieldText(targetAccount, "new-player")
	if d.fields[targetPassword].value() != "" {
		t.Fatal("old password carried across accounts")
	}
	d.setFieldText(targetServer, "192.168.1.20:26")
	d.setFieldText(targetPassword, "new-pass")
	d.setFieldText(targetGame, "")
	d.initResult = &initTaskResult{Resolved: runtimeConfig{Config: d.base}, Session: &cached, AuthRevoked: true, Login: "angler", Message: "stale", AutoGameDir: "old"}
	d.applyInitResult()
	if d.session != nil || d.authRevoked || d.fields[targetAccount].value() != "new-player" || d.fields[targetPassword].value() != "new-pass" || d.fields[targetGame].value() != "" || d.fields[targetServer].value() != "192.168.1.20:26" || d.infoText == "stale" {
		t.Fatal("late initialization replaced manual input")
	}
	d.diagSummary = &diagnoseSummary{FixPlan: diagFixPlan{FixHosts: true}}
	d.setFieldText(targetServer, "192.168.1.21:26")
	if d.diagSummary != nil || d.targetEnabled(targetDiagFix) || d.fields[targetPassword].value() != "" {
		t.Fatal("stale diagnosis or password survived a same-mode address change")
	}
}

func TestExpiredSessionCanBeReplaced(t *testing.T) {
	d := newDialogStateForTest(t)
	d.session.ExpiresAt = time.Now().Unix()
	d.refreshStartReady()
	if d.startReady || d.session != nil || d.fields[targetPassword].value() != "" || d.startField != targetPassword {
		t.Fatal("expired session did not request a new password")
	}
	d.setFieldText(targetPassword, "new")
	if !d.startReady || d.session != nil {
		t.Fatal("new password did not enable sign-in")
	}
	d.loginBusy = true
	d.autoStartAfterLogin = true
	d.loginResult = &loginTaskResult{Field: targetPassword, Err: "rejected", Resolved: runtimeConfig{Config: d.base}}
	d.finishLogin()
	if d.autoStartAfterLogin || d.startReady || d.fields[targetPassword].value() != "" {
		t.Fatal("failed sign-in retained launch intent or rejected password")
	}
}

func TestSaveAddressRoundTripAndBrowseIndependence(t *testing.T) {
	d := newDialogStateForTest(t)
	d.path = filepath.Join(t.TempDir(), "join.json")
	for _, want := range []string{"192.168.1.8:443", "127.0.0.1:443"} {
		d.setFieldText(targetServer, want)
		if err := d.persistUserInput(); err != nil {
			t.Fatal(err)
		}
		got, _ := loadConfigAt(d.path, filepath.Dir(d.path))
		if got.Server != want {
			t.Fatalf("saved address %s, want %s", got.Server, want)
		}
	}
	d.setConnMode(connModeLAN)
	d.setFieldText(targetServer, "0.0.0.0")
	old := d.fields[targetGame].value()
	d.browseResult = &browseTaskResult{Field: targetGame, Err: "wrong file"}
	d.finishBrowse()
	if d.fields[targetGame].value() != old {
		t.Fatal("bad selection replaced previous game path")
	}
	dir := t.TempDir()
	d.browseResult = &browseTaskResult{Dir: dir, Field: targetGame}
	d.finishBrowse()
	got, _ := loadConfigAt(d.path, filepath.Dir(d.path))
	if got.Server != "127.0.0.1:443" || got.GamePath != filepath.Join(dir, "rf4_x64.exe") {
		t.Fatal("browse should save only valid fields")
	}
}

func TestWorkflowMutualExclusion(t *testing.T) {
	for _, block := range []func(*joinDialog){
		func(d *joinDialog) { d.migrateBusy = true }, func(d *joinDialog) { d.backupBusy = true },
		func(d *joinDialog) { d.serverBusy = true }, func(d *joinDialog) { d.fixing = true },
		func(d *joinDialog) { d.diagnosing = true }, func(d *joinDialog) { d.browsing = true },
		func(d *joinDialog) { d.gameActive.Store(true) },
		func(d *joinDialog) { d.server.extPIDs["rf4_x64.exe"] = 123 },
	} {
		d := newDialogStateForTest(t)
		d.server = &serverManager{extPIDs: map[string]int{}}
		d.migrateCandidates = []saveMigrationCandidate{{Name: "old"}}
		d.diagSummary = &diagnoseSummary{FixPlan: diagFixPlan{FixHosts: true}}
		d.refreshStartReady()
		block(d)
		for _, target := range []int{targetStart, targetMigrateBackup, targetMigrateRun, targetDiagFix, targetRestore, targetCompPrimary0, targetServerRestart} {
			if d.targetEnabled(target) {
				t.Fatalf("enabled conflicting target %d", target)
			}
		}
		if !d.targetEnabled(targetMinimize) || !d.targetEnabled(targetMigrateOpenDir) {
			t.Fatal("safe navigation was blocked")
		}
		d.startAction()
		if d.starting || d.loginBusy {
			t.Fatal("started while another operation was active")
		}
	}
}

func TestCancelRiskyActionsLeavesStateIntact(t *testing.T) {
	d := newDialogStateForTest(t)
	d.server = &serverManager{}
	d.diagSummary = &diagnoseSummary{FixPlan: diagFixPlan{FixHosts: true, FixGamePath: true}}
	var prompts []string
	d.confirmFn = func(title, body string) bool { prompts = append(prompts, body); return false }
	d.fixAction()
	d.restoreAction()
	d.serverAction(serverActionStop)
	d.componentAction("gateway", "restart")
	d.componentAction("seed", "seed")
	d.gameActive.Store(true)
	d.requestManualClose("test")
	if len(prompts) != 6 || !strings.Contains(prompts[0], "Hosts") || d.isClosed() || d.busy() || d.session == nil {
		t.Fatalf("unexpected confirmation flow: %v", prompts)
	}
	d.confirmFn = func(string, string) bool { return true }
	d.backupBusy = true
	if d.allowClose() {
		t.Fatal("cannot interrupt save copy")
	}
	d.backupBusy = false
	if !d.allowClose() {
		t.Fatal("explicit close should be honored")
	}
}

func TestBackupUsesServerWorkDirAndReleasesControls(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "data")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rf4server.db"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	d := newDialogStateForTest(t)
	d.server = &serverManager{workDir: root, binDir: root}
	if g := d.joinDataGuard(); g == nil || g.DataDir != dir {
		t.Fatal("backup and migration use different data paths")
	}
	done := make(chan struct{})
	d.backupBusy = true
	d.startSaveTask(func() (bool, string) { <-done; return false, "copy failed" })
	if d.targetEnabled(targetMigrateBackup) || d.startReady {
		t.Fatal("backup did not disable conflicting controls")
	}
	close(done)
	deadline := time.Now().Add(time.Second * 3)
	for d.backupBusy && time.Now().Before(deadline) {
		d.finishSaveTask()
		time.Sleep(time.Millisecond)
	}
	if d.busy() || !d.startReady || !strings.Contains(d.migrateErr, "copy failed") {
		t.Fatal("failed backup did not release controls")
	}
}

func TestStaleOrMultilinePasteKeepsInput(t *testing.T) {
	d := newDialogStateForTest(t)
	for _, raw := range []string{"a\nb", strings.Repeat("x", 200), "delayed"} {
		f := &d.fields[targetAccount]
		d.pasteResult = &pasteTaskResult{Field: targetAccount, Text: raw, caret: f.caret, anchor: f.anchor, revision: d.editRevision}
		if raw == "delayed" {
			d.editRevision++
		}
		d.finishPaste()
		if f.value() != "angler" {
			t.Fatal("unexpected paste modified field")
		}
	}
}

func TestComponentPathGuard(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "bin", "gateway.exe")
	if !sameComponentPath(path, strings.ToUpper(path)) {
		t.Fatal("Windows path casing should not change identity")
	}
	for _, other := range []string{"", "gateway.exe", filepath.Join(root, "old", "gateway.exe"), filepath.Join(root, "bin", "admin.exe")} {
		if sameComponentPath(path, other) {
			t.Errorf("accepted unrelated file %q", other)
		}
	}
	mgr := &serverManager{binDir: root}
	if mgr.checkComponentPath("gateway.exe", os.Getpid()) == nil {
		t.Fatal("non-component process should be protected")
	}

	other := filepath.Join(root, "other", "gateway.exe")
	got := selectComponentPID([]int{10, 20, 30}, path, func(pid uint32) (string, string) {
		switch pid {
		case 10:
			return "gateway.exe", other
		case 20:
			return "gateway.exe", path
		default:
			return "gateway.exe", filepath.Join(root, "bin", "admin.exe")
		}
	})
	if got != 20 {
		t.Fatalf("selected PID %d, want current-install PID 20", got)
	}
}

func TestEnterStopsAtInvalidField(t *testing.T) {
	d := newDialogStateForTest(t)
	d.setFieldText(targetServer, "192.168.1.4:0")
	d.handleKey(vkReturn)
	if d.errField != targetServer || d.focus != targetServer {
		t.Fatal("Enter advanced past invalid server")
	}
	d.setFieldText(targetServer, "192.168.1.4:443")
	d.handleKey(vkReturn)
	if d.focus != targetAccount {
		t.Fatal("Enter should advance after correction")
	}
}
