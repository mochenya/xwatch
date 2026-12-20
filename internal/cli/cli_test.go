package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/cli"
	"github.com/mochenya/xwatch/internal/config"
	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/mcp"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/store/sqlite"
	"github.com/mochenya/xwatch/internal/version"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

type source struct{}

func (source) Name() string { return "test" }
func (source) FetchTimeline(_ context.Context, r provider.FetchTimelineRequest) (provider.TimelinePage, error) {
	if r.Username == "broken" {
		return provider.TimelinePage{}, fmt.Errorf("数据源不可用")
	}
	return provider.TimelinePage{Profile: &provider.AccountProfile{PlatformID: "123", Username: r.Username}, Records: []provider.FetchedRecord{{Type: domain.Original, Post: domain.Post{ID: "1", Content: "hello", PublishedAt: time.Unix(1700000000, 0)}}}}, nil
}
func (source) FetchPost(_ context.Context, id string) (domain.Post, error) {
	if id == "404" {
		return domain.Post{}, fmt.Errorf("帖子不存在: %w", domain.ErrNotFound)
	}
	return domain.Post{ID: id, URL: "https://x.com/user/status/" + id, Content: "fetched " + id, PublishedAt: time.Unix(1700000001, 0), Media: []domain.MediaItem{{Type: "photo", URL: "https://example.test/p.jpg"}}}, nil
}
func TestCLI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	db, err := sqlite.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	engine := app.New(db, source{}, app.Options{HydrateArticles: true})
	factory := func(context.Context, config.Config) (app.Engine, func() error, error) {
		return engine, func() error { return nil }, nil
	}
	run := func(input string, args ...string) (int, string, string) {
		var out, stderr bytes.Buffer
		code := cli.Run(context.Background(), args, strings.NewReader(input), &out, &stderr, factory)
		return code, out.String(), stderr.String()
	}
	for _, args := range [][]string{{"group", "add", "ai"}, {"account", "add", "good", "--group", "ai"}, {"account", "add", "broken"}} {
		code, out, stderr := run("", args...)
		if code != 0 || !json.Valid([]byte(out)) || stderr != "" {
			t.Fatalf("%v: %d %q %q", args, code, out, stderr)
		}
	}
	code, out, stderr := run("", "sync")
	if code != 4 || !json.Valid([]byte(out)) || !strings.Contains(out, `"partial"`) || !strings.Contains(stderr, "失败") {
		t.Fatalf("partial %d %q %q", code, out, stderr)
	}
	code, out, stderr = run("", "posts", "list", "--from", "7d", "--compact")
	if code != 0 || !json.Valid([]byte(out)) || strings.Count(out, "\n") != 1 || stderr != "" {
		t.Fatalf("list %d %q %q", code, out, stderr)
	}
	for _, tt := range []struct {
		args []string
		code int
	}{{[]string{"posts", "list", "--from", "bad"}, 2}, {[]string{"sync", "--group", "ai", "--account", "good"}, 2}, {[]string{"account", "rm", "missing"}, 3}, {[]string{"posts", "list", "--unknown"}, 2}, {[]string{"posts", "fetch", "https://x.com/i/article/123"}, 2}, {[]string{"posts", "fetch", "404"}, 3}} {
		code, out, _ := run("", tt.args...)
		if code != tt.code || out != "" {
			t.Errorf("%v: %d %q", tt.args, code, out)
		}
	}
	code, out, stderr = run("", "posts", "fetch", "https://x.com/user/status/99", "--no-save", "--no-media")
	if code != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, `"fetched 99"`) || strings.Contains(out, `"media"`) || stderr != "" {
		t.Fatalf("fetch no-save %d %s %s", code, out, stderr)
	}
	code, _, _ = run("", "posts", "get", "99")
	if code != 3 {
		t.Fatalf("expected 99 not saved, got %d", code)
	}
	code, out, stderr = run("", "posts", "fetch", "https://x.com/user/status/88")
	if code != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, `"fetched 88"`) || !strings.Contains(out, `"media"`) || stderr != "" {
		t.Fatalf("fetch save %d %s %s", code, out, stderr)
	}
	code, out, stderr = run("", "posts", "get", "https://x.com/user/status/88")
	if code != 0 || !json.Valid([]byte(out)) || !strings.Contains(out, `"fetched 88"`) || stderr != "" {
		t.Fatalf("get by url %d %s %s", code, out, stderr)
	}
	code, out, _ = run("", "account", "export")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("export %d %s", code, out)
	}
	code, out, stderr = run(out, "account", "import", "-")
	if code != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("import %d %s %s", code, out, stderr)
	}
	code, out, stderr = run("", "config", "show")
	if code != 0 || !json.Valid([]byte(out)) || stderr != "" {
		t.Fatalf("config %d %s %s", code, out, stderr)
	}
}
func TestHelpDoesNotOpenDatabase(t *testing.T) {
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"sync", "--help"}, strings.NewReader(""), &out, &stderr, func(context.Context, config.Config) (app.Engine, func() error, error) {
		t.Fatal("help opened database")
		return nil, nil, nil
	})
	if code != 0 || !strings.Contains(out.String(), "--max-pages") {
		t.Fatalf("help %d %s", code, out.String())
	}
}
func TestVersionDoesNotLoadConfigOrOpenDatabase(t *testing.T) {
	t.Setenv("XWATCH_CONFIG", "/does-not-exist")
	origVersion, origCommit, origDate := version.Version, version.Commit, version.Date
	version.Version, version.Commit, version.Date = "v0.1.0", "916288f", "2026-12-20T08:00:00Z"
	t.Cleanup(func() {
		version.Version, version.Commit, version.Date = origVersion, origCommit, origDate
	})

	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"--compact", "version"}, strings.NewReader(""), &out, &stderr, func(context.Context, config.Config) (app.Engine, func() error, error) {
		t.Fatal("version opened database")
		return nil, nil, nil
	})
	if code != 0 || stderr.Len() != 0 || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("version %d %q %q", code, out.String(), stderr.String())
	}
	var got version.Info
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("解析 version 输出: %v", err)
	}
	want := version.Info{Version: "v0.1.0", Commit: "916288f", Date: "2026-12-20T08:00:00Z"}
	if got != want {
		t.Fatalf("version = %+v, want %+v", got, want)
	}
}

func TestUpdateRejectsDevBuildWithoutLoadingConfigOrDatabase(t *testing.T) {
	t.Setenv("XWATCH_CONFIG", "/does-not-exist")
	origVersion, origCommit, origDate := version.Version, version.Commit, version.Date
	version.Version, version.Commit, version.Date = "v0.0.0-20261216133803-916288f0f1a1+dirty", "916288f", "2026-12-20T08:00:00Z"
	t.Cleanup(func() {
		version.Version, version.Commit, version.Date = origVersion, origCommit, origDate
	})

	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"update"}, strings.NewReader(""), &out, &stderr, func(context.Context, config.Config) (app.Engine, func() error, error) {
		t.Fatal("update opened database")
		return nil, nil, nil
	})
	if code != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "不是正式发布版本") {
		t.Fatalf("update %d %q %q", code, out.String(), stderr.String())
	}
}

func TestInvalidConfig(t *testing.T) {
	t.Setenv("XWATCH_CONFIG", "/does-not-exist")
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"config", "show"}, strings.NewReader(""), &out, &stderr, nil)
	if code != 2 || out.Len() != 0 || stderr.Len() == 0 {
		t.Fatalf("config %d %s %s", code, out.String(), stderr.String())
	}
	_, _ = io.Copy(io.Discard, &out)
}

type testMCPRunner struct{}

func (testMCPRunner) RunStdio(ctx context.Context, engine app.Engine, _ config.Config, in io.Reader, out, _ io.Writer) error {
	srv, err := mcp.NewServer(mcp.Options{Engine: engine})
	if err != nil {
		return err
	}
	return mcp.RunStdio(ctx, srv, in, out)
}

func (testMCPRunner) RunHTTP(ctx context.Context, engine app.Engine, cfg config.Config, _ io.Writer) error {
	srv, err := mcp.NewServer(mcp.Options{Engine: engine})
	if err != nil {
		return err
	}
	return mcp.ServeHTTP(ctx, srv, cfg.MCP, nil)
}

func TestMCPCLICommands(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XWATCH_MCP_TOKEN", "top-secret-token")

	// config show 应自动脱敏 MCP Token。
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"config", "show"}, strings.NewReader(""), &out, &stderr, nil)
	if code != 0 || strings.Contains(out.String(), "top-secret-token") || !strings.Contains(out.String(), "[REDACTED]") {
		t.Fatalf("expected redacted token in config show: code=%d out=%s stderr=%s", code, out.String(), stderr.String())
	}

	// mcp http --help 不应打开数据库。
	out.Reset()
	stderr.Reset()
	code = cli.RunWithMCP(context.Background(), []string{"mcp", "http", "--help"}, strings.NewReader(""), &out, &stderr, func(context.Context, config.Config) (app.Engine, func() error, error) {
		t.Fatal("mcp http --help opened database")
		return nil, nil, nil
	}, testMCPRunner{})
	if code != 0 || !strings.Contains(out.String(), "--trusted-proxy") {
		t.Fatalf("mcp http help: code=%d out=%s", code, out.String())
	}

	// 非本机监听且未设 Token 应在打开数据库前返回退出码 2。
	t.Setenv("XWATCH_MCP_TOKEN", "")
	out.Reset()
	stderr.Reset()
	code = cli.RunWithMCP(context.Background(), []string{"mcp", "http", "--listen", "0.0.0.0:8080"}, strings.NewReader(""), &out, &stderr, func(context.Context, config.Config) (app.Engine, func() error, error) {
		t.Fatal("invalid mcp http config should fail before opening database")
		return nil, nil, nil
	}, testMCPRunner{})
	if code != 2 || stderr.Len() == 0 {
		t.Fatalf("expected exit 2 for insecure public listen, got %d stderr=%q", code, stderr.String())
	}

	// mcp stdio 管道端到端冒烟：客户端握手并列出全部 13 个工具。
	db, err := sqlite.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	engine := app.New(db, source{}, app.Options{})
	factory := func(context.Context, config.Config) (app.Engine, func() error, error) {
		return engine, func() error { return nil }, nil
	}

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var stdioErr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- cli.RunWithMCP(ctx, []string{"mcp", "stdio"}, c2sR, s2cW, &stdioErr, factory, testMCPRunner{})
		_ = s2cW.Close()
	}()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "cli-stdio-test", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.IOTransport{Reader: s2cR, Writer: c2sW}, nil)
	if err != nil {
		t.Fatalf("stdio client connect failed: %v (stderr=%s)", err, stdioErr.String())
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("stdio ListTools failed: %v", err)
	}
	if len(tools.Tools) != 13 {
		t.Fatalf("expected 13 stdio tools, got %d", len(tools.Tools))
	}
	_ = session.Close()
	cancel()
	select {
	case exitCode := <-done:
		if exitCode != 0 {
			t.Fatalf("stdio exited with %d, stderr=%s", exitCode, stdioErr.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stdio server did not exit")
	}
}
