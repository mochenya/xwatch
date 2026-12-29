package teapawt_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/provider/teapawt"
)

func server(t *testing.T, h http.HandlerFunc) *teapawt.Client {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return teapawt.New(s.URL, "test", time.Second, 0)
}

const profile = `<div class="profile-banner"><img src="https://pbs.twimg.com/profile_banners/42/111/1500x500"></div>
<div class="profile-card"><a class="profile-card-fullname">Alice</a><a class="profile-card-username">@alice</a></div>
<div class="show-more"><a href="/alice?cursor=a%2Bb">Load more</a></div>`

func TestTimeline(t *testing.T) {
	const quote = `<blockquote><b>Bob (@bob)</b><p>quoted</p><footer>— <cite><a href="/bob/status/2132948985224794121">link</a></cite></footer></blockquote>`
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cursor") != "a+b" {
			t.Errorf("cursor %s", r.URL)
		}
		switch r.URL.Path {
		case "/alice":
			fmt.Fprint(w, profile)
		case "/alice/rss":
			fmt.Fprint(w, "<rss><channel><title>Alice / @alice</title>")
			for i, v := range []struct{ title, author, body string }{
				{"Pinned: short", "alice", "<p>one &amp; two<br>line</p><img src=\"https://img/a\">"},
				{"RT @bob (by @alice): hi", "bob", "<p>hi</p>" + quote},
				{"R to @bob: ok", "alice", "<p>ok</p>"},
				{"quote", "alice", "<p>main</p>" + quote},
				{"Article", "alice", `<a href="/alice/article/11">preview</a>`},
			} {
				fmt.Fprintf(w, `<item><title>%s</title><link>https://example.org/%s/status/%d</link><guid>ignored</guid><description><![CDATA[%s]]></description><pubDate>Mon, 07 Dec 2026 20:31:23 GMT</pubDate></item>`, v.title, v.author, i+1, v.body)
			}
			fmt.Fprint(w, "</channel></rss>")
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	})
	page, err := c.FetchTimeline(t.Context(), provider.FetchTimelineRequest{Username: "alice", Cursor: "a+b"})
	if err != nil || page.Profile.PlatformID != "42" || page.NextCursor != "a+b" || len(page.Records) != 5 {
		t.Fatalf("%+v %v", page, err)
	}
	for i, want := range []domain.EventType{domain.Original, domain.Repost, domain.Reply, domain.Quote, domain.Original} {
		r := page.Records[i]
		if r.Type != want || r.Post.PublishedAt.IsZero() || !json.Valid([]byte(r.Post.RawJSON)) {
			t.Fatalf("%+v", r)
		}
	}
	if p := page.Records[0].Post; p.Content != "one & two\nline" || p.AuthorID != "42" || len(p.Media) != 1 {
		t.Fatalf("%+v", p)
	}
	if p := page.Records[1].Post; p.AuthorID != "" || p.AuthorUsername != "bob" || p.ID != "2" {
		t.Fatalf("%+v", p)
	}
	if p := page.Records[3].Post; p.Content != "main" || p.QuotedPost == nil || p.QuotedPost.Content != "quoted" || p.QuotedPost.PublishedAt.IsZero() {
		t.Fatalf("%+v", p)
	}
	if !page.Records[4].Post.ContentIncomplete {
		t.Fatal("文章预览误标完整")
	}
}

func TestIdentityAndErrors(t *testing.T) {
	for _, tt := range []struct {
		name, id, html, rss string
		status              int
		want                error
	}{
		{"bound empty profile", "42", strings.ReplaceAll(profile, "profile_banners", "profile_images"), "<rss><channel><title>A / @alice</title></channel></rss>", 200, nil},
		{"unbound empty profile", "", strings.ReplaceAll(profile, "profile_banners", "profile_images"), "<rss><channel><title>A / @alice</title></channel></rss>", 200, domain.ErrUpstreamUnavailable},
		{"rename", "42", profile, "<rss><channel><title>A / @alice</title></channel></rss>", 200, nil},
		{"wrong ID", "43", profile, "", 200, domain.ErrUpstreamUnavailable},
		{"no banner", "", strings.ReplaceAll(profile, "profile_banners", "profile_images"), "", 200, domain.ErrUpstreamUnavailable},
		{"challenge", "", profile, "<html></html>", 200, domain.ErrUpstreamUnavailable},
		{"wrong feed", "", profile, "<rss><channel><title>B / @bob</title></channel></rss>", 200, domain.ErrUpstreamUnavailable},
		{"missing", "", profile, "", 404, domain.ErrNotFound},
		{"limited", "", profile, "", 429, domain.ErrRateLimited},
	} {
		t.Run(tt.name, func(t *testing.T) {
			name := "alice"
			path := "/alice"
			if tt.id != "" {
				name = "old"
				path = "/i/user/" + tt.id
			}
			c := server(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case path:
					fmt.Fprint(w, tt.html)
				case "/alice/rss":
					w.WriteHeader(tt.status)
					fmt.Fprint(w, tt.rss)
				default:
					t.Errorf("unexpected %s", r.URL)
				}
			})
			page, err := c.FetchTimeline(t.Context(), provider.FetchTimelineRequest{Username: name, PlatformID: tt.id})
			if !errors.Is(err, tt.want) || err == nil && page.Profile.Username != "alice" {
				t.Fatalf("%+v %v", page, err)
			}
		})
	}
}

func TestFetchPost(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/statuses/2132941505845239908" {
			fmt.Fprint(w, `{"id":"2132941505845239908","account":{"id":"42","username":"alice"}}`)
			return
		}
		if r.URL.Path == "/alice/article/11" {
			fmt.Fprint(w, `<div class="note"><article><h1>Title</h1><p>Full body</p></article></div>`)
			return
		}
		fmt.Fprint(w, `<div class="before-tweet"><a class="tweet-link" href="/bob/status/20"></a></div>
 <div class="main-tweet"><span class="tweet-date"><a href="/alice/status/2132941505845239908#m"></a></span>
 <div class="tweet-content">Intro</div><a href="/alice/article/11"></a></div><div class="tweet-content">other</div>`)
	})
	p, err := c.FetchPost(t.Context(), "2132941505845239908")
	if err != nil || p.AuthorID != "42" || !p.FullArticle || p.Content != "Intro\n\nTitle\nFull body" || p.ReplyToPostID != "20" || p.AuthorUsername != "alice" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err = c.FetchPost(t.Context(), "21"); !errors.Is(err, domain.ErrUpstreamUnavailable) {
		t.Fatal(err)
	}
}

func TestResolveIDFromOwnPost(t *testing.T) {
	for _, author := range []string{"alice", "bob"} {
		t.Run(author, func(t *testing.T) {
			c := server(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/alice":
					fmt.Fprint(w, strings.ReplaceAll(profile, "profile_banners", "profile_images"))
				case "/alice/rss":
					fmt.Fprint(w, `<rss><channel><title>Alice / @alice</title>
 <item><title>RT @bob (by @alice): hi</title><link>/bob/status/1</link><description>hi</description><pubDate>Mon, 07 Dec 2026 20:31:23 GMT</pubDate></item>
 <item><link>/alice/status/2</link><description>hello</description><pubDate>Mon, 07 Dec 2026 20:31:23 GMT</pubDate></item></channel></rss>`)
				case "/api/v1/statuses/2":
					fmt.Fprintf(w, `{"id":"2","account":{"id":"99","username":"%s"}}`, author)
				default:
					t.Errorf("unexpected %s", r.URL)
				}
			})
			page, err := c.FetchTimeline(t.Context(), provider.FetchTimelineRequest{Username: "alice"})
			if author == "bob" {
				if !errors.Is(err, domain.ErrUpstreamUnavailable) {
					t.Fatal(err)
				}
			} else if err != nil || page.Profile.PlatformID != "99" || page.Records[1].Post.AuthorID != "99" {
				t.Fatalf("%+v %v", page, err)
			}
		})
	}
}

func TestPostLinks(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<div class="main-tweet"><span class="tweet-date"><a href="/alice/status/2132941505845239908"></a></span>
 <div class="tweet-content"><a href="/bob">@bob</a> <a href="https://example.org/full?a=1&amp;b=2"><span>example…</span></a> <a href="javascript:void(0)">bad…</a></div>
 <div class="quote"><a class="quote-link" href="/bob/status/2132941505845239907"></a><div class="quote-text"><a href="https://example.org/quoted">example...</a></div></div></div>`)
	})
	p, err := c.FetchPost(t.Context(), "2132941505845239908")
	if err != nil || p.AuthorID != "" || p.Content != "@bob https://example.org/full?a=1&b=2 bad…" || p.QuotedPost == nil || p.QuotedPost.Content != "https://example.org/quoted" {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestRSSProxyLinks(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/alice" {
			fmt.Fprint(w, profile)
			return
		}
		fmt.Fprintf(w, `<rss><channel><title>Alice / @alice</title>
 <item><link>/alice/status/1</link><description><![CDATA[<p>http://%[1]s/t.co/abc https://other.test/t.co/def</p><blockquote><p>http://%[1]s/t.co/xyz</p><footer><cite><a href="/bob/status/2132948985224794121">link</a></cite></footer></blockquote>]]></description><pubDate>Mon, 07 Dec 2026 20:31:23 GMT</pubDate></item></channel></rss>`, r.Host)
	})
	page, err := c.FetchTimeline(t.Context(), provider.FetchTimelineRequest{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	p := page.Records[0].Post
	if p.ContentIncomplete || p.Content != "https://t.co/abc https://other.test/t.co/def" || p.QuotedPost == nil || !p.QuotedPost.ContentIncomplete || p.QuotedPost.Content != "https://t.co/xyz" || !strings.Contains(p.RawJSON, "/t.co/abc") {
		t.Fatalf("%+v", p)
	}
}

func TestRSSFirstDeferCursor(t *testing.T) {
	t.Run("fast path single request", func(t *testing.T) {
		var paths []string
		c := server(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			fmt.Fprint(w, `<rss><channel><title>Alice Display / @Alice</title><item><link>/Alice/status/1</link><description>hi</description><pubDate>Mon, 07 Dec 2026 20:31:23 GMT</pubDate></item></channel></rss>`)
		})
		page, err := c.FetchTimeline(t.Context(), provider.FetchTimelineRequest{
			PlatformID:  "42",
			Username:    "alice",
			DeferCursor: true,
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if len(paths) != 1 || paths[0] != "/alice/rss" {
			t.Fatalf("expected single /alice/rss call, got %v", paths)
		}
		if !page.CursorDeferred || page.NextCursor != "" {
			t.Fatalf("expected deferred cursor, got %+v", page)
		}
		if page.Profile == nil || page.Profile.PlatformID != "42" || page.Profile.Username != "Alice" || page.Profile.DisplayName != "Alice Display" {
			t.Fatalf("unexpected profile: %+v", page.Profile)
		}
	})

	t.Run("fallback to profile on 404 rename", func(t *testing.T) {
		var paths []string
		c := server(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch r.URL.Path {
			case "/old/rss":
				w.WriteHeader(http.StatusNotFound)
			case "/i/user/42":
				fmt.Fprint(w, profile)
			case "/alice/rss":
				fmt.Fprint(w, `<rss><channel><title>Alice / @alice</title></channel></rss>`)
			default:
				t.Errorf("unexpected %s", r.URL)
			}
		})
		page, err := c.FetchTimeline(t.Context(), provider.FetchTimelineRequest{
			PlatformID:  "42",
			Username:    "old",
			DeferCursor: true,
		})
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if page.CursorDeferred || page.NextCursor != "a+b" || page.Profile.Username != "alice" {
			t.Fatalf("unexpected page: %+v", page)
		}
		if strings.Join(paths, ",") != "/old/rss,/i/user/42,/alice/rss" {
			t.Fatalf("unexpected paths: %v", paths)
		}
	})

	t.Run("fallback on title mismatch", func(t *testing.T) {
		var paths []string
		c := server(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch r.URL.Path {
			case "/old/rss":
				fmt.Fprint(w, `<rss><channel><title>Other / @other</title></channel></rss>`)
			case "/i/user/42":
				fmt.Fprint(w, profile)
			case "/alice/rss":
				fmt.Fprint(w, `<rss><channel><title>Alice / @alice</title></channel></rss>`)
			}
		})
		page, err := c.FetchTimeline(t.Context(), provider.FetchTimelineRequest{
			PlatformID:  "42",
			Username:    "old",
			DeferCursor: true,
		})
		if err != nil || page.CursorDeferred || page.Profile.Username != "alice" {
			t.Fatalf("unexpected %+v %v", page, err)
		}
	})

	t.Run("no fallback on 429", func(t *testing.T) {
		var paths []string
		c := server(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			w.WriteHeader(http.StatusTooManyRequests)
		})
		_, err := c.FetchTimeline(t.Context(), provider.FetchTimelineRequest{
			PlatformID:  "42",
			Username:    "alice",
			DeferCursor: true,
		})
		if !errors.Is(err, domain.ErrRateLimited) || len(paths) != 1 {
			t.Fatalf("expected single 429 failure, got paths=%v err=%v", paths, err)
		}
	})

	t.Run("resolve next cursor", func(t *testing.T) {
		c := server(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/i/user/42" {
				t.Errorf("unexpected %s", r.URL)
			}
			fmt.Fprint(w, profile)
		})
		p, cursor, err := c.ResolveNextCursor(t.Context(), provider.FetchTimelineRequest{
			PlatformID: "42",
			Username:   "old",
		})
		if err != nil || cursor != "a+b" || p.Username != "alice" || p.PlatformID != "42" {
			t.Fatalf("unexpected %+v cursor=%q err=%v", p, cursor, err)
		}
	})
}
