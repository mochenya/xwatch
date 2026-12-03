package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/config"
	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/mcp"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/store/sqlite"
)

type fakeProvider struct {
	mu      sync.Mutex
	pages   map[string]provider.TimelinePage
	failure map[string]error
	posts   map[string]domain.Post
	onFetch func(ctx context.Context, r provider.FetchTimelineRequest)
}

func (f *fakeProvider) Name() string { return "fake" }

func (f *fakeProvider) FetchTimeline(ctx context.Context, r provider.FetchTimelineRequest) (provider.TimelinePage, error) {
	f.mu.Lock()
	hook := f.onFetch
	f.mu.Unlock()
	if hook != nil {
		hook(ctx, r)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure[r.Username]; err != nil {
		return provider.TimelinePage{}, err
	}
	p, ok := f.pages[r.Username+":"+r.Cursor]
	if !ok {
		return provider.TimelinePage{}, fmt.Errorf("missing page %s:%s", r.Username, r.Cursor)
	}
	return p, nil
}

func (f *fakeProvider) FetchPost(_ context.Context, id string) (domain.Post, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.posts[id]
	if !ok {
		return domain.Post{}, fmt.Errorf("帖子 %s 不存在: %w", id, domain.ErrNotFound)
	}
	return p, nil
}

func decodeStructured[T any](t *testing.T, res *sdkmcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("unexpected tool error: %+v", res.Content)
	}
	if res.StructuredContent == nil {
		t.Fatalf("expected structured content, got nil")
	}
	data, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("unmarshal structured content into %T: %v (%s)", out, err, string(data))
	}
	return out
}

func errorText(res *sdkmcp.CallToolResult) string {
	var parts []string
	for _, c := range res.Content {
		if tc, ok := c.(*sdkmcp.TextContent); ok {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func newTestEnv(t *testing.T, f *fakeProvider, nowFn func() time.Time) (app.Engine, *sdkmcp.Server) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	engine := app.New(db, f, app.Options{Concurrency: 2, DefaultMaxPages: 5, HydrateArticles: true, Now: nowFn})
	srv, err := mcp.NewServer(mcp.Options{Engine: engine, Now: nowFn})
	if err != nil {
		t.Fatal(err)
	}
	return engine, srv
}

func connectInMemory(t *testing.T, srv *sdkmcp.Server, onProgress func(*sdkmcp.ProgressNotificationParams)) *sdkmcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	t1, t2 := sdkmcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, t1, nil); err != nil {
		t.Fatal(err)
	}
	var opts *sdkmcp.ClientOptions
	if onProgress != nil {
		opts = &sdkmcp.ClientOptions{
			ProgressNotificationHandler: func(_ context.Context, req *sdkmcp.ProgressNotificationClientRequest) {
				onProgress(req.Params)
			},
		}
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "1.0"}, opts)
	session, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func TestMCPServerToolsAndWorkflow(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	nowFn := func() time.Time { return now }

	longArticle := strings.Repeat("深度学习架构演进", 250) // 2000 runes
	nestedLeaf := domain.Post{
		ID:             "300",
		URL:            "https://x.com/leaf/status/300",
		AuthorID:       "30",
		AuthorUsername: "leaf",
		AuthorName:     "Leaf",
		Content:        "底层原始观点",
		PublishedAt:    now.Add(-48 * time.Hour),
		RawJSON:        "{}",
	}
	quotedMid := domain.Post{
		ID:             "200",
		URL:            "https://x.com/mid/status/200",
		AuthorID:       "20",
		AuthorUsername: "mid",
		AuthorName:     "Mid",
		Content:        "中间层引用",
		PublishedAt:    now.Add(-24 * time.Hour),
		QuotedPost:     &nestedLeaf,
		RawJSON:        "{}",
	}
	p1 := domain.Post{
		ID:             "101",
		URL:            "https://x.com/alice/status/101",
		AuthorID:       "1",
		AuthorUsername: "alice",
		AuthorName:     "Alice",
		Content:        longArticle,
		PublishedAt:    now.Add(-2 * time.Hour),
		Media:          []domain.MediaItem{{Type: "photo", URL: "https://example.test/101.jpg"}},
		QuotedPost:     &quotedMid,
		RawJSON:        "{}",
	}
	p2 := domain.Post{
		ID:             "102",
		URL:            "https://x.com/alice/status/102",
		AuthorID:       "1",
		AuthorUsername: "alice",
		AuthorName:     "Alice",
		Content:        "简短快讯：新版本发布",
		PublishedAt:    now.Add(-1 * time.Hour),
		RawJSON:        "{}",
	}
	fetchedPost := domain.Post{
		ID:             "999",
		URL:            "https://x.com/ext/status/999",
		AuthorID:       "99",
		AuthorUsername: "ext",
		AuthorName:     "External",
		Content:        "直拉单帖正文",
		PublishedAt:    now.Add(-30 * time.Minute),
		Media:          []domain.MediaItem{{Type: "photo", URL: "https://example.test/999.jpg"}},
		RawJSON:        "{}",
	}

	f := &fakeProvider{
		pages: map[string]provider.TimelinePage{
			"alice:": {
				Profile: &provider.AccountProfile{PlatformID: "1", Username: "alice", DisplayName: "Alice"},
				Records: []provider.FetchedRecord{
					{Type: domain.Quote, Post: p1},
					{Type: domain.Original, Post: p2},
				},
			},
		},
		failure: map[string]error{},
		posts:   map[string]domain.Post{"999": fetchedPost},
	}

	_, srv := newTestEnv(t, f, nowFn)
	var progressMu sync.Mutex
	var progressEvents []*sdkmcp.ProgressNotificationParams
	session := connectInMemory(t, srv, func(p *sdkmcp.ProgressNotificationParams) {
		progressMu.Lock()
		progressEvents = append(progressEvents, p)
		progressMu.Unlock()
	})
	ctx := context.Background()

	// 1. 校验全部 13 个工具元数据、Schema 与 Annotations。
	toolsRes, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(toolsRes.Tools) != 13 {
		t.Fatalf("expected 13 tools, got %d", len(toolsRes.Tools))
	}
	toolByName := map[string]*sdkmcp.Tool{}
	for _, tool := range toolsRes.Tools {
		toolByName[tool.Name] = tool
		if strings.TrimSpace(tool.Description) == "" {
			t.Errorf("tool %s missing description", tool.Name)
		}
		if tool.InputSchema == nil || tool.OutputSchema == nil {
			t.Errorf("tool %s missing input/output schema", tool.Name)
		}
		if tool.Annotations == nil {
			t.Errorf("tool %s missing annotations", tool.Name)
		}
	}
	if !toolByName["query_timeline"].Annotations.ReadOnlyHint {
		t.Errorf("query_timeline should set ReadOnlyHint=true")
	}
	if toolByName["delete_group"].Annotations.DestructiveHint == nil || !*toolByName["delete_group"].Annotations.DestructiveHint {
		t.Errorf("delete_group should set DestructiveHint=true")
	}

	// 2. 分组与账号管理闭环。
	res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "upsert_group",
		Arguments: map[string]any{"name": "ai", "description": "AI 观察"},
	})
	if err != nil {
		t.Fatal(err)
	}
	gOut := decodeStructured[mcp.GroupOutput](t, res)
	if gOut.Name != "ai" || gOut.Description != "AI 观察" {
		t.Fatalf("upsert_group: %+v", gOut)
	}

	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "upsert_account",
		Arguments: map[string]any{"username": "@alice", "groups": []string{"ai"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	aOut := decodeStructured[mcp.AccountOutput](t, res)
	if aOut.Username != "alice" || !aOut.Active || len(aOut.Groups) != 1 {
		t.Fatalf("upsert_account default active=true failed: %+v", aOut)
	}

	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "list_groups"})
	if err != nil {
		t.Fatal(err)
	}
	lgOut := decodeStructured[mcp.ListGroupsOutput](t, res)
	if lgOut.Count != 1 || lgOut.Groups[0].AccountCount != 1 {
		t.Fatalf("list_groups: %+v", lgOut)
	}

	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "list_accounts",
		Arguments: map[string]any{"group": "ai"},
	})
	if err != nil {
		t.Fatal(err)
	}
	laOut := decodeStructured[mcp.ListAccountsOutput](t, res)
	if laOut.Count != 1 || laOut.Accounts[0].Username != "alice" {
		t.Fatalf("list_accounts: %+v", laOut)
	}

	// 3. 同步 + ProgressToken 进度推送。
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "sync_timeline",
		Arguments: map[string]any{"group": "ai"},
		Meta:      sdkmcp.Meta{"progressToken": "sync-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	syncOut := decodeStructured[mcp.SyncTimelineOutput](t, res)
	if syncOut.Status != "completed" || syncOut.NewPosts != 2 || syncOut.NewEvents != 2 {
		t.Fatalf("sync_timeline: %+v", syncOut)
	}
	progressMu.Lock()
	pCount := len(progressEvents)
	progressMu.Unlock()
	if pCount != 1 {
		t.Fatalf("expected 1 progress notification, got %d", pCount)
	}

	// 4. query_timeline：默认 limit=20、include_media=false、长文截断到 1500、分页游标。
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "query_timeline",
		Arguments: map[string]any{"group": "ai"},
	})
	if err != nil {
		t.Fatal(err)
	}
	qOut := decodeStructured[mcp.QueryTimelineOutput](t, res)
	if qOut.Total != 2 || qOut.Count != 2 || qOut.HasMore || qOut.Filter.Limit != 20 || qOut.Filter.IncludeMedia {
		t.Fatalf("query defaults: %+v", qOut)
	}
	// p2 发布更晚排第一，p1（长文）排第二。
	longItem := qOut.Items[1].Post
	if !longItem.ContentTruncated || longItem.ContentLength != 2000 || len(longItem.Media) != 0 {
		t.Fatalf("expected truncated post without media: %+v", longItem)
	}
	if !utf8.ValidString(longItem.Content) {
		t.Fatalf("truncated content has invalid utf-8")
	}
	if longItem.QuotedPost == nil || longItem.QuotedPost.QuotedPost == nil || longItem.QuotedPost.QuotedPost.ID != "300" {
		t.Fatalf("expected two-level quoted post: %+v", longItem.QuotedPost)
	}

	// 分页 + 全文模式（max_content_chars=0）+ 含媒体。
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "query_timeline",
		Arguments: map[string]any{
			"group":             "ai",
			"limit":             1,
			"offset":            0,
			"include_media":     true,
			"max_content_chars": 0,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	page1 := decodeStructured[mcp.QueryTimelineOutput](t, res)
	if !page1.HasMore || page1.NextOffset == nil || *page1.NextOffset != 1 {
		t.Fatalf("page1 pagination: %+v", page1)
	}

	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "query_timeline",
		Arguments: map[string]any{
			"group":             "ai",
			"limit":             1,
			"offset":            *page1.NextOffset,
			"include_media":     true,
			"max_content_chars": 0,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	page2 := decodeStructured[mcp.QueryTimelineOutput](t, res)
	if page2.HasMore || page2.Items[0].Post.ContentTruncated || page2.Items[0].Post.Content != longArticle || len(page2.Items[0].Post.Media) != 1 {
		t.Fatalf("page2 full content: %+v", page2)
	}

	// 5. get_post 与 fetch_post。
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "get_post",
		Arguments: map[string]any{"target": "https://x.com/alice/status/101"},
	})
	if err != nil {
		t.Fatal(err)
	}
	gotPost := decodeStructured[mcp.PostOutput](t, res)
	if gotPost.ContentTruncated || gotPost.Content != longArticle || len(gotPost.Media) != 1 {
		t.Fatalf("get_post full: %+v", gotPost)
	}

	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "fetch_post",
		Arguments: map[string]any{"target": "https://x.com/ext/status/999", "save": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	fpOut := decodeStructured[mcp.PostOutput](t, res)
	if fpOut.ID != "999" || fpOut.Content != "直拉单帖正文" {
		t.Fatalf("fetch_post no-save: %+v", fpOut)
	}
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "get_post",
		Arguments: map[string]any{"target": "999"},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected not found for unsaved 999, got err=%v res=%+v", err, res)
	}
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "fetch_post",
		Arguments: map[string]any{"target": "999"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = decodeStructured[mcp.PostOutput](t, res)
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "get_post",
		Arguments: map[string]any{"target": "999"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if decodeStructured[mcp.PostOutput](t, res).ID != "999" {
		t.Fatalf("expected 999 saved after default fetch_post")
	}

	// 6. 高频复合工具 sync_and_query_timeline：only_new=true + partial 容错。
	now = now.Add(10 * time.Minute)
	p3 := domain.Post{
		ID:             "103",
		URL:            "https://x.com/alice/status/103",
		AuthorID:       "1",
		AuthorUsername: "alice",
		AuthorName:     "Alice",
		Content:        "刚刚发布的新帖",
		PublishedAt:    now.Add(-2 * time.Minute),
		RawJSON:        "{}",
	}
	f.mu.Lock()
	f.pages["alice:"] = provider.TimelinePage{
		Profile: &provider.AccountProfile{PlatformID: "1", Username: "alice", DisplayName: "Alice"},
		Records: []provider.FetchedRecord{
			{Type: domain.Original, Post: p3},
			{Type: domain.Original, Post: p2},
			{Type: domain.Quote, Post: p1},
		},
	}
	f.failure["broken"] = errors.New("upstream 503")
	f.mu.Unlock()

	_, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "upsert_account",
		Arguments: map[string]any{"username": "broken", "groups": []string{"ai"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "sync_and_query_timeline",
		Arguments: map[string]any{"group": "ai", "only_new": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	comboOut := decodeStructured[mcp.SyncAndQueryTimelineOutput](t, res)
	if comboOut.Sync.Status != "partial" || comboOut.Sync.NewEvents != 1 {
		t.Fatalf("combo partial sync: %+v", comboOut.Sync)
	}
	if comboOut.Timeline.Total != 1 || comboOut.Timeline.Items[0].Post.ID != "103" {
		t.Fatalf("combo only_new timeline: %+v", comboOut.Timeline)
	}

	// 全失败时 sync_and_query_timeline 应返回 IsError 并提示 query_timeline。
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "sync_and_query_timeline",
		Arguments: map[string]any{"account": "broken"},
	})
	if err != nil || !res.IsError || !strings.Contains(errorText(res), "query_timeline") {
		t.Fatalf("expected all-failed error guidance, got err=%v isErr=%v text=%q", err, res.IsError, errorText(res))
	}

	// 7. 导出、导入与删除。
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "export_accounts"})
	if err != nil {
		t.Fatal(err)
	}
	expOut := decodeStructured[mcp.ExportAccountsOutput](t, res)
	if len(expOut.Groups) != 1 || len(expOut.Accounts) != 2 {
		t.Fatalf("export: %+v", expOut)
	}
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "import_accounts",
		Arguments: map[string]any{
			"groups":   []map[string]any{{"name": "infra", "description": "基础架构"}},
			"accounts": []map[string]any{{"username": "bob", "groups": []string{"infra"}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	impOut := decodeStructured[mcp.ImportAccountsOutput](t, res)
	if impOut.Groups != 1 || impOut.Accounts != 1 {
		t.Fatalf("import: %+v", impOut)
	}

	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "delete_account",
		Arguments: map[string]any{"account": "bob"},
	})
	if err != nil || !decodeStructured[mcp.DeleteAccountOutput](t, res).Deleted {
		t.Fatalf("delete_account failed: %v %+v", err, res)
	}
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "delete_group",
		Arguments: map[string]any{"name": "infra"},
	})
	if err != nil || !decodeStructured[mcp.DeleteGroupOutput](t, res).Deleted {
		t.Fatalf("delete_group failed: %v %+v", err, res)
	}

	// 8. 互斥参数与不存在目标返回 IsError。
	res, err = session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "sync_timeline",
		Arguments: map[string]any{"group": "ai", "account": "alice"},
	})
	if err != nil || !res.IsError {
		t.Fatalf("expected mutually exclusive error, got err=%v res=%+v", err, res)
	}
}

func TestSyncConcurrentReject(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	f := &fakeProvider{
		pages: map[string]provider.TimelinePage{
			"slow:": {
				Profile: &provider.AccountProfile{PlatformID: "7", Username: "slow"},
				Records: []provider.FetchedRecord{{Type: domain.Original, Post: domain.Post{ID: "77", Content: "hi", PublishedAt: now, RawJSON: "{}"}}},
			},
		},
		onFetch: func(_ context.Context, _ provider.FetchTimelineRequest) {
			once.Do(func() {
				close(started)
				<-release
			})
		},
	}

	engine, srv := newTestEnv(t, f, func() time.Time { return now })
	ctx := context.Background()
	if _, err := engine.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "slow", Active: true}); err != nil {
		t.Fatal(err)
	}
	session := connectInMemory(t, srv, nil)

	firstDone := make(chan error, 1)
	go func() {
		res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "sync_timeline"})
		if err != nil {
			firstDone <- err
			return
		}
		if res.IsError {
			firstDone <- fmt.Errorf("first sync failed: %s", errorText(res))
			return
		}
		firstDone <- nil
	}()

	<-started
	secondRes, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "sync_timeline"})
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	if !secondRes.IsError || !strings.Contains(errorText(secondRes), "当前已有同步任务正在执行") {
		close(release)
		t.Fatalf("expected concurrent reject error, got isErr=%v text=%q", secondRes.IsError, errorText(secondRes))
	}

	close(release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}

	// 第一次释放后应恢复可同步。
	thirdRes, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "sync_timeline"})
	if err != nil || thirdRes.IsError {
		t.Fatalf("expected sync after release to succeed: err=%v res=%+v", err, thirdRes)
	}
}

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
	host  string
}

func (b bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if b.token != "" {
		clone.Header.Set("Authorization", "Bearer "+b.token)
	}
	if b.host != "" {
		clone.Host = b.host
	}
	return b.base.RoundTrip(clone)
}

func TestMCPStreamableHTTPAuthAndProxy(t *testing.T) {
	now := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)
	f := &fakeProvider{
		pages: map[string]provider.TimelinePage{
			"alice:": {
				Profile: &provider.AccountProfile{PlatformID: "1", Username: "alice", DisplayName: "Alice"},
				Records: []provider.FetchedRecord{{
					Type: domain.Original,
					Post: domain.Post{ID: "501", URL: "https://x.com/alice/status/501", AuthorID: "1", AuthorUsername: "alice", AuthorName: "Alice", Content: "远程 HTTP 同步动态", PublishedAt: now.Add(-10 * time.Minute), RawJSON: "{}"},
				}},
			},
		},
	}
	engine, srv := newTestEnv(t, f, func() time.Time { return now })
	ctx := context.Background()
	if _, err := engine.UpsertGroup(ctx, app.UpsertGroupRequest{Name: "ai", Description: "AI"}); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "alice", Groups: []string{"ai"}, Active: true}); err != nil {
		t.Fatal(err)
	}

	cfg := config.MCP{
		Listen:         "127.0.0.1:8080",
		Path:           "/mcp",
		Token:          "super-secret-token",
		TrustedProxy:   true,
		AllowedHosts:   []string{"mcp.example.com"},
		AllowedOrigins: []string{"https://inspector.example.com"},
	}
	handler, err := mcp.NewHTTPHandler(srv, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)

	// 1. /healthz 无需鉴权。
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d", resp.StatusCode)
	}

	postMCP := func(host, origin, secFetchSite, authHeader string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if secFetchSite != "" {
			req.Header.Set("Sec-Fetch-Site", secFetchSite)
		}
		if authHeader != "" {
			req.Header.Set("Authorization", authHeader)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	// 2. 反代 Host 白名单校验。
	resp = postMCP("evil.example.com", "", "", "Bearer super-secret-token")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid host, got %d", resp.StatusCode)
	}

	// 3. 跨站非法 Origin 拦截。
	resp = postMCP("mcp.example.com", "https://evil.example.com", "cross-site", "Bearer super-secret-token")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for untrusted origin, got %d", resp.StatusCode)
	}

	// 4. 白名单 Origin 预检放行并返回精确 ACAO。
	optReq, err := http.NewRequest(http.MethodOptions, ts.URL+"/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	optReq.Host = "mcp.example.com"
	optReq.Header.Set("Origin", "https://inspector.example.com")
	resp, err = http.DefaultClient.Do(optReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != "https://inspector.example.com" {
		t.Fatalf("unexpected preflight response: status=%d acao=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

	// 5. 缺失与错误 Bearer Token 均返回 401。
	resp = postMCP("mcp.example.com", "", "", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing token, got %d", resp.StatusCode)
	}
	resp = postMCP("mcp.example.com", "", "", "Bearer wrong-token")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong token, got %d", resp.StatusCode)
	}

	// 6. 使用官方 StreamableClientTransport 完成完整协议端到端调用与 SSE 进度流验证。
	var remoteProgressMu sync.Mutex
	var remoteProgress []*sdkmcp.ProgressNotificationParams
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "remote-agent", Version: "1.0"}, &sdkmcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *sdkmcp.ProgressNotificationClientRequest) {
			remoteProgressMu.Lock()
			remoteProgress = append(remoteProgress, req.Params)
			remoteProgressMu.Unlock()
		},
	})
	transport := &sdkmcp.StreamableClientTransport{
		Endpoint: ts.URL + "/mcp",
		HTTPClient: &http.Client{
			Transport: bearerRoundTripper{
				base:  http.DefaultTransport,
				token: "super-secret-token",
				host:  "mcp.example.com",
			},
		},
	}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("streamable client connect failed: %v", err)
	}
	t.Cleanup(func() { session.Close() })

	callRes, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: "list_groups"})
	if err != nil {
		t.Fatalf("streamable CallTool failed: %v", err)
	}
	lgOut := decodeStructured[mcp.ListGroupsOutput](t, callRes)
	if lgOut.Count != 1 || lgOut.Groups[0].Name != "ai" {
		t.Fatalf("unexpected remote list_groups: %+v", lgOut)
	}

	comboRes, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "sync_and_query_timeline",
		Arguments: map[string]any{"group": "ai"},
		Meta:      sdkmcp.Meta{"progressToken": "http-sync-1"},
	})
	if err != nil {
		t.Fatalf("remote sync_and_query_timeline failed: %v", err)
	}
	comboOut := decodeStructured[mcp.SyncAndQueryTimelineOutput](t, comboRes)
	if comboOut.Sync.NewEvents != 1 || comboOut.Timeline.Count != 1 || comboOut.Timeline.Items[0].Post.ID != "501" {
		t.Fatalf("unexpected remote sync_and_query_timeline: %+v", comboOut)
	}
	remoteProgressMu.Lock()
	gotProgress := len(remoteProgress)
	remoteProgressMu.Unlock()
	if gotProgress != 1 {
		t.Fatalf("expected 1 remote SSE progress notification, got %d", gotProgress)
	}
}

func TestServeHTTPGracefulShutdown(t *testing.T) {
	_, srv := newTestEnv(t, &fakeProvider{}, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- mcp.ServeHTTP(ctx, srv, config.MCP{Listen: "127.0.0.1:0", Path: "/mcp"}, nil)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil on graceful shutdown, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ServeHTTP did not shut down in time")
	}
}
