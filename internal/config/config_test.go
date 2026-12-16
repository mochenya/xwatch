package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mochenya/xwatch/internal/config"
)

func TestLoadLayers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	c, err := config.Load(config.Overrides{})
	if err != nil || c.Sync.Concurrency != 2 || c.DB != filepath.Join(dir, "data/xwatch/xwatch.db") {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("db = '~/file.db'\n[sync]\nconcurrency = 3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XWATCH_CONFIG", path)
	t.Setenv("XWATCH_DB", "~/env.db")
	t.Setenv("XWATCH_SYNC_CONCURRENCY", "4")
	db := "~/flag.db"
	c, err = config.Load(config.Overrides{DB: &db})
	if err != nil || c.DB != filepath.Join(dir, "flag.db") || c.Sync.Concurrency != 4 {
		t.Fatalf("overrides: %+v %v", c, err)
	}
	t.Setenv("XWATCH_SYNC_CONCURRENCY", "0")
	_, err = config.Load(config.Overrides{})
	if !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected invalid config: %v", err)
	}
	missing := filepath.Join(dir, "missing")
	_, err = config.Load(config.Overrides{ConfigPath: &missing})
	if !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("missing explicit file: %v", err)
	}
}

func TestMCPConfigLayersAndSecurity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))

	c, err := config.Load(config.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.MCP.Listen != "127.0.0.1:8080" || c.MCP.Path != "/mcp" || c.MCP.Token != "" {
		t.Fatalf("unexpected defaults: %+v", c.MCP)
	}
	if err := c.MCP.ValidateForHTTP(); err != nil {
		t.Fatalf("loopback without token should be allowed: %v", err)
	}

	cfgPath := filepath.Join(dir, "config.toml")
	tomlContent := `
[mcp]
listen = "127.0.0.1:9000"
path = "/custom-mcp"
token = "file-secret"
trusted_proxy = true
allowed_hosts = ["file.example.com"]
allowed_origins = ["https://app.example.com"]
`
	if err := os.WriteFile(cfgPath, []byte(tomlContent), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XWATCH_CONFIG", cfgPath)
	t.Setenv("XWATCH_MCP_TOKEN", "env-secret")
	t.Setenv("XWATCH_MCP_ALLOWED_HOSTS", "env.example.com, alt.example.com:8443")

	flagToken := "flag-secret"
	c, err = config.Load(config.Overrides{MCPToken: &flagToken})
	if err != nil {
		t.Fatal(err)
	}
	if c.MCP.Listen != "127.0.0.1:9000" || c.MCP.Path != "/custom-mcp" || c.MCP.Token != "flag-secret" {
		t.Fatalf("merged mcp: %+v", c.MCP)
	}
	if len(c.MCP.AllowedHosts) != 2 || c.MCP.AllowedHosts[0] != "env.example.com" || c.MCP.AllowedHosts[1] != "alt.example.com:8443" {
		t.Fatalf("allowed hosts: %+v", c.MCP.AllowedHosts)
	}
	if err := c.MCP.ValidateForHTTP(); err != nil {
		t.Fatalf("valid proxy config rejected: %v", err)
	}
	redacted := c.Redacted()
	if redacted.MCP.Token != "[REDACTED]" || c.MCP.Token != "flag-secret" {
		t.Fatalf("redacted failed: %+v / %+v", redacted.MCP, c.MCP)
	}

	tests := []struct {
		name string
		mcp  config.MCP
		want bool
	}{
		{name: "public_without_token", mcp: config.MCP{Listen: "0.0.0.0:8080", Path: "/mcp"}, want: false},
		{name: "public_with_token", mcp: config.MCP{Listen: "0.0.0.0:8080", Path: "/mcp", Token: "ok"}, want: true},
		{name: "public_allow_insecure", mcp: config.MCP{Listen: "0.0.0.0:8080", Path: "/mcp", AllowInsecureNoAuth: true}, want: true},
		{name: "proxy_missing_hosts", mcp: config.MCP{Listen: "127.0.0.1:8080", Path: "/mcp", Token: "ok", TrustedProxy: true}, want: false},
		{name: "proxy_missing_token", mcp: config.MCP{Listen: "127.0.0.1:8080", Path: "/mcp", TrustedProxy: true, AllowedHosts: []string{"mcp.example.com"}}, want: false},
		{name: "path_healthz_conflict", mcp: config.MCP{Listen: "127.0.0.1:8080", Path: "/healthz"}, want: false},
		{name: "invalid_origin", mcp: config.MCP{Listen: "127.0.0.1:8080", Path: "/mcp", AllowedOrigins: []string{"https://example.com/path"}}, want: false},
		{name: "invalid_host", mcp: config.MCP{Listen: "127.0.0.1:8080", Path: "/mcp", AllowedHosts: []string{"https://example.com"}}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.mcp.ValidateForHTTP()
			if tt.want && err != nil {
				t.Fatalf("expected valid, got %v", err)
			}
			if !tt.want && !errors.Is(err, config.ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig, got %v", err)
			}
		})
	}
}

func TestProviderSelection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	c, err := config.Load(config.Overrides{})
	if err != nil || c.Provider != "teapawt" || c.ActiveSource().BaseURL != "https://nitter.cf" {
		t.Fatalf("%+v %v", c, err)
	}
	path := filepath.Join(dir, "config.toml")
	if err = os.WriteFile(path, []byte("provider='fxembed'\n[teapawt]\ntimeout='bad'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XWATCH_CONFIG", path)
	c, err = config.Load(config.Overrides{})
	if err != nil || c.ActiveSource() != c.FxEmbed {
		t.Fatalf("%+v %v", c, err)
	}
	t.Setenv("XWATCH_PROVIDER", "teapawt")
	if _, err = config.Load(config.Overrides{}); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatal(err)
	}
	t.Setenv("XWATCH_TEAPAWT_TIMEOUT", "5s")
	c, err = config.Load(config.Overrides{})
	if err != nil || c.ActiveSource().Timeout != "5s" {
		t.Fatalf("%+v %v", c, err)
	}
	t.Setenv("XWATCH_PROVIDER", "unknown")
	if _, err = config.Load(config.Overrides{}); !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatal(err)
	}
}
