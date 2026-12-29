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
	"github.com/mochenya/xwatch/internal/store"
	"github.com/mochenya/xwatch/internal/store/sqlite"
)

type fakeProvider struct {
	mu        sync.Mutex
	pages     map[string]provider.TimelinePage
	calls     []string
	failure   map[string]bool
	posts     map[string]domain.Post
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
func (f *fakeProvider) FetchPost(_ context.Context, id string) (domain.Post, error) {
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
	return provider.FetchedRecord{Type: domain.Original, Post: domain.Post{ID: id, PublishedAt: time.Unix(1700000000, 0).UTC(), Content: "content " + id, RawJSON: "{}"}}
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
	f := &fakeProvider{pages: map[string]provider.TimelinePage{}, failure: map[string]bool{}, posts: map[string]domain.Post{}}
	e := app.New(db, f, app.Options{Concurrency: 2, DefaultMaxPages: 5, HydrateArticles: true, Now: func() time.Time { return now }})
	if _, err = e.UpsertGroup(ctx, app.UpsertGroupRequest{Name: "ai"}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "person", Groups: []string{"ai"}, Active: true}); err != nil {
		t.Fatal(err)
	}
	f.pages["person:"] = provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{record("101"), record("102")}, NextCursor: "next"}
	r, err := e.Sync(ctx, app.SyncRequest{Account: "person"})
	if err != nil || r.NewEvents != 2 || r.Results[0].Pages != 1 {
		t.Fatalf("baseline %+v %v", r, err)
	}
	f.pages["person:"] = provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{record("101"), record("201")}, NextCursor: "p2"}
	f.pages["person:p2"] = provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{record("201"), record("202")}, NextCursor: "p3"}
	f.pages["person:p3"] = provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{record("202"), record("102"), record("203")}, NextCursor: "p4"}
	r, err = e.Sync(ctx, app.SyncRequest{Group: "ai"})
	if err != nil || r.NewEvents != 3 || r.Results[0].Pages != 3 {
		t.Fatalf("incremental %+v %v", r, err)
	}
	q, err := e.QueryTimeline(ctx, app.QueryTimelineRequest{Account: "123", Group: "ai", Keyword: "20", Limit: 2})
	if err != nil || q.Total != 3 || q.Count != 2 {
		t.Fatalf("query %+v %v", q, err)
	}
	if _, err = e.GetPost(ctx, "201"); err != nil {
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
	rec := record("901")
	rec.Post.ContentIncomplete = true
	rec.Post.AuthorID = "1"
	full := record("901").Post
	full.Content = "完整正文"
	f := &fakeProvider{pages: map[string]provider.TimelinePage{"person:": {Profile: &provider.AccountProfile{PlatformID: "1", Username: "person"}, Records: []provider.FetchedRecord{rec}}}, posts: map[string]domain.Post{"901": full}}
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
	p, err := e.GetPost(ctx, "901")
	if err != nil || p.Author.PlatformID != "1" || p.Content != "完整正文" {
		t.Fatalf("post %+v %v", p, err)
	}
}

func TestHydrateQuotedAndSelfHealing(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	quotedPreview := record("800").Post
	quotedPreview.Content = "文章标题\n\n预览摘要"
	quotedPreview.ContentIncomplete = true
	outer := record("801")
	outer.Type = domain.Quote
	outer.Post.QuotedPost = &quotedPreview

	quotedFull := record("800").Post
	quotedFull.Content = "导语\n\n文章标题\n\n完整长文"
	quotedFull.ContentIncomplete = false

	f := &fakeProvider{
		pages: map[string]provider.TimelinePage{
			"person:": {
				Profile: &provider.AccountProfile{PlatformID: "1", Username: "person"},
				Records: []provider.FetchedRecord{outer},
			},
		},
		posts: map[string]domain.Post{},
	}
	e := app.New(db, f, app.Options{HydrateArticles: true})
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "person", Active: true}); err != nil {
		t.Fatal(err)
	}

	// 首次同步时上游补全失败，降级保存残缺版。
	r, err := e.Sync(ctx, app.SyncRequest{})
	if err != nil || r.Status != "completed" {
		t.Fatalf("degraded sync %+v %v", r, err)
	}
	p, err := e.GetPost(ctx, "800")
	if err != nil || p.Content != quotedPreview.Content {
		t.Fatalf("degraded post %+v %v", p, err)
	}

	// 上游恢复后再次同步，应自动重试补全并升级覆盖本地记录。
	f.posts["800"] = quotedFull
	r, err = e.Sync(ctx, app.SyncRequest{})
	if err != nil || r.Status != "completed" || r.NewPosts != 0 {
		t.Fatalf("healing sync %+v %v", r, err)
	}
	p, err = e.GetPost(ctx, "800")
	if err != nil || p.Content != quotedFull.Content {
		t.Fatalf("healed post %+v %v", p, err)
	}

	// 完整记录落库后第三次同步不应再调用 FetchPost。
	callsBefore := f.postCalls
	if _, err = e.Sync(ctx, app.SyncRequest{}); err != nil {
		t.Fatal(err)
	}
	if f.postCalls != callsBefore {
		t.Fatalf("unexpected extra hydrate calls: before=%d after=%d", callsBefore, f.postCalls)
	}
}

func TestFetchPostDirectAndNoSave(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	quotedPreview := record("700").Post
	quotedPreview.Content = "被引用预览"
	quotedPreview.ContentIncomplete = true
	quotedFull := record("700").Post
	quotedFull.Content = "被引用全文"
	quotedFull.Media = []domain.MediaItem{{Type: "photo", URL: "https://example.test/cover.jpg"}}

	mainPost := record("701").Post
	mainPost.Content = "主帖内容"
	mainPost.FullArticle = true
	mainPost.Media = []domain.MediaItem{{Type: "photo", URL: "https://example.test/main.jpg"}}
	mainPost.QuotedPost = &quotedPreview

	f := &fakeProvider{
		pages: map[string]provider.TimelinePage{},
		posts: map[string]domain.Post{"701": mainPost, "700": quotedFull},
	}
	e := app.New(db, f, app.Options{HydrateArticles: true})

	noSave := false
	noMedia := false
	got, err := e.FetchPost(ctx, app.FetchPostRequest{
		Target:       "https://x.com/user/status/701?s=20",
		Save:         &noSave,
		IncludeMedia: &noMedia,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "701" || len(got.Media) != 0 || got.QuotedPost == nil || got.QuotedPost.Content != "被引用全文" || len(got.QuotedPost.Media) != 0 {
		t.Fatalf("no-save fetch: %+v", got)
	}
	if _, err = e.GetPost(ctx, "701"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected not saved, got %v", err)
	}

	// 早期同步可能将短链预览误标为完整正文。
	legacy := record("701").Post
	legacy.Content = "https://t.co/abc"
	legacy.AuthorID = "42"
	if _, err = db.SavePost(ctx, legacy, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err = e.FetchPost(ctx, app.FetchPostRequest{Target: "https://x.com/user/status/701"})
	if err != nil || len(got.Media) != 1 || got.QuotedPost == nil || got.QuotedPost.Content != "被引用全文" {
		t.Fatalf("saved fetch: %+v %v", got, err)
	}
	saved, err := e.GetPost(ctx, "https://x.com/user/status/701")
	if err != nil || saved.Content != mainPost.Content || saved.QuotedPost == nil || saved.QuotedPost.Content != "被引用全文" {
		t.Fatalf("get saved by url: %+v %v", saved, err)
	}
	q, err := e.QueryTimeline(ctx, app.QueryTimelineRequest{})
	if err != nil || q.Total != 0 {
		t.Fatalf("timeline polluted: %+v %v", q, err)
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
		"old:":           {Profile: profile, Records: []provider.FetchedRecord{record("a")}, NextCursor: "next"},
		"renamed:next":   {Profile: profile, Records: []provider.FetchedRecord{record("a")}, NextCursor: "third"},
		"renamed:third":  {Profile: profile, Records: []provider.FetchedRecord{record("a")}, NextCursor: "fourth"},
		"renamed:fourth": {Profile: profile, Records: []provider.FetchedRecord{record("b")}, NextCursor: "next"},
	}}
	e := app.New(db, f, app.Options{})
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "old", Active: true}); err != nil {
		t.Fatal(err)
	}
	r, err := e.Sync(ctx, app.SyncRequest{Account: "old", MaxPages: 5})
	if err != nil || r.Status != "completed" || r.Results[0].Pages != 4 || r.NewEvents != 2 {
		t.Fatalf("backfill %+v %v", r, err)
	}
	a, err := db.GetAccount(ctx, "9")
	if err != nil || a.Username != "renamed" || a.DisplayName != "New Name" {
		t.Fatalf("identity %+v %v", a, err)
	}
}

func TestParseTimeExpr(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	got, err := app.ParseTimeExpr("", false, now)
	if err != nil || got != nil {
		t.Fatalf("empty: %v %v", got, err)
	}
	got, err = app.ParseTimeExpr("2026-12-01", true, now)
	if err != nil || !got.Equal(time.Date(2026, 12, 1, 23, 59, 59, 0, time.UTC)) {
		t.Fatalf("date end: %v %v", got, err)
	}
	got, err = app.ParseTimeExpr("7d", false, now)
	if err != nil || !got.Equal(now.Add(-7*24*time.Hour)) {
		t.Fatalf("relative days: %v %v", got, err)
	}
	got, err = app.ParseTimeExpr("2026-12-01T08:00:00+08:00", false, now)
	if err != nil || !got.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("rfc3339: %v %v", got, err)
	}
	if _, err = app.ParseTimeExpr("invalid", false, now); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected invalid argument, got %v", err)
	}
}

func TestSyncProgressCallback(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := &fakeProvider{
		pages: map[string]provider.TimelinePage{
			"ok1:": {Profile: &provider.AccountProfile{PlatformID: "1", Username: "ok1"}, Records: []provider.FetchedRecord{record("p1")}},
		},
		failure: map[string]bool{"bad1": true},
	}
	e := app.New(db, f, app.Options{Concurrency: 2})
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "ok1", Active: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.UpsertAccount(ctx, app.UpsertAccountRequest{Username: "bad1", Active: true}); err != nil {
		t.Fatal(err)
	}
	var events []app.SyncProgress
	pCtx := app.WithSyncProgress(ctx, func(p app.SyncProgress) {
		events = append(events, p)
	})
	res, err := e.Sync(pCtx, app.SyncRequest{})
	if err != nil || res.Status != "partial" {
		t.Fatalf("sync result: %+v %v", res, err)
	}
	if len(events) != 2 || events[0].Completed != 1 || events[1].Completed != 2 || events[1].Total != 2 {
		t.Fatalf("unexpected progress events: %+v", events)
	}
}

func TestAccountIdentityMigration(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e := app.New(db, &fakeProvider{}, app.Options{})
	load := func(name, id string) error {
		_, err := e.ImportAccounts(ctx, app.AccountsImportDTO{Accounts: []app.ImportAccount{{Username: name, PlatformID: id, Active: true}}})
		return err
	}
	for _, id := range []string{"", "42", "42", ""} {
		if err := load("alice", id); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range [][2]string{{"alice", "43"}, {"bob", "42"}, {"alice", "bad"}} {
		if err := load(v[0], v[1]); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatal(err)
		}
	}
	data, err := e.ExportAccounts(ctx)
	if err != nil || len(data.Accounts) != 1 || data.Accounts[0].PlatformID != "42" {
		t.Fatalf("%+v %v", data, err)
	}
}

type deferredCursorProvider struct {
	fakeProvider
	deferCalls   []bool
	resolveCalls int
	cursor       string
	resolved     provider.AccountProfile
}

func (d *deferredCursorProvider) FetchTimeline(ctx context.Context, r provider.FetchTimelineRequest) (provider.TimelinePage, error) {
	d.mu.Lock()
	d.deferCalls = append(d.deferCalls, r.DeferCursor)
	d.mu.Unlock()
	p, err := d.fakeProvider.FetchTimeline(ctx, r)
	if err == nil && r.DeferCursor {
		p.NextCursor = ""
		p.CursorDeferred = true
	}
	return p, err
}

func (d *deferredCursorProvider) ResolveNextCursor(_ context.Context, r provider.FetchTimelineRequest) (provider.AccountProfile, string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.resolveCalls++
	return d.resolved, d.cursor, nil
}

func TestDeferredCursorLazyResolution(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.UpsertAccount(ctx, store.UpsertAccountParams{Username: "alice", Active: true}); err != nil {
		t.Fatal(err)
	}
	a, err := db.GetAccount(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.UpdateAccountIdentity(ctx, a.ID, "42", "alice", "Alice Kept", time.Unix(1700000000, 0).UTC()); err != nil {
		t.Fatal(err)
	}

	p := &deferredCursorProvider{
		fakeProvider: fakeProvider{
			pages: map[string]provider.TimelinePage{
				"alice:":   {Profile: &provider.AccountProfile{PlatformID: "42", Username: "alice"}, Records: []provider.FetchedRecord{record("1")}},
				"alice:p2": {Profile: &provider.AccountProfile{PlatformID: "42", Username: "alice"}, Records: []provider.FetchedRecord{record("2")}},
			},
		},
		cursor:   "p2",
		resolved: provider.AccountProfile{PlatformID: "42", Username: "alice", DisplayName: "Alice Resolved"},
	}
	e := app.New(db, p, app.Options{DefaultMaxPages: 5})

	// 单页同步不应触发 ResolveNextCursor，且应保留已有 DisplayName。
	r, err := e.Sync(ctx, app.SyncRequest{Account: "alice", MaxPages: 1})
	if err != nil || r.Status != "completed" || p.resolveCalls != 0 {
		t.Fatalf("single page sync: res=%+v resolveCalls=%d err=%v", r, p.resolveCalls, err)
	}
	got, err := db.GetAccount(ctx, "42")
	if err != nil || got.DisplayName != "Alice Kept" {
		t.Fatalf("display name overwritten: %+v %v", got, err)
	}

	// 多页增量同步在首页全为新帖时应按需调用 ResolveNextCursor 并继续翻页。
	p.pages["alice:"] = provider.TimelinePage{
		Profile: &provider.AccountProfile{PlatformID: "42", Username: "alice"},
		Records: []provider.FetchedRecord{record("10"), record("11")},
	}
	p.pages["alice:p2"] = provider.TimelinePage{
		Profile: &provider.AccountProfile{PlatformID: "42", Username: "alice"},
		Records: []provider.FetchedRecord{record("1")},
	}
	r, err = e.Sync(ctx, app.SyncRequest{Account: "alice", MaxPages: 5})
	if err != nil || r.Status != "completed" || p.resolveCalls != 1 || r.Results[0].Pages != 2 {
		t.Fatalf("multi page sync: res=%+v resolveCalls=%d err=%v", r, p.resolveCalls, err)
	}
}
