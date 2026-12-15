//go:build windows

package main

// 服务端组件管理：负责探测并控制同目录（或 bin/ 子目录）下的全部服务端组件：
//
//	seed.exe（一次性幂等建库）→ gameserver.exe → gateway.exe → admin.exe
//	以及 launcher.exe（独立托盘控制中心，默认 127.0.0.1:9500）
//
// 常驻服务端组件直接复用 internal/supervisor：它已处理启动顺序、健康等待、
// 环形日志、指数退避重启与显式停止不重启；同时通过进程快照识别由 launcher.exe
// 在外部拉起的同名进程，避免重复拉起造成端口冲突。

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/OpenFisherCommunity/OFCL/internal/dataguard"
	"github.com/OpenFisherCommunity/OFCL/internal/supervisor"
	"golang.org/x/sys/windows"
	"gopkg.in/yaml.v3"
)

// serverComponents 是受管的常驻进程，顺序即依赖顺序。
// gateway 依赖 gameserver 的隧道，admin 依赖数据库，故不能并行拉起。
var serverComponents = []struct {
	Name  string
	Exe   string
	Label string
	Desc  string
}{
	{"gameserver", "gameserver.exe", "游戏主服", "钓鱼、背包、任务等核心玩法计算"},
	{"gateway", "gateway.exe", "登录网关", "处理登录认证与游戏实时连接转发"},
	{"admin", "admin.exe", "管理后台", "Web 管理后台与玩家账号管理"},
}

// seedExeName 是一次性初始化程序：幂等完成迁移、静态数据导入与默认档案创建。
// launcherExeName 是独立的托盘控制中心，由玩家按需单独启动。
const (
	seedExeName     = "seed.exe"
	launcherExeName = "launcher.exe"

	defaultLauncherPanelURL = "http://127.0.0.1:9500"
	defaultAdminURL         = "http://127.0.0.1:8080"
)

// serverConfigSummary 保存从本机 config.yaml 读取到的真实配置摘要。
// 不保留自定义密码原文，只标记是否仍为默认密码 player123。
type serverConfigSummary struct {
	Loaded                bool
	ConfigPath            string
	LoginAccount          string
	HasLoginPassword      bool
	HasDefaultLoginPass   bool
	PlayerRegisterEnabled bool
	AdminUsername         string
	AdminURL              string
	LauncherPanelURL      string
	LoginAddr             string
	RealtimeAddr          string
	SQLitePath            string
	StaticDBPath          string
}

// managedBinaryStatus 描述 5 个服务端/控制中心二进制的实时状态，供界面卡片渲染。
type managedBinaryStatus struct {
	Name     string
	Exe      string
	Label    string
	Desc     string
	PortHint string
	Exists   bool
	State    string // idle / running / starting / backoff / failed / stopped / done / missing
	PID      int
	External bool
	Note     string
}

// serverManager 封装 join.exe 侧的服务端进程组与独立控制中心启动器。
type serverManager struct {
	mu               sync.Mutex
	sup              *supervisor.Supervisor
	binDir           string
	workDir          string
	cfgPath          string
	closed           bool   // Close 后拒绝任何迟到的启动请求
	ready            bool   // 是否找得到完整服务端包（4 个服务端二进制 + config.yaml + static.sqlite3）
	reason           string // ready=false 时说明原因
	readyFlag        int32  // ready 的无锁镜像，供 WM_PAINT 读取
	staticDBPath     string
	staticDBOverride bool
	launcherPath     string

	binExists map[string]bool
	cfgSum    serverConfigSummary

	starting bool // seed 或 StartAll 正在跑
	lastErr  string

	seedState string // idle / running / done / failed
	seedNote  string

	launcherPID int

	extMu      sync.RWMutex
	extPIDs    map[string]int
	extAllPIDs map[string][]int

	autoStarted bool
}

// newServerManager 按目录探测服务端组件。
func newServerManager(binDir, cfgPath string) *serverManager {
	m := &serverManager{
		binDir:     binDir,
		cfgPath:    cfgPath,
		binExists:  map[string]bool{},
		extPIDs:    map[string]int{},
		extAllPIDs: map[string][]int{},
		seedState:  "idle",
	}
	m.probe()
	return m
}

// hasAllCoreServerBins 判断目录中是否齐备 4 个核心服务端可执行文件。
func hasAllCoreServerBins(dir string) bool {
	if dir == "" {
		return false
	}
	for _, c := range serverComponents {
		if !fileExists(filepath.Join(dir, c.Exe)) {
			return false
		}
	}
	return fileExists(filepath.Join(dir, seedExeName))
}

// hasStaticDBForBinDir 判断服务端二进制目录自身或其父目录下是否存在 server_data/static.sqlite3。
func hasStaticDBForBinDir(binDir string) bool {
	if binDir == "" {
		return false
	}
	return fileExists(filepath.Join(binDir, "server_data", "static.sqlite3")) ||
		fileExists(filepath.Join(filepath.Dir(binDir), "server_data", "static.sqlite3"))
}

// resolveServerBinDir 在当前目录、bin/、dist/server-* 或同级 rf4_server_simulator 中定位服务端二进制目录。
func resolveServerBinDir(baseDir string) string {
	directCandidates := []string{baseDir, filepath.Join(baseDir, "bin")}
	// 1. 优先标准 rf4ss 发布包布局（4 个核心服务端组件 + static.sqlite3 齐备）
	for _, dir := range directCandidates {
		if hasAllCoreServerBins(dir) && hasStaticDBForBinDir(dir) {
			return dir
		}
	}
	// 2. 次选本地 dist/server-* 完整包（倒序取最新）或相邻 rf4_server_simulator 仓库
	if baseDir != "" {
		distDir := filepath.Join(baseDir, "dist")
		if entries, err := os.ReadDir(distDir); err == nil {
			var serverDirs []string
			for _, ent := range entries {
				if ent.IsDir() && strings.HasPrefix(ent.Name(), "server-") {
					serverDirs = append(serverDirs, ent.Name())
				}
			}
			sort.Sort(sort.Reverse(sort.StringSlice(serverDirs)))
			for _, name := range serverDirs {
				d := filepath.Join(distDir, name)
				for _, sub := range []string{d, filepath.Join(d, "bin")} {
					if hasAllCoreServerBins(sub) && hasStaticDBForBinDir(sub) {
						return sub
					}
				}
			}
		}
		sibling := filepath.Join(filepath.Dir(baseDir), "rf4_server_simulator")
		for _, sub := range []string{sibling, filepath.Join(sibling, "bin")} {
			if hasAllCoreServerBins(sub) && hasStaticDBForBinDir(sub) {
				return sub
			}
		}
	}
	// 3. 回退到直接目录中的任意可执行文件（保留半成品提示行为）
	probeBins := []string{seedExeName, "gameserver.exe", "gateway.exe", "admin.exe", launcherExeName}
	for _, dir := range directCandidates {
		if dir == "" {
			continue
		}
		for _, name := range probeBins {
			if fileExists(filepath.Join(dir, name)) {
				return dir
			}
		}
	}
	return baseDir
}

// resolveStaticDBPath 定位静态配置库（server_data/static.sqlite3），并返回是否需要通过环境变量/-static-db 覆盖。
func resolveStaticDBPath(workDir, binDir, configuredStaticPath string) (string, bool) {
	cfgRel := strings.TrimSpace(configuredStaticPath)
	if cfgRel == "" {
		cfgRel = filepath.Join("server_data", "static.sqlite3")
	}
	if filepath.IsAbs(cfgRel) {
		if fileExists(cfgRel) {
			return cfgRel, false
		}
	} else if workDir != "" {
		p := filepath.Join(workDir, cfgRel)
		if fileExists(p) {
			return p, false
		}
	}

	var candidates []string
	if binDir != "" {
		if !filepath.IsAbs(cfgRel) {
			candidates = append(candidates,
				filepath.Join(binDir, cfgRel),
				filepath.Join(filepath.Dir(binDir), cfgRel),
			)
		}
		candidates = append(candidates,
			filepath.Join(binDir, "server_data", "static.sqlite3"),
			filepath.Join(filepath.Dir(binDir), "server_data", "static.sqlite3"),
		)
	}
	for _, root := range uniqueStrings([]string{workDir, exeDir()}) {
		if root == "" {
			continue
		}
		distDir := filepath.Join(root, "dist")
		if entries, err := os.ReadDir(distDir); err == nil {
			var serverDirs []string
			for _, ent := range entries {
				if ent.IsDir() && strings.HasPrefix(ent.Name(), "server-") {
					serverDirs = append(serverDirs, ent.Name())
				}
			}
			sort.Sort(sort.Reverse(sort.StringSlice(serverDirs)))
			for _, name := range serverDirs {
				candidates = append(candidates, filepath.Join(distDir, name, "server_data", "static.sqlite3"))
			}
		}
		candidates = append(candidates, filepath.Join(filepath.Dir(root), "rf4_server_simulator", "server_data", "static.sqlite3"))
	}
	for _, c := range uniqueStrings(candidates) {
		if fileExists(c) {
			if abs, err := filepath.Abs(c); err == nil {
				return abs, true
			}
			return c, true
		}
	}
	return "", false
}

// resolveLauncherExePath 定位 launcher.exe，按服务端目录 -> exe 同级 -> exe/bin 查找。
func resolveLauncherExePath(binDir string) string {
	var candidates []string
	if binDir != "" {
		candidates = append(candidates, filepath.Join(binDir, launcherExeName))
	}
	if exe := exeDir(); exe != "" {
		candidates = append(candidates,
			filepath.Join(exe, launcherExeName),
			filepath.Join(exe, "bin", launcherExeName),
		)
	}
	for _, c := range uniqueStrings(candidates) {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

func parseServerConfigSummary(cfgPath string) serverConfigSummary {
	sum := serverConfigSummary{
		ConfigPath:       cfgPath,
		AdminUsername:    "admin",
		AdminURL:         defaultAdminURL,
		LauncherPanelURL: defaultLauncherPanelURL,
		LoginAddr:        ":443",
		RealtimeAddr:     ":9341",
		SQLitePath:       "data/rf4server.db",
		StaticDBPath:     "server_data/static.sqlite3",
	}
	if strings.TrimSpace(cfgPath) == "" {
		return sum
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return sum
	}
	var raw struct {
		SQLite struct {
			Path       string `yaml:"path"`
			StaticPath string `yaml:"static_path"`
		} `yaml:"sqlite"`
		Gateway struct {
			LoginAddr             string `yaml:"login_addr"`
			RealtimeAddr          string `yaml:"realtime_addr"`
			LoginAccount          string `yaml:"login_account"`
			LoginPassword         string `yaml:"login_password"`
			PlayerRegisterEnabled bool   `yaml:"player_register_enabled"`
		} `yaml:"gateway"`
		Admin struct {
			HTTPAddr string `yaml:"http_addr"`
			Username string `yaml:"username"`
		} `yaml:"admin"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return sum
	}
	sum.Loaded = true
	if p := strings.TrimSpace(raw.SQLite.Path); p != "" {
		sum.SQLitePath = p
	}
	if sp := strings.TrimSpace(raw.SQLite.StaticPath); sp != "" {
		sum.StaticDBPath = sp
	}
	sum.LoginAccount = strings.TrimSpace(raw.Gateway.LoginAccount)
	sum.HasLoginPassword = strings.TrimSpace(raw.Gateway.LoginPassword) != ""
	sum.HasDefaultLoginPass = raw.Gateway.LoginPassword == "player123"
	sum.PlayerRegisterEnabled = raw.Gateway.PlayerRegisterEnabled
	if addr := strings.TrimSpace(raw.Gateway.LoginAddr); addr != "" {
		sum.LoginAddr = addr
	}
	if addr := strings.TrimSpace(raw.Gateway.RealtimeAddr); addr != "" {
		sum.RealtimeAddr = addr
	}
	if u := strings.TrimSpace(raw.Admin.Username); u != "" {
		sum.AdminUsername = u
	}
	if httpAddr := strings.TrimSpace(raw.Admin.HTTPAddr); httpAddr != "" {
		if u := normalizeLocalHTTPURL(httpAddr); u != "" {
			sum.AdminURL = u
		}
	}
	return sum
}

func normalizeLocalHTTPURL(addr string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || port == "" {
		return ""
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" {
		host = "127.0.0.1"
	} else if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// probe 检查 5 个二进制是否存在、解析 config.yaml，并判定完整服务端包是否齐全。
func (m *serverManager) probe() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ready, m.reason = false, ""
	atomic.StoreInt32(&m.readyFlag, 0)

	exists := map[string]bool{}
	var missing []string
	for _, c := range serverComponents {
		ok := fileExists(filepath.Join(m.binDir, c.Exe))
		exists[c.Exe] = ok
		if !ok {
			missing = append(missing, c.Exe)
		}
	}
	seedOK := fileExists(filepath.Join(m.binDir, seedExeName))
	exists[seedExeName] = seedOK
	if !seedOK {
		missing = append(missing, seedExeName)
	}
	m.launcherPath = resolveLauncherExePath(m.binDir)
	exists[launcherExeName] = m.launcherPath != ""
	m.binExists = exists

	if m.cfgPath == "" || !fileExists(m.cfgPath) {
		m.cfgPath = pickServerConfigPathFor("", m.binDir)
	}
	m.cfgSum = parseServerConfigSummary(m.cfgPath)
	if m.cfgPath != "" && fileExists(m.cfgPath) {
		m.workDir = filepath.Dir(m.cfgPath)
	} else {
		m.workDir = m.binDir
	}
	m.staticDBPath, m.staticDBOverride = resolveStaticDBPath(m.workDir, m.binDir, m.cfgSum.StaticDBPath)

	if len(missing) > 0 {
		m.reason = "缺少 " + strings.Join(missing, "、") + "：RF4 开源版启动器.exe 不在完整服务端包内，只能连接别人已经开好的服务器"
		return
	}
	if m.cfgPath == "" || !fileExists(m.cfgPath) {
		m.reason = "找不到 config.yaml：请确认 RF4 开源版启动器.exe 与 config.yaml 在同一目录或上级目录"
		return
	}
	if m.staticDBPath == "" {
		m.reason = "缺少静态配置库 server_data/static.sqlite3（由 rf4_server_simulator 发布包提供；OFCL 仅含客户端启动器，请将 RF4 开源版启动器.exe 放入 rf4ss 完整包或补充 server_data/static.sqlite3）"
		return
	}
	m.ready = true
	atomic.StoreInt32(&m.readyFlag, 1)
	m.sup = nil
}

// RefreshExternalProcesses 刷新外部同名进程（gameserver/gateway/admin/launcher/rf4_x64）的 PID 快照。
// 必须在后台 goroutine 调用，绝不在 WM_PAINT 中调用。
func (m *serverManager) RefreshExternalProcesses() {
	if m == nil {
		return
	}
	snap := snapshotRunningProcesses()
	tracked := []string{"gameserver.exe", "gateway.exe", "admin.exe", launcherExeName, "rf4_x64.exe"}
	next := make(map[string]int, len(tracked))
	nextAll := make(map[string][]int, len(tracked))
	for _, exe := range tracked {
		pids := findPIDsByExeName(snap, exe)
		if len(pids) > 0 {
			next[exe] = int(pids[0])
			all := make([]int, len(pids))
			for i, pid := range pids {
				all[i] = int(pid)
			}
			nextAll[exe] = all
		}
	}
	m.extMu.Lock()
	m.extPIDs = next
	m.extAllPIDs = nextAll
	m.extMu.Unlock()
}

func (m *serverManager) externalPID(exe string) int {
	if m == nil {
		return 0
	}
	m.extMu.RLock()
	defer m.extMu.RUnlock()
	return m.extPIDs[strings.ToLower(exe)]
}

func (m *serverManager) externalPIDs(exe string) []int {
	if m == nil {
		return nil
	}
	key := strings.ToLower(exe)
	m.extMu.RLock()
	all := append([]int(nil), m.extAllPIDs[key]...)
	first := m.extPIDs[key]
	m.extMu.RUnlock()
	if len(all) == 0 && first > 0 {
		// Tests and older callers can seed extPIDs directly.
		all = []int{first}
	}
	return all
}

func (m *serverManager) componentPath(exe string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.EqualFold(exe, launcherExeName) {
		return m.launcherPath
	}
	return filepath.Join(m.binDir, exe)
}

func selectComponentPID(pids []int, want string, info func(uint32) (string, string)) int {
	for _, pid := range pids {
		_, actual := info(uint32(pid))
		if sameComponentPath(want, actual) {
			return pid
		}
	}
	return 0
}

func componentProcessInfo(pid uint32) (string, string) {
	return processInfoByPID(pid, nil)
}

func (m *serverManager) matchingExternalPIDLocked(exe string) int {
	want := filepath.Join(m.binDir, exe)
	if strings.EqualFold(exe, launcherExeName) {
		want = m.launcherPath
	}
	return selectComponentPID(m.externalPIDs(exe), want, componentProcessInfo)
}

func (m *serverManager) matchingExternalPID(exe string) int {
	if m == nil {
		return 0
	}
	want := m.componentPath(exe)
	return selectComponentPID(m.externalPIDs(exe), want, componentProcessInfo)
}

func (m *serverManager) GameClientPID() int {
	return m.externalPID("rf4_x64.exe")
}

// ConfigSummary 返回已解析的 config.yaml 摘要快照（短锁读取）。
func (m *serverManager) ConfigSummary() serverConfigSummary {
	if m == nil {
		return parseServerConfigSummary("")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfgSum
}

func (m *serverManager) BinDir() string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.binDir
}

func (m *serverManager) ConfigPath() string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfgPath
}

func (m *serverManager) LogsDir() string {
	if m == nil {
		return ""
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	base := m.workDir
	if base == "" {
		base = m.binDir
	}
	return filepath.Join(base, "logs")
}

// Available 报告本机是否具备启动完整服务端组件的条件。
func (m *serverManager) Available() (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ready, m.reason
}

// availableCached 是 Available 的无锁读版本，供 WM_PAINT 调用。
func (m *serverManager) availableCached() bool {
	if m == nil {
		return false
	}
	return atomic.LoadInt32(&m.readyFlag) == 1
}

// supervisorForLocked 惰性创建监督器（调用方持锁）。
func (m *serverManager) supervisorForLocked() *supervisor.Supervisor {
	if m.sup == nil {
		base := m.workDir
		if base == "" {
			base = m.binDir
		}
		sup := supervisor.New(m.binDir, m.cfgPath, filepath.Join(base, "logs"))
		if m.workDir != "" {
			sup.SetWorkDir(m.workDir)
		}
		if m.staticDBOverride && m.staticDBPath != "" {
			sup.SetEnv([]string{"RF4_SQLITE_STATIC_PATH=" + m.staticDBPath})
		}
		m.sup = sup
	}
	return m.sup
}

func (m *serverManager) seedArgsLocked() []string {
	args := []string{"-config", m.cfgPath}
	if m.staticDBOverride && m.staticDBPath != "" {
		args = append(args, "-static-db", m.staticDBPath)
	}
	return args
}

func (m *serverManager) externalCoreServerRunning() bool {
	return m.matchingExternalPID("gameserver.exe") > 0 && m.matchingExternalPID("gateway.exe") > 0
}

// HasManagedRunning 报告当前是否有由 join.exe 监督器拉起的常驻服务端进程在运行。
func (m *serverManager) HasManagedRunning() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	sup := m.sup
	m.mu.Unlock()
	if sup == nil {
		return false
	}
	for _, p := range sup.Status() {
		if p.State == supervisor.StateRunning || p.State == supervisor.StateStarting || p.State == supervisor.StateBackoff {
			return true
		}
	}
	return false
}

// hasLiveComponentsLocked 持 mu.Lock 时调用：本管理器或外部进程组是否有
// 常驻服务端正在运行。join.exe 不做 launcher 那种端口独占扫描，但要挡住
// 「用户在启动器运行期间又从 launcher / cmd 脚本拉了一组服务端起来」——
// 那种情况下再跑 seed.exe 等于在活库上迁移，回滚还可能覆盖活库。
func (m *serverManager) hasLiveComponentsLocked() bool {
	if m.sup != nil {
		for _, p := range m.sup.Status() {
			if p.State == supervisor.StateRunning || p.State == supervisor.StateStarting || p.State == supervisor.StateBackoff {
				return true
			}
		}
	}
	// RefreshExternalProcesses 只使用独立的 extMu，不需要释放 m.mu。
	// 释放主状态锁会制造 TOCTOU：两个调用可同时通过检查并各自执行 seed。
	m.RefreshExternalProcesses()
	// 任一核心组件（gateway / gameserver / admin）在外部 PID 表里就算活跃。
	for _, exe := range []string{"gateway.exe", "gameserver.exe", "admin.exe"} {
		if pid := m.matchingExternalPIDLocked(exe); pid > 0 {
			return true
		}
	}
	return false
}

// EnsureStarted 是「服务器启动前置」的入口：没有可用的服务端就直接返回
// (false, 原因)；可用时若外部已运行则直接放行，否则跑 seed 并按序拉起组件。
func (m *serverManager) EnsureStarted(timeout time.Duration) (bool, string) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	if !m.ready {
		reason := m.reason
		m.mu.Unlock()
		return false, reason
	}
	// 并发保护：starting=true 或 seedState=running 任一说明 seed/StartAll 正在跑。
	// 评审指出原代码只查 starting，RunSeed 只设 seedState 不设 starting，
	// 导致 RunSeed 运行中 EnsureStarted 还能进来并发跑第二次 seed。
	if m.starting || m.seedState == "running" {
		m.mu.Unlock()
		return false, "服务器正在启动中，请稍候"
	}
	if m.sup != nil && m.sup.AllRunning() {
		m.mu.Unlock()
		m.ensureLauncherAttached()
		return true, ""
	}
	m.mu.Unlock()

	m.RefreshExternalProcesses()
	if m.externalCoreServerRunning() && !m.HasManagedRunning() {
		m.ensureLauncherAttached()
		return true, ""
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	// 二次检查：RefreshExternalProcesses 期间状态可能变（外部进程已被 stop），
	// 但更关键的是 starting/seedState 可能被并发的 RunSeed 设置。
	if m.starting || m.seedState == "running" {
		m.mu.Unlock()
		return false, "服务器正在启动中，请稍候"
	}
	if m.sup != nil && m.sup.AllRunning() {
		m.mu.Unlock()
		m.ensureLauncherAttached()
		return true, ""
	}
	// 只有仍需执行 seed 时，部分运行或外部占用的服务端才应被拒绝。
	if m.hasLiveComponentsLocked() {
		m.mu.Unlock()
		return false, "检测到已有服务端进程在运行，请先停止所有服务端再重新启动"
	}
	m.starting = true
	m.autoStarted = true
	m.lastErr = ""
	m.seedState = "running"
	m.seedNote = ""
	dbPath := m.dbPathLocked()
	sup := m.supervisorForLocked()
	seedArgs := m.seedArgsLocked()
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.starting = false
		m.mu.Unlock()
		m.RefreshExternalProcesses()
	}()

	out, err := runSeedProtected(dbPath, m.migrationBusy, func() ([]byte, error) {
		return sup.RunOnce(seedExeName, seedArgs...)
	})
	if err != nil {
		msg := fmt.Sprintf("seed.exe 初始化失败: %v", err)
		if tail := tailLines(string(out), 3); tail != "" {
			msg += "（" + tail + "）"
		}
		m.mu.Lock()
		m.seedState = "failed"
		m.seedNote = msg
		m.lastErr = msg
		m.mu.Unlock()
		return false, msg
	}
	m.mu.Lock()
	m.seedState = "done"
	m.seedNote = "已完成"
	m.mu.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	err = sup.StartAll()
	m.mu.Unlock()
	if err != nil {
		msg := "启动服务器组件失败: " + err.Error()
		m.setErr(msg)
		return false, msg
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if sup.AllRunning() {
			m.ensureLauncherAttached()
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

// MigrateSave imports an old release's data directory and runs this release's seed.
// The original current save is snapshotted before import so any failure restores it.
func (m *serverManager) MigrateSave(sourceDataDir string) (bool, string) {
	m.mu.Lock()
	if m.closed || !m.ready {
		m.mu.Unlock()
		return false, "服务端尚未就绪"
	}
	if m.starting || m.seedState == "running" {
		m.mu.Unlock()
		return false, "服务端正在执行操作，请稍候"
	}
	if m.hasLiveComponentsLocked() {
		m.mu.Unlock()
		return false, "检测到服务端仍在运行，请先停止服务端"
	}
	m.starting = true
	m.seedState = "running"
	m.seedNote = "正在迁移旧版本存档"
	dbPath := m.dbPathLocked()
	sup := m.supervisorForLocked()
	args := m.seedArgsLocked()
	m.mu.Unlock()
	succeeded := false
	defer func() {
		m.mu.Lock()
		m.starting = false
		if !succeeded && m.seedState == "running" {
			m.seedState = "failed"
			m.seedNote = "存档迁移未完成"
		}
		m.mu.Unlock()
	}()

	guard, err := dataguard.New(filepath.Dir(dbPath), filepath.Base(dbPath), "")
	if err != nil {
		return false, err.Error()
	}
	snap, err := guard.Backup()
	if err != nil {
		return false, "迁移前备份失败: " + err.Error()
	}
	if err := guard.ImportFrom(sourceDataDir); err != nil {
		if reason := m.migrationBusy(); reason != "" {
			return false, fmt.Sprintf("导入失败: %v；%s，当前存档备份位于 %s", err, reason, snap.Dir)
		}
		if restoreErr := guard.RestoreExact(snap); restoreErr != nil {
			return false, fmt.Sprintf("导入失败: %v；恢复当前存档也失败: %v", err, restoreErr)
		}
		return false, "导入旧存档失败: " + err.Error()
	}
	_, err = runSeedProtected(dbPath, m.migrationBusy, func() ([]byte, error) {
		return sup.RunOnce(seedExeName, args...)
	})
	if err != nil {
		if reason := m.migrationBusy(); reason != "" {
			return false, fmt.Sprintf("%v；%s，原存档备份位于 %s", err, reason, snap.Dir)
		}
		if restoreErr := guard.RestoreExact(snap); restoreErr != nil {
			return false, fmt.Sprintf("迁移失败: %v；恢复当前存档也失败: %v（备份位于 %s）", err, restoreErr, snap.Dir)
		}
		m.mu.Lock()
		m.seedState = "failed"
		m.seedNote = err.Error()
		m.mu.Unlock()
		return false, "迁移失败，已恢复当前存档: " + err.Error()
	}
	m.mu.Lock()
	m.seedState = "done"
	m.seedNote = "旧版本存档迁移完成"
	m.mu.Unlock()
	succeeded = true
	return true, "迁移完成，原存档备份位于 " + snap.Dir
}

// RunSeed 单独执行一次 seed.exe 幂等建库与静态数据初始化。
func (m *serverManager) RunSeed() (bool, string) {
	if m == nil {
		return false, "服务端管理器未初始化"
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	if !m.binExists[seedExeName] {
		m.mu.Unlock()
		return false, "找不到 seed.exe"
	}
	if m.cfgPath == "" || !fileExists(m.cfgPath) {
		m.mu.Unlock()
		return false, "找不到 config.yaml，无法执行 seed.exe"
	}
	if m.staticDBPath == "" {
		msg := "缺少静态配置库 server_data/static.sqlite3（由 rf4_server_simulator 发布包提供；OFCL 仅含客户端启动器，请将 RF4 开源版启动器.exe 放入 rf4ss 完整包或补充 server_data/static.sqlite3）"
		m.seedState = "failed"
		m.seedNote = msg
		m.lastErr = msg
		m.mu.Unlock()
		return false, msg
	}
	if m.starting || m.seedState == "running" {
		m.mu.Unlock()
		return false, "seed.exe 正在运行中，请稍候"
	}
	// 运行中保护：如果有受管/外部组件正在跑，不能在活库上跑 seed。
	if m.hasLiveComponentsLocked() {
		m.mu.Unlock()
		return false, "检测到已有服务端进程在运行，请先停止所有服务端再重新启动"
	}
	// starting 与 seedState 都置 running——和 EnsureStarted 共用同一个并发门，
	// 评审指出原代码 RunSeed 只设 seedState 不设 starting，而 EnsureStarted 只查 starting，
	// 导致两条链路可以并发跑两次 seed。
	m.starting = true
	m.seedState = "running"
	m.seedNote = ""
	dbPath := m.dbPathLocked()
	sup := m.supervisorForLocked()
	seedArgs := m.seedArgsLocked()
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.starting = false
		m.mu.Unlock()
	}()

	out, err := runSeedProtected(dbPath, m.migrationBusy, func() ([]byte, error) {
		return sup.RunOnce(seedExeName, seedArgs...)
	})
	if err != nil {
		msg := fmt.Sprintf("seed.exe 初始化失败: %v", err)
		if tail := tailLines(string(out), 3); tail != "" {
			msg += "（" + tail + "）"
		}
		m.mu.Lock()
		m.seedState = "failed"
		m.seedNote = msg
		m.lastErr = msg
		m.mu.Unlock()
		return false, msg
	}
	m.mu.Lock()
	m.seedState = "done"
	m.seedNote = "已完成"
	m.mu.Unlock()
	return true, "seed.exe 数据库与静态数据初始化完成"
}

// StartComponent 按名称启动单个服务端组件（seed / gameserver / gateway / admin / launcher）。
func (m *serverManager) StartComponent(name string) (bool, string) {
	if m == nil {
		return false, "服务端管理器未初始化"
	}
	switch name {
	case "seed":
		return m.RunSeed()
	case "launcher":
		return m.startLauncher()
	case "gameserver", "gateway", "admin":
		return m.startManagedDaemon(name)
	default:
		return false, "未知服务端组件: " + name
	}
}

// 同名进程可能来自另一套安装。仍保留它对端口、活库存档的占用提示，
// 但在所有外部停止入口都要求可核实的本包路径。
func (m *serverManager) checkComponentPath(exe string, pid int) error {
	m.mu.Lock()
	want := filepath.Join(m.binDir, exe)
	if exe == launcherExeName {
		want = m.launcherPath
	}
	m.mu.Unlock()
	_, actual := processInfoByPID(uint32(pid), nil)
	if !sameComponentPath(want, actual) {
		return fmt.Errorf("%s (PID %d) %s", exe, pid, workflowText(
			"无法确认属于当前安装目录，已保留。请从原启动器关闭该组件。",
			"was left running because its installation could not be verified. Stop it from its own launcher.",
			"reste actif car son installation n’a pas pu être vérifiée. Arrêtez-le depuis son lanceur.",
			"оставлен запущенным: не удалось проверить папку установки. Остановите его из исходного лаунчера."))
	}
	return nil
}

func sameComponentPath(want, actual string) bool {
	return filepath.IsAbs(want) && filepath.IsAbs(actual) && strings.EqualFold(filepath.Clean(want), filepath.Clean(actual))
}

// StopComponent 按名称停止当前安装目录中的单个服务端组件。
func (m *serverManager) StopComponent(name string) (bool, string) {
	if m == nil {
		return false, "服务端管理器未初始化"
	}
	defer m.RefreshExternalProcesses()
	switch name {
	case "launcher":
		return m.stopLauncher()
	case "gameserver", "gateway", "admin":
		exe := name + ".exe"
		m.mu.Lock()
		sup := m.sup
		m.mu.Unlock()
		var managedState supervisor.ProcState
		if sup != nil {
			for _, p := range sup.Status() {
				if p.Name == name {
					managedState = p.State
					break
				}
			}
		}
		if sup != nil && (managedState == supervisor.StateRunning || managedState == supervisor.StateStarting || managedState == supervisor.StateBackoff) {
			if err := sup.StopOne(name); err != nil {
				return false, fmt.Sprintf("停止 %s 失败: %v", exe, err)
			}
			return true, fmt.Sprintf("已停止 %s", exe)
		}
		m.RefreshExternalProcesses()
		if pid := m.matchingExternalPID(exe); pid > 0 {
			if err := m.checkComponentPath(exe, pid); err != nil {
				return false, err.Error()
			}
			if err := killProcessByPID(uint32(pid)); err != nil {
				return false, fmt.Sprintf("停止外部进程 %s (PID %d) 失败: %v", exe, pid, err)
			}
			return true, fmt.Sprintf("已停止 %s (PID %d)", exe, pid)
		}
		return true, fmt.Sprintf("%s 当前未运行", exe)
	default:
		return false, "未知服务端组件: " + name
	}
}

// RestartComponent 按名称重启单个常驻服务端组件（gameserver / gateway / admin）。
func (m *serverManager) RestartComponent(name string) (bool, string) {
	if m == nil {
		return false, "服务端管理器未初始化"
	}
	switch name {
	case "gameserver", "gateway", "admin":
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return false, "启动器正在关闭"
		}
		exists := m.binExists[name+".exe"]
		cfgOK := m.cfgPath != "" && fileExists(m.cfgPath)
		sup := m.supervisorForLocked()
		// 评审指出 RestartComponent 的 managed=true 分支直接 RestartOne，
		// 不经过 startManagedDaemon 的 seed 状态检查——seed 失败后仍可重启。
		if m.seedState == "running" {
			m.mu.Unlock()
			return false, "数据库初始化正在进行中，请稍候"
		}
		if m.seedState == "failed" {
			note := m.seedNote
			if note == "" {
				note = "seed.exe 失败"
			}
			m.mu.Unlock()
			return false, "数据库初始化失败，请先修复后再启动服务端（" + note + "）"
		}
		m.mu.Unlock()
		if !exists {
			return false, fmt.Sprintf("找不到 %s.exe", name)
		}
		if !cfgOK {
			return false, "找不到 config.yaml"
		}
		var managed bool
		for _, p := range sup.Status() {
			if p.Name == name && (p.State == supervisor.StateRunning || p.State == supervisor.StateStarting || p.State == supervisor.StateBackoff) {
				managed = true
				break
			}
		}
		if managed {
			if err := sup.RestartOne(name); err != nil {
				return false, fmt.Sprintf("重启 %s.exe 失败: %v", name, err)
			}
			m.RefreshExternalProcesses()
			return true, fmt.Sprintf("已重启 %s.exe", name)
		}
		m.RefreshExternalProcesses()
		if pid := m.matchingExternalPID(name + ".exe"); pid > 0 {
			if err := m.checkComponentPath(name+".exe", pid); err != nil {
				return false, err.Error()
			}
			if err := killProcessByPID(uint32(pid)); err != nil {
				return false, fmt.Sprintf("停止旧进程 %s.exe (PID %d) 失败: %v", name, pid, err)
			}
			time.Sleep(300 * time.Millisecond)
		}
		return m.startManagedDaemon(name)
	default:
		return false, "该组件不支持单独重启: " + name
	}
}

func (m *serverManager) startManagedDaemon(name string) (bool, string) {
	exe := name + ".exe"
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	exists := m.binExists[exe]
	cfgOK := m.cfgPath != "" && fileExists(m.cfgPath)
	sup := m.supervisorForLocked()
	// 评审指出 seed 失败后用户仍可直接启动常驻组件——服务端会带着旧 schema 运行。
	// seedState="failed" 或 "running" 时必须挡住；"idle"（未跑过 seed）允许，
	// 因为新用户可能直接点启动组件，而 seed 是幂等的。
	if m.seedState == "running" {
		m.mu.Unlock()
		return false, "数据库初始化正在进行中，请稍候"
	}
	if m.seedState == "failed" {
		note := m.seedNote
		if note == "" {
			note = "seed.exe 失败"
		}
		m.mu.Unlock()
		return false, "数据库初始化失败，请先修复后再启动服务端（" + note + "）"
	}
	m.mu.Unlock()
	if !exists {
		return false, "找不到 " + exe
	}
	if !cfgOK {
		return false, "找不到 config.yaml，无法启动 " + exe
	}
	var managedRunning bool
	for _, p := range sup.Status() {
		if p.Name == name && (p.State == supervisor.StateRunning || p.State == supervisor.StateStarting) {
			managedRunning = true
			break
		}
	}
	if managedRunning {
		return true, exe + " 已在运行中"
	}
	m.RefreshExternalProcesses()
	if pid := m.matchingExternalPID(exe); pid > 0 {
		return true, fmt.Sprintf("%s 已在后台运行 (PID %d)", exe, pid)
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	err := sup.StartOne(name)
	m.mu.Unlock()
	if err != nil {
		return false, fmt.Sprintf("启动 %s 失败: %v", exe, err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range sup.Status() {
			if p.Name == name {
				switch p.State {
				case supervisor.StateRunning:
					m.RefreshExternalProcesses()
					return true, fmt.Sprintf("%s 已启动 (PID %d)", exe, p.PID)
				case supervisor.StateFailed:
					return false, fmt.Sprintf("%s 启动失败，请查看 logs/%s.log", exe, name)
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	m.RefreshExternalProcesses()
	return true, exe + " 正在启动中"
}

func buildLauncherArgs(cfgPath, binDir string, noAutostart, noBrowser bool) []string {
	args := []string{"-config", cfgPath}
	if strings.TrimSpace(binDir) != "" {
		args = append(args, "-bin-dir", binDir)
	}
	if noAutostart {
		args = append(args, "-no-autostart")
	}
	if noBrowser {
		args = append(args, "-no-browser")
	}
	return args
}

func (m *serverManager) ensureLauncherAttached() {
	m.mu.Lock()
	exists := m.binExists[launcherExeName]
	m.mu.Unlock()
	if !exists {
		return
	}
	m.RefreshExternalProcesses()
	if m.matchingExternalPID(launcherExeName) > 0 {
		return
	}
	_, _ = m.startLauncherMode(true)
}

func (m *serverManager) startLauncher() (bool, string) {
	return m.startLauncherMode(false)
}

func (m *serverManager) startLauncherMode(attached bool) (bool, string) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	exists := m.binExists[launcherExeName]
	cfgPath := m.cfgPath
	binDir := m.binDir
	launcherPath := m.launcherPath
	workDir := m.workDir
	staticDBOverride := m.staticDBOverride
	staticDBPath := m.staticDBPath
	panelURL := m.cfgSum.LauncherPanelURL
	if panelURL == "" {
		panelURL = defaultLauncherPanelURL
	}
	m.mu.Unlock()
	if !exists {
		return false, "找不到 launcher.exe"
	}
	if cfgPath == "" || !fileExists(cfgPath) {
		return false, "找不到 config.yaml，无法启动 launcher.exe"
	}
	m.RefreshExternalProcesses()
	if pid := m.matchingExternalPID(launcherExeName); pid > 0 {
		return true, fmt.Sprintf("launcher.exe 已在运行 (PID %d · %s)", pid, panelURL)
	}
	// 当服务端已由 join.exe 托管或正在运行时，以托管面板模式启动 launcher.exe，避免端口冲突。
	noAutostart := attached || m.HasManagedRunning() || m.externalCoreServerRunning()
	noBrowser := attached
	exePath := launcherPath
	if exePath == "" {
		exePath = filepath.Join(binDir, launcherExeName)
	}
	cmd := exec.Command(exePath, buildLauncherArgs(cfgPath, binDir, noAutostart, noBrowser)...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	if staticDBOverride && staticDBPath != "" {
		cmd.Env = append(os.Environ(), "RF4_SQLITE_STATIC_PATH="+staticDBPath)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		return false, fmt.Sprintf("启动 launcher.exe 失败: %v", err)
	}
	pid := cmd.Process.Pid
	m.launcherPID = pid
	m.mu.Unlock()
	_ = cmd.Process.Release()
	m.RefreshExternalProcesses()
	return true, fmt.Sprintf("已启动本地控制中心 launcher.exe (PID %d · %s)", pid, panelURL)
}

func (m *serverManager) stopLauncher() (bool, string) {
	m.RefreshExternalProcesses()
	pid := m.matchingExternalPID(launcherExeName)
	m.mu.Lock()
	owned, closing := m.launcherPID, m.closed
	m.mu.Unlock()
	if pid == 0 && owned > 0 {
		pid = owned
	}
	if pid <= 0 {
		return true, "launcher.exe 当前未运行"
	}
	if closing && owned > 0 && pid != owned {
		return false, "未检测到本次启动的 launcher.exe"
	}
	if err := m.checkComponentPath(launcherExeName, pid); err != nil {
		return false, err.Error()
	}
	if err := killProcessByPID(uint32(pid)); err != nil {
		return false, fmt.Sprintf("停止 launcher.exe (PID %d) 失败: %v", pid, err)
	}
	m.mu.Lock()
	m.launcherPID = 0
	m.mu.Unlock()
	m.RefreshExternalProcesses()
	return true, fmt.Sprintf("已停止 launcher.exe (PID %d)", pid)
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

// Running 报告是否所有常驻组件都在运行（包括外部运行的同名进程）。
func (m *serverManager) Running() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	sup := m.sup
	m.mu.Unlock()
	if sup != nil && sup.AllRunning() {
		return true
	}
	return m.externalPID("gameserver.exe") > 0 &&
		m.externalPID("gateway.exe") > 0 &&
		m.externalPID("admin.exe") > 0
}

// Status 返回三个受管常驻组件的展示状态，保持既有签名兼容。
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
		if state == "" || state == string(supervisor.StateStopped) {
			if m.externalPID(c.Exe) > 0 {
				state = "running"
			} else if state == "" {
				state = string(supervisor.StateStopped)
			}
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

// AllComponentStatus 返回全部 5 个可执行组件的完整状态快照（不触碰磁盘，可安全用于 WM_PAINT）。
func (m *serverManager) AllComponentStatus() []managedBinaryStatus {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	sup := m.sup
	starting := m.starting
	seedState := m.seedState
	seedNote := m.seedNote
	cfgSum := m.cfgSum
	binExists := make(map[string]bool, len(m.binExists))
	for k, v := range m.binExists {
		binExists[k] = v
	}
	m.mu.Unlock()

	byName := map[string]supervisor.ProcInfo{}
	if sup != nil {
		for _, p := range sup.Status() {
			byName[p.Name] = p
		}
	}

	loginPort := cfgSum.LoginAddr
	if loginPort == "" {
		loginPort = ":443"
	}
	rtPort := cfgSum.RealtimeAddr
	if rtPort == "" {
		rtPort = ":9341"
	}
	adminURL := cfgSum.AdminURL
	if adminURL == "" {
		adminURL = defaultAdminURL
	}
	panelURL := cfgSum.LauncherPanelURL
	if panelURL == "" {
		panelURL = defaultLauncherPanelURL
	}

	out := make([]managedBinaryStatus, 0, 5)
	// 1. seed.exe
	seedItem := managedBinaryStatus{
		Name:     "seed",
		Exe:      seedExeName,
		Label:    "数据库初始化",
		Desc:     "幂等建库、导入静态数据与初始化默认档案",
		PortHint: "一次性前置",
		Exists:   binExists[seedExeName],
		State:    seedState,
		Note:     seedNote,
	}
	if !seedItem.Exists {
		seedItem.State = "missing"
	}
	out = append(out, seedItem)

	// 2-4. gameserver / gateway / admin
	portHints := map[string]string{
		"gameserver": "隧道 :9401 · 监控 :9502",
		"gateway":    "登录 " + loginPort + " · 实时 " + rtPort,
		"admin":      adminURL,
	}
	for _, c := range serverComponents {
		exists := binExists[c.Exe]
		item := managedBinaryStatus{
			Name:     c.Name,
			Exe:      c.Exe,
			Label:    c.Label,
			Desc:     c.Desc,
			PortHint: portHints[c.Name],
			Exists:   exists,
			State:    string(supervisor.StateStopped),
		}
		if !exists {
			item.State = "missing"
			out = append(out, item)
			continue
		}
		if p, ok := byName[c.Name]; ok && p.State != "" && p.State != supervisor.StateStopped {
			item.State = string(p.State)
			item.PID = p.PID
		} else if extPID := m.externalPID(c.Exe); extPID > 0 {
			item.State = "running"
			item.PID = extPID
			item.External = true
		} else if starting {
			item.State = string(supervisor.StateStarting)
		}
		out = append(out, item)
	}

	// 5. launcher.exe
	m.mu.Lock()
	managedLauncherPID := m.launcherPID
	m.mu.Unlock()
	launcherItem := managedBinaryStatus{
		Name:     "launcher",
		Exe:      launcherExeName,
		Label:    "本地控制中心",
		Desc:     "托盘控制中心与内嵌管理面板（独立进程）",
		PortHint: panelURL,
		Exists:   binExists[launcherExeName],
		State:    string(supervisor.StateStopped),
	}
	if !launcherItem.Exists {
		launcherItem.State = "missing"
	} else if extPID := m.externalPID(launcherExeName); extPID > 0 {
		launcherItem.State = "running"
		launcherItem.PID = extPID
		launcherItem.External = managedLauncherPID == 0 || extPID != managedLauncherPID
	}
	out = append(out, launcherItem)

	return out
}

// serverComponentStatus 是给界面画卡片用的组件快照。
type serverComponentStatus struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Desc  string `json:"desc"`
	State string `json:"state"`
}

// Restart 重启全部受管常驻组件（先停再跑 seed 并按序拉起）。
func (m *serverManager) Restart() (bool, string) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return false, "启动器正在关闭"
	}
	if !m.ready {
		reason := m.reason
		m.mu.Unlock()
		return false, reason
	}
	m.mu.Unlock()

	if err := m.Stop(); err != nil {
		return false, err.Error()
	}
	time.Sleep(300 * time.Millisecond)
	return m.EnsureStarted(60 * time.Second)
}

// Stop 只处理当前安装目录的组件；其他安装的同名进程会被忽略。
func (m *serverManager) Stop() error {
	m.RefreshExternalProcesses()
	m.mu.Lock()
	sup := m.sup
	m.mu.Unlock()
	if sup != nil {
		sup.StopAll()
	}
	if ok, msg := m.stopLauncher(); !ok {
		return fmt.Errorf("%s", msg)
	}
	m.RefreshExternalProcesses()
	for _, c := range serverComponents {
		if pid := m.matchingExternalPID(c.Exe); pid > 0 {
			if err := m.checkComponentPath(c.Exe, pid); err != nil {
				return err
			}
			if err := killProcessByPID(uint32(pid)); err != nil {
				return err
			}
		}
	}
	m.RefreshExternalProcesses()
	return nil
}

// Close 释放监督器资源。程序退出前调用，并停止由 join.exe 拉起的 launcher.exe。
func (m *serverManager) Close() {
	m.mu.Lock()
	m.closed = true
	m.ready = false
	m.reason = "启动器已关闭"
	atomic.StoreInt32(&m.readyFlag, 0)
	sup := m.sup
	m.sup = nil
	launcherPID := m.launcherPID
	m.mu.Unlock()
	if sup != nil {
		sup.StopAll()
		sup.Close()
	}
	if launcherPID > 0 {
		_, _ = m.stopLauncher()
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
func pickServerConfigPath(joinJSONPath string) string {
	return pickServerConfigPathFor(joinJSONPath, resolveServerBinDir(exeDir()))
}

// pickServerConfigPathFor 在 join.json 与服务端二进制目录及其父目录中查找 config.yaml。
func pickServerConfigPathFor(joinJSONPath, binDir string) string {
	var candidates []string
	if joinJSONPath != "" {
		dir := filepath.Dir(joinJSONPath)
		candidates = append(candidates,
			filepath.Join(dir, "config.yaml"),
			filepath.Join(filepath.Dir(dir), "config.yaml"),
		)
	}
	if binDir != "" {
		candidates = append(candidates,
			filepath.Join(binDir, "config.yaml"),
			filepath.Join(filepath.Dir(binDir), "config.yaml"),
		)
	}
	exe := exeDir()
	candidates = append(candidates,
		filepath.Join(exe, "config.yaml"),
		filepath.Join(filepath.Dir(exe), "config.yaml"),
	)
	for _, c := range uniqueStrings(candidates) {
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

// runSeedProtected 用 dataguard 包装一次 seed.exe 调用：
//  1. 迁移前快照备份（备份失败即中止迁移，没有回滚依据就不能改写主库）；
//  2. 正常跑 seed.exe；
//  3. seed 报错指向库损坏时，清理旁路文件（-wal/-shm）后重试一次；
//  4. 重试仍失败时用快照回滚 data/，让用户的旧数据回到可再次尝试的状态。
//
// 逻辑与 cmd/launcher 的 prepareServerLocked 一致——两边必须共用同一套"备份→
// seed→损坏重试→回滚"语义，否则用户从 launcher 进、或从 join.exe 进，
// 得到的数据保护会不一致。
func runSeedProtected(dbPath string, busy func() string, run func() ([]byte, error)) ([]byte, error) {
	dataDir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建存档目录失败: %w", err)
	}
	guard, err := dataguard.New(dataDir, filepath.Base(dbPath), "")
	if err != nil {
		return nil, fmt.Errorf("初始化数据保护失败: %w", err)
	}

	snap, err := guard.Prepare()
	if err != nil {
		return nil, fmt.Errorf("迁移前备份 data 目录失败: %w", err)
	}

	out, err := run()
	if err == nil {
		return out, nil
	}

	// 只有"库损坏"错误值得清 WAL 重试；其他错误（缺表、字段不符、找不到文件）
	// 清旁路文件也没用，反而多丢一次数据。
	if repaired, repairErr := supervisor.PrepareSeedRetry(guard, snap, out, busy); repairErr != nil {
		err = fmt.Errorf("%v（%w）", err, repairErr)
	} else if repaired {
		out, err = run()
		if err == nil {
			return out, nil
		}
	}

	// 最终失败：有快照就回滚，让用户的旧数据回到可再次尝试的状态。
	if snap != nil {
		if reason := busy(); reason != "" {
			return out, fmt.Errorf("%w；%s，跳过回滚，备份位于 %s", err, reason, snap.Dir)
		}
		if restoreErr := guard.Restore(snap); restoreErr != nil {
			return out, fmt.Errorf("seed.exe 初始化失败: %v（回滚也失败: %w）", err, restoreErr)
		}
	}
	return out, err
}

func (m *serverManager) migrationBusy() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hasLiveComponentsLocked() {
		return "检测到服务端正在运行"
	}
	return ""
}

func (m *serverManager) dbPathLocked() string {
	dbPath := strings.TrimSpace(m.cfgSum.SQLitePath)
	if dbPath == "" {
		dbPath = filepath.Join("data", "rf4server.db")
	}
	if !filepath.IsAbs(dbPath) {
		base := m.workDir
		if base == "" {
			base = m.binDir
		}
		if base != "" {
			dbPath = filepath.Join(base, dbPath)
		}
	}
	return filepath.Clean(dbPath)
}
