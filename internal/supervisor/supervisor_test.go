package supervisor

import "testing"

func TestNewSupervisesServerProcesses(t *testing.T) {
	s := New(t.TempDir(), "config.yaml", "")
	status := s.Status()
	if len(status) != 3 {
		t.Fatalf("process count=%d, want 3", len(status))
	}
	want := []string{"gameserver", "gateway", "admin"}
	for i, name := range want {
		if status[i].Name != name {
			t.Fatalf("status[%d]=%q, want %q", i, status[i].Name, name)
		}
	}
}
