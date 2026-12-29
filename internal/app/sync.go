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

// SyncProgress 描述同步过程中单个账号完成后的实时进度。
type SyncProgress struct {
	Scope     string
	Completed int
	Total     int
	Account   string
	Status    string
	NewPosts  int
	NewEvents int
	Error     string
}

// SyncProgressFunc 在同步期间按账号完成顺序接收进度通知。
type SyncProgressFunc func(SyncProgress)

type syncProgressKey struct{}

// WithSyncProgress 在上下文中附加可选的同步进度回调，供流式入口上报进度。
func WithSyncProgress(ctx context.Context, fn SyncProgressFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, syncProgressKey{}, fn)
}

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
	progressFn, _ := ctx.Value(syncProgressKey{}).(SyncProgressFunc)
	var progressMu sync.Mutex
	completed := 0
	sem := make(chan struct{}, e.opts.Concurrency)
	var wg sync.WaitGroup
	for i, a := range accounts {
		wg.Add(1)
		go func(i int, a domain.Account) {
			defer wg.Done()
			var res AccountSyncResult
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
				res = e.syncAccount(ctx, a, r)
			case <-ctx.Done():
				res = AccountSyncResult{Account: a.Username, Status: "failed", Error: ctx.Err().Error()}
			}
			out.Results[i] = res
			if progressFn != nil {
				// 串行化递增与回调，保证进度序号单调递增且调用方无需额外加锁。
				progressMu.Lock()
				completed++
				p := SyncProgress{
					Scope:     scope,
					Completed: completed,
					Total:     len(accounts),
					Account:   res.Account,
					Status:    res.Status,
					NewPosts:  res.NewPosts,
					NewEvents: res.NewEvents,
					Error:     res.Error,
				}
				progressFn(p)
				progressMu.Unlock()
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
		req := provider.FetchTimelineRequest{
			PlatformID:  a.PlatformID,
			Username:    a.Username,
			Cursor:      cursor,
			DeferCursor: cursor == "" && a.PlatformID != "" && a.Username != "",
		}
		page, err := e.provider.FetchTimeline(ctx, req)
		if err != nil {
			return fail(fmt.Errorf("获取时间线: %w", err))
		}
		result.Pages++
		if page.Profile != nil {
			if a.PlatformID != "" && a.PlatformID != page.Profile.PlatformID {
				return fail(fmt.Errorf("数据源返回的账号 ID 与监控账号不一致"))
			}
			merged := *page.Profile
			if merged.DisplayName == "" {
				merged.DisplayName = a.DisplayName
			}
			profile = &merged
			// 本次翻页也需要沿用首页确认的身份，避免改名后继续读取旧用户名。
			a.PlatformID, a.Username, a.DisplayName = merged.PlatformID, merged.Username, merged.DisplayName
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
		// 首次回填可能连续遇到仅含置顶帖的缓存页，仍可沿新游标找到历史记录。
		if result.Pages >= max || (history && (oldHits >= 2 || newOnPage == 0)) {
			break
		}
		nextCursor := page.NextCursor
		if nextCursor == "" && page.CursorDeferred {
			resolver, ok := e.provider.(provider.CursorResolver)
			if !ok {
				break
			}
			// 首页确定需要翻页时才补查资料页游标，避免日常增量同步多发一次请求。
			resolved, resolvedCursor, err := resolver.ResolveNextCursor(ctx, provider.FetchTimelineRequest{
				PlatformID: a.PlatformID,
				Username:   a.Username,
				Cursor:     cursor,
			})
			if err != nil {
				return fail(fmt.Errorf("获取翻页游标: %w", err))
			}
			if a.PlatformID != "" && resolved.PlatformID != "" && a.PlatformID != resolved.PlatformID {
				return fail(fmt.Errorf("数据源返回的账号 ID 与监控账号不一致"))
			}
			if resolved.DisplayName == "" {
				resolved.DisplayName = a.DisplayName
			}
			profile = &resolved
			a.PlatformID, a.Username, a.DisplayName = resolved.PlatformID, resolved.Username, resolved.DisplayName
			nextCursor = resolvedCursor
		}
		if nextCursor == "" || cursors[nextCursor] {
			break
		}
		cursors[nextCursor] = true
		cursor = nextCursor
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
			p = withPostMetadata(existing, p)
		} else {
			full, err := e.provider.FetchPost(ctx, p.ID)
			if err != nil {
				e.opts.Logger.Warn("补全文章正文失败，保留已有内容", "post_id", p.ID, "error", err)
			} else if full.ID == p.ID {
				p = withPostMetadata(full, p)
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

// 补全正文时保留时间线已验证的身份与上下文。
func withPostMetadata(full, source domain.Post) domain.Post {
	if source.AuthorID != "" {
		full.AuthorID = source.AuthorID
	}
	if full.AuthorName == "" {
		full.AuthorName = source.AuthorName
	}
	if full.AuthorUsername == "" {
		full.AuthorUsername = source.AuthorUsername
	}
	if full.QuotedPost == nil {
		full.QuotedPost = source.QuotedPost
	}
	if full.ReplyToPostID == "" {
		full.ReplyToPostID = source.ReplyToPostID
	}
	if len(full.Media) == 0 {
		full.Media = source.Media
	}
	return full
}
