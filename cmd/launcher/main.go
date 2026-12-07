// launcher owns the client-facing desktop experience. The rf4ss server
// processes and their database remain in the server repository; this program
// only supervises the released binaries, proxies the admin UI and launches RF4.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/getlantern/systray"

	"github.com/OpenFisherCommunity/OFCL/internal/buildinfo"
	"github.com/OpenFisherCommunity/OFCL/internal/launchercfg"
	"github.com/OpenFisherCommunity/OFCL/internal/logging"
	"github.com/OpenFisherCommunity/OFCL/internal/supervisor"
	"github.com/OpenFisherCommunity/OFCL/internal/updatecheck"
)

//go:embed panel.html
var panelHTML []byte

type app struct {
	cfg      *launchercfg.Config
	cfgPath  string
	sup      *supervisor.Supervisor
	log      logger
	panelURL string
	admin    http.Handler

	ctx             context.Context
	cancel          context.CancelFunc
	externalManaged bool

	runErrMu sync.RWMutex
	runErr   string

	gameMu    sync.RWMutex
	startGame func(*exec.Cmd) error

	updates *updatecheck.Checker

	updateHealthMu    sync.RWMutex
	updateHealthState updateHealth

	trayMu    sync.Mutex
	trayReady bool
	trayColor int
	trayTip   string
}

type logger interface {
	Info(string)
	Warn(string)
	Error(string)
}

func main() {
	configPath := flag.String("config", "config.yaml", "配置文件路径")
	panelAddr := flag.String("panel-addr", "127.0.0.1:9500", "控制面板监听地址（仅本机）")
	binDirFlag := flag.String("bin-dir", "", "服务端可执行文件目录（留空则使用 launcher 同目录）")
	noAutostart := flag.Bool("no-autostart", false, "启动时不自动拉起服务端进程（由外部管理器托管时使用）")
	noBrowser := flag.Bool("no-browser", false, "启动时不自动打开浏览器面板")
	flag.Parse()

	if workDir := resolveWorkDir(*configPath); workDir != "" {
		if err := os.Chdir(workDir); err != nil {
			showFatal("切换工作目录失败", err)
			return
		}
	}
	cfg, err := launchercfg.Load(*configPath)
	if err != nil {
		showFatal("配置加载失败", err)
		return
	}
	launcherLog, logErr := logging.OpenFile(filepath.Join("logs", "launcher.log"))
	if logErr != nil {
		fmt.Println("launcher WARN: 日志落盘不可用:", logErr)
	}

	appCtx, appCancel := context.WithCancel(context.Background())
	a := &app{
		cfg: cfg, cfgPath: *configPath, log: panelLogger{f: launcherLog},
		ctx: appCtx, cancel: appCancel,
		externalManaged: *noAutostart,
		trayColor:       3, trayTip: "RF4 本地服务控制中心",
		updates: updatecheck.New(updatecheck.DefaultSources, updateStateFile),
	}
	a.admin, err = newAdminProxy(cfg)
	if err != nil {
		showFatal("管理后台代理初始化失败", err)
		return
	}

	mux := http.NewServeMux()
	mux.Handle("/admin/", http.HandlerFunc(a.handleAdmin))
	mux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/api/admin/retry", a.handleAdminRetry)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		lang, fromQuery := panelLangFromRequest(r)
		if fromQuery {
			http.SetCookie(w, &http.Cookie{
				Name: "lang", Value: lang, Path: "/", MaxAge: panelLangCookieMaxAge, SameSite: http.SameSiteLaxMode,
			})
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Vary", "Cookie, Accept-Language")
		_, _ = w.Write(renderPanel(panelHTML, lang))
	})
	mux.HandleFunc("/api/status", a.handleStatus)
	mux.HandleFunc("/api/overview", a.handleOverview)
	mux.HandleFunc("/api/logs", a.handleLogs)
	mux.HandleFunc("/api/start", a.actionHandler("start"))
	mux.HandleFunc("/api/stop", a.actionHandler("stop"))
	mux.HandleFunc("/api/restart", a.actionHandler("restart"))
	mux.HandleFunc("/api/game/config", a.handleGameConfig)
	mux.HandleFunc("/api/game/launch", a.handleGameLaunch)
	mux.HandleFunc("/api/hosts", a.handleHosts)
	mux.HandleFunc("POST /api/update/dismiss", a.handleUpdateDismiss)
	mux.HandleFunc("/api/open-admin", func(w http.ResponseWriter, r *http.Request) {
		openBrowser(a.panelURL + "#admin")
		_ = r
		w.WriteHeader(http.StatusNoContent)
	})

	ln, err := net.Listen("tcp", *panelAddr)
	if err != nil {
		showFatal("控制面板监听失败", err)
		return
	}
	a.panelURL = "http://" + normalizeLocal(ln.Addr().String())
	go func() { _ = http.Serve(ln, mux) }()
	go a.runUpdateChecks()
	if !*noBrowser {
		openBrowser(a.panelURL)
	}

	binDir := strings.TrimSpace(*binDirFlag)
	if binDir == "" {
		binDir = filepath.Dir(mustExePath())
	}
	a.sup = newSupervisor(binDir, *configPath, "logs", launcherLog)
	a.sup.SetStateCallback(func() {
		defer func() {
			if r := recover(); r != nil {
				a.log.Error(fmt.Sprintf("托盘状态刷新异常: %v", r))
			}
		}()
		updateTrayIcon(a)
	})
	if !*noAutostart {
		if err := hostsRestore(hostsFilePath()); err != nil {
			a.log.Warn("清理上次 hosts 遗留状态失败: " + err.Error())
		}
	}
	go a.trackBuildIdentity()
	if !*noAutostart {
		go a.startAll()
	}

	systray.Run(a.onTrayReady, func() {
		a.sup.StopAll()
		defer a.sup.Close()
		a.cancel()
		if !a.externalManaged && a.cfg.Launcher.HostsSwitch {
			if err := hostsRestore(hostsFilePath()); err != nil {
				a.log.Error("hosts 还原失败: " + err.Error())
			} else {
				a.log.Info("hosts 已还原为官方解析")
			}
		}
	})
}

func (a *app) startAll() {
	if err := a.prepareServer(); err != nil {
		a.setRunError(err.Error())
		a.log.Error(err.Error())
		return
	}
	if err := a.sup.StartAll(); err != nil {
		a.setRunError(err.Error())
		a.log.Error("进程启动失败: " + err.Error())
		return
	}
	a.setRunError("")
	if a.cfg.Launcher.HostsSwitch {
		if err := hostsSetLocal(hostsFilePath(), a.cfg.LoginDomains()); err != nil {
			a.log.Warn("hosts 自动切换失败（请以管理员身份运行 launcher）: " + err.Error())
		} else {
			a.log.Info("hosts 已指向本地服，launcher 退出时自动还原")
		}
	}
}

func (a *app) prepareServer() error {
	if a.sup == nil {
		return errors.New("监督器未初始化")
	}
	a.log.Info("正在初始化 rf4ss 数据库（幂等，请稍候）…")
	out, err := a.sup.RunOnce("seed.exe", "-config", a.cfgPath)
	for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			a.log.Info(line)
		}
	}
	if err != nil {
		return fmt.Errorf("seed.exe 初始化失败: %w", err)
	}
	a.log.Info("rf4ss 数据库初始化完成")
	return nil
}

func (a *app) setRunError(message string) {
	a.runErrMu.Lock()
	a.runErr = message
	a.runErrMu.Unlock()
}

func (a *app) runError() string {
	a.runErrMu.RLock()
	defer a.runErrMu.RUnlock()
	return a.runErr
}

func newAdminProxy(cfg *launchercfg.Config) (http.Handler, error) {
	targetText, err := cfg.AdminURL()
	if err != nil {
		return nil, err
	}
	target, err := url.Parse(targetText)
	if err != nil {
		return nil, err
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, proxyErr error) {
		http.Error(w, "管理后台服务不可用: "+proxyErr.Error(), http.StatusBadGateway)
	}
	return http.StripPrefix("/admin", proxy), nil
}

var (
	mItemPanel   *systray.MenuItem
	mItemAdmin   *systray.MenuItem
	mItemStart   *systray.MenuItem
	mItemStop    *systray.MenuItem
	mItemRestart *systray.MenuItem
	mItemQuit    *systray.MenuItem
)

func (a *app) onTrayReady() {
	systray.SetIcon(iconColor(3))
	systray.SetTitle("RF4 local server")
	systray.SetTooltip("RF4 本地服务控制中心")

	mItemPanel = systray.AddMenuItem("打开控制中心", "进程状态、日志与游戏管理")
	mItemAdmin = systray.AddMenuItem("打开管理后台", "打开 rf4ss 管理后台")
	systray.AddSeparator()
	mItemStart = systray.AddMenuItem("启动全部", "启动 gameserver、gateway 与 admin")
	mItemStop = systray.AddMenuItem("停止全部", "停止全部服务")
	mItemRestart = systray.AddMenuItem("重启全部", "重启全部服务")
	systray.AddSeparator()
	mItemQuit = systray.AddMenuItem("退出", "停止服务并退出")

	go func() {
		for range mItemPanel.ClickedCh {
			openBrowser(a.panelURL)
		}
	}()
	go func() {
		for range mItemAdmin.ClickedCh {
			openBrowser(a.panelURL + "#admin")
		}
	}()
	go func() {
		for range mItemStart.ClickedCh {
			go func() { _ = a.sup.StartAll() }()
		}
	}()
	go func() {
		for range mItemStop.ClickedCh {
			a.sup.StopAll()
		}
	}()
	go func() {
		for range mItemRestart.ClickedCh {
			a.sup.StopAll()
			time.Sleep(500 * time.Millisecond)
			go func() { _ = a.sup.StartAll() }()
		}
	}()
	go func() {
		for range mItemQuit.ClickedCh {
			systray.Quit()
		}
	}()

	a.trayMu.Lock()
	a.trayReady = true
	applyTrayLocked(a.trayColor, a.trayTip)
	a.trayMu.Unlock()
}

func updateTrayIcon(a *app) {
	if a.sup == nil {
		return
	}
	procs := a.sup.Status()
	running := 0
	for _, p := range procs {
		if p.State == supervisor.StateRunning {
			running++
		}
	}
	switch {
	case len(procs) > 0 && running == len(procs):
		a.setTray(0, "RF4 本地服务：全部就绪")
	case running > 0:
		a.setTray(1, fmt.Sprintf("RF4 本地服务：%d/%d 运行中", running, len(procs)))
	default:
		a.setTray(2, "RF4 本地服务：已停止")
	}
}

func (a *app) setTray(color int, tip string) {
	a.trayMu.Lock()
	defer a.trayMu.Unlock()
	a.trayColor, a.trayTip = color, tip
	if !a.trayReady {
		return
	}
	applyTrayLocked(color, tip)
}

func applyTrayLocked(color int, tip string) {
	systray.SetIcon(iconColor(color))
	systray.SetTooltip(tip)
}

func (a *app) handleStatus(w http.ResponseWriter, _ *http.Request) {
	procs := []supervisor.ProcInfo{}
	lastErr := a.runError()
	if a.sup != nil {
		procs = a.sup.Status()
		if lastErr == "" {
			lastErr = a.sup.LastError()
		}
	}
	adminReady := processRunning(procs, "admin") || a.externalManaged
	gamePath, gameRegion := a.gameState()
	var update *updatecheck.Result
	if a.updates != nil {
		update = a.updates.Result()
	}
	logDir := ""
	if a.sup != nil {
		if p := a.sup.LauncherLogPath(); p != "" {
			logDir = filepath.Dir(p)
		}
	}
	adminUser, _ := a.cfg.EffectiveAdminCredentials()
	writeJSON(w, map[string]any{
		"procs":           procs,
		"log_dir":         logDir,
		"last_error":      lastErr,
		"launcher_build":  launcherBuild(),
		"admin":           "/admin/",
		"admin_ready":     adminReady,
		"admin_user":      adminUser,
		"admin_error":     adminFailure(lastErr, adminReady),
		"game_path":       gamePath,
		"game_region":     gameRegion,
		"hosts":           hostsMode(hostsFilePath()),
		"current_version": buildinfo.Version,
		"update":          update,
		"update_status":   a.updateHealthSnapshot(),
	})
}

func adminFailure(lastErr string, ready bool) string {
	if ready || !strings.Contains(strings.ToLower(lastErr), "admin") {
		return ""
	}
	return lastErr
}

func processRunning(procs []supervisor.ProcInfo, name string) bool {
	for _, p := range procs {
		if p.Name == name {
			return p.State == supervisor.StateRunning
		}
	}
	return false
}

func (a *app) handleOverview(w http.ResponseWriter, r *http.Request) {
	adminUser, _ := a.cfg.EffectiveAdminCredentials()
	procs := []supervisor.ProcInfo{}
	if a.sup != nil {
		procs = a.sup.Status()
	}
	writeJSON(w, map[string]any{
		"admin": "/admin/", "admin_user": adminUser, "host": r.Host,
		"ready": processRunning(procs, "admin") || a.externalManaged,
	})
}

func (a *app) handleHosts(w http.ResponseWriter, r *http.Request) {
	path := hostsFilePath()
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{"mode": hostsMode(path)})
	case http.MethodPost:
		mode := r.URL.Query().Get("mode")
		var err error
		switch mode {
		case "local":
			err = hostsSetLocal(path, a.cfg.LoginDomains())
		case "official":
			err = hostsRestore(path)
		default:
			httpError(w, "mode 必须是 local 或 official")
			return
		}
		if err != nil {
			httpError(w, "hosts 写入失败（请以管理员身份运行 launcher）: "+err.Error())
			return
		}
		a.log.Info("hosts 指向已切换为 " + map[string]string{"local": "本地服务器", "official": "官方服务器"}[mode])
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (a *app) handleLogs(w http.ResponseWriter, r *http.Request) {
	if a.sup == nil {
		writeJSON(w, map[string]any{"lines": []string{}, "next": 0})
		return
	}
	name := r.URL.Query().Get("name")
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	lines, next := a.sup.Logs(name, since)
	writeJSON(w, map[string]any{"lines": lines, "next": next})
}

func (a *app) actionHandler(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.sup == nil {
			httpError(w, "服务初始化中，请稍候")
			return
		}
		name := r.URL.Query().Get("name")
		var err error
		switch action {
		case "start":
			if name == "" {
				err = a.sup.StartAll()
			} else {
				err = a.sup.StartOne(name)
			}
		case "stop":
			if name == "" {
				a.sup.StopAll()
			} else {
				err = a.sup.StopOne(name)
			}
		case "restart":
			if name == "" {
				a.sup.StopAll()
				time.Sleep(500 * time.Millisecond)
				err = a.sup.StartAll()
			} else {
				err = a.sup.RestartOne(name)
			}
		}
		if err != nil {
			actionError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *app) handleAdmin(w http.ResponseWriter, r *http.Request) {
	if !a.externalManaged && (a.sup == nil || !processRunning(a.sup.Status(), "admin")) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>管理后台未就绪</title><style>body{background:#09111d;color:#e8f0f8;font:15px/1.7 "Segoe UI",sans-serif;padding:48px}</style><h2>管理后台尚未就绪</h2><p>请返回“运行控制”查看 admin.exe 的状态并重试。</p>`)
		return
	}
	a.admin.ServeHTTP(w, r)
}

func (a *app) handleAdminRetry(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if a.sup == nil {
		httpError(w, "服务初始化中，请稍候")
		return
	}
	if err := a.sup.RestartOne("admin"); err != nil {
		httpError(w, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func launcherBuild() map[string]string {
	version, buildts, commit, source := buildinfo.MetricLabels()
	return map[string]string{"version": version, "buildts": buildts, "commit": commit, "source": source}
}

func (a *app) trackBuildIdentity() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	warned := map[string]bool{}
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
		}
		if a.sup == nil {
			continue
		}
		a.sup.RefreshBuilds()
		for _, p := range a.sup.Status() {
			if p.ExeChanged && !warned[p.Name] {
				a.log.Warn(fmt.Sprintf("%s.exe 已被替换，但当前运行的仍是启动时那份（pid=%d，自报版本 %s）；重启后才会切到新构建",
					p.Name, p.PID, buildVersionOf(p.RunningBuild)))
			}
			warned[p.Name] = p.ExeChanged
		}
	}
}

func buildVersionOf(b *supervisor.BuildInfo) string {
	if b == nil || b.Version == "" {
		return "未知"
	}
	return b.Version
}

func newSupervisor(binDir, configPath, logDir string, launcherLog *logging.File) *supervisor.Supervisor {
	sup := supervisor.New(binDir, configPath, logDir)
	sup.SetLauncherLog(launcherLog)
	return sup
}

type panelLogger struct{ f *logging.File }

func (l panelLogger) Info(m string) {
	fmt.Println("launcher:", m)
	l.write("launcher: " + m)
}

func (l panelLogger) Warn(m string) {
	fmt.Println("launcher WARN:", m)
	l.write("launcher WARN: " + m)
}

func (l panelLogger) Error(m string) {
	fmt.Println("launcher ERROR:", m)
	l.write("launcher ERROR: " + m)
}

func (l panelLogger) write(line string) {
	if l.f == nil {
		return
	}
	_ = l.f.WriteLine(time.Now().Format("15:04:05") + " " + line)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func actionError(w http.ResponseWriter, err error) {
	if errors.Is(err, supervisor.ErrUnknownProcess) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	httpError(w, err.Error())
}

func normalizeLocal(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	ip := net.ParseIP(host)
	if host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func mustExePath() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe
}

func openBrowser(target string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
}

func showFatal(msg string, err error) {
	text := msg + ": " + err.Error()
	panelLogger{}.Error(text)
	_ = os.WriteFile("launcher_error.log", []byte(text+"\n"), 0o644)
	if f, ferr := logging.OpenFile(filepath.Join("logs", "launcher.log")); ferr == nil {
		_ = f.WriteLine(time.Now().Format("15:04:05") + " launcher FATAL: " + text)
		_ = f.Close()
	}
}

func showTrayTip(_ string) {}

func resolveWorkDir(configPath string) string {
	candidates := []string{"."}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates, dir, filepath.Dir(dir))
	}
	for _, dir := range candidates {
		full := configPath
		if dir != "." {
			full = filepath.Join(dir, configPath)
		}
		if _, err := os.Stat(full); err == nil {
			if dir == "." {
				return ""
			}
			return dir
		}
	}
	return ""
}
