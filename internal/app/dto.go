package app

import (
	"time"

	"github.com/mochenya/xwatch/internal/domain"
)

// UpsertGroupRequest 描述分组名称和说明。
type UpsertGroupRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// GroupDTO 是可供各入口共享的分组数据。
type GroupDTO = domain.Group

// AccountDTO 是可供各入口共享的监控账号数据。
type AccountDTO = domain.Account

// UpsertAccountRequest 描述账号状态与需要添加的分组。
type UpsertAccountRequest struct {
	Username string   `json:"username"`
	Groups   []string `json:"groups"`
	Active   bool     `json:"active"`
}

// ListAccountsRequest 指定账号列表的分组和启用状态。
type ListAccountsRequest struct {
	Group           string `json:"group"`
	IncludeInactive bool   `json:"include_inactive"`
}

// ImportGroup 描述可导入的分组。
type ImportGroup struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ImportAccount 描述可导入的监控账号。
type ImportAccount struct {
	PlatformID string   `json:"platform_id,omitempty"`
	Username   string   `json:"username"`
	Groups     []string `json:"groups"`
	Active     bool     `json:"active"`
}

// AccountsImportDTO 是监控名单导入导出的共享格式。
type AccountsImportDTO struct {
	Groups   []ImportGroup   `json:"groups"`
	Accounts []ImportAccount `json:"accounts"`
}

// ImportAccountsResult 报告成功处理的分组及账号数量。
type ImportAccountsResult struct {
	Groups   int `json:"groups"`
	Accounts int `json:"accounts"`
}

// SyncRequest 指定同步范围、页数和文章正文补全策略。
type SyncRequest struct {
	Account         string `json:"account,omitempty"`
	Group           string `json:"group,omitempty"`
	MaxPages        int    `json:"max_pages,omitempty"`
	HydrateArticles *bool  `json:"hydrate_articles,omitempty"`
}

// AccountSyncResult 描述单个账号的同步结果。
type AccountSyncResult struct {
	Account   string `json:"account"`
	Status    string `json:"status"`
	Pages     int    `json:"pages"`
	NewPosts  int    `json:"new_posts"`
	NewEvents int    `json:"new_events"`
	Error     string `json:"error,omitempty"`
}

// SyncResult 汇总本次同步的范围、状态和每个账号的结果。
type SyncResult struct {
	Scope             string              `json:"scope"`
	Status            string              `json:"status"`
	StartedAt         time.Time           `json:"started_at"`
	FinishedAt        time.Time           `json:"finished_at"`
	AccountsTotal     int                 `json:"accounts_total"`
	AccountsSucceeded int                 `json:"accounts_succeeded"`
	AccountsFailed    int                 `json:"accounts_failed"`
	NewPosts          int                 `json:"new_posts"`
	NewEvents         int                 `json:"new_events"`
	Results           []AccountSyncResult `json:"results"`
}

// QueryTimelineRequest 描述无状态过滤、时间区间及分页。
type QueryTimelineRequest struct {
	Group        string             `json:"group,omitempty"`
	Account      string             `json:"account,omitempty"`
	EventTypes   []domain.EventType `json:"event_types,omitempty"`
	TimeField    domain.TimeField   `json:"time_field"`
	From         *time.Time         `json:"from,omitempty"`
	To           *time.Time         `json:"to,omitempty"`
	Keyword      string             `json:"keyword,omitempty"`
	IncludeMedia *bool              `json:"include_media,omitempty"`
	Limit        int                `json:"limit"`
	Offset       int                `json:"offset"`
}

// AccountRefDTO 是帖子作者或监控账号的轻量身份快照。
type AccountRefDTO struct {
	PlatformID  string `json:"platform_id,omitempty"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// PostDTO 是含最多两层引用上下文的规范帖子。
type PostDTO struct {
	ID            string             `json:"id"`
	URL           string             `json:"url"`
	Author        AccountRefDTO      `json:"author"`
	Content       string             `json:"content"`
	PublishedAt   time.Time          `json:"published_at"`
	ReplyToPostID string             `json:"reply_to_post_id,omitempty"`
	Media         []domain.MediaItem `json:"media,omitempty"`
	QuotedPost    *PostDTO           `json:"quoted_post,omitempty"`
}

// TimelineItemDTO 将时间线事件关联到监控账号和帖子。
type TimelineItemDTO struct {
	ID           int64            `json:"id"`
	Type         domain.EventType `json:"type"`
	Account      AccountRefDTO    `json:"account"`
	DiscoveredAt time.Time        `json:"discovered_at"`
	Post         PostDTO          `json:"post"`
}

// QueryTimelineResult 返回规范化查询、总数及当前页。
type QueryTimelineResult struct {
	Query QueryTimelineRequest `json:"query"`
	Total int                  `json:"total"`
	Count int                  `json:"count"`
	Items []TimelineItemDTO    `json:"items"`
}

// FetchPostRequest 描述按 ID 或链接直拉单条帖子的选项。
type FetchPostRequest struct {
	Target          string `json:"target"`
	Save            *bool  `json:"save,omitempty"`
	HydrateArticles *bool  `json:"hydrate_articles,omitempty"`
	IncludeMedia    *bool  `json:"include_media,omitempty"`
}
