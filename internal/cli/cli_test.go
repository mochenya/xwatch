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
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/store/sqlite"
)

type source struct{}

func (source) Name() string { return "test" }
func (source) FetchTimeline(_ context.Context, r provider.FetchTimelineRequest) (provider.TimelinePage, error) {
	if r.Username == "broken" {
		return provider.TimelinePage{}, fmt.Errorf("数据源不可用")
	}
	return provider.TimelinePage{Profile: &provider.AccountProfile{PlatformID: "123", Username: r.Username}, Records: []provider.FetchedRecord{{Type: domain.Original, Post: provider.FetchedPost{Post: domain.Post{ID: "1", Content: "hello", PublishedAt: time.Unix(1700000000, 0)}}}}}, nil
}
func (source) FetchPost(context.Context, string) (provider.FetchedPost, error) {
	return provider.FetchedPost{}, fmt.Errorf("unavailable")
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
	}{{[]string{"posts", "list", "--from", "bad"}, 2}, {[]string{"sync", "--group", "ai", "--account", "good"}, 2}, {[]string{"account", "rm", "missing"}, 3}, {[]string{"posts", "list", "--unknown"}, 2}} {
		code, out, _ := run("", tt.args...)
		if code != tt.code || out != "" {
			t.Errorf("%v: %d %q", tt.args, code, out)
		}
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
func TestInvalidConfig(t *testing.T) {
	t.Setenv("XWATCH_CONFIG", "/does-not-exist")
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), []string{"config", "show"}, strings.NewReader(""), &out, &stderr, nil)
	if code != 2 || out.Len() != 0 || stderr.Len() == 0 {
		t.Fatalf("config %d %s %s", code, out.String(), stderr.String())
	}
	_, _ = io.Copy(io.Discard, &out)
}
