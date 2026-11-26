package app_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/store/sqlite"
)

type fakeProvider struct {
	mu        sync.Mutex
	pages     map[string]provider.TimelinePage
	calls     []string
	failure   map[string]bool
	posts     map[string]provider.FetchedPost
	postCalls int
}

func (f *fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) FetchTimeline(_ context.Context, r provider.FetchTimelineRequest) (provider.TimelinePage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := r.Username + ":" + r.Cursor
	f.calls = append(f.calls, key)
	if f.failure[r.Username] {
		return provider.TimelinePage{}, errors.New("offline failure")
	}
	p, ok := f.pages[key]
	if !ok {
		return provider.TimelinePage{}, fmt.Errorf("unexpected page %s", key)
	}
	return p, nil
}
func (f *fakeProvider) FetchPost(_ context.Context, id string) (provider.FetchedPost, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.postCalls++
	p, ok := f.posts[id]
	if !ok {
		return p, errors.New("unavailable")
	}
	return p, nil
}
func record(id string) provider.FetchedRecord {
	return provider.FetchedRecord{Type: domain.Original, Post: provider.FetchedPost{Post: domain.Post{ID: id, PublishedAt: time.Unix(1700000000, 0).UTC(), Content: "content " + id, RawJSON: "{}"}}}
}
func TestSyncAndQuery(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	now := time.Unix(1800000000, 0).UTC()
	profile := &provider.AccountProfile{PlatformID: "123", Username: "person", DisplayName: "Person"}
	f := &fakeProvider{pages: map[string]provider.TimelinePage{}, failure: map[string]bool{}, posts: map[string]provider.FetchedPost{}}
	e := app.New(db, f, app.Options{Concurrency: 2, DefaultMaxPages: 5, HydrateArticles: true, Now: func() time.Time { return now }})
	if _, err = e.UpsertGroup(ctx, app.UpsertGroupRequest{Name: "ai"}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "person", Groups: []string{"ai"}, Active: true}); err != nil {
		t.Fatal(err)
	}
	f.pages["person:"] = provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{record("old1"), record("old2")}, NextCursor: "next"}
	r, err := e.Sync(ctx, app.SyncRequest{Account: "person"})
	if err != nil || r.NewEvents != 2 || r.Results[0].Pages != 1 {
		t.Fatalf("baseline %+v %v", r, err)
	}
	f.pages["person:"] = provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{record("old1"), record("new1")}, NextCursor: "p2"}
	f.pages["person:p2"] = provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{record("new1"), record("new2")}, NextCursor: "p3"}
	f.pages["person:p3"] = provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{record("new2"), record("old2"), record("new3")}, NextCursor: "p4"}
	r, err = e.Sync(ctx, app.SyncRequest{Group: "ai"})
	if err != nil || r.NewEvents != 3 || r.Results[0].Pages != 3 {
		t.Fatalf("incremental %+v %v", r, err)
	}
	q, err := e.QueryTimeline(ctx, app.QueryTimelineRequest{Account: "123", Group: "ai", Keyword: "new", Limit: 2})
	if err != nil || q.Total != 3 || q.Count != 2 {
		t.Fatalf("query %+v %v", q, err)
	}
	if _, err = e.GetPost(ctx, "new1"); err != nil {
		t.Fatal(err)
	}
	if _, err = e.QueryTimeline(ctx, app.QueryTimelineRequest{Limit: 201}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("limit %v", err)
	}
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "broken", Active: true}); err != nil {
		t.Fatal(err)
	}
	f.failure["broken"] = true
	r, err = e.Sync(ctx, app.SyncRequest{})
	if err != nil || r.Status != "partial" || r.AccountsSucceeded != 1 || r.AccountsFailed != 1 {
		t.Fatalf("partial %+v %v", r, err)
	}
	exported, err := e.ExportAccounts(ctx)
	if err != nil || len(exported.Accounts) != 2 || len(exported.Groups) != 1 {
		t.Fatalf("export %+v %v", exported, err)
	}
	if _, err = e.ImportAccounts(ctx, exported); err != nil {
		t.Fatal(err)
	}
}

func TestHydrateOnlyNewPosts(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	rec := record("article")
	rec.Post.NeedsPostHydrate = true
	full := record("article").Post
	full.Post.Content = "完整正文"
	f := &fakeProvider{pages: map[string]provider.TimelinePage{"person:": {Profile: &provider.AccountProfile{PlatformID: "1", Username: "person"}, Records: []provider.FetchedRecord{rec}}}, posts: map[string]provider.FetchedPost{"article": full}}
	e := app.New(db, f, app.Options{HydrateArticles: true})
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "person", Active: true}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		r, err := e.Sync(ctx, app.SyncRequest{})
		if err != nil || r.Status != "completed" {
			t.Fatalf("sync %+v %v", r, err)
		}
	}
	if f.postCalls != 1 {
		t.Fatalf("hydrate calls = %d", f.postCalls)
	}
	p, err := e.GetPost(ctx, "article")
	if err != nil || p.Content != "完整正文" {
		t.Fatalf("post %+v %v", p, err)
	}
}

func TestExplicitBackfillAndRename(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	profile := &provider.AccountProfile{PlatformID: "9", Username: "renamed", DisplayName: "New Name"}
	f := &fakeProvider{pages: map[string]provider.TimelinePage{
		"old:":     {Profile: profile, Records: []provider.FetchedRecord{record("a")}, NextCursor: "next"},
		"old:next": {Profile: profile, Records: []provider.FetchedRecord{record("b")}},
	}}
	e := app.New(db, f, app.Options{})
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "old", Active: true}); err != nil {
		t.Fatal(err)
	}
	r, err := e.Sync(ctx, app.SyncRequest{Account: "old", MaxPages: 2})
	if err != nil || r.Status != "completed" || r.Results[0].Pages != 2 || r.NewEvents != 2 {
		t.Fatalf("backfill %+v %v", r, err)
	}
	a, err := db.GetAccount(ctx, "9")
	if err != nil || a.Username != "renamed" || a.DisplayName != "New Name" {
		t.Fatalf("identity %+v %v", a, err)
	}
}
