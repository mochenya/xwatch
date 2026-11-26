// Package config 加载并校验应用运行配置。
package config

import (
	"errors"
	"fmt"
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
	ConfigPath string  `toml:"-" json:"config_path"`
	DB         string  `toml:"db" json:"db"`
	FxEmbed    FxEmbed `toml:"fxembed" json:"fxembed"`
	Sync       Sync    `toml:"sync" json:"sync"`
	Log        Log     `toml:"log" json:"log"`
}

// FxEmbed 保存数据源连接与限速配置。
type FxEmbed struct {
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

// Overrides 仅包含显式传入的全局命令行参数。
type Overrides struct {
	ConfigPath *string
	DB         *string
	LogLevel   *string
	LogFormat  *string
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
	c := Config{ConfigPath: filepath.Join(configDir, "xwatch", "config.toml"), DB: filepath.Join(dataDir, "xwatch", "xwatch.db"), FxEmbed: FxEmbed{BaseURL: "https://api.fxtwitter.com", UserAgent: "xwatch/0.1", Timeout: "15s", RequestInterval: "200ms"}, Sync: Sync{Concurrency: 2, DefaultMaxPages: 5, HydrateArticles: true}, Log: Log{Level: "info", Format: "text"}}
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
	}{{"XWATCH_DB", &c.DB}, {"XWATCH_FXEMBED_BASE_URL", &c.FxEmbed.BaseURL}, {"XWATCH_FXEMBED_USER_AGENT", &c.FxEmbed.UserAgent}, {"XWATCH_FXEMBED_TIMEOUT", &c.FxEmbed.Timeout}, {"XWATCH_FXEMBED_REQUEST_INTERVAL", &c.FxEmbed.RequestInterval}, {"XWATCH_LOG_LEVEL", &c.Log.Level}, {"XWATCH_LOG_FORMAT", &c.Log.Format}} {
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
	if v, ok := os.LookupEnv("XWATCH_SYNC_HYDRATE_ARTICLES"); ok {
		b, e := strconv.ParseBool(v)
		if e != nil {
			return Config{}, fmt.Errorf("XWATCH_SYNC_HYDRATE_ARTICLES 需要布尔值: %w", ErrInvalidConfig)
		}
		c.Sync.HydrateArticles = b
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
	c.DB = expand(c.DB, home)
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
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

// Validate 检查地址、时长和数值是否适合运行。
func (c Config) Validate() error {
	invalid := func(msg string) error { return fmt.Errorf("%s: %w", msg, ErrInvalidConfig) }
	if strings.TrimSpace(c.DB) == "" {
		return invalid("数据库路径不能为空")
	}
	u, e := url.Parse(c.FxEmbed.BaseURL)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return invalid("fxembed.base_url 必须是 HTTP 或 HTTPS 地址")
	}
	if strings.TrimSpace(c.FxEmbed.UserAgent) == "" {
		return invalid("fxembed.user_agent 不能为空")
	}
	timeout, e := time.ParseDuration(c.FxEmbed.Timeout)
	if e != nil || timeout <= 0 {
		return invalid("fxembed.timeout 必须是正时长，例如 15s")
	}
	interval, e := time.ParseDuration(c.FxEmbed.RequestInterval)
	if e != nil || interval < 0 {
		return invalid("fxembed.request_interval 必须是非负时长，例如 200ms")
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
	return nil
}
