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
}

type Admin struct {
	HTTPAddr string `yaml:"http_addr"`
	ObsAddr  string `yaml:"obs_addr"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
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
