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
