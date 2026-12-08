package supervisor

import "testing"

// 观测端口来自配置，不能写死默认值。
//
// 事故形态：把整套端口平移（例如为了和已运行实例并存而 +2000）后，
// 子进程其实已经起来了，launcher 却按写死的 9501/9502/9503 做健康检查，
// 于是 StartAll 在第一次 waitHealthy 就失败，面板显示「健康检查超时」，
// 而同一份 /api/status 里的 ports 快照（读配置）却显示端口有人监听——
// 两条信息互相矛盾，用户无从判断到底起没起来。
func TestSetObsAddrsOverridesDefaults(t *testing.T) {
	s := New(t.TempDir(), "config.yaml", "")
	s.SetObsAddrs("127.0.0.1:11501", "127.0.0.1:11502", "127.0.0.1:11503")

	want := map[string]string{
		"gateway":    "127.0.0.1:11501",
		"gameserver": "127.0.0.1:11502",
		"admin":      "127.0.0.1:11503",
	}
	for name, addr := range want {
		p := s.procs[name]
		if p == nil {
			t.Fatalf("缺少进程 %s", name)
		}
		if p.spec.ObsPort != addr {
			t.Fatalf("%s.ObsPort=%q, want %q", name, p.spec.ObsPort, addr)
		}
	}
}

// 空值表示「沿用默认」，否则只配一部分就会把没配的那些清成空字符串，
// 等于悄悄关掉健康检查。
func TestSetObsAddrsIgnoresEmpty(t *testing.T) {
	s := New(t.TempDir(), "config.yaml", "")
	before := map[string]string{}
	for name, p := range s.procs {
		before[name] = p.spec.ObsPort
	}
	s.SetObsAddrs("", "  ", "")
	for name, p := range s.procs {
		if p.spec.ObsPort != before[name] {
			t.Fatalf("%s.ObsPort 被空值覆盖：%q -> %q", name, before[name], p.spec.ObsPort)
		}
	}
}
