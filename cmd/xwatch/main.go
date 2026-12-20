// Package main 组合应用依赖并映射进程退出码。
package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/cli"
	"github.com/mochenya/xwatch/internal/config"
	"github.com/mochenya/xwatch/internal/mcp"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/provider/fxembed"
	"github.com/mochenya/xwatch/internal/provider/teapawt"
	"github.com/mochenya/xwatch/internal/store/sqlite"
	"github.com/mochenya/xwatch/internal/version"
)

func newLogger(c config.Config, w io.Writer) *slog.Logger {
	level := slog.LevelInfo
	switch c.Log.Level {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	if c.Log.Format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

type mcpAdapter struct{}

func (mcpAdapter) RunStdio(ctx context.Context, engine app.Engine, cfg config.Config, in io.Reader, out, stderr io.Writer) error {
	logger := newLogger(cfg, stderr)
	srv, err := mcp.NewServer(mcp.Options{Engine: engine, Logger: logger, Version: version.Current().Version})
	if err != nil {
		return err
	}
	return mcp.RunStdio(ctx, srv, in, out)
}

func (mcpAdapter) RunHTTP(ctx context.Context, engine app.Engine, cfg config.Config, stderr io.Writer) error {
	logger := newLogger(cfg, stderr)
	srv, err := mcp.NewServer(mcp.Options{Engine: engine, Logger: logger, Version: version.Current().Version})
	if err != nil {
		return err
	}
	return mcp.ServeHTTP(ctx, srv, cfg.MCP, logger)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	code := cli.RunWithMCP(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr, func(ctx context.Context, c config.Config) (app.Engine, func() error, error) {
		db, err := sqlite.Open(ctx, c.DB)
		if err != nil {
			return nil, nil, err
		}
		cfg := c.ActiveSource()
		timeout, _ := time.ParseDuration(cfg.Timeout)
		interval, _ := time.ParseDuration(cfg.RequestInterval)
		var source provider.Provider
		if c.Provider == "fxembed" {
			source = fxembed.New(cfg.BaseURL, cfg.UserAgent, timeout, interval)
		} else {
			source = teapawt.New(cfg.BaseURL, cfg.UserAgent, timeout, interval)
		}
		engine := app.New(db, source, app.Options{
			Concurrency:     c.Sync.Concurrency,
			DefaultMaxPages: c.Sync.DefaultMaxPages,
			HydrateArticles: c.Sync.HydrateArticles,
			Logger:          newLogger(c, os.Stderr),
		})
		return engine, db.Close, nil
	}, mcpAdapter{})
	os.Exit(code)
}
