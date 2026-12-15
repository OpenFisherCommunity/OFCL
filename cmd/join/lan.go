//go:build windows

package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"golang.org/x/sys/windows"
)

// 分类只影响提示，保留原错误用于诊断报告。HTTP 登录拒绝仍交给登录流程处理。
func gatewayErrorHint(err error) string {
	var verify *tls.CertificateVerificationError
	var network net.Error
	var dns *net.DNSError
	var record tls.RecordHeaderError
	switch {
	case errors.As(err, &verify), errors.As(err, &x509.UnknownAuthorityError{}), errors.As(err, &x509.HostnameError{}), errors.As(err, &x509.CertificateInvalidError{}):
		return workflowText("证书校验失败，请核对房主地址、系统时间和房主提供的联机包。", "Certificate check failed. Check the host address, system clock and host’s client package.",
			"Certificat refusé. Vérifiez l’adresse, l’heure et le paquet fourni par l’hôte.", "Ошибка сертификата. Проверьте адрес, время и пакет подключения хоста.")
	case errors.As(err, &dns):
		return workflowText("地址解析失败，请填写房主的虚拟 IP。", "Name lookup failed. Enter the host’s virtual IP.",
			"Adresse introuvable. Entrez l’IP virtuelle de l’hôte.", "Адрес не найден. Введите виртуальный IP хоста.")
	case errors.Is(err, windows.WSAECONNREFUSED):
		return workflowText("连接被拒绝，请房主检查登录网关是否已启动，并核对监听地址和端口。", "Connection refused. Check the host’s gateway, listening address and port.",
			"Connexion refusée. Vérifiez la passerelle, l’adresse d’écoute et le port.", "Подключение отклонено. Проверьте шлюз, адрес и порт хоста.")
	case errors.Is(err, windows.WSAEHOSTUNREACH), errors.Is(err, windows.WSAENETUNREACH):
		return workflowText("地址不可达，请检查组网工具是否在线、双方是否在同一虚拟网络。", "Host unreachable. Check that both peers are on the same virtual network.",
			"Hôte inaccessible. Vérifiez le réseau virtuel des deux postes.", "Хост недоступен. Проверьте виртуальную сеть обоих игроков.")
	case errors.As(err, &network) && network.Timeout():
		return workflowText("连接超时，请检查双方组网状态、房主端口及防火墙规则。", "Timed out. Check the virtual network, host port and firewall.",
			"Délai dépassé. Vérifiez le réseau virtuel, le port et le pare-feu.", "Время ожидания истекло. Проверьте сеть, порт и брандмауэр.")
	case errors.As(err, &record), errors.Is(err, http.ErrSchemeMismatch):
		return workflowText("请核对端口，应填写房主的 HTTPS 登录端口。", "Check the host’s HTTPS login port.",
			"Vérifiez le port de connexion HTTPS de l’hôte.", "Проверьте порт входа HTTPS на хосте.")
	}
	return ""
}

// 在已连通的同一条 TCP 连接上复用登录的 TLS 校验，不发送账号、口令或会话。
func checkGatewayTLS(conn net.Conn, cfg config) error {
	tlsCfg, err := loginTLSConfig(cfg)
	if err != nil {
		return err
	}
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return tls.Client(conn, tlsCfg).Handshake()
}

// 本机开服可用回环监听。诊断里单独提示这种配置无法让其他机器直接加入。
func hostLANNotes(sum serverConfigSummary, add func(string, string, ...any)) {
	if !sum.Loaded {
		return
	}
	for _, service := range []struct{ name, addr string }{
		{"登录", sum.LoginAddr}, {"实时", sum.RealtimeAddr},
	} {
		host, port, err := net.SplitHostPort(service.addr)
		if err != nil {
			continue
		}
		switch {
		case isLoopbackHost(host):
			add("warn", "房主%s端口 %s 仅监听本机回环，其他玩家无法通过虚拟 IP 直连", service.name, port)
		case host == "" || net.ParseIP(host).IsUnspecified():
			add("info", "房主%s端口配置为 %s，联机时请确认组网工具及防火墙允许该端口", service.name, port)
		default:
			add("info", "房主%s监听地址为 %s，请核对是否绑定组网工具的网卡", service.name, service.addr)
		}
	}
}

func lanDialFailure(addr string, local bool, err error) string {
	if local {
		return fmt.Sprintf("%s 属于本机网卡，请核对是否误填了自己的 IP。", addr)
	}
	if hint := gatewayErrorHint(err); hint != "" {
		return addr + " · " + hint
	}
	return fmt.Sprintf("无法连接局域网服务端 %s（请确认房主服务端已启动且房主防火墙放行端口）", addr)
}

func serverUnavailableHint(cfg config, err error) string {
	addr := canonicalServer(cfg.Host, cfg.Port) + " · "
	if isLoopbackHost(cfg.Host) {
		return addr + workflowText("本机登录网关未就绪，请启动服务端并核对端口后重试。",
			"Local gateway unavailable. Start the server and check the port before retrying.",
			"Passerelle locale indisponible. Démarrez le serveur et vérifiez le port avant de réessayer.",
			"Локальный шлюз недоступен. Запустите сервер, проверьте порт и повторите попытку.")
	}
	if hint := gatewayErrorHint(err); hint != "" {
		return addr + hint
	}
	return addr + workflowText("无法验证房主的登录网关，请确认房主已开服并核对地址和端口。",
		"Cannot verify the host’s gateway. Check that the host started the server and confirm the address and port.",
		"Passerelle de l’hôte inaccessible. Vérifiez que le serveur est démarré et confirmez l’adresse et le port.",
		"Не удалось проверить шлюз хоста. Проверьте запуск сервера, адрес и порт.")
}
