package main

// 内置连接诊断（支持界面「连接诊断」按钮与 `--diagnose` 命令行模式）。
//
// 只读检查登录链路上的关键环节：打包地址、服务器连通性、hosts/DNS、证书、
// 本机 443 代理、游戏与客户端 DLL。输出分项结论，并把同样的内容写一份
// RF4诊断报告.txt，玩家直接回传即可。

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	diagnoseReportName  = "RF4诊断报告.txt"
	attachParentProcess = ^uintptr(0)
)

var (
	modOle32               = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx     = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize     = modOle32.NewProc("CoUninitialize")
	procSetConsoleOutputCP = modKernel.NewProc("SetConsoleOutputCP")
	procAttachConsole      = modKernel.NewProc("AttachConsole")
	procAllocConsole       = modKernel.NewProc("AllocConsole")
	launchBrowserURL       = openBrowserURL
)

type diagOptions struct {
	Args             []string
	ServerOverride   string
	GamePathOverride string
	Mode             int
	ModeExplicit     bool
	FixHistory       []diagItem
	Progress         func(diagItem)
}

type diagCheck struct {
	Key     string
	Title   string
	Level   string // ok / warn / fail
	Detail  string
	Fixable bool
}

type diagFixPlan struct {
	FixConfig    bool
	ConfigPath   string
	FixGamePath  bool
	AutoGamePath string
	FixCert      bool
	CertConfig   config
	FixHosts     bool
	HostsIP      string
	FixDLL       bool
	DLLGamePath  string
}

func (p diagFixPlan) Count() int {
	n := 0
	if p.FixConfig {
		n++
	}
	if p.FixGamePath {
		n++
	}
	if p.FixCert {
		n++
	}
	if p.FixHosts {
		n++
	}
	if p.FixDLL {
		n++
	}
	return n
}

type diagFixResult struct {
	Fixed       []string
	Failed      []string
	UpdatedGame string
	Refreshed   diagnoseSummary
}

type diagnoseSummary struct {
	Items      []diagItem
	Fails      int
	Warns      int
	Report     string
	ReportPath string
	SaveErr    error

	ServerAddr string
	Mode       int
	Checks     []diagCheck
	CheckFails int
	CheckWarns int
	CheckOKs   int
	FixPlan    diagFixPlan
}

func (s diagnoseSummary) SummaryHeadline() string {
	fixable := s.FixPlan.Count()
	switch {
	case s.CheckFails == 0 && s.CheckWarns == 0:
		return joinText("全部检查通过，可以直接启动游戏")
	case s.CheckFails > 0 && fixable > 0:
		return joinTextf("发现 %d 项阻断问题 · %d 项可一键修复", s.CheckFails, fixable)
	case s.CheckFails > 0:
		return joinTextf("发现 %d 项阻断问题（需按右侧提示处理）", s.CheckFails)
	case fixable > 0:
		return joinTextf("发现 %d 项待处理 · %d 项可一键修复", s.CheckWarns, fixable)
	default:
		return joinTextf("发现 %d 项提醒（暂不影响直接启动）", s.CheckWarns)
	}
}

func sortDiagChecks(checks []diagCheck) {
	rank := func(level string) int {
		switch level {
		case "fail":
			return 0
		case "warn":
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(checks, func(i, j int) bool {
		return rank(checks[i].Level) < rank(checks[j].Level)
	})
}

func (s diagnoseSummary) Conclusion() string {
	switch {
	case s.Fails > 0:
		return joinTextf("发现 %d 个阻断性问题、%d 个待修复项（详见下方 [失败]）。", s.Fails, s.Warns)
	case s.Warns > 0:
		return joinTextf("没有阻断性问题，有 %d 个待修复项（多数点一次「启动游戏加入服务器」会自动处理）。", s.Warns)
	default:
		return joinText("各项检查正常。")
	}
}

func (s diagnoseSummary) DialogMessage() string {
	var b strings.Builder
	b.WriteString(s.Conclusion())
	b.WriteString("\n\n")
	for _, item := range s.Items {
		b.WriteString(item.String())
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	if s.SaveErr != nil {
		b.WriteString(joinText("报告保存失败") + ": " + s.SaveErr.Error() + "\n")
	} else if s.ReportPath != "" {
		b.WriteString(joinText("报告已保存") + ": " + s.ReportPath + "\n")
	}
	b.WriteString(joinTextf("如仍有问题，请把报告和 %s 一起发回。", logFileName))
	return b.String()
}

type diagItem struct {
	level string // ok / warn / fail / info
	text  string
}

func (d diagItem) String() string {
	var prefix string
	switch d.level {
	case "ok":
		prefix = "[正常]"
	case "warn":
		prefix = "[注意]"
	case "fail":
		prefix = "[失败]"
	default:
		prefix = "[信息]"
	}
	return joinText(prefix) + " " + joinText(d.text)
}

// diagnoseRequested 由文件名或参数决定是否进入诊断模式。
func diagnoseRequested() bool {
	for _, arg := range os.Args[1:] {
		if arg == "--diagnose" || arg == "--diag" {
			return true
		}
	}
	base := strings.ToLower(filepath.Base(os.Args[0]))
	return strings.Contains(base, "诊断") || strings.Contains(base, "diagnose") || strings.Contains(base, "doctor")
}

// ensureDiagnoseConsole 在 -H=windowsgui 下运行 `--diagnose` 时附着或分配控制台。
func ensureDiagnoseConsole() bool {
	if st, err := os.Stdout.Stat(); err == nil && st.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	allocated := false
	if r, _, _ := procAttachConsole.Call(attachParentProcess); r == 0 {
		if r2, _, _ := procAllocConsole.Call(); r2 != 0 {
			allocated = true
		}
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDONLY, 0); err == nil {
		os.Stdin = f
	}
	return allocated
}

func runDiagnose() int {
	allocated := ensureDiagnoseConsole()
	procSetConsoleOutputCP.Call(65001) // 控制台按 UTF-8 输出中文

	fmt.Println(joinText("RF4 诊断工具"))
	fmt.Println()

	summary := collectDiagnose(diagOptions{
		Args: os.Args[1:],
		Progress: func(item diagItem) {
			fmt.Println(item.String())
		},
	})

	fmt.Println()
	fmt.Println(joinText("结论")+":", summary.Conclusion())
	if summary.SaveErr != nil {
		fmt.Println(joinText("报告保存失败")+":", summary.SaveErr)
	} else {
		fmt.Println(joinText("报告已保存")+":", summary.ReportPath)
	}
	fmt.Println(joinTextf("如仍有问题，请把本报告和同目录的 %s 一起发回。", logFileName))
	if allocated {
		fmt.Print("\n" + joinText("按回车键退出…"))
		fmt.Scanln()
	}

	if summary.Fails > 0 {
		return 1
	}
	return 0
}

func collectDiagnose(opts diagOptions) diagnoseSummary {
	var items []diagItem
	var checks []diagCheck
	var fixPlan diagFixPlan
	add := func(level, format string, args ...any) {
		item := diagItem{level: level, text: fmt.Sprintf(format, args...)}
		items = append(items, item)
		if opts.Progress != nil {
			opts.Progress(item)
		}
	}

	add("info", "时间: %s", time.Now().Format("2006-01-02 15:04:05"))
	add("info", "系统: %s", osVersion())
	add("info", "程序: %s", exeInfo())
	if isElevated() {
		add("info", "权限: 管理员")
	} else {
		add("info", "权限: 普通用户（启动器写 hosts、装证书时会弹一次 UAC）")
	}
	logTailInfo(add)

	localCfg, cfgPath := loadConfig()
	cfg := localCfg
	overrides, overrideErr := parseRuntimeOverrides(opts.Args)
	rawOverride := strings.TrimSpace(opts.ServerOverride)
	lanAddrMissing := opts.ModeExplicit && opts.Mode == connModeLAN && (rawOverride == "" || detectConnMode(rawOverride) == connModeLocal)
	if overrideErr == nil && rawOverride != "" {
		host, _, canonical, err := normalizeServerInput(rawOverride, joinInputPort())
		if err != nil || addressProblem(host) != "" {
			overrideErr = fmt.Errorf("%s", invalidAddressHint())
		} else {
			overrides.Server = canonical
		}
	}
	var resolved runtimeConfig
	if overrideErr != nil {
		add("fail", "运行时配置参数无效: %v", overrideErr)
	} else if !lanAddrMissing {
		// 用户还没指定房主时，不探测上次保存的网关。
		resolved, overrideErr = newRuntimeResolver().resolve(localCfg, overrides, false)
		if overrideErr != nil {
			add("fail", "运行时配置解析失败: %v", overrideErr)
		} else {
			cfg, cfgPath = resolved.Config, resolved.Path
		}
	}
	s := resolved.Sources
	diagMode := detectConnMode(canonicalServer(cfg.Host, cfg.Port))
	if opts.ModeExplicit {
		diagMode = opts.Mode
	}
	if overrideErr != nil {
		checks = append(checks, diagCheck{Key: "server", Title: "服务器连通", Level: "fail", Detail: overrideErr.Error()})
	} else if diagMode == connModeLAN {
		if lanAddrMissing {
			add("info", "诊断模式: 局域网（尚未填写局域网服务器地址，跳过本地服务端与本机 443 端口检查）")
		} else {
			add("info", "诊断模式: 局域网（目标 %s:%d）", cfg.Host, cfg.Port)
		}
	} else {
		add("info", "诊断模式: 本地（目标 %s:%d）", cfg.Host, cfg.Port)
		hostLANNotes(parseServerConfigSummary(pickServerConfigPathFor(cfgPath, resolveServerBinDir(exeDir()))), add)
	}
	skipEndpoint := lanAddrMissing || overrideErr != nil
	if !skipEndpoint {
		add("info", "生效地址: %s:%d（区域 %s）", cfg.Host, cfg.Port, cfg.Region)
		add("info", "配置来源: host=%s port=%s region=%s cert=%s", s.Host, s.Port, s.Region, s.Cert)
		add("info", "配置引导: source=%s key_source=%s url=%s key_id=%s", s.Bootstrap, s.Key, s.RemoteURL, s.KeyID)
		if s.Warning != "" {
			add("warn", "配置回退: %s", s.Warning)
		}
	}
	if !skipEndpoint && !opts.ModeExplicit && isLoopbackHost(cfg.Host) {
		add("info", "地址是本机回环（%s）：这是本地模式，只有这台电脑上跑着服务端时才连得上", cfg.Host)
	}
	var plan connectionPlan
	var owner443 port443Owner
	var owner443Checked bool
	getOwner443 := func(targetIP string) port443Owner {
		if !owner443Checked {
			owner443 = probePort443Owner(targetIP)
			owner443Checked = true
		}
		return owner443
	}
	// 远端连接验证成功前不建议修改本机映射或装入可能属于上一个房主的证书。
	canFixEndpoint := diagMode != connModeLAN
	if overrideErr != nil {
		add("info", "地址无效，跳过连通性、Hosts 和证书检查")
	} else if lanAddrMissing {
		add("info", "尚未填写局域网服务器地址，已跳过服务端连通性探测")
	} else if hostErr := validateLocalOrLANHost(cfg.Host); hostErr != nil {
		add("fail", "%v", hostErr)
		checks = append(checks, diagCheck{
			Key: "server", Title: "服务器连通", Level: "fail",
			Detail: hostErr.Error(),
		})
	} else {
		ip, ipErr := resolveHostIP(cfg.Host)
		if ipErr != nil {
			add("fail", "解析服务器地址失败: %v", ipErr)
			checks = append(checks, diagCheck{
				Key: "server", Title: "服务器连通", Level: "fail",
				Detail: fmt.Sprintf("无法解析地址 %s，请检查服务器地址是否正确", cfg.Host),
			})
		} else if ipGuardErr := validateLocalOrLANResolvedIP(cfg.Host, ip); ipGuardErr != nil {
			add("fail", "%v", ipGuardErr)
			checks = append(checks, diagCheck{
				Key: "server", Title: "服务器连通", Level: "fail",
				Detail: ipGuardErr.Error(),
			})
		} else {
			plan = connectionPlanForIP(ip, cfg.Port, localInterfaceIPs())
			add("info", "服务器 IP: %s", plan.IP)
			if isLAN, netLabel := classifyLANNetwork(ip); isLAN && !ip.IsLoopback() && netLabel != "局域网内网" {
				add("info", "已识别虚拟局域网段: %s（%s）", netLabel, ip.String())
			}
			if cfg.Port != 443 {
				add("info", "目标使用自定义端口 %d，启动游戏时将自动启用本机 443 代理转发至 %s:%d", cfg.Port, plan.IP, cfg.Port)
			}
			if plan.Local {
				add("info", "目标是本机地址，客户端将使用本机网关连接")
			}
			addr := net.JoinHostPort(plan.IP, strconv.Itoa(cfg.Port))
			serverTitle := "本地服务端"
			failHint := fmt.Sprintf("无法连接本地服务端 %s（请确认本机服务端已启动）", addr)
			if diagMode == connModeLAN {
				serverTitle = "局域网服务端"
				if plan.Local {
					add("warn", "目标 %s 是本机网卡地址。加入他人房间请填房主在同一组网工具中的 IP。", addr)
				}
			}
			occupiedByOther := false
			if !plan.UseProxy && plan.Local && cfg.Port == 443 {
				o := getOwner443(plan.IP)
				if o.Listening && !o.IsServer {
					occupiedByOther = true
					var detail string
					if o.PID == 4 {
						detail = fmt.Sprintf("%s 当前被系统进程 System (PID 4，常见为 IIS/HTTP.sys) 占用，并非服务端 gateway.exe；请先停止相关系统服务后再启动服务端重试", addr)
					} else {
						detail = fmt.Sprintf("%s 当前被 %s (PID %d) 占用，并非服务端 gateway.exe；请先杀掉该进程（taskkill /F /PID %d）后再启动服务端重试", addr, o.ProcName, o.PID, o.PID)
					}
					add("fail", "%s", detail)
					checks = append(checks, diagCheck{
						Key: "server", Title: serverTitle, Level: "fail",
						Detail: detail,
					})
				}
			}
			if !occupiedByOther {
				started := time.Now()
				conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
				if err != nil {
					if diagMode == connModeLAN {
						failHint = lanDialFailure(addr, plan.Local, err)
					}
					add("fail", "连接 %s 失败: %v（请检查本机或局域网防火墙是否放行 %d）", addr, err, cfg.Port)
					add("info", "%s", failHint)
					checks = append(checks, diagCheck{
						Key: "server", Title: serverTitle, Level: "fail",
						Detail: failHint,
					})
				} else {
					ms := time.Since(started).Milliseconds()
					detail := fmt.Sprintf("已连通本地服务端 %s（延迟 %d ms）", addr, ms)
					level := "ok"
					add("ok", "连接 %s 成功（%d ms）", addr, ms)
					if diagMode == connModeLAN {
						add("info", "本机出口 %s → %s", conn.LocalAddr(), conn.RemoteAddr())
						if gatewayTLSErr := checkGatewayTLS(conn, cfg); gatewayTLSErr != nil {
							hint := gatewayErrorHint(gatewayTLSErr)
							if hint == "" {
								hint = "请确认端口对应房主的 HTTPS 登录网关。"
							}
							level = "fail"
							detail = addr + " TCP 已连通，TLS 失败。" + hint
							add("fail", "%s (%v)", detail, gatewayTLSErr)
						} else {
							canFixEndpoint = true
							detail = fmt.Sprintf("已连通局域网服务端 %s（延迟 %d ms），TLS 校验通过", addr, ms)
							add("ok", "%s", detail)
						}
					}
					conn.Close()
					checks = append(checks, diagCheck{
						Key: "server", Title: serverTitle, Level: level,
						Detail: detail,
					})
				}
			}
		}
	}

	if overrideErr != nil {
		canFixEndpoint = false
	} else if lanAddrMissing {
		add("info", "尚未填写局域网服务器地址，登录启动时将按所填内网 IP 自动配置 hosts")
		checks = append(checks, diagCheck{
			Key: "hosts", Title: "Hosts 域名映射", Level: "ok",
			Detail: "填写局域网服务器地址后，启动游戏时将自动配置",
		})
	} else if diagMode == connModeLAN && plan.HostsIP == "127.0.0.1" {
		add("info", "局域网反代模式（目标 %s:%d），启动游戏时将自动配置本地代理映射", cfg.Host, cfg.Port)
		checks = append(checks, diagCheck{
			Key: "hosts", Title: "Hosts 域名映射", Level: "ok",
			Detail: "局域网反代模式，启动游戏时将自动配置本地代理映射",
		})
	} else if plan.IP == "" {
		add("warn", "服务器地址解析失败，暂无法核对 hosts 映射")
		checks = append(checks, diagCheck{
			Key: "hosts", Title: "Hosts 域名映射", Level: "warn",
			Detail: "服务器地址未解析，暂无法检查 Hosts 映射",
		})
	} else if !canFixEndpoint {
		add("info", "尚未验证房主网关，保留当前 Hosts 映射")
	} else {
		wantIP := plan.HostsIP
		add("info", "客户端固定访问 %s:443，hosts 应指向 %s", rf4HostRU, wantIP)
		hostsOK, notes := inspectHostsFile(wantIP)
		if hostsOK {
			add("ok", "hosts 映射正确")
		} else {
			add("warn", "hosts 映射不正确: %s（启动器点启动时会自动提权修正）", strings.Join(notes, "；"))
		}
		dnsGot := ""
		if ips, err := net.LookupIP(rf4HostRU); err != nil {
			add("warn", "系统解析 %s 失败: %v", rf4HostRU, err)
		} else if len(ips) > 0 {
			dnsGot = ips[0].String()
			if dnsGot != wantIP {
				add("warn", "系统解析 %s = %s，与 hosts 期望的 %s 不一致（可能有 DNS 缓存或安全软件拦截）", rf4HostRU, dnsGot, wantIP)
			} else {
				add("ok", "系统解析 %s → %s", rf4HostRU, dnsGot)
			}
		}
		switch {
		case !hostsOK:
			fixPlan.FixHosts = true
			fixPlan.HostsIP = wantIP
			checks = append(checks, diagCheck{
				Key: "hosts", Title: "Hosts 域名映射", Level: "warn", Fixable: true,
				Detail: fmt.Sprintf("%s（应指向 %s）", strings.Join(notes, "；"), wantIP),
			})
		case dnsGot != "" && dnsGot != wantIP:
			fixPlan.FixHosts = true
			fixPlan.HostsIP = wantIP
			checks = append(checks, diagCheck{
				Key: "hosts", Title: "Hosts 域名映射", Level: "warn", Fixable: true,
				Detail: fmt.Sprintf("Hosts 已配置，但系统 DNS 仍解析为 %s（可一键刷新 DNS 缓存）", dnsGot),
			})
		default:
			checks = append(checks, diagCheck{
				Key: "hosts", Title: "Hosts 域名映射", Level: "ok",
				Detail: fmt.Sprintf("api.rf4game.ru / .com → %s", wantIP),
			})
		}
	}

	var certThumb string
	if !skipEndpoint {
		cert, certErr := configCertificate(cfg)
		switch {
		case certErr != nil && strings.TrimSpace(packagedCertB64) != "":
			add("warn", "证书不可用（%v），内置证书也无法使用", certErr)
			checks = append(checks, diagCheck{
				Key: "cert", Title: "HTTPS 证书信任", Level: "fail",
				Detail: fmt.Sprintf("证书加载失败：%v", certErr),
			})
		case certErr != nil:
			add("fail", "证书文件不可用: %v（%s）", certErr, cfg.Cert)
			checks = append(checks, diagCheck{
				Key: "cert", Title: "HTTPS 证书信任", Level: "fail",
				Detail: fmt.Sprintf("证书文件不可用（%s）", cfg.Cert),
			})
		default:
			certThumb = certSHA1(cert)
			left := time.Until(cert.NotAfter)
			switch {
			case left <= 0:
				add("fail", "证书已过期: %s，请检查远程配置或重新签发服务端证书", cert.NotAfter.Format("2006-01-02"))
				checks = append(checks, diagCheck{
					Key: "cert", Title: "HTTPS 证书信任", Level: "fail",
					Detail: fmt.Sprintf("证书已于 %s 过期，请联系服主更新证书", cert.NotAfter.Format("2006-01-02")),
				})
			case left < 30*24*time.Hour:
				add("warn", "证书即将到期: %s（剩 %d 天）", cert.NotAfter.Format("2006-01-02"), int(left.Hours()/24))
			default:
				add("ok", "证书有效: 到期 %s", cert.NotAfter.Format("2006-01-02"))
			}
			if certInStore(certThumb) {
				add("ok", "证书已安装到「受信任的根证书颁发机构」")
				if left > 0 {
					checks = append(checks, diagCheck{
						Key: "cert", Title: "HTTPS 证书信任", Level: "ok",
						Detail: fmt.Sprintf("已信任且有效（到期 %s）", cert.NotAfter.Format("2006-01-02")),
					})
				}
			} else if !canFixEndpoint {
				add("info", "尚未验证房主网关，跳过证书安装建议")
			} else {
				add("warn", "证书未安装到受信任根存储（启动器点启动时会自动安装）")
				if left > 0 {
					fixPlan.FixCert = true
					fixPlan.CertConfig = cfg
					checks = append(checks, diagCheck{
						Key: "cert", Title: "HTTPS 证书信任", Level: "warn", Fixable: true,
						Detail: "证书有效但尚未安装到系统受信任根证书（可一键安装）",
					})
				}
			}
		}
	}
	activeCache, primaryCache, primaryErr, cacheWritable := resolveRuntimeCacheInfo()
	add("info", "证书与配置缓存目录: %s", activeCache)
	if !cacheWritable {
		add("fail", "证书/配置缓存目录不可写（%s）: %v", activeCache, primaryErr)
		checks = append(checks, diagCheck{
			Key: "cache", Title: "证书缓存目录", Level: "fail",
			Detail: fmt.Sprintf("无法写入 %s（%v）", activeCache, primaryErr),
		})
	} else if primaryErr != nil && !strings.EqualFold(activeCache, primaryCache) {
		add("warn", "默认缓存目录不可写（%s: %v），已自动回退到 %s", primaryCache, primaryErr, activeCache)
	}

	if diagMode == connModeLAN {
		switch {
		case lanAddrMissing:
			// 局域网尚未填写目标地址时不需要检测本机 443 端口
		case plan.IP != "" && plan.UseProxy:
			o := getOwner443(plan.HostsIP)
			if o.Listening {
				if o.IsProxy || probePort443TLS(certThumb) == "ours" {
					add("ok", "本机登录代理正在运行（127.0.0.1:443 → %s:%d，PID %d）", plan.ProxyHost, cfg.Port, o.PID)
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 代理", Level: "ok",
						Detail: fmt.Sprintf("本机登录代理正在运行（→ %s:%d）", plan.ProxyHost, cfg.Port),
					})
				} else {
					add("fail", "%s", formatPort443ConflictReport(o, true))
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 代理", Level: "fail",
						Detail: formatPort443ConflictDetail(o, true),
					})
				}
			} else {
				switch probePort443TLS(certThumb) {
				case "ours":
					add("ok", "本机登录代理正在运行（127.0.0.1:443 → %s:%d）", plan.ProxyHost, cfg.Port)
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 代理", Level: "ok",
						Detail: fmt.Sprintf("本机登录代理正在运行（→ %s:%d）", plan.ProxyHost, cfg.Port),
					})
				case "other":
					add("fail", "本机 443 被其他未知程序占用，登录代理无法启动；请在任务管理器排查并杀掉占用 443 的进程后重试")
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 代理", Level: "fail",
						Detail: "本机 443 被其他未知程序占用，登录代理无法启动；请在任务管理器排查并杀掉占用 443 的进程后重试",
					})
				default:
					add("warn", "本机 443 当前没有监听：点「启动游戏加入服务器」后启动器才会起代理；如果点了启动还是连不上，请把日志一并发回")
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 代理", Level: "ok",
						Detail: "443 端口空闲，启动游戏时将自动开启本机代理",
					})
				}
			}
		case plan.IP != "":
			add("info", "局域网模式直连目标 443（%s），无需检测本机 443 端口", plan.IP)
		}
	} else {
		switch {
		case plan.IP == "":
			add("warn", "服务器地址解析失败，无法判断是否需要本机 443 反代")
			checks = append(checks, diagCheck{
				Key: "port443", Title: "本机 443 端口", Level: "warn",
				Detail: "服务器地址未解析，暂未检测 443 端口状态",
			})
		case plan.UseProxy:
			o := getOwner443(plan.HostsIP)
			if o.Listening {
				if o.IsProxy || probePort443TLS(certThumb) == "ours" {
					add("ok", "本机登录代理正在运行（127.0.0.1:443 → %s:%d，PID %d）", plan.ProxyHost, cfg.Port, o.PID)
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 端口", Level: "ok",
						Detail: fmt.Sprintf("本机登录代理正在运行（→ %s:%d）", plan.ProxyHost, cfg.Port),
					})
				} else {
					add("fail", "%s", formatPort443ConflictReport(o, true))
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 端口", Level: "fail",
						Detail: formatPort443ConflictDetail(o, true),
					})
				}
			} else {
				switch probePort443TLS(certThumb) {
				case "ours":
					add("ok", "本机登录代理正在运行（127.0.0.1:443 → %s:%d）", plan.ProxyHost, cfg.Port)
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 端口", Level: "ok",
						Detail: fmt.Sprintf("本机登录代理正在运行（→ %s:%d）", plan.ProxyHost, cfg.Port),
					})
				case "other":
					add("fail", "本机 443 被其他未知程序占用，登录代理无法启动；请在任务管理器排查并杀掉占用 443 的进程后重试")
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 端口", Level: "fail",
						Detail: "本机 443 被其他未知程序占用，登录代理无法启动；请在任务管理器排查并杀掉占用 443 的进程后重试",
					})
				default:
					add("warn", "本机 443 当前没有监听：点「启动游戏加入服务器」后启动器才会起代理；如果点了启动还是连不上，请把日志一并发回")
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 端口", Level: "ok",
						Detail: "443 端口空闲，启动游戏时将自动开启本机代理",
					})
				}
			}
		case !plan.Local:
			add("ok", "目标是远端 443，客户端直连 %s，无需占用本机 443", plan.IP)
			checks = append(checks, diagCheck{
				Key: "port443", Title: "本机 443 端口", Level: "ok",
				Detail: fmt.Sprintf("直连远端 %s:443，无需占用本机 443", plan.IP),
			})
		default:
			addr := net.JoinHostPort(plan.IP, "443")
			o := getOwner443(plan.IP)
			switch {
			case o.Listening && o.IsServer:
				detail := fmt.Sprintf("本机 443 已由服务端 %s (PID %d) 正常监听", o.ProcName, o.PID)
				if o.ExePath != "" {
					add("ok", "%s（%s）", detail, o.ExePath)
				} else {
					add("ok", "%s", detail)
				}
				checks = append(checks, diagCheck{
					Key: "port443", Title: "本机 443 端口", Level: "ok",
					Detail: detail,
				})
			case o.Listening:
				add("fail", "%s", formatPort443ConflictReport(o, false))
				checks = append(checks, diagCheck{
					Key: "port443", Title: "本机 443 端口", Level: "fail",
					Detail: formatPort443ConflictDetail(o, false),
				})
			default:
				if conn, err := net.DialTimeout("tcp", addr, 800*time.Millisecond); err != nil {
					add("fail", "本机 443 未监听（%s 无法连接）：请先在「服务器管理」启动服务端 gateway.exe", addr)
					checks = append(checks, diagCheck{
						Key: "port443", Title: "本机 443 端口", Level: "fail",
						Detail: fmt.Sprintf("本机 443 未监听，请先在「服务器管理」启动服务端（gateway.exe）"),
					})
				} else {
					conn.Close()
					if probePort443TLS(certThumb) == "ours" {
						add("ok", "本机网关 %s 正在监听，无需启动 443 反代", addr)
						checks = append(checks, diagCheck{
							Key: "port443", Title: "本机 443 端口", Level: "ok",
							Detail: fmt.Sprintf("本机网关 %s 监听正常", addr),
						})
					} else {
						add("fail", "本机 443 正被其他未知程序占用，并非服务端 gateway.exe；请在任务管理器排查并杀掉占用 443 的进程后重试")
						checks = append(checks, diagCheck{
							Key: "port443", Title: "本机 443 端口", Level: "fail",
							Detail: "本机 443 正被其他未知程序占用，并非服务端 gateway.exe；请杀掉占用 443 的进程后重试",
						})
					}
				}
			}
		}
	}

	game := cfg.GamePath
	if strings.TrimSpace(opts.GamePathOverride) != "" {
		if g, err := normalizeGamePath(opts.GamePathOverride); err == nil {
			game = g
		}
	}
	if quickIsGameExe(game) {
		add("ok", "游戏可执行文件: %s", game)
		checks = append(checks, diagCheck{
			Key: "game", Title: "游戏目录", Level: "ok",
			Detail: game,
		})
	} else if found := findGame(); found != "" {
		add("warn", "配置里的游戏路径不可用（%q），自动查到 %s；在窗口里重新选择后会保存", game, found)
		game = found
		fixPlan.FixGamePath = true
		fixPlan.AutoGamePath = found
		fixPlan.ConfigPath = cfgPath
		checks = append(checks, diagCheck{
			Key: "game", Title: "游戏目录", Level: "warn", Fixable: true,
			Detail: "未配置目录，已自动检测到：" + found,
		})
	} else {
		add("fail", "找不到 rf4_x64.exe：请在启动器窗口点「浏览…」选择游戏文件")
		game = ""
		checks = append(checks, diagCheck{
			Key: "game", Title: "游戏目录", Level: "fail",
			Detail: "未找到 rf4_x64.exe，请返回点击「浏览…」手动选择",
		})
	}
	running := gameRunning()
	if game == "" {
		checks = append(checks, diagCheck{
			Key: "dll", Title: "客户端 DLL", Level: "warn",
			Detail: "未定位游戏目录，暂未检查 GameAssembly.dll",
		})
	} else {
		if step, err := checkClientDLL(game, false); err != nil {
			add("fail", "客户端 DLL 检查失败: %v", err)
			checks = append(checks, diagCheck{
				Key: "dll", Title: "客户端 DLL", Level: "fail",
				Detail: fmt.Sprintf("客户端 DLL 检查失败：%v", err),
			})
		} else if step == nil {
			add("ok", "GameAssembly.dll 为原始版本")
			checks = append(checks, diagCheck{
				Key: "dll", Title: "客户端 DLL", Level: "ok",
				Detail: "GameAssembly.dll 为官方原始版本",
			})
		} else {
			add("warn", "GameAssembly.dll 被第三方登录器改过，启动器会自动备份并还原（需要先退出游戏）")
			if running {
				checks = append(checks, diagCheck{
					Key: "dll", Title: "客户端 DLL", Level: "warn",
					Detail: "GameAssembly.dll 被第三方改动，请先退出游戏后再修复",
				})
			} else {
				fixPlan.FixDLL = true
				fixPlan.DLLGamePath = game
				checks = append(checks, diagCheck{
					Key: "dll", Title: "客户端 DLL", Level: "warn", Fixable: true,
					Detail: "GameAssembly.dll 被第三方改动，可一键备份并还原",
				})
			}
		}
	}
	if running {
		add("warn", "游戏正在运行：涉及 DLL 还原时需要先退出游戏")
	}

	add("info", "配置文件: %s", cfgPath)
	if raw, err := os.ReadFile(cfgPath); err != nil {
		if os.IsNotExist(err) {
			add("info", "未发现本地 join.json，当前使用启动器内置配置")
		} else {
			add("warn", "读不到配置文件（%v），启动器会使用内置默认配置", err)
			fixPlan.FixConfig = true
			fixPlan.ConfigPath = cfgPath
			checks = append(checks, diagCheck{
				Key: "config", Title: "本地配置文件", Level: "warn", Fixable: true,
				Detail: fmt.Sprintf("无法读取配置文件（%v），可一键恢复默认", err),
			})
		}
	} else {
		var parsed config
		if err := json.Unmarshal([]byte(strings.TrimPrefix(string(raw), "\ufeff")), &parsed); err != nil {
			add("warn", "配置文件格式损坏，启动器会自动还原")
			fixPlan.FixConfig = true
			fixPlan.ConfigPath = cfgPath
			checks = append(checks, diagCheck{
				Key: "config", Title: "本地配置文件", Level: "warn", Fixable: true,
				Detail: "本地 join.json 格式损坏，可一键重置为内置默认",
			})
		} else if issue := validateConfigContent(parsed); issue != "" {
			add("warn", "配置文件内容异常（%s），启动器会自动还原", issue)
			fixPlan.FixConfig = true
			fixPlan.ConfigPath = cfgPath
			checks = append(checks, diagCheck{
				Key: "config", Title: "本地配置文件", Level: "warn", Fixable: true,
				Detail: fmt.Sprintf("本地 join.json 内容异常（%s），可一键重置", issue),
			})
		} else {
			add("ok", "配置文件正常")
		}
	}

	for _, fh := range opts.FixHistory {
		add(fh.level, "%s", fh.text)
	}

	fails, warns := 0, 0
	for _, item := range items {
		switch item.level {
		case "fail":
			fails++
		case "warn":
			warns++
		}
	}
	sortDiagChecks(checks)
	checkFails, checkWarns, checkOKs := 0, 0, 0
	for _, c := range checks {
		switch c.Level {
		case "fail":
			checkFails++
		case "warn":
			checkWarns++
		case "ok":
			checkOKs++
		}
	}

	report := renderDiagnoseReport(items, fails, warns)
	reportPath, saveErr := writeDiagnoseReport(report)
	serverAddr := canonicalServer(cfg.Host, cfg.Port)
	if skipEndpoint {
		serverAddr = ""
	}
	return diagnoseSummary{
		Items:      items,
		Fails:      fails,
		Warns:      warns,
		Report:     report,
		ReportPath: reportPath,
		SaveErr:    saveErr,
		ServerAddr: serverAddr,
		Mode:       diagMode,
		Checks:     checks,
		CheckFails: checkFails,
		CheckWarns: checkWarns,
		CheckOKs:   checkOKs,
		FixPlan:    fixPlan,
	}
}

func executeDiagnoseFixes(plan diagFixPlan, opts *diagOptions) (fixed []string, failed []string, updatedGame string) {
	if plan.FixConfig && strings.TrimSpace(plan.ConfigPath) != "" {
		_ = ensureConfigFile(plan.ConfigPath)
		fixed = append(fixed, "本地配置文件")
	}
	if plan.FixGamePath && strings.TrimSpace(plan.AutoGamePath) != "" {
		cfgPath := strings.TrimSpace(plan.ConfigPath)
		if cfgPath == "" {
			cfgPath = configPath()
		}
		cfg, _ := loadConfigAt(cfgPath, exeDir())
		cfg.GamePath = plan.AutoGamePath
		if err := saveConfig(cfgPath, cfg); err != nil {
			failed = append(failed, "保存游戏目录失败: "+err.Error())
		} else {
			updatedGame = filepath.Dir(plan.AutoGamePath)
			fixed = append(fixed, "游戏目录")
			if opts != nil {
				opts.GamePathOverride = plan.AutoGamePath
			}
		}
	}
	if plan.FixCert {
		certCfg := plan.CertConfig
		if err := materializeRuntimeCertificate(&certCfg); err != nil {
			failed = append(failed, "准备 HTTPS 证书失败: "+err.Error())
		} else if err := ensureCert(certCfg.Cert); err != nil {
			failed = append(failed, "安装 HTTPS 证书失败: "+err.Error())
		} else {
			fixed = append(fixed, "HTTPS 证书")
		}
	}
	if plan.FixHosts && strings.TrimSpace(plan.HostsIP) != "" {
		ok, _ := inspectHostsFile(plan.HostsIP)
		if !ok {
			if err := runElevated(plan.HostsIP); err != nil {
				failed = append(failed, "修改 Hosts 失败: "+err.Error())
			} else if ok2, notes := verifyHostsWithRetry(plan.HostsIP); !ok2 {
				failed = append(failed, "Hosts 写入校验未通过: "+strings.Join(notes, "；"))
			} else {
				flushDNSCache()
				fixed = append(fixed, "Hosts 映射")
			}
		} else {
			flushDNSCache()
			fixed = append(fixed, "DNS 缓存")
		}
	}
	if plan.FixDLL && strings.TrimSpace(plan.DLLGamePath) != "" {
		if gameRunning() {
			failed = append(failed, "游戏正在运行，请先退出游戏再还原 GameAssembly.dll")
		} else if _, err := checkClientDLL(plan.DLLGamePath, true); err != nil {
			failed = append(failed, "还原 GameAssembly.dll 失败: "+err.Error())
		} else {
			fixed = append(fixed, "GameAssembly.dll")
		}
	}
	return fixed, failed, updatedGame
}

func applyDiagnoseFix(plan diagFixPlan, opts diagOptions) diagFixResult {
	fixed, failed, updatedGame := executeDiagnoseFixes(plan, &opts)
	var history []diagItem
	for _, f := range fixed {
		history = append(history, diagItem{level: "ok", text: "一键修复成功: " + f})
	}
	for _, e := range failed {
		history = append(history, diagItem{level: "fail", text: "一键修复失败: " + e})
	}
	opts.FixHistory = history
	refreshed := collectDiagnose(opts)
	return diagFixResult{
		Fixed:       fixed,
		Failed:      failed,
		UpdatedGame: updatedGame,
		Refreshed:   refreshed,
	}
}

func flushDNSCache() {
	cmd := exec.Command("ipconfig.exe", "/flushdns")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}

func isHTTPURL(path string) bool {
	low := strings.ToLower(strings.TrimSpace(path))
	return strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://")
}

// openBrowserURL 在独立进程里通过 rundll32 FileProtocolHandler 拉起默认浏览器（不设置 HideWindow，
// 避免 SW_HIDE 影响浏览器/协议处理器窗口），失败时再回退 explorer.exe。
func openBrowserURL(url string) {
	if err := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start(); err == nil {
		return
	} else {
		logfAsync("rundll32 打开浏览器 %q 失败: %v", url, err)
	}
	if err := exec.Command("explorer.exe", url).Start(); err != nil {
		logfAsync("explorer 打开浏览器 %q 失败: %v", url, err)
	}
}

func openFileWithShell(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	if isHTTPURL(path) {
		launchBrowserURL(path)
		return
	}
	go func(target string) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		const coinitApartmentThreaded = 0x2
		const coinitDisableOLE1DDE = 0x4
		hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
		if hr == 0 || hr == 1 {
			defer procCoUninitialize.Call()
		}
		verb, _ := windows.UTF16PtrFromString("open")
		file, _ := windows.UTF16PtrFromString(target)
		ret, _, err := procShellExe.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, swShow)
		if ret > 32 {
			return
		}
		logfAsync("ShellExecuteW 打开 %q 失败 (ret=%d, err=%v)", target, ret, err)
		if exErr := exec.Command("explorer.exe", target).Start(); exErr != nil {
			logfAsync("explorer 打开 %q 失败: %v", target, exErr)
		}
	}(path)
}

// port443State 判断本机 443 的监听者：ours（本包代理）/ other（被占用）/ none（没人监听）。
func port443State(certThumb string) string {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:443", 800*time.Millisecond)
	if err != nil {
		return "none"
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	tconn := tls.Client(conn, &tls.Config{InsecureSkipVerify: true, ServerName: rf4HostRU})
	if err := tconn.Handshake(); err != nil {
		return "other"
	}
	peers := tconn.ConnectionState().PeerCertificates
	if len(peers) == 0 {
		return "other"
	}
	gotThumb := certSHA1(peers[0])
	if certThumb != "" && strings.EqualFold(gotThumb, certThumb) {
		return "ours"
	}
	if crtPath, _, err := proxyCertPaths(); err == nil {
		if proxyCert, err := readCertificate(crtPath); err == nil && strings.EqualFold(gotThumb, certSHA1(proxyCert)) {
			return "ours"
		}
	}
	return "other"
}

func gameRunning() bool {
	cmd := exec.Command("tasklist.exe", "/FI", "IMAGENAME eq rf4_x64.exe", "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	return err == nil && strings.Contains(strings.ToLower(string(out)), "rf4_x64.exe")
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	return h == "localhost" || net.ParseIP(h).IsLoopback()
}

// logTailInfo 记录启动器日志位置，方便判断启动器最后一次运行到哪一步。
func logTailInfo(add func(level, format string, args ...any)) {
	path := filepath.Join(exeDir(), logFileName)
	if st, err := os.Stat(path); err == nil {
		add("info", "启动器日志: %s（最后修改 %s，%d 字节）", path, st.ModTime().Format("2006-01-02 15:04:05"), st.Size())
	} else {
		add("info", "启动器日志: 未找到（说明启动器还没在这台电脑上运行过）")
	}
}

func renderDiagnoseReport(items []diagItem, fails, warns int) string {
	var b strings.Builder
	b.WriteString(joinText("RF4 诊断报告") + "\n")
	b.WriteString(joinText("生成时间") + ": " + time.Now().Format("2006-01-02 15:04:05") + "\n")
	b.WriteString(joinText("系统") + ": " + osVersion() + "\n")
	b.WriteString(joinText("程序") + ": " + exeInfo() + "\n")
	b.WriteString(strings.Repeat("-", 48) + "\n")
	for _, item := range items {
		b.WriteString(item.String() + "\n")
	}
	b.WriteString(strings.Repeat("-", 48) + "\n")
	b.WriteString(joinText("结论") + ": " + joinTextf("阻断性问题 %d 个，待修复项 %d 个", fails, warns) + "\n")
	return b.String()
}

func writeDiagnoseReport(text string) (string, error) {
	candidates := []string{filepath.Join(exeDir(), diagnoseReportName)}
	if cache, err := os.UserCacheDir(); err == nil {
		candidates = append(candidates, filepath.Join(cache, logFallbackDir, diagnoseReportName))
	}
	for _, path := range candidates {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			continue
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("exe 同目录与 %%LOCALAPPDATA%% 都不可写")
}
