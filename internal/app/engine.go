// Package app 提供与入口和具体数据源无关的应用服务。
package app

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/store"
)

// Engine 为监控名单、同步和查询提供共享应用接口。
type Engine interface {
	UpsertGroup(context.Context, UpsertGroupRequest) (GroupDTO, error)
	ListGroups(context.Context) ([]GroupDTO, error)
	DeleteGroup(context.Context, string) error
	UpsertAccount(context.Context, UpsertAccountRequest) (AccountDTO, error)
	ListAccounts(context.Context, ListAccountsRequest) ([]AccountDTO, error)
	DeleteAccount(context.Context, string) error
	ImportAccounts(context.Context, AccountsImportDTO) (ImportAccountsResult, error)
	ExportAccounts(context.Context) (AccountsImportDTO, error)
	Sync(context.Context, SyncRequest) (SyncResult, error)
	QueryTimeline(context.Context, QueryTimelineRequest) (QueryTimelineResult, error)
	GetPost(context.Context, string) (PostDTO, error)
	FetchPost(context.Context, FetchPostRequest) (PostDTO, error)
}

// Options 配置同步默认值、时钟及诊断日志。
type Options struct {
	Concurrency     int
	DefaultMaxPages int
	HydrateArticles bool
	Now             func() time.Time
	Logger          *slog.Logger
}
type engine struct {
	store    store.Store
	provider provider.Provider
	opts     Options
}

// New 注入持久化、数据源及运行依赖，返回可并发使用的引擎。
func New(s store.Store, p provider.Provider, o Options) Engine {
	if o.Concurrency <= 0 {
		o.Concurrency = 2
	}
	if o.DefaultMaxPages <= 0 {
		o.DefaultMaxPages = 5
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &engine{store: s, provider: p, opts: o}
}
