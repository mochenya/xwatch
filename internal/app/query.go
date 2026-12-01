package app

import (
	"context"
	"fmt"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/store"
)

func postDTO(p domain.Post, media bool) PostDTO {
	out := PostDTO{ID: p.ID, URL: p.URL, Author: AccountRefDTO{PlatformID: p.AuthorID, Username: p.AuthorUsername, DisplayName: p.AuthorName}, Content: p.Content, PublishedAt: p.PublishedAt, ReplyToPostID: p.ReplyToPostID}
	if media {
		out.Media = p.Media
	}
	if p.QuotedPost != nil {
		q := postDTO(*p.QuotedPost, media)
		out.QuotedPost = &q
	}
	return out
}
func (e *engine) QueryTimeline(ctx context.Context, r QueryTimelineRequest) (QueryTimelineResult, error) {
	if r.TimeField == "" {
		r.TimeField = domain.Published
	}
	if !r.TimeField.Valid() {
		return QueryTimelineResult{}, fmt.Errorf("时间字段必须是 published 或 discovered: %w", domain.ErrInvalidArgument)
	}
	if r.Limit == 0 {
		r.Limit = 50
	}
	if r.Limit < 1 || r.Limit > 200 || r.Offset < 0 {
		return QueryTimelineResult{}, fmt.Errorf("limit 需为 1 至 200，offset 不得小于 0: %w", domain.ErrInvalidArgument)
	}
	if r.From != nil && r.To != nil && r.From.After(*r.To) {
		return QueryTimelineResult{}, fmt.Errorf("起始时间不能晚于结束时间: %w", domain.ErrInvalidArgument)
	}
	for _, v := range r.EventTypes {
		if !v.Valid() {
			return QueryTimelineResult{}, fmt.Errorf("事件类型 %q 无效，应为 original、quote、repost 或 reply: %w", v, domain.ErrInvalidArgument)
		}
	}
	if r.Group != "" {
		if err := e.requireGroup(ctx, r.Group); err != nil {
			return QueryTimelineResult{}, err
		}
	}
	if r.Account != "" {
		if _, err := e.store.GetAccount(ctx, r.Account); err != nil {
			return QueryTimelineResult{}, err
		}
	}
	include := r.IncludeMedia == nil || *r.IncludeMedia
	rows, total, err := e.store.QueryTimeline(ctx, store.TimelineQueryFilter{Group: r.Group, Account: r.Account, Types: r.EventTypes, TimeField: r.TimeField, From: r.From, To: r.To, Keyword: r.Keyword, Limit: r.Limit, Offset: r.Offset})
	if err != nil {
		return QueryTimelineResult{}, err
	}
	out := QueryTimelineResult{Query: r, Total: total, Items: []TimelineItemDTO{}}
	for _, row := range rows {
		out.Items = append(out.Items, TimelineItemDTO{ID: row.Event.ID, Type: row.Event.Type, Account: AccountRefDTO{PlatformID: row.Account.PlatformID, Username: row.Account.Username, DisplayName: row.Account.DisplayName}, DiscoveredAt: row.Event.DiscoveredAt, Post: postDTO(row.Post, include)})
	}
	out.Count = len(out.Items)
	return out, nil
}
func (e *engine) GetPost(ctx context.Context, target string) (PostDTO, error) {
	id, err := domain.ParsePostID(target)
	if err != nil {
		return PostDTO{}, err
	}
	p, err := e.store.GetPostWithContext(ctx, id)
	if err != nil {
		return PostDTO{}, err
	}
	return postDTO(p, true), nil
}

func (e *engine) FetchPost(ctx context.Context, r FetchPostRequest) (PostDTO, error) {
	id, err := domain.ParsePostID(r.Target)
	if err != nil {
		return PostDTO{}, err
	}
	p, err := e.provider.FetchPost(ctx, id)
	if err != nil {
		return PostDTO{}, fmt.Errorf("获取帖子: %w", err)
	}
	hydrate := e.opts.HydrateArticles
	if r.HydrateArticles != nil {
		hydrate = *r.HydrateArticles
	}
	if hydrate && p.QuotedPost != nil {
		q, err := e.hydratePostTree(ctx, *p.QuotedPost, 1, true)
		if err != nil {
			return PostDTO{}, err
		}
		p.QuotedPost = &q
	}
	save := r.Save == nil || *r.Save
	if save {
		if _, err = e.store.SavePost(ctx, p, e.opts.Now().UTC()); err != nil {
			return PostDTO{}, fmt.Errorf("保存帖子: %w", err)
		}
	}
	include := r.IncludeMedia == nil || *r.IncludeMedia
	return postDTO(p, include), nil
}
