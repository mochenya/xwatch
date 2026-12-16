package mcp

import (
	"fmt"
	"reflect"
	"time"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/domain"
)

const (
	defaultQueryLimit      = 20
	defaultSyncQueryFrom   = "24h"
	defaultMaxContentChars = 1500
)

var domainTypeSchemas = map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[domain.EventType](): {
		Type: "string",
		Enum: []any{string(domain.Original), string(domain.Quote), string(domain.Repost), string(domain.Reply)},
	},
	reflect.TypeFor[domain.TimeField](): {
		Type: "string",
		Enum: []any{string(domain.Published), string(domain.Discovered)},
	},
}

func schemaFor[T any](tweaks ...func(*jsonschema.Schema)) (*jsonschema.Schema, error) {
	s, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: domainTypeSchemas})
	if err != nil {
		return nil, err
	}
	for _, tweak := range tweaks {
		if tweak != nil {
			tweak(s)
		}
	}
	return s, nil
}

func setIntRange(s *jsonschema.Schema, prop string, min, max *float64) {
	p, ok := s.Properties[prop]
	if !ok {
		return
	}
	if min != nil {
		p.Minimum = min
	}
	if max != nil {
		p.Maximum = max
	}
}

func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }

// ListGroupsInput 表示 list_groups 的无参输入。
type ListGroupsInput struct{}

// GroupOutput 描述单个监控分组及其包含的账号数量。
type GroupOutput struct {
	ID           int64     `json:"id" jsonschema:"分组内部数字 ID。"`
	Name         string    `json:"name" jsonschema:"分组唯一名称，可用于筛选账号、同步或查询时间线。"`
	Description  string    `json:"description" jsonschema:"分组用途说明，可为空字符串。"`
	CreatedAt    time.Time `json:"created_at" jsonschema:"分组创建时间（UTC RFC3339）。"`
	AccountCount int       `json:"account_count" jsonschema:"当前归属该分组的监控账号数量。"`
}

// ListGroupsOutput 返回全部分组清单。
type ListGroupsOutput struct {
	Count  int           `json:"count" jsonschema:"分组总数。"`
	Groups []GroupOutput `json:"groups" jsonschema:"全部分组列表。"`
}

// UpsertGroupInput 描述创建或更新分组的参数。
type UpsertGroupInput struct {
	Name        string `json:"name" jsonschema:"分组名称（必填，不能包含空白首尾）。若分组已存在则更新其说明。"`
	Description string `json:"description,omitempty" jsonschema:"分组说明（可选），用于描述该分组的监控主题。"`
}

// DeleteGroupInput 描述删除分组的参数。
type DeleteGroupInput struct {
	Name string `json:"name" jsonschema:"要删除的分组名称（必填）。删除分组不会删除账号和历史帖子，仅解除分组关联。"`
}

// DeleteGroupOutput 描述删除分组后的确认结果。
type DeleteGroupOutput struct {
	Deleted bool   `json:"deleted" jsonschema:"是否成功删除。"`
	Name    string `json:"name" jsonschema:"已删除的分组名称。"`
}

// ListAccountsInput 描述监控账号列表的筛选条件。
type ListAccountsInput struct {
	Group           string `json:"group,omitempty" jsonschema:"按分组名称过滤（可选）。不确定分组名时请先调用 list_groups。"`
	IncludeInactive bool   `json:"include_inactive,omitempty" jsonschema:"是否包含已停用的监控账号，默认 false（仅返回启用中的账号）。"`
}

// AccountOutput 描述单个监控账号的完整状态。
type AccountOutput struct {
	ID           int64      `json:"id" jsonschema:"账号内部数字 ID。"`
	PlatformID   string     `json:"platform_id,omitempty" jsonschema:"X 平台不可变数字用户 ID，首次同步成功后自动补全。"`
	Username     string     `json:"username" jsonschema:"X 用户名（不含前导 @），账号改名后会在下次同步时自动更新。"`
	DisplayName  string     `json:"display_name" jsonschema:"账号当前展示昵称。"`
	Active       bool       `json:"active" jsonschema:"是否参与同步。"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty" jsonschema:"最近一次成功同步的时间（UTC RFC3339），未同步过时省略。"`
	CreatedAt    time.Time  `json:"created_at" jsonschema:"加入监控的时间（UTC RFC3339）。"`
	UpdatedAt    time.Time  `json:"updated_at" jsonschema:"记录最近更新时间（UTC RFC3339）。"`
	Groups       []string   `json:"groups" jsonschema:"该账号所属的分组名称列表。"`
}

// ListAccountsOutput 返回符合条件的监控账号列表。
type ListAccountsOutput struct {
	Count    int             `json:"count" jsonschema:"返回的监控账号数量。"`
	Accounts []AccountOutput `json:"accounts" jsonschema:"监控账号列表。"`
}

// UpsertAccountInput 描述添加或更新监控账号的参数。
type UpsertAccountInput struct {
	Username string   `json:"username" jsonschema:"X 账号用户名（必填，1-15 位字母数字或下划线，会自动去除前导 @）。"`
	Groups   []string `json:"groups,omitempty" jsonschema:"要追加绑定的分组名称列表（可选）；若分组不存在会自动创建。"`
	Active   *bool    `json:"active,omitempty" jsonschema:"是否启用监控（可选，默认 true）。设为 false 可暂停该账号同步而不删历史数据。"`
}

// DeleteAccountInput 描述移除监控账号的参数。
type DeleteAccountInput struct {
	Account string `json:"account" jsonschema:"要移除的监控账号用户名（可带 @）或 platform_id（必填）。移除会清理该账号的时间线事件，但保留帖子正文。"`
}

// DeleteAccountOutput 描述移除监控账号后的确认结果。
type DeleteAccountOutput struct {
	Deleted bool   `json:"deleted" jsonschema:"是否成功移除。"`
	Account string `json:"account" jsonschema:"请求移除的账号标识。"`
}

// ImportGroupInput 描述批量导入中的单个分组。
type ImportGroupInput struct {
	Name        string `json:"name" jsonschema:"分组名称（必填）。"`
	Description string `json:"description,omitempty" jsonschema:"分组说明（可选）。"`
}

// ImportAccountInput 描述批量导入中的单个监控账号。
type ImportAccountInput struct {
	PlatformID string   `json:"platform_id,omitempty" jsonschema:"已绑定的 X 数字用户 ID，迁移时保留。"`
	Username   string   `json:"username" jsonschema:"X 账号用户名（必填，自动去除前导 @）。"`
	Groups     []string `json:"groups,omitempty" jsonschema:"所属分组名称列表（可选）。"`
	Active     *bool    `json:"active,omitempty" jsonschema:"是否启用监控（可选，默认 true）。"`
}

// ImportAccountsInput 描述幂等批量导入监控名单的请求。
type ImportAccountsInput struct {
	Groups   []ImportGroupInput   `json:"groups,omitempty" jsonschema:"要创建或更新的分组列表（可选）。"`
	Accounts []ImportAccountInput `json:"accounts,omitempty" jsonschema:"要创建或更新的监控账号列表（可选）。对已有账号会更新启停状态并追加分组关系。"`
}

// ImportAccountsOutput 返回批量导入处理计数。
type ImportAccountsOutput struct {
	Groups   int `json:"groups" jsonschema:"成功处理的分组数量。"`
	Accounts int `json:"accounts" jsonschema:"成功处理的账号数量。"`
}

// ExportAccountsInput 表示 export_accounts 的无参输入。
type ExportAccountsInput struct{}

// ExportGroupOutput 描述导出数据中的分组项。
type ExportGroupOutput struct {
	Name        string `json:"name" jsonschema:"分组名称。"`
	Description string `json:"description" jsonschema:"分组说明。"`
}

// ExportAccountOutput 描述导出数据中的账号项。
type ExportAccountOutput struct {
	PlatformID string   `json:"platform_id,omitempty" jsonschema:"已绑定的 X 数字用户 ID，迁移时保留。"`
	Username   string   `json:"username" jsonschema:"X 用户名（不含 @）。"`
	Groups     []string `json:"groups" jsonschema:"所属分组名称列表。"`
	Active     bool     `json:"active" jsonschema:"是否启用监控。"`
}

// ExportAccountsOutput 返回可直接用于 import_accounts 的完整监控名单快照。
type ExportAccountsOutput struct {
	Groups   []ExportGroupOutput   `json:"groups" jsonschema:"全部导出的分组列表。"`
	Accounts []ExportAccountOutput `json:"accounts" jsonschema:"全部导出的监控账号列表（含停用账号）。"`
}

// SyncTimelineInput 描述单次同步时间线的范围与策略。
type SyncTimelineInput struct {
	Group           string `json:"group,omitempty" jsonschema:"仅同步指定分组下的启用账号（可选，与 account 互斥；两者都省略则同步全部启用账号）。"`
	Account         string `json:"account,omitempty" jsonschema:"仅同步单个监控账号的用户名或 platform_id（可选，与 group 互斥）。"`
	MaxPages        int    `json:"max_pages,omitempty" jsonschema:"每个账号最多抓取页数（可选，0 表示使用默认策略：新账号首抓 1 页，日常增量最多 5 页）。"`
	HydrateArticles *bool  `json:"hydrate_articles,omitempty" jsonschema:"是否自动补全残缺的 X Article 完整正文（可选，默认跟随服务配置，通常为 true）。"`
}

// AccountSyncOutput 描述单个账号的同步统计与状态。
type AccountSyncOutput struct {
	Account   string `json:"account" jsonschema:"监控账号用户名。"`
	Status    string `json:"status" jsonschema:"单账号同步状态：completed 或 failed。"`
	Pages     int    `json:"pages" jsonschema:"实际抓取的分页数。"`
	NewPosts  int    `json:"new_posts" jsonschema:"本次新入库的帖子数。"`
	NewEvents int    `json:"new_events" jsonschema:"本次新发现的时间线事件数。"`
	Error     string `json:"error,omitempty" jsonschema:"同步失败时的错误详情，成功时省略。"`
}

// SyncTimelineOutput 汇总本次同步结果。
type SyncTimelineOutput struct {
	ServerTime        time.Time           `json:"server_time" jsonschema:"服务端当前 UTC 时间。"`
	Scope             string              `json:"scope" jsonschema:"本次实际同步范围：all、group:<name> 或 account:<key>。"`
	Status            string              `json:"status" jsonschema:"整体同步状态：completed（全部成功）、partial（部分账号失败）或 failed（全部失败）。"`
	StartedAt         time.Time           `json:"started_at" jsonschema:"同步开始时间（UTC RFC3339）。配合 query_timeline(time_field=discovered, from=started_at) 可精准查看本次新发现的事件。"`
	FinishedAt        time.Time           `json:"finished_at" jsonschema:"同步结束时间（UTC RFC3339）。"`
	AccountsTotal     int                 `json:"accounts_total" jsonschema:"本次计划同步的账号总数。"`
	AccountsSucceeded int                 `json:"accounts_succeeded" jsonschema:"同步成功的账号数。"`
	AccountsFailed    int                 `json:"accounts_failed" jsonschema:"同步失败的账号数。"`
	NewPosts          int                 `json:"new_posts" jsonschema:"本次新入库的帖子总数。"`
	NewEvents         int                 `json:"new_events" jsonschema:"本次新发现的时间线事件总数。"`
	Results           []AccountSyncOutput `json:"results" jsonschema:"逐账号同步结果明细。"`
}

// AccountRefOutput 是帖子作者或监控账号的轻量身份快照。
type AccountRefOutput struct {
	PlatformID  string `json:"platform_id,omitempty" jsonschema:"X 平台数字用户 ID。"`
	Username    string `json:"username" jsonschema:"X 用户名（不含 @）。"`
	DisplayName string `json:"display_name" jsonschema:"展示昵称。"`
}

// MediaItemOutput 描述帖子附带的媒体资源。
type MediaItemOutput struct {
	Type string `json:"type" jsonschema:"媒体类型，如 photo、video、gif。"`
	URL  string `json:"url" jsonschema:"可访问的媒体链接。"`
}

// LeafPostOutput 是第二层被引用帖子（终止层，避免 JSON Schema 循环引用）。
type LeafPostOutput struct {
	ID               string            `json:"id" jsonschema:"帖子唯一数字 ID。"`
	URL              string            `json:"url" jsonschema:"帖子原始 X 链接。"`
	Author           AccountRefOutput  `json:"author" jsonschema:"帖子作者信息快照。"`
	Content          string            `json:"content" jsonschema:"归一化后的可读正文（列表中超过长度上限时可能被截断）。"`
	ContentTruncated bool              `json:"content_truncated,omitempty" jsonschema:"为 true 表示正文已被截断，可调用 get_post 获取完整正文。"`
	ContentLength    int               `json:"content_length,omitempty" jsonschema:"截断前的原始正文字符数（仅截断时返回）。"`
	PublishedAt      time.Time         `json:"published_at" jsonschema:"帖子发布时间（UTC RFC3339）。"`
	ReplyToPostID    string            `json:"reply_to_post_id,omitempty" jsonschema:"若该帖为回复，指向被回复帖子的 ID。"`
	Media            []MediaItemOutput `json:"media,omitempty" jsonschema:"媒体链接列表（仅在 include_media=true 且帖子含媒体时返回）。"`
}

// QuotedPostOutput 是第一层被引用帖子，可携带一层嵌套引用。
type QuotedPostOutput struct {
	ID               string            `json:"id" jsonschema:"帖子唯一数字 ID。"`
	URL              string            `json:"url" jsonschema:"帖子原始 X 链接。"`
	Author           AccountRefOutput  `json:"author" jsonschema:"帖子作者信息快照。"`
	Content          string            `json:"content" jsonschema:"归一化后的可读正文（列表中超过长度上限时可能被截断）。"`
	ContentTruncated bool              `json:"content_truncated,omitempty" jsonschema:"为 true 表示正文已被截断，可调用 get_post 获取完整正文。"`
	ContentLength    int               `json:"content_length,omitempty" jsonschema:"截断前的原始正文字符数（仅截断时返回）。"`
	PublishedAt      time.Time         `json:"published_at" jsonschema:"帖子发布时间（UTC RFC3339）。"`
	ReplyToPostID    string            `json:"reply_to_post_id,omitempty" jsonschema:"若该帖为回复，指向被回复帖子的 ID。"`
	Media            []MediaItemOutput `json:"media,omitempty" jsonschema:"媒体链接列表（仅在 include_media=true 且帖子含媒体时返回）。"`
	QuotedPost       *LeafPostOutput   `json:"quoted_post,omitempty" jsonschema:"嵌套的第二层被引用原帖（可选）。"`
}

// PostOutput 是含最多两层引用上下文的规范帖子。
type PostOutput struct {
	ID               string            `json:"id" jsonschema:"帖子唯一数字 ID。"`
	URL              string            `json:"url" jsonschema:"帖子原始 X 链接。"`
	Author           AccountRefOutput  `json:"author" jsonschema:"帖子作者信息快照。"`
	Content          string            `json:"content" jsonschema:"归一化后的可读正文（列表查询超长时可能截断；get_post/fetch_post 始终返回完整正文）。"`
	ContentTruncated bool              `json:"content_truncated,omitempty" jsonschema:"为 true 表示正文已被截断，可调用 get_post(target=id) 获取完整正文。"`
	ContentLength    int               `json:"content_length,omitempty" jsonschema:"截断前的原始正文字符数（仅截断时返回）。"`
	PublishedAt      time.Time         `json:"published_at" jsonschema:"帖子发布时间（UTC RFC3339）。"`
	ReplyToPostID    string            `json:"reply_to_post_id,omitempty" jsonschema:"若该帖为回复，指向被回复帖子的 ID。"`
	Media            []MediaItemOutput `json:"media,omitempty" jsonschema:"媒体链接列表（仅在 include_media=true 且帖子含媒体时返回）。"`
	QuotedPost       *QuotedPostOutput `json:"quoted_post,omitempty" jsonschema:"被引用原帖及其最多一层嵌套引用（可选）。"`
}

// TimelineItemOutput 描述时间线上的一次监控账号动作及对应帖子。
type TimelineItemOutput struct {
	ID           int64            `json:"id" jsonschema:"时间线事件唯一数字 ID。"`
	Type         domain.EventType `json:"type" jsonschema:"时间线动作类型：original(原创)、quote(引用评论)、repost(纯转发)、reply(回复)。"`
	Account      AccountRefOutput `json:"account" jsonschema:"产生该时间线事件的监控账号。"`
	DiscoveredAt time.Time        `json:"discovered_at" jsonschema:"系统首次采集发现该事件的时间（UTC RFC3339）。"`
	Post         PostOutput       `json:"post" jsonschema:"关联帖子正文及最多两层引用上下文。"`
}

// AppliedQueryFilter 回显本次实际生效的查询参数，方便 Agent 确认边界。
type AppliedQueryFilter struct {
	Group           string             `json:"group,omitempty" jsonschema:"生效的分组过滤条件。"`
	Account         string             `json:"account,omitempty" jsonschema:"生效的账号过滤条件。"`
	EventTypes      []domain.EventType `json:"event_types,omitempty" jsonschema:"生效的事件类型过滤条件。"`
	TimeField       domain.TimeField   `json:"time_field" jsonschema:"生效的时间过滤与排序字段：published 或 discovered。"`
	From            *time.Time         `json:"from,omitempty" jsonschema:"解析后的起始时间（UTC RFC3339）。"`
	To              *time.Time         `json:"to,omitempty" jsonschema:"解析后的结束时间（UTC RFC3339）。"`
	Keyword         string             `json:"keyword,omitempty" jsonschema:"生效的正文关键词过滤条件。"`
	IncludeMedia    bool               `json:"include_media" jsonschema:"本次是否返回了媒体链接。"`
	MaxContentChars int                `json:"max_content_chars" jsonschema:"生效的单帖正文截断上限（0 表示不截断）。"`
	Limit           int                `json:"limit" jsonschema:"生效的每页条数。"`
	Offset          int                `json:"offset" jsonschema:"生效的分页偏移量。"`
}

// QueryTimelineInput 描述无状态查询本地时间线事件的参数。
type QueryTimelineInput struct {
	Group           string             `json:"group,omitempty" jsonschema:"按分组名称过滤（可选）。不确定分组名时请先调用 list_groups。"`
	Account         string             `json:"account,omitempty" jsonschema:"按监控账号用户名或 platform_id 过滤（可选，自动去除前导 @）。"`
	EventTypes      []domain.EventType `json:"event_types,omitempty" jsonschema:"按时间线动作类型多选过滤（可选）：original、quote、repost、reply。"`
	TimeField       domain.TimeField   `json:"time_field,omitempty" jsonschema:"时间区间过滤与排序字段：published（帖子发布时间，默认）或 discovered（本地首次发现时间）。"`
	From            string             `json:"from,omitempty" jsonschema:"起始时间（可选，含边界）。推荐传相对时长（如 24h、7d）或带时区偏移的 RFC3339（如 2026-12-01T00:00:00+08:00）；纯日期 YYYY-MM-DD 按 UTC 零点解释。"`
	To              string             `json:"to,omitempty" jsonschema:"结束时间（可选，含边界）。格式同 from；纯日期 YYYY-MM-DD 按当天 UTC 23:59:59 解释。"`
	Keyword         string             `json:"keyword,omitempty" jsonschema:"按帖子正文关键字匹配（可选，大小写不敏感）。"`
	IncludeMedia    *bool              `json:"include_media,omitempty" jsonschema:"是否返回图片/视频链接，默认 false 以节省上下文，需要媒体链接时设为 true。"`
	MaxContentChars *int               `json:"max_content_chars,omitempty" jsonschema:"单条帖子正文返回的最大字符数，默认 1500；设为 0 返回完整全文。遇到截断可单独调 get_post 读全文。"`
	Limit           int                `json:"limit,omitempty" jsonschema:"每页返回条数，范围 1-200，默认 20。"`
	Offset          int                `json:"offset,omitempty" jsonschema:"分页偏移量，默认 0。翻页时传入上次返回的 next_offset。"`
}

// QueryTimelineOutput 返回时间线查询总数、分页游标与事件列表。
type QueryTimelineOutput struct {
	ServerTime time.Time            `json:"server_time" jsonschema:"服务端当前 UTC 时间，便于推算相对时间窗口。"`
	Filter     AppliedQueryFilter   `json:"filter" jsonschema:"本次实际生效的查询参数。"`
	Total      int                  `json:"total" jsonschema:"符合条件的全部时间线事件总数。"`
	Count      int                  `json:"count" jsonschema:"本页实际返回的事件数量。"`
	HasMore    bool                 `json:"has_more" jsonschema:"是否还有下一页数据。"`
	NextOffset *int                 `json:"next_offset,omitempty" jsonschema:"当 has_more 为 true 时，请求下一页应传入的 offset 值。"`
	Items      []TimelineItemOutput `json:"items" jsonschema:"按时间倒序排列的时间线事件列表。"`
}

// SyncAndQueryTimelineInput 描述一键同步并查看最新动态的高频复合参数。
type SyncAndQueryTimelineInput struct {
	Group           string             `json:"group,omitempty" jsonschema:"按分组同步并查询（可选，与 account 互斥；两者都省略则覆盖全部启用账号）。"`
	Account         string             `json:"account,omitempty" jsonschema:"按单个监控账号同步并查询（可选，与 group 互斥）。"`
	MaxPages        int                `json:"max_pages,omitempty" jsonschema:"同步阶段每账号最多抓取页数（可选，0 使用默认策略）。"`
	HydrateArticles *bool              `json:"hydrate_articles,omitempty" jsonschema:"同步阶段是否自动补全残缺 X Article 全文（可选，默认跟随服务配置）。"`
	OnlyNew         bool               `json:"only_new,omitempty" jsonschema:"为 true 时仅返回本次同步刚发现入库的新事件（自动使用 time_field=discovered 与本次同步开始时间，忽略 from/to）；为 false（默认）时按发布时间返回时间窗内最新动态。"`
	From            string             `json:"from,omitempty" jsonschema:"当 only_new=false 时的起始时间，默认 24h。支持相对时长（如 6h、24h、7d）、带时区偏移 RFC3339 或 UTC 日期 YYYY-MM-DD。"`
	To              string             `json:"to,omitempty" jsonschema:"当 only_new=false 时的结束时间（可选），格式同 from。"`
	EventTypes      []domain.EventType `json:"event_types,omitempty" jsonschema:"按时间线动作类型过滤（可选）：original、quote、repost、reply。"`
	Keyword         string             `json:"keyword,omitempty" jsonschema:"按帖子正文关键字过滤（可选，大小写不敏感）。"`
	IncludeMedia    *bool              `json:"include_media,omitempty" jsonschema:"是否返回媒体链接，默认 false。"`
	MaxContentChars *int               `json:"max_content_chars,omitempty" jsonschema:"单帖正文最大字符数，默认 1500；设为 0 返回全文。"`
	Limit           int                `json:"limit,omitempty" jsonschema:"返回条数上限，范围 1-200，默认 20。"`
}

// SyncAndQueryTimelineOutput 一次性返回同步统计与最新时间线结果。
type SyncAndQueryTimelineOutput struct {
	ServerTime time.Time           `json:"server_time" jsonschema:"服务端当前 UTC 时间。"`
	Sync       SyncTimelineOutput  `json:"sync" jsonschema:"本次同步的统计摘要与逐账号状态。"`
	Timeline   QueryTimelineOutput `json:"timeline" jsonschema:"同步完成后立即查询得到的最新时间线结果；后续翻页或二次筛选请直接调 query_timeline。"`
}

// GetPostInput 描述查询本地单条帖子的参数。
type GetPostInput struct {
	Target       string `json:"target" jsonschema:"纯数字帖子 ID 或包含 /status/<id> 的 X 链接（必填）。"`
	IncludeMedia *bool  `json:"include_media,omitempty" jsonschema:"是否返回媒体链接（可选，默认 true）。"`
}

// FetchPostInput 描述直接从上游实时拉取单条帖子的参数。
type FetchPostInput struct {
	Target          string `json:"target" jsonschema:"纯数字帖子 ID 或包含 /status/<id> 的 X 链接（必填，不支持 /i/article/ 直链）。"`
	Save            *bool  `json:"save,omitempty" jsonschema:"是否写入本地 posts 表缓存（可选，默认 true；不会添加监控账号，也不写入时间线事件）。"`
	HydrateArticles *bool  `json:"hydrate_articles,omitempty" jsonschema:"是否递归补全被引用 X Article 的完整正文（可选，默认跟随服务配置）。"`
	IncludeMedia    *bool  `json:"include_media,omitempty" jsonschema:"是否返回媒体链接（可选，默认 true）。"`
}

func toGroupOutput(g app.GroupDTO) GroupOutput {
	return GroupOutput{
		ID:           g.ID,
		Name:         g.Name,
		Description:  g.Description,
		CreatedAt:    g.CreatedAt,
		AccountCount: g.AccountCount,
	}
}

func toAccountOutput(a app.AccountDTO) AccountOutput {
	groups := a.Groups
	if groups == nil {
		groups = []string{}
	}
	return AccountOutput{
		ID:           a.ID,
		PlatformID:   a.PlatformID,
		Username:     a.Username,
		DisplayName:  a.DisplayName,
		Active:       a.Active,
		LastSyncedAt: a.LastSyncedAt,
		CreatedAt:    a.CreatedAt,
		UpdatedAt:    a.UpdatedAt,
		Groups:       groups,
	}
}

func toSyncOutput(r app.SyncResult, now time.Time) SyncTimelineOutput {
	results := make([]AccountSyncOutput, 0, len(r.Results))
	for _, item := range r.Results {
		results = append(results, AccountSyncOutput{
			Account:   item.Account,
			Status:    item.Status,
			Pages:     item.Pages,
			NewPosts:  item.NewPosts,
			NewEvents: item.NewEvents,
			Error:     item.Error,
		})
	}
	return SyncTimelineOutput{
		ServerTime:        now.UTC(),
		Scope:             r.Scope,
		Status:            r.Status,
		StartedAt:         r.StartedAt,
		FinishedAt:        r.FinishedAt,
		AccountsTotal:     r.AccountsTotal,
		AccountsSucceeded: r.AccountsSucceeded,
		AccountsFailed:    r.AccountsFailed,
		NewPosts:          r.NewPosts,
		NewEvents:         r.NewEvents,
		Results:           results,
	}
}

func toMediaOutputs(items []domain.MediaItem) []MediaItemOutput {
	if len(items) == 0 {
		return nil
	}
	out := make([]MediaItemOutput, 0, len(items))
	for _, m := range items {
		out = append(out, MediaItemOutput{Type: m.Type, URL: m.URL})
	}
	return out
}

func truncateContent(s string, maxChars int) (string, bool, int) {
	if maxChars <= 0 {
		return s, false, 0
	}
	total := utf8.RuneCountInString(s)
	if total <= maxChars {
		return s, false, 0
	}
	runes := []rune(s)
	return string(runes[:maxChars]) + fmt.Sprintf("...(已截断，共 %d 字符，请调用 get_post 获取完整正文)", total), true, total
}

func toLeafPostOutput(p app.PostDTO, includeMedia bool, maxChars int) LeafPostOutput {
	content, truncated, origLen := truncateContent(p.Content, maxChars)
	out := LeafPostOutput{
		ID:               p.ID,
		URL:              p.URL,
		Author:           AccountRefOutput{PlatformID: p.Author.PlatformID, Username: p.Author.Username, DisplayName: p.Author.DisplayName},
		Content:          content,
		ContentTruncated: truncated,
		ContentLength:    origLen,
		PublishedAt:      p.PublishedAt,
		ReplyToPostID:    p.ReplyToPostID,
	}
	if includeMedia {
		out.Media = toMediaOutputs(p.Media)
	}
	return out
}

func toQuotedPostOutput(p app.PostDTO, includeMedia bool, maxChars int) QuotedPostOutput {
	content, truncated, origLen := truncateContent(p.Content, maxChars)
	out := QuotedPostOutput{
		ID:               p.ID,
		URL:              p.URL,
		Author:           AccountRefOutput{PlatformID: p.Author.PlatformID, Username: p.Author.Username, DisplayName: p.Author.DisplayName},
		Content:          content,
		ContentTruncated: truncated,
		ContentLength:    origLen,
		PublishedAt:      p.PublishedAt,
		ReplyToPostID:    p.ReplyToPostID,
	}
	if includeMedia {
		out.Media = toMediaOutputs(p.Media)
	}
	if p.QuotedPost != nil {
		leaf := toLeafPostOutput(*p.QuotedPost, includeMedia, maxChars)
		out.QuotedPost = &leaf
	}
	return out
}

func toPostOutput(p app.PostDTO, includeMedia bool, maxChars int) PostOutput {
	content, truncated, origLen := truncateContent(p.Content, maxChars)
	out := PostOutput{
		ID:               p.ID,
		URL:              p.URL,
		Author:           AccountRefOutput{PlatformID: p.Author.PlatformID, Username: p.Author.Username, DisplayName: p.Author.DisplayName},
		Content:          content,
		ContentTruncated: truncated,
		ContentLength:    origLen,
		PublishedAt:      p.PublishedAt,
		ReplyToPostID:    p.ReplyToPostID,
	}
	if includeMedia {
		out.Media = toMediaOutputs(p.Media)
	}
	if p.QuotedPost != nil {
		q := toQuotedPostOutput(*p.QuotedPost, includeMedia, maxChars)
		out.QuotedPost = &q
	}
	return out
}

func toQueryTimelineOutput(res app.QueryTimelineResult, includeMedia bool, maxChars int, now time.Time) QueryTimelineOutput {
	items := make([]TimelineItemOutput, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, TimelineItemOutput{
			ID:           it.ID,
			Type:         it.Type,
			Account:      AccountRefOutput{PlatformID: it.Account.PlatformID, Username: it.Account.Username, DisplayName: it.Account.DisplayName},
			DiscoveredAt: it.DiscoveredAt,
			Post:         toPostOutput(it.Post, includeMedia, maxChars),
		})
	}
	hasMore := res.Query.Offset+res.Count < res.Total
	var nextOffset *int
	if hasMore {
		v := res.Query.Offset + res.Count
		nextOffset = &v
	}
	return QueryTimelineOutput{
		ServerTime: now.UTC(),
		Filter: AppliedQueryFilter{
			Group:           res.Query.Group,
			Account:         res.Query.Account,
			EventTypes:      res.Query.EventTypes,
			TimeField:       res.Query.TimeField,
			From:            res.Query.From,
			To:              res.Query.To,
			Keyword:         res.Query.Keyword,
			IncludeMedia:    includeMedia,
			MaxContentChars: maxChars,
			Limit:           res.Query.Limit,
			Offset:          res.Query.Offset,
		},
		Total:      res.Total,
		Count:      res.Count,
		HasMore:    hasMore,
		NextOffset: nextOffset,
		Items:      items,
	}
}
