package fxembed_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/provider/fxembed"
)

func TestClient(t *testing.T) {
	timeline, err := os.ReadFile("testdata/timeline.json")
	if err != nil {
		t.Fatal(err)
	}
	article, err := os.ReadFile("testdata/article.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "test-agent" {
			t.Error("missing agent")
		}
		switch r.URL.Path {
		case "/2/profile/id:1/statuses":
			if r.URL.Query().Get("cursor") != "abc" {
				t.Error("missing cursor")
			}
			w.Write(timeline)
		case "/2/status/102":
			w.Write(article)
		case "/2/status/429":
			w.WriteHeader(429)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := fxembed.New(server.URL, "test-agent", time.Second, 0)
	page, err := c.FetchTimeline(context.Background(), provider.FetchTimelineRequest{PlatformID: "1", Username: "old", Cursor: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Profile.PlatformID != "1" || page.NextCursor != "next" || len(page.Records) != 4 {
		t.Fatalf("page: %+v", page)
	}
	for i, want := range []domain.EventType{domain.Original, domain.Repost, domain.Reply, domain.Quote} {
		if page.Records[i].Type != want {
			t.Errorf("type %d: %s", i, page.Records[i].Type)
		}
	}
	if page.Records[2].Post.ReplyToPostID != "103" {
		t.Fatal("reply target missing")
	}
	if !page.Records[1].Post.ContentIncomplete || page.Records[1].Post.QuotedPost.ID != "103" || len(page.Records[0].Post.Media) != 1 {
		t.Fatal("normalization failed")
	}
	p, err := c.FetchPost(context.Background(), "102")
	if err != nil || p.ContentIncomplete || !strings.Contains(p.Content, "Paragraph two") {
		t.Fatalf("article: %+v %v", p, err)
	}
	_, err = c.FetchPost(context.Background(), "429")
	if !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("rate limit: %v", err)
	}
	_, err = c.FetchPost(context.Background(), "missing")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("not found: %v", err)
	}
}
func TestRateLimitCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	defer srv.Close()
	c := fxembed.New(srv.URL, "test", time.Second, time.Hour)
	c.FetchPost(context.Background(), "1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.FetchPost(ctx, "2")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestEmptyTimelineResolvesProfile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/2/profile/empty/statuses":
			w.Write([]byte(`{"code":200,"results":[],"cursor":{"bottom":null}}`))
		case "/2/profile/empty":
			w.Write([]byte(`{"code":200,"user":{"id":"9","screen_name":"empty","name":"Empty"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := fxembed.New(server.URL, "test", time.Second, 0)
	page, err := c.FetchTimeline(context.Background(), provider.FetchTimelineRequest{Username: "empty"})
	if err != nil || page.Profile == nil || page.Profile.PlatformID != "9" || len(page.Records) != 0 {
		t.Fatalf("empty timeline: %+v %v", page, err)
	}
}

func TestTimelineNotFoundCanMeanEmpty(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/2/profile/empty" {
			w.Write([]byte(`{"code":200,"user":{"id":"9","screen_name":"empty"}}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer server.Close()
	c := fxembed.New(server.URL, "test", time.Second, 0)
	page, err := c.FetchTimeline(context.Background(), provider.FetchTimelineRequest{Username: "empty"})
	if err != nil || page.Profile == nil || page.Profile.PlatformID != "9" || len(page.Records) != 0 {
		t.Fatalf("empty: %+v %v", page, err)
	}
	_, err = c.FetchTimeline(context.Background(), provider.FetchTimelineRequest{Username: "missing"})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestDecodeArticleFidelityAndQuotedIncomplete(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/2/status/200":
			w.Write([]byte(`{"code":200,"status":{"type":"status","id":"200","text":"推荐阅读 https://x.com/i/article/999","created_timestamp":1700000010,"author":{"id":"1","screen_name":"writer"},"article":{"title":"文章标题","preview_text":"预览","cover_media":{"media_info":{"original_img_url":"https://example.test/cover.jpg"}},"content":{"blocks":[{"text":"第一段"},{"text":"   "},{"text":"第二段"}]}}}}`))
		case "/2/profile/owner/statuses":
			w.Write([]byte(`{"code":200,"results":[{"type":"status","id":"201","text":"引用一篇长文","created_timestamp":1700000011,"author":{"id":"1","screen_name":"owner"},"quote":{"type":"status","id":"200","text":"https://x.com/i/article/999","created_timestamp":1700000010,"author":{"id":"2","screen_name":"writer"},"article":{"title":"文章标题","preview_text":"预览摘要","content":{"blocks":[]}}}}],"cursor":{"bottom":""}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := fxembed.New(server.URL, "test", time.Second, 0)
	p, err := c.FetchPost(context.Background(), "200")
	if err != nil {
		t.Fatal(err)
	}
	wantContent := "推荐阅读\n\n文章标题\n\n第一段\n\n第二段"
	if p.ContentIncomplete || p.Content != wantContent {
		t.Fatalf("content = %q (incomplete=%v), want %q", p.Content, p.ContentIncomplete, wantContent)
	}
	if len(p.Media) != 1 || p.Media[0].Type != "photo" || p.Media[0].URL != "https://example.test/cover.jpg" {
		t.Fatalf("cover media = %+v", p.Media)
	}
	page, err := c.FetchTimeline(context.Background(), provider.FetchTimelineRequest{Username: "owner"})
	if err != nil || len(page.Records) != 1 || page.Records[0].Post.QuotedPost == nil {
		t.Fatalf("timeline: %+v %v", page, err)
	}
	quoted := page.Records[0].Post.QuotedPost
	if !quoted.ContentIncomplete || quoted.Content != "文章标题\n\n预览摘要" {
		t.Fatalf("quoted = %+v", quoted)
	}
}
