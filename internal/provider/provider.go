// Package provider 定义数据源无关的时间线抓取接口。
package provider

import (
	"context"

	"github.com/mochenya/xwatch/internal/domain"
)

// Provider 提供账号时间线与单帖内容。
type Provider interface {
	Name() string
	FetchTimeline(context.Context, FetchTimelineRequest) (TimelinePage, error)
	FetchPost(context.Context, string) (FetchedPost, error)
}

// FetchTimelineRequest 通过稳定 ID 或用户名选择账号，Cursor 为空时请求首页。
type FetchTimelineRequest struct {
	PlatformID string
	Username   string
	Cursor     string
}

// AccountProfile 是数据源解析出的监控账号身份。
type AccountProfile struct {
	PlatformID  string
	Username    string
	DisplayName string
}

// FetchedPost 包含规范帖子和是否需要补全正文的标记。
type FetchedPost struct {
	Post             domain.Post
	NeedsPostHydrate bool
}

// FetchedRecord 是一条规范化时间线动作。
type FetchedRecord struct {
	Type domain.EventType
	Post FetchedPost
}

// TimelinePage 是一页事件、下一页游标及可选账号身份。
type TimelinePage struct {
	Profile    *AccountProfile
	Records    []FetchedRecord
	NextCursor string
}
