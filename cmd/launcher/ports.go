package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/OpenFisherCommunity/OFCL/internal/portscan"
)

// 端口诊断：面板首页要把「哪个端口被哪个进程占了」直接摊开，并允许一次带确认的强制结束。
//
// 为什么放在 launcher 而不是 rf4ss 服务端：端口冲突发生在子进程起来之前/起来的瞬间，
// 那时 gameserver/gateway 自己的 HTTP 观测口还没开，服务端根本没机会报这件事。
// 只有 launcher 这个"旁观者"能在子进程起不来的时候回答「谁占了端口」。

// portSpecs 把配置里的监听地址摊成面板要展示的端口清单。
// 顺序即面板展示顺序：先登录/接入（最容易撞车的 443/7515/9341），再内部口，再控制面。
func (a *app) portSpecs() []portscan.Port {
	raw := []struct {
		addr  string
		key   string
		label string
	}{
		{a.cfg.LoginAddr(), "login", "HTTPS 登录"},
		{a.cfg.Gateway.LoginCompatAddr, "login_compat", "登录兼容口"},
		{a.cfg.RealtimeAddr(), "realtime", "游戏实时连接"},
		{a.cfg.GameTunnelAddr(), "tunnel", "内部隧道"},
		{a.cfg.GatewayObsAddr(), "gateway_obs", "登录服务诊断"},
		{a.cfg.GameObsAddr(), "game_obs", "游戏逻辑诊断"},
		{a.cfg.AdminObsAddr(), "admin_obs", "管理后台诊断"},
		{a.cfg.Admin.HTTPAddr, "admin_http", "管理后台"},
	}
	out := make([]portscan.Port, 0, len(raw))
	for _, r := range raw {
		port := portscan.PortOf(r.addr)
		if port == 0 {
			// 地址写坏了（缺端口、越界）时不要猜一个端口去查，否则面板会指着
			// 一个不存在的端口说"被占用"，比不显示更坏。
			continue
		}
		out = append(out, portscan.Port{Port: port, Addr: r.addr, Key: r.key, Label: r.label})
	}
	return out
}

// selfPIDs 是本 launcher 自己与它正在管的子进程的进程号。
//
// 注意：这只是「自己人」判据的一部分，不能只用它。launcher 重启后不会接管
// 上次遗留的子进程，那些进程仍在跑、仍占着 443/9341/9401/9501-9503，
// 但 PID 不在 supervisor 记录里。只按 PID 判会让面板对着自己这套服务拉红灯。
// 真正的归属判定见 portscan.classify（还会比对可执行文件路径与目录）。
func (a *app) selfPIDs() map[int]bool {
	self := map[int]bool{os.Getpid(): true}
	if a.sup == nil {
		return self
	}
	for _, p := range a.sup.Status() {
		if p.PID > 0 {
			self[p.PID] = true
		}
	}
	return self
}

// serverDir 是本发布包里服务端程序所在目录。
//
// 与 supervisor 用的是同一个目录（resolveBinDir 的结果），因此「本包的服务端」
// 与「外部程序」的区分与进程启动口径一致，不会出现「launcher 从 A 目录启动服务端，
// 面板却认为 A 目录的 gateway.exe 是外人」这种自相矛盾。
func (a *app) serverDir() string {
	if a.sup == nil {
		return ""
	}
	return a.sup.Dir()
}

// handlePortKill 强制结束占用某端口的进程。
//
// 三重保护，缺一不可：
//  1. 只接受同源 POST（面板本身就在 127.0.0.1:9500，跨站点请求必须挡掉）；
//  2. 只允许杀"确实占着 launcher 关心的那个端口"的 PID —— 不接受任意 PID，
//     否则这个接口就变成一个本机任意进程终止器；
//  3. 系统进程 / 自己的子进程一律拒绝（portscan.KillBlockedReason）。
func (a *app) handlePortKill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !sameOrigin(r) {
		httpError(w, "拒绝跨站请求")
		return
	}
	var body struct {
		Port int `json:"port"`
		PID  int `json:"pid"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		httpError(w, "请求格式错误："+err.Error())
		return
	}
	if body.Port <= 0 || body.PID <= 0 {
		httpError(w, "请求缺少端口或进程号")
		return
	}
	// 端口必须是本 launcher 认识的端口：防止把接口当通用杀进程器用。
	if !a.knownPort(body.Port) {
		httpError(w, "端口不在本启动器管理的范围内")
		return
	}
	if a.sup == nil {
		httpError(w, "服务初始化中，请稍候")
		return
	}
	// 必须现场复核一次占用关系，不能信前端传来的 PID：
	// 页面每 2 秒刷新一次，用户点下去时那个 PID 可能已经退出了，
	// 而 PID 会被系统复用到别的进程上——照着旧快照杀就是误杀。
	state, ok := a.portState(body.Port)
	if !ok || state.Occupied == nil {
		httpError(w, "这个端口现在已经空了，请直接重启服务器")
		return
	}
	if state.Occupied.PID != body.PID {
		httpError(w, "占用进程已经变了（现在是 PID "+itoa(state.Occupied.PID)+"），请刷新后再确认")
		return
	}
	// 本发布包的服务端进程一律拒绝：它占端口是正常工作，不是冲突。
	// 这种情况通常意味着 launcher 没接管那个进程（上次遗留 / 由 cmd 脚本单独启动），
	// 正确做法是用「重启服务器」，而不是杀掉正在服务玩家的进程。
	if state.Self {
		httpError(w, "这个端口由本服务器的程序正常使用，不需要强制结束。如果服务状态不对，请用「重启服务器」。")
		return
	}
	if reason := portscan.KillBlockedReason(state.Occupied.PID, state.Occupied.Name, a.selfPIDs()); reason != "" {
		httpError(w, reason)
		return
	}
	if err := portscan.Kill(state.Occupied.PID, true); err != nil {
		a.log.Error("强制结束进程失败: " + err.Error())
		httpError(w, err.Error())
		return
	}
	a.log.Warn("已按用户要求强制结束占用端口的进程: " + state.Describe())
	writeJSON(w, map[string]any{
		"freed": portscan.PortFree(state.Port),
		"port":  state.Port,
		"pid":   state.Occupied.PID,
	})
}

// knownPort 判断端口是否属于 launcher 管理的清单。
func (a *app) knownPort(port int) bool {
	for _, p := range a.portSpecs() {
		if p.Port == port {
			return true
		}
	}
	return false
}

// adoptExternalServers 在「接管并重启」之前，结束那些占着本包端口、
// 却不归当前 supervisor 管的外部服务端进程。
//
// 为什么必须有这一步：服务端可能是由 join.exe、一键启动服务端.cmd 或上一次的
// launcher 启动的。supervisor 的 StopOne 只结束自己 cmd 句柄里的那个进程，
// 对外部进程无能为力——于是「重启」会拉起一组新进程去抢同一批端口，
// 新进程绑不上 443/9401/9501-9503，只能进 backoff 无限重试。
//
// 只结束「本发布包的服务端程序」（Ownership == OwnerServer），
// 外部无关程序不动：那种情况应该由用户通过端口面板自己决定要不要强杀。
// 返回被结束的 PID，供日志与调用方核对。
func (a *app) adoptExternalServers() []int {
	if a.sup == nil {
		return nil
	}
	self := a.selfPIDs()
	serverDir := a.serverDir()
	var killed []int
	for _, occ := range adoptTargets(portscan.Scan(a.portSpecs(), self, serverDir), self, serverDir) {
		if err := portscan.Kill(occ.PID, true); err != nil {
			a.log.Warn("接管时结束遗留服务端失败（PID " + itoa(occ.PID) + "）: " + err.Error())
			continue
		}
		killed = append(killed, occ.PID)
		a.log.Info("接管：已结束不归本控制器管理的服务端进程 PID " + itoa(occ.PID) +
			"（" + occ.Name + "），让它让出端口")
	}
	if len(killed) > 0 {
		// 进程退出与端口真正释放之间有一小段窗口，给系统一点时间，
		// 否则紧接着的 StartAll 仍可能撞上还没回收的端口。
		time.Sleep(600 * time.Millisecond)
	}
	return killed
}

// adoptTargets 筛选出接管时需要结束的本发布包服务端，并按 PID 去重。
func adoptTargets(states []portscan.State, selfPIDs map[int]bool, serverDir string) []portscan.Occupant {
	seen := map[int]bool{}
	out := make([]portscan.Occupant, 0)
	for _, st := range states {
		occ := st.Occupied
		if occ == nil {
			continue
		}
		// 归当前 supervisor 管的进程由 StopOne 负责，这里只处理其余的。
		if selfPIDs[occ.PID] {
			continue
		}
		if portscan.Classify(occ, selfPIDs, serverDir) != portscan.OwnerServer {
			continue
		}
		if seen[occ.PID] {
			continue
		}
		seen[occ.PID] = true
		out = append(out, *occ)
	}
	return out
}

// portState 现场重扫指定端口（不复用上一次的缓存快照）。
func (a *app) portState(port int) (portscan.State, bool) {
	for _, st := range portscan.Scan(a.portSpecs(), a.selfPIDs(), a.serverDir()) {
		if st.Port == port {
			return st, true
		}
	}
	return portscan.State{}, false
}

// portStates 供 /api/status 使用。
func (a *app) portStates() []portscan.State {
	return portscan.Scan(a.portSpecs(), a.selfPIDs(), a.serverDir())
}

// conflictSummary 把"被外部进程占着的端口"拼成一句中文，供后台消息与托盘提示复用。
// 空串表示没有冲突。
func (a *app) conflictSummary() string {
	var parts []string
	for _, st := range a.portStates() {
		if st.Occupied != nil && !st.Self {
			parts = append(parts, st.Describe())
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "；")
}

// sameOrigin 判断请求是否来自面板同源页面。
// Origin 头缺失时兼容旧客户端；存在时必须精确匹配请求主机，不能用后缀比较。
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	} else if r.URL.Scheme != "" {
		scheme = r.URL.Scheme
	}
	return strings.EqualFold(u.Scheme, scheme) && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}

// itoa 避免为一句提示引入 strconv 依赖的语义混淆。
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
