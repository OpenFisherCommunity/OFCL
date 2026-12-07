//go:build windows

package main

// 服务端组件管理：join.exe 之前只负责客户端登录，服务器必须由用户另外启动
// launcher.exe 才存在。这里把「服务器启动前置」补上：
//
//	seed.exe（一次性，幂等建库）→ gameserver → gateway → admin
//
// 直接复用 internal/supervisor：它已经处理了启动顺序、健康等待、环形日志、
// 指数退避重启与显式停止不重启这些语义，重复实现只会让两边行为漂移。
//
// 组件由 rf4ss 发布包提供，与 join.exe 同目录（完整 rf4ss zip 的 bin/）；
// 找不到时按「不是完整包」处理，不报致命错误——用户可能只想连别人的服务器。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/OpenFisherCommunity/OFCL/internal/supervisor"
)

// serverComponents 是受管的常驻进程，顺序即依赖顺序。
// gateway 依赖 gameserver 的隧道，admin 依赖数据库，故不能并行拉起。
var serverComponents = []struct {
	Name  string
	Exe   string
	Label string
	Desc  string
}{
	{"gameserver", "gameserver.exe", "游戏逻辑", "钓鱼、背包、任务等玩法计算"},
	{"gateway", "gateway.exe", "登录与连接", "处理登录，把游戏连接转给游戏逻辑"},
	{"admin", "admin.exe", "管理后台", "Web 管理后台与运营配置"},
}

// seedExeName 是一次性初始化程序：幂等完成迁移、静态数据导入与默认档案创建。
// 没有它就没有 player 档案与 admin 初始账号，后续登录会失败。
const seedExeName = "seed.exe"

// serverManager 封装 join.exe 侧的服务端进程组。
//
// 生命周期：窗口打开时探测并在需要时启动；窗口关闭时默认保留（用户可能正在
// 游戏里），只有显式停止才拉下。这一点与 launcher 不同——launcher 退出即停服。
type serverManager struct {
	mu      sync.Mutex
	sup     *supervisor.Supervisor
	binDir  string
	cfgPath string
	ready   bool   // 目录里是否找得到服务端二进制
	reason  string // ready=false 时说明原因
	// readyFlag 是 ready 的无锁镜像（atomic），只给 WM_PAINT 读取。
	// 绘制路径不能拿 mu：EnsureStarted 持锁期间界面会整块卡住。
	readyFlag int32

	starting bool // seed 或 StartAll 正在跑
	lastErr  string

	// startupOnce 保证同一个窗口实例只自动启动一次，避免用户手动停掉后
	// 下一次刷新又把它拉起来。
	autoStarted bool
}

// newServerManager 按 join.exe 所在目录探测服务端组件。
// cfgPath 为空时使用当前工作目录下的 config.yaml（rf4ss 发布包默认布局）。
func newServerManager(binDir, cfgPath string) *serverManager {
	m := &serverManager{binDir: binDir, cfgPath: cfgPath}
	m.probe()
	return m
}

// probe 检查四个服务端可执行文件是否齐全。缺任何一个都视为「不是完整服务端包」。
func (m *serverManager) probe() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ready, m.reason = false, ""
	atomic.StoreInt32(&m.readyFlag, 0)
	var missing []string
	for _, c := range serverComponents {
		if _, err := os.Stat(filepath.Join(m.binDir, c.Exe)); err != nil {
			missing = append(missing, c.Exe)
		}
	}
	if _, err := os.Stat(filepath.Join(m.binDir, seedExeName)); err != nil {
		missing = append(missing, seedExeName)
	}
	if len(missing) > 0 {
		m.reason = "缺少 " + strings.Join(missing, "、") + "：join.exe 不在完整服务端包内，只能连接别人已经开好的服务器"
		return
	}
	if m.cfgPath == "" || !fileExists(m.cfgPath) {
		m.cfgPath = filepath.Join(m.binDir, "config.yaml")
		if !fileExists(m.cfgPath) {
			m.reason = "找不到 config.yaml：请确认 join.exe 与 config.yaml 在同一目录"
			return
		}
	}
	m.ready = true
	atomic.StoreInt32(&m.readyFlag, 1)
	m.sup = nil // 目录变化时丢弃旧监督器，下次 ensure 时重建
}

// Available 报告本机是否具备启动服务端组件的条件。
func (m *serverManager) Available() (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ready, m.reason
}

// availableCached 是 Available 的无锁读版本，供 WM_PAINT 调用。
// 绘制时不能拿管理器锁：EnsureStarted 会长时间持锁等子进程，界面会卡住。
func (m *serverManager) availableCached() bool {
	if m == nil {
		return false
	}
	return atomic.LoadInt32(&m.readyFlag) == 1
}

// supervisorForLocked 惰性创建监督器（调用方持锁）。
// logDir 用 logs/，与 rf4ss 发布包的默认日志位置一致。
func (m *serverManager) supervisorForLocked() *supervisor.Supervisor {
	if m.sup == nil {
		m.sup = supervisor.New(m.binDir, m.cfgPath, filepath.Join(m.binDir, "logs"))
	}
	return m.sup
}

// EnsureStarted 是「服务器启动前置」的入口：没有可用的服务端就直接返回
// (false, 原因)；可用时在需要的情况下跑 seed 并按序拉起组件。
//
// 阻塞到组件就绪或超时（seed 首次导入静态数据可能耗时数十秒），因此必须在
// 后台 goroutine 调用——Win32 消息循环不能让出。
func (m *serverManager) EnsureStarted(timeout time.Duration) (bool, string) {
	m.mu.Lock()
	if !m.ready {
		reason := m.reason
		m.mu.Unlock()
		return false, reason
	}
	if m.starting {
		m.mu.Unlock()
		return false, "服务器正在启动中，请稍候"
	}
	if m.sup != nil && m.sup.AllRunning() {
		m.mu.Unlock()
		return true, ""
	}
	m.starting = true
	m.autoStarted = true
	m.lastErr = ""
	sup := m.supervisorForLocked()
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.starting = false
		m.mu.Unlock()
	}()

	// 1) seed 是幂等的：已初始化过会很快返回，首次则导入静态数据。
	out, err := sup.RunOnce(seedExeName, "-config", m.cfgPath)
	if err != nil {
		msg := fmt.Sprintf("seed.exe 初始化失败: %v", err)
		if tail := tailLines(string(out), 3); tail != "" {
			msg += "（" + tail + "）"
		}
		m.setErr(msg)
		return false, msg
	}
	// 2) 按依赖顺序启动常驻组件。
	if err := sup.StartAll(); err != nil {
		msg := "启动服务器组件失败: " + err.Error()
		m.setErr(msg)
		return false, msg
	}
	// 3) 等待全部进入 running；超时不算失败，把当前状态交给界面继续轮询。
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if sup.AllRunning() {
			return true, ""
		}
		if err := sup.LastError(); err != "" && hasFailed(sup) {
			msg := "服务器组件异常: " + err
			m.setErr(msg)
			return false, msg
		}
		time.Sleep(250 * time.Millisecond)
	}
	return false, "服务器组件还没全部就绪，可以稍后在界面重试"
}

// setErr 记录最近一次失败原因。
func (m *serverManager) setErr(msg string) {
	m.mu.Lock()
	m.lastErr = msg
	m.mu.Unlock()
}

// LastError 返回最近一次启动失败的原因。
func (m *serverManager) LastError() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastErr
}

// Running 报告是否所有常驻组件都在运行。
func (m *serverManager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sup != nil && m.sup.AllRunning()
}

// Status 返回各组件的展示状态；监督器尚未创建时全部为「未启动」。
func (m *serverManager) Status() []serverComponentStatus {
	m.mu.Lock()
	sup := m.sup
	starting := m.starting
	m.mu.Unlock()

	byName := map[string]string{}
	if sup != nil {
		for _, p := range sup.Status() {
			state := string(p.State)
			if p.State == supervisor.StateRunning && p.PID > 0 {
				state = "running"
			}
			byName[p.Name] = state
		}
	}
	out := make([]serverComponentStatus, 0, len(serverComponents))
	for _, c := range serverComponents {
		state := byName[c.Name]
		if state == "" {
			state = string(supervisor.StateStopped)
		}
		if starting && state == string(supervisor.StateStopped) {
			state = string(supervisor.StateStarting)
		}
		out = append(out, serverComponentStatus{
			Name: c.Name, Label: c.Label, Desc: c.Desc, State: state,
		})
	}
	return out
}

// serverComponentStatus 是给界面画卡片用的组件快照。
type serverComponentStatus struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Desc  string `json:"desc"`
	State string `json:"state"`
}

// Restart 重启全部组件（先 seed 再按序拉起）。
func (m *serverManager) Restart() (bool, string) {
	m.mu.Lock()
	if !m.ready {
		reason := m.reason
		m.mu.Unlock()
		return false, reason
	}
	sup := m.supervisorForLocked()
	m.mu.Unlock()

	sup.StopAll()
	return m.EnsureStarted(60 * time.Second)
}

// Stop 停止全部组件。用于用户显式关服；窗口关闭不走这里。
func (m *serverManager) Stop() {
	m.mu.Lock()
	sup := m.sup
	m.mu.Unlock()
	if sup != nil {
		sup.StopAll()
	}
}

// Close 释放监督器资源。程序退出前调用。
func (m *serverManager) Close() {
	m.mu.Lock()
	sup := m.sup
	m.sup = nil
	m.mu.Unlock()
	if sup != nil {
		sup.StopAll()
		sup.Close()
	}
}

// hasFailed 报告是否已有组件进入失败态（连续重启放弃）。
func hasFailed(sup *supervisor.Supervisor) bool {
	for _, p := range sup.Status() {
		if p.State == supervisor.StateFailed {
			return true
		}
	}
	return false
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// pickServerConfigPath 定位服务端使用的 config.yaml。
//
// 顺序：join.json 同目录 → 可执行文件目录。完整 rf4ss 包里 join.json 在
// bin/ 而 config.yaml 在包根，因此 join.json 的父目录要一起试。
func pickServerConfigPath(joinJSONPath string) string {
	var candidates []string
	if joinJSONPath != "" {
		dir := filepath.Dir(joinJSONPath)
		candidates = append(candidates, filepath.Join(dir, "config.yaml"), filepath.Join(filepath.Dir(dir), "config.yaml"))
	}
	candidates = append(candidates, filepath.Join(exeDir(), "config.yaml"))
	for _, c := range candidates {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

// tailLines 取最后 n 行非空内容，用于把子进程报错塞进一行提示。
func tailLines(text string, n int) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var kept []string
	for i := len(lines) - 1; i >= 0 && len(kept) < n; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			kept = append([]string{line}, kept...)
		}
	}
	return strings.Join(kept, " / ")
}
