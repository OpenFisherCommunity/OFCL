// Package launchercfg reads the small part of the rf4ss config that the
// launcher needs. The server owns the full schema; unknown fields are ignored.
package launchercfg

import (
	"fmt"
	"net"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	DefaultAdminUsername = "admin"
	DefaultAdminPassword = "admin123"
	DefaultAdminAddr     = "127.0.0.1:8080"
	DefaultGameRegion    = "CN"
	DefaultLoginDomain   = "api.rf4game.ru"
)

type Config struct {
	Launcher Launcher `yaml:"launcher"`
	Gateway  Gateway  `yaml:"gateway"`
	Admin    Admin    `yaml:"admin"`
	Game     Game     `yaml:"game"`
	// SQLite 只读 sqlite.path：launcher 需要知道主库位置才能在做 seed 前
	// 备份 data 目录并清掉旧版残留的 WAL 旁路文件。launcher 不打开这个库，
	// 只按文件路径操作，仓库边界（不读 SQLite）不变。
	SQLite SQLite `yaml:"sqlite"`
}

// SQLite 是 rf4ss 主库路径声明；其余字段由服务端自己解释。
type SQLite struct {
	Path string `yaml:"path"`
}

type Launcher struct {
	GamePath    string `yaml:"game_path"`
	GameRegion  string `yaml:"game_region"`
	HostsSwitch bool   `yaml:"hosts_switch"`
}

type Gateway struct {
	LoginDomain     string `yaml:"login_domain"`
	LoginAddr       string `yaml:"login_addr"`
	LoginCompatAddr string `yaml:"login_compat_addr"`
	RealtimeAddr    string `yaml:"realtime_addr"`
	ObsAddr         string `yaml:"obs_addr"`
	PortalAddr      string `yaml:"portal_addr"`
	TunnelAddr      string `yaml:"tunnel_addr"`
	Tunnel          struct {
		Addr string `yaml:"addr"`
	} `yaml:"tunnel"`
}

type Admin struct {
	HTTPAddr string `yaml:"http_addr"`
	ObsAddr  string `yaml:"obs_addr"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// Game 只读 launcher 诊断需要的字段：隧道口与观测口在游戏逻辑进程上，
// 而它们恰好是最容易和别的程序撞车的两个（9401 隧道、9502 观测）。
type Game struct {
	ObsAddr string `yaml:"obs_addr"`
	Tunnel  struct {
		Addr string `yaml:"addr"`
	} `yaml:"tunnel"`
}

func Defaults() *Config {
	return &Config{
		Launcher: Launcher{GameRegion: DefaultGameRegion},
		Gateway: Gateway{
			LoginDomain:  DefaultLoginDomain,
			LoginAddr:    ":443",
			RealtimeAddr: ":9341",
			ObsAddr:      ":9501",
		},
		Admin: Admin{
			HTTPAddr: DefaultAdminAddr,
			ObsAddr:  ":9503",
			Username: DefaultAdminUsername,
			Password: DefaultAdminPassword,
		},
	}
}

func Load(path string) (*Config, error) {
	cfg := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取配置 %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("解析配置 %s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if strings.TrimSpace(c.Admin.HTTPAddr) == "" {
		return fmt.Errorf("admin.http_addr 未配置")
	}
	if _, _, err := net.SplitHostPort(strings.TrimSpace(c.Admin.HTTPAddr)); err != nil {
		return fmt.Errorf("admin.http_addr 无效: %w", err)
	}
	if strings.TrimSpace(c.Gateway.LoginDomain) == "" {
		return fmt.Errorf("gateway.login_domain 未配置")
	}
	if strings.TrimSpace(c.Launcher.GameRegion) == "" {
		c.Launcher.GameRegion = DefaultGameRegion
	}
	return nil
}

// DefaultSQLitePath 与 rf4ss 的默认值一致：相对工作目录的 data/rf4server.db。
const DefaultSQLitePath = "data/rf4server.db"

// SQLitePath 返回主库路径；未配置时回落到 rf4ss 的默认值，
// 这样老 config.yaml 不写 sqlite 段也能被正确保护。
func (c *Config) SQLitePath() string {
	if path := strings.TrimSpace(c.SQLite.Path); path != "" {
		return path
	}
	return DefaultSQLitePath
}

func (c *Config) EffectiveAdminCredentials() (string, string) {
	username := strings.TrimSpace(c.Admin.Username)
	if username == "" {
		return DefaultAdminUsername, DefaultAdminPassword
	}
	return username, c.Admin.Password
}

func (c *Config) AdminURL() (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(c.Admin.HTTPAddr))
	if err != nil {
		return "", fmt.Errorf("admin.http_addr 无效: %w", err)
	}
	if strings.TrimSpace(host) == "" {
		host = "127.0.0.1"
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port), nil
}

func (c *Config) LoginDomains() []string {
	primary := strings.TrimSpace(c.Gateway.LoginDomain)
	if primary == "" {
		primary = DefaultLoginDomain
	}
	fallback := "api.rf4game.com"
	if strings.EqualFold(primary, fallback) {
		return []string{primary}
	}
	return []string{primary, fallback}
}

// GameRegion returns a normalized non-empty region for the game process.
func (c *Config) GameRegion() string {
	region := strings.TrimSpace(c.Launcher.GameRegion)
	if region == "" {
		return DefaultGameRegion
	}
	return region
}

func (c *Config) LoginAddr() string {
	if strings.TrimSpace(c.Gateway.LoginAddr) == "" {
		return ":443"
	}
	return c.Gateway.LoginAddr
}

func (c *Config) RealtimeAddr() string {
	if strings.TrimSpace(c.Gateway.RealtimeAddr) == "" {
		return ":9341"
	}
	return c.Gateway.RealtimeAddr
}

// GameTunnelAddr 是游戏逻辑进程的内部隧道口。旧配置把它写在 gateway.tunnel.addr，
// 新配置写在 game.tunnel.addr；两处都要认，否则换了写法的配置会让面板漏报 9401。
func (c *Config) GameTunnelAddr() string {
	if v := strings.TrimSpace(c.Game.Tunnel.Addr); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.Gateway.Tunnel.Addr); v != "" {
		return v
	}
	return "127.0.0.1:9401"
}

// GatewayObsAddr / GameObsAddr / AdminObsAddr 是三个进程的观测口，健康检查就打在这里。
func (c *Config) GatewayObsAddr() string {
	if strings.TrimSpace(c.Gateway.ObsAddr) == "" {
		return ":9501"
	}
	return c.Gateway.ObsAddr
}

func (c *Config) GameObsAddr() string {
	if strings.TrimSpace(c.Game.ObsAddr) == "" {
		return ":9502"
	}
	return c.Game.ObsAddr
}

func (c *Config) AdminObsAddr() string {
	if strings.TrimSpace(c.Admin.ObsAddr) == "" {
		return ":9503"
	}
	return c.Admin.ObsAddr
}
