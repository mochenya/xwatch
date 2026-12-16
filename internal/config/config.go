// Package config 加载并校验应用运行配置。
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// ErrInvalidConfig 表示配置无法解析或不满足运行约束。
var ErrInvalidConfig = errors.New("配置无效")

// Config 保存最终生效的运行参数。
type Config struct {
	ConfigPath string `toml:"-" json:"config_path"`
	DB         string `toml:"db" json:"db"`
	Provider   string `toml:"provider" json:"provider"`
	Teapawt    Source `toml:"teapawt" json:"teapawt"`
	FxEmbed    Source `toml:"fxembed" json:"fxembed"`
	Sync       Sync   `toml:"sync" json:"sync"`
	Log        Log    `toml:"log" json:"log"`
	MCP        MCP    `toml:"mcp" json:"mcp"`
}

// Source 保存数据源连接与限速配置。
type Source struct {
	BaseURL         string `toml:"base_url" json:"base_url"`
	UserAgent       string `toml:"user_agent" json:"user_agent"`
	Timeout         string `toml:"timeout" json:"timeout"`
	RequestInterval string `toml:"request_interval" json:"request_interval"`
}

// Sync 保存同步默认策略。
type Sync struct {
	Concurrency     int  `toml:"concurrency" json:"concurrency"`
	DefaultMaxPages int  `toml:"default_max_pages" json:"default_max_pages"`
	HydrateArticles bool `toml:"hydrate_articles" json:"hydrate_articles"`
}

// Log 保存日志级别与格式。
type Log struct {
	Level  string `toml:"level" json:"level"`
	Format string `toml:"format" json:"format"`
}

// MCP 保存 MCP HTTP 服务的监听地址、路径、鉴权与代理防护配置。
type MCP struct {
	Listen              string   `toml:"listen" json:"listen"`
	Path                string   `toml:"path" json:"path"`
	Token               string   `toml:"token" json:"token"`
	TrustedProxy        bool     `toml:"trusted_proxy" json:"trusted_proxy"`
	AllowedHosts        []string `toml:"allowed_hosts" json:"allowed_hosts"`
	AllowedOrigins      []string `toml:"allowed_origins" json:"allowed_origins"`
	AllowInsecureNoAuth bool     `toml:"allow_insecure_no_auth" json:"allow_insecure_no_auth"`
}

// Overrides 仅包含显式传入的命令行参数。
type Overrides struct {
	ConfigPath             *string
	DB                     *string
	LogLevel               *string
	LogFormat              *string
	MCPListen              *string
	MCPPath                *string
	MCPToken               *string
	MCPTrustedProxy        *bool
	MCPAllowedHosts        *[]string
	MCPAllowedOrigins      *[]string
	MCPAllowInsecureNoAuth *bool
}

// Load 按默认值、配置文件、环境变量、显式参数的顺序合并配置。
func Load(o Overrides) (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("获取用户目录: %w", err)
	}
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		configDir = filepath.Join(home, ".config")
	}
	dataDir := os.Getenv("XDG_DATA_HOME")
	if dataDir == "" {
		dataDir = filepath.Join(home, ".local", "share")
	}
	c := Config{
		ConfigPath: filepath.Join(configDir, "xwatch", "config.toml"),
		DB:         filepath.Join(dataDir, "xwatch", "xwatch.db"),
		Provider:   "teapawt",
		Teapawt:    Source{BaseURL: "https://nitter.cf", UserAgent: "xwatch/0.1", Timeout: "15s", RequestInterval: "1s"},
		FxEmbed:    Source{BaseURL: "https://api.fxtwitter.com", UserAgent: "xwatch/0.1", Timeout: "15s", RequestInterval: "200ms"},
		Sync:       Sync{Concurrency: 2, DefaultMaxPages: 5, HydrateArticles: true},
		Log:        Log{Level: "info", Format: "text"},
		MCP:        MCP{Listen: "127.0.0.1:8080", Path: "/mcp"},
	}
	explicit := false
	if v, ok := os.LookupEnv("XWATCH_CONFIG"); ok {
		c.ConfigPath = v
		explicit = true
	}
	if o.ConfigPath != nil {
		c.ConfigPath = *o.ConfigPath
		explicit = true
	}
	c.ConfigPath = expand(c.ConfigPath, home)
	if c.ConfigPath == "" {
		return Config{}, fmt.Errorf("配置文件路径不能为空: %w", ErrInvalidConfig)
	}
	if _, err = toml.DecodeFile(c.ConfigPath, &c); err != nil && (explicit || !errors.Is(err, os.ErrNotExist)) {
		return Config{}, fmt.Errorf("读取配置文件 %s: %v: %w", c.ConfigPath, err, ErrInvalidConfig)
	}
	for _, item := range []struct {
		key    string
		target *string
	}{
		{"XWATCH_DB", &c.DB},
		{"XWATCH_PROVIDER", &c.Provider},
		{"XWATCH_TEAPAWT_BASE_URL", &c.Teapawt.BaseURL},
		{"XWATCH_TEAPAWT_USER_AGENT", &c.Teapawt.UserAgent},
		{"XWATCH_TEAPAWT_TIMEOUT", &c.Teapawt.Timeout},
		{"XWATCH_TEAPAWT_REQUEST_INTERVAL", &c.Teapawt.RequestInterval},
		{"XWATCH_FXEMBED_BASE_URL", &c.FxEmbed.BaseURL},
		{"XWATCH_FXEMBED_USER_AGENT", &c.FxEmbed.UserAgent},
		{"XWATCH_FXEMBED_TIMEOUT", &c.FxEmbed.Timeout},
		{"XWATCH_FXEMBED_REQUEST_INTERVAL", &c.FxEmbed.RequestInterval},
		{"XWATCH_LOG_LEVEL", &c.Log.Level},
		{"XWATCH_LOG_FORMAT", &c.Log.Format},
		{"XWATCH_MCP_LISTEN", &c.MCP.Listen},
		{"XWATCH_MCP_PATH", &c.MCP.Path},
		{"XWATCH_MCP_TOKEN", &c.MCP.Token},
	} {
		if v, ok := os.LookupEnv(item.key); ok {
			*item.target = v
		}
	}
	for _, item := range []struct {
		key    string
		target *int
	}{{"XWATCH_SYNC_CONCURRENCY", &c.Sync.Concurrency}, {"XWATCH_SYNC_DEFAULT_MAX_PAGES", &c.Sync.DefaultMaxPages}} {
		if v, ok := os.LookupEnv(item.key); ok {
			n, e := strconv.Atoi(v)
			if e != nil {
				return Config{}, fmt.Errorf("%s 需要整数: %w", item.key, ErrInvalidConfig)
			}
			*item.target = n
		}
	}
	for _, item := range []struct {
		key    string
		target *bool
	}{
		{"XWATCH_SYNC_HYDRATE_ARTICLES", &c.Sync.HydrateArticles},
		{"XWATCH_MCP_TRUSTED_PROXY", &c.MCP.TrustedProxy},
		{"XWATCH_MCP_ALLOW_INSECURE_NO_AUTH", &c.MCP.AllowInsecureNoAuth},
	} {
		if v, ok := os.LookupEnv(item.key); ok {
			b, e := strconv.ParseBool(v)
			if e != nil {
				return Config{}, fmt.Errorf("%s 需要布尔值: %w", item.key, ErrInvalidConfig)
			}
			*item.target = b
		}
	}
	if v, ok := os.LookupEnv("XWATCH_MCP_ALLOWED_HOSTS"); ok {
		c.MCP.AllowedHosts = splitList(v)
	}
	if v, ok := os.LookupEnv("XWATCH_MCP_ALLOWED_ORIGINS"); ok {
		c.MCP.AllowedOrigins = splitList(v)
	}
	if o.DB != nil {
		c.DB = *o.DB
	}
	if o.LogLevel != nil {
		c.Log.Level = *o.LogLevel
	}
	if o.LogFormat != nil {
		c.Log.Format = *o.LogFormat
	}
	if o.MCPListen != nil {
		c.MCP.Listen = *o.MCPListen
	}
	if o.MCPPath != nil {
		c.MCP.Path = *o.MCPPath
	}
	if o.MCPToken != nil {
		c.MCP.Token = *o.MCPToken
	}
	if o.MCPTrustedProxy != nil {
		c.MCP.TrustedProxy = *o.MCPTrustedProxy
	}
	if o.MCPAllowedHosts != nil {
		c.MCP.AllowedHosts = cleanList(*o.MCPAllowedHosts)
	} else {
		c.MCP.AllowedHosts = cleanList(c.MCP.AllowedHosts)
	}
	if o.MCPAllowedOrigins != nil {
		c.MCP.AllowedOrigins = cleanList(*o.MCPAllowedOrigins)
	} else {
		c.MCP.AllowedOrigins = cleanList(c.MCP.AllowedOrigins)
	}
	if o.MCPAllowInsecureNoAuth != nil {
		c.MCP.AllowInsecureNoAuth = *o.MCPAllowInsecureNoAuth
	}
	c.DB = expand(c.DB, home)
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}
func splitList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return cleanList(strings.Split(raw, ","))
}
func cleanList(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s := strings.TrimSpace(item); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
func expand(path, home string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return path
}

// Redacted 返回敏感字段已脱敏的配置副本，适合诊断输出。
func (c Config) Redacted() Config {
	if c.MCP.Token != "" {
		c.MCP.Token = "[REDACTED]"
	}
	return c
}

// IsLoopbackListen 判断监听地址是否仅绑定到本机回环网卡。
func IsLoopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Validate 检查地址、时长和数值是否适合运行。
func (c Config) Validate() error {
	invalid := func(msg string) error { return fmt.Errorf("%s: %w", msg, ErrInvalidConfig) }
	if strings.TrimSpace(c.DB) == "" {
		return invalid("数据库路径不能为空")
	}
	if c.Provider != "fxembed" && c.Provider != "teapawt" {
		return invalid("provider 必须为 teapawt 或 fxembed")
	}
	source := c.ActiveSource()
	u, e := url.Parse(source.BaseURL)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return invalid(c.Provider + ".base_url 必须是 HTTP 或 HTTPS 地址")
	}
	if strings.TrimSpace(source.UserAgent) == "" {
		return invalid(c.Provider + ".user_agent 不能为空")
	}
	timeout, e := time.ParseDuration(source.Timeout)
	if e != nil || timeout <= 0 {
		return invalid(c.Provider + ".timeout 必须是正时长，例如 15s")
	}
	interval, e := time.ParseDuration(source.RequestInterval)
	if e != nil || interval < 0 {
		return invalid(c.Provider + ".request_interval 必须是非负时长，例如 200ms")
	}
	if c.Sync.Concurrency < 1 || c.Sync.DefaultMaxPages < 1 {
		return invalid("sync.concurrency 和 sync.default_max_pages 必须为正整数")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return invalid("log.level 必须为 debug、info、warn 或 error")
	}
	if c.Log.Format != "text" && c.Log.Format != "json" {
		return invalid("log.format 必须为 text 或 json")
	}
	if err := c.MCP.validateSyntax(); err != nil {
		return err
	}
	return nil
}

func (m MCP) validateSyntax() error {
	invalid := func(msg string) error { return fmt.Errorf("%s: %w", msg, ErrInvalidConfig) }
	_, portStr, err := net.SplitHostPort(strings.TrimSpace(m.Listen))
	if err != nil {
		return invalid("mcp.listen 必须是有效的 host:port 地址，例如 127.0.0.1:8080")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return invalid("mcp.listen 端口必须为 0 至 65535 之间的整数")
	}
	p := strings.TrimSpace(m.Path)
	if p == "" || !strings.HasPrefix(p, "/") || strings.ContainsAny(p, " \t\r\n?#") {
		return invalid("mcp.path 必须以 / 开头且不能包含空白或查询字符")
	}
	if p == "/healthz" {
		return invalid("mcp.path 不能与内置健康检查路由 /healthz 冲突")
	}
	for _, host := range m.AllowedHosts {
		if strings.Contains(host, "://") || strings.ContainsAny(host, "/ \t\r\n") {
			return invalid(fmt.Sprintf("mcp.allowed_hosts 中的 %q 无效，请只填写域名或 host:port", host))
		}
	}
	for _, origin := range m.AllowedOrigins {
		ou, err := url.Parse(origin)
		if err != nil || (ou.Scheme != "http" && ou.Scheme != "https") || ou.Host == "" || ou.Path != "" || ou.RawQuery != "" || ou.Fragment != "" {
			return invalid(fmt.Sprintf("mcp.allowed_origins 中的 %q 无效，请填写如 https://example.com 的规范 Origin", origin))
		}
	}
	return nil
}

// ValidateForHTTP 校验启动 MCP Streamable HTTP 服务所需的安全约束。
func (m MCP) ValidateForHTTP() error {
	if err := m.validateSyntax(); err != nil {
		return err
	}
	if m.TrustedProxy && len(m.AllowedHosts) == 0 {
		return fmt.Errorf("启用 mcp.trusted_proxy 时必须同时配置 mcp.allowed_hosts 白名单以防 DNS Rebinding: %w", ErrInvalidConfig)
	}
	// 非本机监听或经反代对外暴露时强制要求鉴权，避免无意识将工具裸露到公网。
	if (!IsLoopbackListen(m.Listen) || m.TrustedProxy) && strings.TrimSpace(m.Token) == "" && !m.AllowInsecureNoAuth {
		return fmt.Errorf("非本机监听或反代暴露必须配置 mcp.token（或 XWATCH_MCP_TOKEN），如仅限受信内网调试可显式开启 allow_insecure_no_auth: %w", ErrInvalidConfig)
	}
	return nil
}

// ActiveSource 返回选中数据源的连接配置。
func (c Config) ActiveSource() Source {
	if c.Provider == "fxembed" {
		return c.FxEmbed
	}
	return c.Teapawt
}
