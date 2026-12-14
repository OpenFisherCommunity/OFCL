//go:build windows

package main

import (
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 窗口交互提示与首次使用指引一样，跟随当前界面语言。
func workflowText(zh, en, fr, ru string) string {
	switch currentJoinLanguage() {
	case "en":
		return en
	case "fr":
		return fr
	case "ru":
		return ru
	default:
		return zh
	}
}

// 只做内存检查。域名仍交给后台解析，不在键入或绘制时访问网络、磁盘。
func addressProblem(host string) string {
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsUnspecified() {
			return "0.0.0.0 是服务端监听地址，连接本机请填 127.0.0.1，局域网联机请填房主实际 IP"
		}
		if !ip.IsMulticast() && !ip.Equal(net.IPv4bcast) {
			return ""
		}
	} else if strings.Trim(host, "0123456789.") != "" && !strings.Contains(host, "..") && !strings.HasPrefix(host, ".") {
		return ""
	}
	return invalidAddressHint()
}

func invalidAddressHint() string {
	return workflowText("请检查服务器地址和端口（1–65535），例如 192.168.1.20:443",
		"Check the address and port (1–65535), e.g. 192.168.1.20:443.",
		"Vérifiez l’adresse et le port (1–65535), ex. 192.168.1.20:443.",
		"Проверьте адрес и порт (1–65535), например 192.168.1.20:443.")
}

// 占位符展示实际默认端口，避免把虚拟 IP 的首段当成端口。
func lanAddressExamples(key string) string {
	port := strconv.Itoa(joinInputPort())
	return strings.NewReplacer("192.168.1.100:443", "192.168.1.100:"+port,
		"26.x.x.x:26", "26.1.2.3:"+port).Replace(joinText(key))
}

func missingLANAddress() string {
	return lanAddressExamples("当前为局域网模式，请填写房主局域网或虚拟局域网 IP（如 192.168.1.100:443 或 26.x.x.x:26）")
}

func (d *joinDialog) gameRunning() bool {
	return d.gameActive.Load() || d.server.GameClientPID() > 0
}

// 每次只指出最先需要处理的字段。按钮、鼠标点击和回车共用此判断。
func (d *joinDialog) launchProblem() (int, string) {
	if d.gameRunning() {
		return targetNone, "游戏已经在运行，请先退出当前游戏后再启动"
	}
	if d.authRevoked {
		return targetPassword, "会话已被服务端吊销（密码被修改、账号被停用或登录失效），请重新输入密码后再启动"
	}
	if strings.TrimSpace(d.fields[targetServer].value()) == "" {
		if d.connMode == connModeLAN {
			return targetServer, missingLANAddress()
		}
		return targetServer, "请填写服务器地址（本地一般为 127.0.0.1:443）"
	}
	cfg, _, err := d.collect(false)
	if err != nil {
		return targetServer, invalidAddressHint()
	}
	if msg := addressProblem(cfg.Host); msg != "" {
		return targetServer, msg
	}
	if cfg.Account == "" {
		return targetAccount, "请填写登录账号后启动游戏"
	}
	if d.session != nil && !d.sessionReady(*d.session, cfg) {
		return targetPassword, expiredHint()
	}
	if d.session == nil && strings.TrimSpace(d.fields[targetPassword].value()) == "" {
		return targetPassword, "请填写密码后启动游戏"
	}
	game := strings.Trim(strings.TrimSpace(d.fields[targetGame].value()), "\"")
	if game == "" {
		return targetGame, "请填写游戏根目录，或点击「浏览…」选择 rf4_x64.exe"
	}
	if strings.EqualFold(filepath.Ext(game), ".exe") && !strings.EqualFold(filepath.Base(game), "rf4_x64.exe") {
		return targetGame, "选择 rf4_x64.exe"
	}
	return targetNone, ""
}

func expiredHint() string {
	return workflowText("登录状态已失效，请重新输入密码。", "Session expired. Enter your password again.",
		"Session expirée. Saisissez votre mot de passe à nouveau.", "Сеанс истёк. Введите пароль снова.")
}

func (d *joinDialog) launchHint() string {
	switch d.startField {
	case targetServer:
		return workflowText("检查服务器地址", "Check server address", "Vérifier l’adresse", "Проверьте адрес")
	case targetAccount:
		return workflowText("填写玩家账号", "Enter player login", "Saisir l’identifiant", "Введите логин")
	case targetPassword:
		return workflowText("填写密码", "Enter password", "Saisir le mot de passe", "Введите пароль")
	case targetGame:
		return workflowText("选择游戏目录", "Select game folder", "Choisir le dossier du jeu", "Выберите папку игры")
	}
	return ""
}

func (d *joinDialog) resetDiagnosis() {
	d.diagSummary = nil
	d.fixStatus = ""
	d.fixStatusErr = false
}

func (d *joinDialog) clearPassword() {
	d.fields[targetPassword] = newSecretInputField("", d.fields[targetPassword].maxLen)
}

// 有破坏性或会断开连接的操作，默认焦点放在“否”。仅在明确选择“是”后继续。
func (d *joinDialog) confirmAction(title, body string) bool {
	if d.confirmFn != nil {
		return d.confirmFn(title, body)
	}
	if d.hwnd == 0 || d.isClosed() {
		return false
	}
	const yesNoWarningDefaultNo = 0x04 | 0x30 | 0x100
	text, err := windows.UTF16PtrFromString(body)
	if err != nil {
		return false
	}
	caption, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return false
	}
	answer, _, _ := procMessage.Call(d.hwnd, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(caption)), yesNoWarningDefaultNo)
	return answer == 6 && !d.isClosed()
}

func (d *joinDialog) confirmServiceChange(name string) bool {
	body := workflowText("将停止当前安装目录中的服务端组件，并断开正在使用这些组件的玩家。请确认所有玩家已退出游戏。继续吗？",
		"This stops server components in this installation and disconnects players using them. Ask players to exit first. Continue?",
		"Cette action arrête les composants de cette installation et déconnecte les joueurs qui les utilisent. Demandez-leur de quitter le jeu. Continuer ?",
		"Будут остановлены компоненты текущей установки, а подключённые игроки отключатся. Попросите их выйти из игры. Продолжить?")
	return d.confirmAction(joinText("服务器管理"), name+"\n\n"+body)
}

func gameInUseHint() string {
	return workflowText("游戏运行中。请先退出游戏，再执行此操作。", "Exit the game before performing this action.",
		"Quittez le jeu avant cette opération.", "Сначала закройте игру.")
}

func waitForTaskHint() string {
	return workflowText("请等待当前操作完成后再试。", "Wait for the current operation to finish.",
		"Attendez la fin de l’opération en cours.", "Дождитесь завершения текущей операции.")
}

func (d *joinDialog) allowClose() bool {
	if d.isClosed() {
		return false
	}
	if d.migrateBusy || d.backupBusy || d.restoring || d.fixing {
		if d.hwnd != 0 {
			messageBox(waitForTaskHint(), appTitle, mbOK|mbIconInfo)
		}
		return false
	}
	if !d.gameRunning() && !d.server.HasManagedRunning() {
		return true
	}
	body := workflowText("关闭启动器会停止它管理的服务和代理，游戏或其他玩家可能断线。若要继续游玩，请选择“否”并最小化窗口。确定退出吗？",
		"Closing stops managed services and may disconnect players. Choose No and minimize to keep playing. Exit?",
		"Fermer arrête les services gérés et peut déconnecter les joueurs. Choisissez Non puis réduisez la fenêtre pour continuer. Quitter ?",
		"Закрытие остановит службы и может отключить игроков. Чтобы продолжить игру, выберите «Нет» и сверните окно. Выйти?")
	return d.confirmAction(joinText(appTitle), body)
}

func (d *joinDialog) confirmFix(plan diagFixPlan) bool {
	var changes []string
	for _, part := range []struct {
		apply bool
		name  string
	}{
		{plan.FixConfig, "配置文件"}, {plan.FixGamePath, "游戏目录"}, {plan.FixCert, "HTTPS 证书信任"},
		{plan.FixHosts, "Hosts 域名映射"}, {plan.FixDLL, "DLL"},
	} {
		if part.apply {
			changes = append(changes, "• "+joinText(part.name))
		}
	}
	body := workflowText("将修改以下项目，是否继续？", "Apply the following changes?",
		"Appliquer les modifications suivantes ?", "Применить следующие изменения?")
	return d.confirmAction(joinText("连接诊断"), body+"\n\n"+strings.Join(changes, "\n"))
}

func (d *joinDialog) confirmRestore() bool {
	return d.confirmAction(joinText("一键还原官方配置"), workflowText(
		"将关闭登录代理，清理联机 Hosts 映射并移除相关根证书。游戏目录和存档会保留。继续还原吗？",
		"Stop the proxy, remove multiplayer Hosts entries and remove related root certificates? Game files and saves will be kept.",
		"Arrêter le proxy, effacer les entrées Hosts multijoueur et retirer les certificats associés ? Le jeu et les sauvegardes seront conservés.",
		"Остановить прокси, удалить записи Hosts и связанные сертификаты? Игра и сохранения останутся на месте."))
}

func (d *joinDialog) serverFeedback(text string, failed bool) {
	d.serverMu.Lock()
	if !d.serverBusy {
		d.serverNote, d.serverErr = text, failed
	}
	d.serverMu.Unlock()
	if failed {
		d.setError(text, targetNone)
	} else {
		d.setInfo(text)
	}
}
