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
	FetchPost(context.Context, string) (domain.Post, error)
}

// CursorResolver 是可选接口，供支持延迟解析下一页游标的数据源按需补查游标。
type CursorResolver interface {
	ResolveNextCursor(context.Context, FetchTimelineRequest) (AccountProfile, string, error)
}

// FetchTimelineRequest 通过稳定 ID 或用户名选择账号，Cursor 为空时请求首页。
type FetchTimelineRequest struct {
	PlatformID  string
	Username    string
	Cursor      string
	DeferCursor bool
}

// AccountProfile 是数据源解析出的监控账号身份。
type AccountProfile struct {
	PlatformID  string
	Username    string
	DisplayName string
}

// FetchedRecord 是一条规范化时间线动作。
type FetchedRecord struct {
	Type domain.EventType
	Post domain.Post
}

// TimelinePage 是一页事件、下一页游标及可选账号身份。
type TimelinePage struct {
	Profile        *AccountProfile
	Records        []FetchedRecord
	NextCursor     string
	CursorDeferred bool
}
