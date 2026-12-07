//go:build windows

package main

import (
	"encoding/binary"
	"net"
	"strings"
	"testing"
)

func TestDecodeTCP4AndTCP6Listeners(t *testing.T) {
	// IPv4 table: 2 entries, one on port 443 (127.0.0.1 PID 11300) and one on port 8080.
	buf4 := make([]byte, 4+2*24)
	binary.LittleEndian.PutUint32(buf4[:4], 2)
	// Row 0: 127.0.0.1:443 -> PID 11300 (443 = 0x01BB -> network order bytes 0x01, 0xBB -> LE uint32 = 0xBB01)
	copy(buf4[4+4:4+8], net.IPv4(127, 0, 0, 1).To4())
	binary.LittleEndian.PutUint32(buf4[4+8:4+12], 0xBB01)
	binary.LittleEndian.PutUint32(buf4[4+20:4+24], 11300)
	// Row 1: 0.0.0.0:8080 -> PID 999
	binary.LittleEndian.PutUint32(buf4[28+8:28+12], 0x901F)
	binary.LittleEndian.PutUint32(buf4[28+20:28+24], 999)

	got4, err := decodeTCP4Listeners(buf4, 443)
	if err != nil {
		t.Fatalf("decodeTCP4Listeners failed: %v", err)
	}
	if len(got4) != 1 || got4[0].LocalIP != "127.0.0.1" || got4[0].Port != 443 || got4[0].PID != 11300 {
		t.Fatalf("unexpected TCPv4 listeners: %+v", got4)
	}

	// IPv6 table: 1 entry on [::1]:443 -> PID 4567
	buf6 := make([]byte, 4+56)
	binary.LittleEndian.PutUint32(buf6[:4], 1)
	copy(buf6[4:20], net.IPv6loopback.To16())
	binary.LittleEndian.PutUint32(buf6[4+20:4+24], 0xBB01)
	binary.LittleEndian.PutUint32(buf6[4+52:4+56], 4567)

	got6, err := decodeTCP6Listeners(buf6, 443)
	if err != nil {
		t.Fatalf("decodeTCP6Listeners failed: %v", err)
	}
	if len(got6) != 1 || got6[0].LocalIP != "::1" || got6[0].Port != 443 || got6[0].PID != 4567 {
		t.Fatalf("unexpected TCPv6 listeners: %+v", got6)
	}
}

func TestDiagnosePort443OccupierDetection(t *testing.T) {
	origOwner := probePort443Owner
	origTLS := probePort443TLS
	t.Cleanup(func() {
		probePort443Owner = origOwner
		probePort443TLS = origTLS
	})

	findCheck := func(s diagnoseSummary, key string) (diagCheck, bool) {
		for _, c := range s.Checks {
			if c.Key == key {
				return c, true
			}
		}
		return diagCheck{}, false
	}

	// 1) Local 443 owned by gateway.exe -> ok and names gateway.exe + PID
	probePort443Owner = func(string) port443Owner {
		return port443Owner{
			Listening: true,
			PID:       11300,
			ProcName:  "gateway.exe",
			ExePath:   `E:\rf4\bin\gateway.exe`,
			LocalAddr: "0.0.0.0:443",
			IsServer:  true,
		}
	}
	probePort443TLS = func(string) string { return "ours" }
	s1 := collectDiagnose(diagOptions{Mode: connModeLocal, ModeExplicit: true, ServerOverride: "127.0.0.1:443"})
	chk443, ok := findCheck(s1, "port443")
	if !ok || chk443.Level != "ok" || !strings.Contains(chk443.Detail, "gateway.exe") || !strings.Contains(chk443.Detail, "11300") {
		t.Fatalf("gateway.exe listening on 443 should pass and show PID: ok=%v chk=%+v", ok, chk443)
	}

	// 2) Local 443 occupied by non-server program -> both server & port443 fail, name process + PID + kill hint
	probePort443Owner = func(string) port443Owner {
		return port443Owner{
			Listening: true,
			PID:       4567,
			ProcName:  "vmware-hostd.exe",
			ExePath:   `C:\Program Files (x86)\VMware\vmware-hostd.exe`,
			LocalAddr: "0.0.0.0:443",
			IsServer:  false,
		}
	}
	probePort443TLS = func(string) string { return "other" }
	s2 := collectDiagnose(diagOptions{Mode: connModeLocal, ModeExplicit: true, ServerOverride: "127.0.0.1:443"})
	chkSrv, okSrv := findCheck(s2, "server")
	chk443, ok443 := findCheck(s2, "port443")
	if !okSrv || chkSrv.Level != "fail" || !strings.Contains(chkSrv.Detail, "vmware-hostd.exe") || !strings.Contains(chkSrv.Detail, "4567") {
		t.Fatalf("server check should fail when 443 is occupied by non-server: ok=%v chk=%+v", okSrv, chkSrv)
	}
	if !ok443 || chk443.Level != "fail" || !strings.Contains(chk443.Detail, "vmware-hostd.exe") || !strings.Contains(chk443.Detail, "taskkill /F /PID 4567") || !strings.Contains(chk443.Detail, "不是服务端占用") {
		t.Fatalf("port443 check should fail with occupier name, PID, and kill instruction: ok=%v chk=%+v", ok443, chk443)
	}
	if !strings.Contains(s2.Report, "vmware-hostd.exe") || !strings.Contains(s2.Report, "4567") {
		t.Fatalf("diagnose report missing occupier details:\n%s", s2.Report)
	}

	// 3) Local 443 occupied by System (PID 4)
	probePort443Owner = func(string) port443Owner {
		return port443Owner{
			Listening: true,
			PID:       4,
			ProcName:  "System",
			LocalAddr: "0.0.0.0:443",
			IsServer:  false,
		}
	}
	s3 := collectDiagnose(diagOptions{Mode: connModeLocal, ModeExplicit: true, ServerOverride: "127.0.0.1:443"})
	chk443, ok = findCheck(s3, "port443")
	if !ok || chk443.Level != "fail" || !strings.Contains(chk443.Detail, "System") || !strings.Contains(chk443.Detail, "PID 4") {
		t.Fatalf("System PID 4 conflict not reported properly: ok=%v chk=%+v", ok, chk443)
	}

	// 4) Proxy mode (127.0.0.1:8443) when 443 is occupied by nginx.exe
	probePort443Owner = func(string) port443Owner {
		return port443Owner{
			Listening: true,
			PID:       8899,
			ProcName:  "nginx.exe",
			LocalAddr: "127.0.0.1:443",
			IsServer:  false,
		}
	}
	s4 := collectDiagnose(diagOptions{Mode: connModeLocal, ModeExplicit: true, ServerOverride: "127.0.0.1:8443"})
	chk443, ok = findCheck(s4, "port443")
	if !ok || chk443.Level != "fail" || !strings.Contains(chk443.Detail, "nginx.exe") || !strings.Contains(chk443.Detail, "taskkill /F /PID 8899") {
		t.Fatalf("proxy mode 443 conflict not reported properly: ok=%v chk=%+v", ok, chk443)
	}

	// 5) Local 443 not listening
	probePort443Owner = func(string) port443Owner { return port443Owner{} }
	probePort443TLS = func(string) string { return "none" }
	s5 := collectDiagnose(diagOptions{Mode: connModeLocal, ModeExplicit: true, ServerOverride: "127.0.0.1:443"})
	chk443, ok = findCheck(s5, "port443")
	if !ok || chk443.Level != "fail" || !strings.Contains(chk443.Detail, "gateway.exe") {
		t.Fatalf("local 443 idle should instruct starting gateway.exe: ok=%v chk=%+v", ok, chk443)
	}
}
