// Package store 定义持久化接口及其数据结构。
package store

import (
	"context"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
)

// Store 提供监控名单、原子写入和无状态查询。
type Store interface {
	Close() error
	UpsertGroup(context.Context, string, string, time.Time) (domain.Group, error)
	ListGroups(context.Context) ([]domain.Group, error)
	DeleteGroup(context.Context, string) error
	UpsertAccount(context.Context, UpsertAccountParams) (domain.Account, error)
	GetAccount(context.Context, string) (domain.Account, error)
	ListAccounts(context.Context, AccountListFilter) ([]domain.Account, error)
	DeleteAccount(context.Context, string) error
	UpdateAccountIdentity(context.Context, int64, string, string, string, time.Time) error
	HasTimelineHistory(context.Context, int64) (bool, error)
	SavePost(context.Context, domain.Post, time.Time) (bool, error)
	SaveTimelineRecord(context.Context, SaveRecordParams) (SaveRecordResult, error)
	QueryTimeline(context.Context, TimelineQueryFilter) ([]TimelineRow, int, error)
	GetPostWithContext(context.Context, string) (domain.Post, error)
}

// UpsertAccountParams 描述账号资料和需要添加的分组关系。
type UpsertAccountParams struct {
	PlatformID string
	Username   string
	Active     bool
	Groups     []string
	Now        time.Time
}

// AccountListFilter 限制账号列表的范围。
type AccountListFilter struct {
	Group           string
	IncludeInactive bool
}

// SaveRecordParams 描述一次需要原子保存的时间线事件。
type SaveRecordParams struct {
	AccountID    int64
	Post         domain.Post
	Type         domain.EventType
	DiscoveredAt time.Time
}

// SaveRecordResult 报告主帖和事件是否首次入库。
type SaveRecordResult struct {
	PostCreated  bool
	EventCreated bool
}

// TimelineQueryFilter 描述时间线的过滤和分页条件。
type TimelineQueryFilter struct {
	Group     string
	Account   string
	Types     []domain.EventType
	TimeField domain.TimeField
	From      *time.Time
	To        *time.Time
	Keyword   string
	Limit     int
	Offset    int
}

// TimelineRow 包含事件、监控账号及其帖子上下文。
type TimelineRow struct {
	Event   domain.TimelineEvent
	Account domain.Account
	Post    domain.Post
}
