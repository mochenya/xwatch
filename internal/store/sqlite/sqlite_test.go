package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/store"
	"github.com/mochenya/xwatch/internal/store/sqlite"
)

func TestStore(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "db.sqlite")
	s, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, name := range []string{"AI", "Go"} {
		if _, err = s.UpsertGroup(ctx, name, "", now); err != nil {
			t.Fatal(err)
		}
	}
	a, err := s.UpsertAccount(ctx, store.UpsertAccountParams{Username: "@person", Active: true, Groups: []string{"ai", "Go"}, Now: now})
	if err != nil || len(a.Groups) != 2 {
		t.Fatalf("account: %+v %v", a, err)
	}
	if _, err = s.UpsertAccount(ctx, store.UpsertAccountParams{Username: "missing", Active: true, Groups: []string{"unknown"}, Now: now}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected missing group: %v", err)
	}
	if _, err = s.GetAccount(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("rollback: %v", err)
	}
	if err = s.UpdateAccountIdentity(ctx, a.ID, "123", "renamed", "Name", now); err != nil {
		t.Fatal(err)
	}
	a, err = s.GetAccount(ctx, "123")
	if err != nil || a.Username != "renamed" {
		t.Fatalf("identity: %+v %v", a, err)
	}
	p := domain.Post{ID: "1", Content: "hello world", PublishedAt: now, QuotedPost: &domain.Post{ID: "2", PublishedAt: now, QuotedPost: &domain.Post{ID: "3", PublishedAt: now}}}
	for _, tt := range []struct {
		typ         domain.EventType
		post, event bool
	}{{domain.Original, true, true}, {domain.Original, false, false}, {domain.Repost, false, true}} {
		r, e := s.SaveTimelineRecord(ctx, store.SaveRecordParams{AccountID: a.ID, Post: p, Type: tt.typ, DiscoveredAt: now})
		if e != nil || r.PostCreated != tt.post || r.EventCreated != tt.event {
			t.Fatalf("save: %+v %v", r, e)
		}
	}
	from, to := now.Add(-time.Second), now.Add(time.Second)
	rows, total, err := s.QueryTimeline(ctx, store.TimelineQueryFilter{Group: "ai", Account: "123", Types: []domain.EventType{domain.Repost}, TimeField: domain.Discovered, From: &from, To: &to, Keyword: "hello", Limit: 10})
	if err != nil || total != 1 || len(rows) != 1 || rows[0].Post.QuotedPost == nil || rows[0].Post.QuotedPost.QuotedPost == nil {
		t.Fatalf("query: %+v %d %v", rows, total, err)
	}
	if _, err = s.GetPostWithContext(ctx, "3"); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteGroup(ctx, "AI"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetAccount(ctx, "renamed"); err != nil {
		t.Fatal(err)
	}
}

func TestSavePostUpgradeAndIsolation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	s, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })

	preview := domain.Post{
		ID:                "500",
		URL:               "https://x.com/writer/status/500",
		AuthorUsername:    "writer",
		Content:           "标题\n\n预览摘要",
		PublishedAt:       now,
		RawJSON:           `{"preview":true}`,
		ContentIncomplete: true,
	}
	created, err := s.SavePost(ctx, preview, now)
	if err != nil || !created {
		t.Fatalf("save preview: created=%v err=%v", created, err)
	}
	got, err := s.GetPostWithContext(ctx, "500")
	if err != nil || !got.ContentIncomplete || got.Content != preview.Content {
		t.Fatalf("get preview: %+v %v", got, err)
	}

	full := preview
	full.Content = "导语\n\n标题\n\n完整正文"
	full.Media = []domain.MediaItem{{Type: "photo", URL: "https://example.test/cover.jpg"}}
	full.RawJSON = `{"full":true}`
	full.ContentIncomplete = false
	created, err = s.SavePost(ctx, full, now)
	if err != nil || created {
		t.Fatalf("upgrade to full: created=%v err=%v", created, err)
	}
	got, err = s.GetPostWithContext(ctx, "500")
	if err != nil || got.ContentIncomplete || got.Content != full.Content || len(got.Media) != 1 || got.RawJSON != full.RawJSON {
		t.Fatalf("get full: %+v %v", got, err)
	}

	// 完整记录不应被后续残缺记录反向覆盖。
	created, err = s.SavePost(ctx, preview, now)
	if err != nil || created {
		t.Fatalf("ignore downgrade: created=%v err=%v", created, err)
	}
	got, err = s.GetPostWithContext(ctx, "500")
	if err != nil || got.ContentIncomplete || got.Content != full.Content {
		t.Fatalf("downgraded unexpectedly: %+v %v", got, err)
	}

	// SavePost 不应写入任何时间线事件。
	rows, total, err := s.QueryTimeline(ctx, store.TimelineQueryFilter{TimeField: domain.Published, Limit: 10})
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("unexpected timeline rows: total=%d len=%d err=%v", total, len(rows), err)
	}
}

func TestMergePostMetadata(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	p := domain.Post{ID: "1", PublishedAt: now, Content: "original"}
	outer := domain.Post{ID: "2", PublishedAt: now, QuotedPost: &p}
	if _, err = db.SavePost(ctx, outer, now); err != nil {
		t.Fatal(err)
	}
	p.AuthorID = "42"
	p.AuthorName = "Alice"
	p.Content = "other"
	p.ReplyToPostID = "8"
	p.QuotedPost = &domain.Post{ID: "3", PublishedAt: now}
	if _, err = db.SavePost(ctx, p, now); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetPostWithContext(ctx, "1")
	if err != nil || got.AuthorID != "42" || got.AuthorName != "Alice" || got.Content != "original" || got.ReplyToPostID != "8" || got.QuotedPost == nil || got.QuotedPost.ID != "3" {
		t.Fatalf("%+v %v", got, err)
	}
	p.AuthorID = "99"
	if _, err = db.SavePost(ctx, p, now); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatal(err)
	}
}

func TestSaveExpandedLinks(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	p := domain.Post{ID: "42", PublishedAt: now}
	const full = "Read https://www.example.org/news"
	for _, tc := range []struct{ in, want string }{
		{"Read https://mirror.test/t.co/abc", "Read https://mirror.test/t.co/abc"},
		{"Read https://t.co/abc", "Read https://t.co/abc"},
		{"Changed https://example.org/other", "Read https://t.co/abc"},
		{full, full},
		{"Read https://t.co/abc", full},
		{"Read https://example.org/other", full},
	} {
		p.Content = tc.in
		if _, err = db.SavePost(ctx, p, now); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetPostWithContext(ctx, p.ID)
		if err != nil || got.Content != tc.want {
			t.Fatalf("%q: %+v %v", tc.in, got, err)
		}
	}
	if !domain.ImprovesPostLinks("Read example.org/ne…", full) {
		t.Fatal("未恢复省略链接")
	}
}
