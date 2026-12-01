package app

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/store"
)

func (e *engine) Sync(ctx context.Context, r SyncRequest) (SyncResult, error) {
	if r.Account != "" && r.Group != "" {
		return SyncResult{}, fmt.Errorf("账号与分组不能同时指定: %w", domain.ErrInvalidArgument)
	}
	if r.MaxPages < 0 {
		return SyncResult{}, fmt.Errorf("最大页数不能小于 0: %w", domain.ErrInvalidArgument)
	}
	scope := "all"
	var accounts []domain.Account
	var err error
	if r.Account != "" {
		scope = "account:" + r.Account
		var a domain.Account
		a, err = e.store.GetAccount(ctx, r.Account)
		if err == nil {
			accounts = []domain.Account{a}
		}
	} else {
		if r.Group != "" {
			scope = "group:" + r.Group
			if err = e.requireGroup(ctx, r.Group); err != nil {
				return SyncResult{}, err
			}
		}
		accounts, err = e.store.ListAccounts(ctx, store.AccountListFilter{Group: r.Group})
	}
	if err != nil {
		return SyncResult{}, err
	}
	out := SyncResult{Scope: scope, Status: "completed", StartedAt: e.opts.Now().UTC(), AccountsTotal: len(accounts), Results: make([]AccountSyncResult, len(accounts))}
	sem := make(chan struct{}, e.opts.Concurrency)
	var wg sync.WaitGroup
	for i, a := range accounts {
		wg.Add(1)
		go func(i int, a domain.Account) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
				out.Results[i] = e.syncAccount(ctx, a, r)
			case <-ctx.Done():
				out.Results[i] = AccountSyncResult{Account: a.Username, Status: "failed", Error: ctx.Err().Error()}
			}
		}(i, a)
	}
	wg.Wait()
	for _, item := range out.Results {
		out.NewPosts += item.NewPosts
		out.NewEvents += item.NewEvents
		if item.Status == "completed" {
			out.AccountsSucceeded++
		} else {
			out.AccountsFailed++
		}
	}
	if out.AccountsFailed > 0 {
		if out.AccountsSucceeded > 0 {
			out.Status = "partial"
		} else {
			out.Status = "failed"
		}
	}
	out.FinishedAt = e.opts.Now().UTC()
	return out, nil
}
func (e *engine) syncAccount(ctx context.Context, a domain.Account, r SyncRequest) AccountSyncResult {
	result := AccountSyncResult{Account: a.Username, Status: "failed"}
	fail := func(err error) AccountSyncResult { result.Error = err.Error(); return result }
	history, err := e.store.HasTimelineHistory(ctx, a.ID)
	if err != nil {
		return fail(err)
	}
	max := r.MaxPages
	if max == 0 {
		max = e.opts.DefaultMaxPages
		if !history {
			max = 1
		}
	}
	hydrate := e.opts.HydrateArticles
	if r.HydrateArticles != nil {
		hydrate = *r.HydrateArticles
	}
	seen := map[string]bool{}
	cursors := map[string]bool{}
	cursor := ""
	oldHits := 0
	var profile *provider.AccountProfile
	for result.Pages < max {
		page, err := e.provider.FetchTimeline(ctx, provider.FetchTimelineRequest{PlatformID: a.PlatformID, Username: a.Username, Cursor: cursor})
		if err != nil {
			return fail(fmt.Errorf("获取时间线: %w", err))
		}
		result.Pages++
		if page.Profile != nil {
			if a.PlatformID != "" && a.PlatformID != page.Profile.PlatformID {
				return fail(fmt.Errorf("数据源返回的账号 ID 与监控账号不一致"))
			}
			profile = page.Profile
		}
		newOnPage := 0
		for _, rec := range page.Records {
			key := string(rec.Type) + "\x00" + rec.Post.ID
			if seen[key] {
				continue
			}
			seen[key] = true
			p, err := e.hydratePostTree(ctx, rec.Post, 0, hydrate)
			if err != nil {
				return fail(err)
			}
			saved, err := e.store.SaveTimelineRecord(ctx, store.SaveRecordParams{AccountID: a.ID, Post: p, Type: rec.Type, DiscoveredAt: e.opts.Now().UTC()})
			if err != nil {
				return fail(fmt.Errorf("保存时间线: %w", err))
			}
			if saved.PostCreated {
				result.NewPosts++
			}
			if saved.EventCreated {
				result.NewEvents++
				newOnPage++
			} else {
				oldHits++
			}
		}
		if oldHits >= 2 || newOnPage == 0 || page.NextCursor == "" || cursors[page.NextCursor] {
			break
		}
		cursors[page.NextCursor] = true
		cursor = page.NextCursor
	}
	if profile != nil {
		if err = e.store.UpdateAccountIdentity(ctx, a.ID, profile.PlatformID, profile.Username, profile.DisplayName, e.opts.Now().UTC()); err != nil {
			return fail(fmt.Errorf("更新账号身份: %w", err))
		}
		result.Account = profile.Username
	} else if a.PlatformID == "" {
		return fail(fmt.Errorf("上游未返回账号身份，无法绑定平台 ID"))
	} else {
		if err = e.store.UpdateAccountIdentity(ctx, a.ID, a.PlatformID, a.Username, a.DisplayName, e.opts.Now().UTC()); err != nil {
			return fail(err)
		}
	}
	result.Status = "completed"
	return result
}

// hydratePostTree 递归补全当前帖子及最多两层引用帖的不完整正文。
func (e *engine) hydratePostTree(ctx context.Context, p domain.Post, depth int, hydrate bool) (domain.Post, error) {
	if hydrate && p.ContentIncomplete {
		existing, lookupErr := e.store.GetPostWithContext(ctx, p.ID)
		if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
			return domain.Post{}, fmt.Errorf("检查帖子是否已存在: %w", lookupErr)
		}
		if lookupErr == nil && !existing.ContentIncomplete {
			// 本地已有完整正文时直接复用，避免重复请求上游，同时保证返回给调用方的内容完整。
			if existing.QuotedPost == nil && p.QuotedPost != nil {
				existing.QuotedPost = p.QuotedPost
			}
			p = existing
		} else {
			full, err := e.provider.FetchPost(ctx, p.ID)
			if err != nil {
				e.opts.Logger.Warn("补全文章正文失败，保留已有内容", "post_id", p.ID, "error", err)
			} else if full.ID == p.ID {
				if full.QuotedPost == nil && p.QuotedPost != nil {
					full.QuotedPost = p.QuotedPost
				}
				p = full
			}
		}
	}
	if p.QuotedPost != nil && depth < 2 {
		q, err := e.hydratePostTree(ctx, *p.QuotedPost, depth+1, hydrate)
		if err != nil {
			return domain.Post{}, err
		}
		p.QuotedPost = &q
	} else if depth >= 2 {
		p.QuotedPost = nil
	}
	return p, nil
}
