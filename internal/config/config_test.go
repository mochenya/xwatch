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
