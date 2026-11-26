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
	if page.Records[2].Post.Post.ReplyToPostID != "103" {
		t.Fatal("reply target missing")
	}
	if !page.Records[1].Post.NeedsPostHydrate || page.Records[1].Post.Post.QuotedPost.ID != "103" || len(page.Records[0].Post.Post.Media) != 1 {
		t.Fatal("normalization failed")
	}
	p, err := c.FetchPost(context.Background(), "102")
	if err != nil || p.NeedsPostHydrate || !strings.Contains(p.Post.Content, "Paragraph two") {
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
