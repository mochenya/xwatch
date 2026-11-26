// Package main 组合应用依赖并映射进程退出码。
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/cli"
	"github.com/mochenya/xwatch/internal/config"
	"github.com/mochenya/xwatch/internal/provider/fxembed"
	"github.com/mochenya/xwatch/internal/store/sqlite"
)

func main() {
	os.Exit(cli.Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr, func(ctx context.Context, c config.Config) (app.Engine, func() error, error) {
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
		var handler slog.Handler
		if c.Log.Format == "json" {
			handler = slog.NewJSONHandler(os.Stderr, opts)
		} else {
			handler = slog.NewTextHandler(os.Stderr, opts)
		}
		db, err := sqlite.Open(ctx, c.DB)
		if err != nil {
			return nil, nil, err
		}
		timeout, _ := time.ParseDuration(c.FxEmbed.Timeout)
		interval, _ := time.ParseDuration(c.FxEmbed.RequestInterval)
		source := fxembed.New(c.FxEmbed.BaseURL, c.FxEmbed.UserAgent, timeout, interval)
		engine := app.New(db, source, app.Options{Concurrency: c.Sync.Concurrency, DefaultMaxPages: c.Sync.DefaultMaxPages, HydrateArticles: c.Sync.HydrateArticles, Logger: slog.New(handler)})
		return engine, db.Close, nil
	}))
}
