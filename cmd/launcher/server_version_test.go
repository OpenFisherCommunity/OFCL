package main

import (
	"github.com/OpenFisherCommunity/OFCL/internal/supervisor"
	"testing"
)

func TestServerVersionNeverUsesAssistant(t *testing.T) {
	var list []supervisor.ProcInfo
	for _, name := range []string{"gameserver", "admin", "gateway"} {
		list = append(list, supervisor.ProcInfo{Name: name, State: supervisor.StateRunning, RunningBuild: &supervisor.BuildInfo{Version: "v0.1.13", Commit: "abcd123"}})
	}
	if serverVersion(list) != "v0.1.13" || serverVersion(list[:2]) != "unknown" {
		t.Fatal("missing or wrong identity")
	}
	list[1].RunningBuild.Commit = "abcdef0"
	if serverVersion(list) != "mixed" {
		t.Fatal("mixed build accepted")
	}
	list[1].RunningBuild = nil
	if serverVersion(list) != "unknown" {
		t.Fatal("guessed missing build")
	}
}
