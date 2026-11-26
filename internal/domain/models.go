// Package domain 定义与数据源和存储无关的核心业务类型。
package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// EventType 表示监控账号时间线中的动作类型。
type EventType string

// 时间线事件支持的动作类型。
const (
	Original EventType = "original"
	Quote    EventType = "quote"
	Repost   EventType = "repost"
	Reply    EventType = "reply"
)

// Valid 判断事件类型是否受支持。
func (e EventType) Valid() bool { return e == Original || e == Quote || e == Repost || e == Reply }

// TimeField 指定时间线查询使用的时间字段。
type TimeField string

// 时间线查询支持的时间字段。
const (
	Published  TimeField = "published"
	Discovered TimeField = "discovered"
)

// Valid 判断时间字段是否受支持。
func (t TimeField) Valid() bool { return t == Published || t == Discovered }

// MediaItem 保存可访问的媒体类型和地址。
type MediaItem struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// Group 是监控账号的命名集合。
type Group struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	CreatedAt    time.Time `json:"created_at"`
	AccountCount int       `json:"account_count"`
}

// Account 是由用户主动监控的平台账号。
type Account struct {
	ID           int64      `json:"id"`
	PlatformID   string     `json:"platform_id,omitempty"`
	Username     string     `json:"username"`
	DisplayName  string     `json:"display_name"`
	Active       bool       `json:"active"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	Groups       []string   `json:"groups"`
}

// Post 是去重后的帖子及其最多两层引用上下文。
type Post struct {
	ID             string      `json:"id"`
	URL            string      `json:"url"`
	AuthorID       string      `json:"author_id"`
	AuthorUsername string      `json:"author_username"`
	AuthorName     string      `json:"author_name"`
	Content        string      `json:"content"`
	PublishedAt    time.Time   `json:"published_at"`
	ReplyToPostID  string      `json:"reply_to_post_id,omitempty"`
	Media          []MediaItem `json:"media,omitempty"`
	RawJSON        string      `json:"-"`
	QuotedPost     *Post       `json:"quoted_post,omitempty"`
}

// TimelineEvent 记录账号时间线中发现的一次动作。
type TimelineEvent struct {
	ID           int64
	AccountID    int64
	PostID       string
	Type         EventType
	DiscoveredAt time.Time
}

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)

// NormalizeUsername 去除空白和前导 @，并校验平台用户名格式。
func NormalizeUsername(raw string) (string, error) {
	name := strings.TrimPrefix(strings.TrimSpace(raw), "@")
	if !usernamePattern.MatchString(name) {
		return "", fmt.Errorf("用户名 %q 应由 1 至 15 位英文字母、数字或下划线组成: %w", raw, ErrInvalidArgument)
	}
	return name, nil
}
