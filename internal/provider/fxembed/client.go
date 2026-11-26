// Package fxembed 将 FxEmbed 的 HTTP 结果转换为数据源无关的领域模型。
package fxembed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
)

// Client 是共享限速器的并发安全数据源客户端。
type Client struct {
	baseURL   string
	userAgent string
	http      *http.Client
	interval  time.Duration
	mu        sync.Mutex
	next      time.Time
}

// New 构建客户端；timeout 必须为正，interval 允许为零。
func New(baseURL, userAgent string, timeout, interval time.Duration) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), userAgent: userAgent, http: &http.Client{Timeout: timeout}, interval: interval}
}

// Name 返回数据源名称。
func (c *Client) Name() string { return "fxembed" }
func (c *Client) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	c.mu.Lock()
	wait := time.Until(c.next)
	if wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			c.mu.Unlock()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	c.next = time.Now().Add(c.interval)
	c.mu.Unlock()
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("创建上游请求: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求数据源: %w: %v", domain.ErrUpstreamUnavailable, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, fmt.Errorf("上游目标不存在: %w", domain.ErrNotFound)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("上游 HTTP 429: %w", domain.ErrRateLimited)
	case resp.StatusCode >= 500:
		return nil, fmt.Errorf("上游 HTTP %d: %w", resp.StatusCode, domain.ErrUpstreamUnavailable)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, fmt.Errorf("上游 HTTP %d: %w", resp.StatusCode, domain.ErrUpstreamUnavailable)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20+1))
	if err != nil {
		return nil, fmt.Errorf("读取上游响应: %w", err)
	}
	if len(data) > 16<<20 {
		return nil, fmt.Errorf("上游响应超过 16 MiB: %w", domain.ErrUpstreamUnavailable)
	}
	return data, nil
}

// FetchTimeline 拉取单页；存在平台 ID 时优先使用该稳定标识。
func (c *Client) FetchTimeline(ctx context.Context, req provider.FetchTimelineRequest) (provider.TimelinePage, error) {
	target := req.Username
	if req.PlatformID != "" {
		target = "id:" + req.PlatformID
	}
	if target == "" {
		return provider.TimelinePage{}, fmt.Errorf("账号标识不能为空: %w", domain.ErrInvalidArgument)
	}
	q := url.Values{"count": {"20"}}
	if req.Cursor != "" {
		q.Set("cursor", req.Cursor)
	}
	data, err := c.get(ctx, "/2/profile/"+url.PathEscape(target)+"/statuses", q)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) && req.Cursor == "" {
			profile, profileErr := c.fetchProfile(ctx, target)
			if profileErr != nil {
				return provider.TimelinePage{}, profileErr
			}
			return provider.TimelinePage{Profile: profile, Records: []provider.FetchedRecord{}}, nil
		}
		return provider.TimelinePage{}, err
	}
	var body struct {
		Code    int               `json:"code"`
		Results []json.RawMessage `json:"results"`
		Cursor  struct {
			Bottom string `json:"bottom"`
		} `json:"cursor"`
	}
	if err = json.Unmarshal(data, &body); err != nil {
		return provider.TimelinePage{}, fmt.Errorf("解析时间线: %w", err)
	}
	if body.Code != 0 && body.Code != 200 {
		return provider.TimelinePage{}, fmt.Errorf("上游响应代码 %d: %w", body.Code, domain.ErrUpstreamUnavailable)
	}
	page := provider.TimelinePage{Records: []provider.FetchedRecord{}, NextCursor: body.Cursor.Bottom}
	for _, raw := range body.Results {
		rec, profile, err := decodeRecord(raw)
		if err != nil {
			return provider.TimelinePage{}, fmt.Errorf("解析时间线记录: %w", err)
		}
		if rec == nil {
			continue
		}
		page.Records = append(page.Records, *rec)
		if page.Profile == nil && profile != nil {
			page.Profile = profile
		}
	}
	if page.Profile == nil && req.Cursor == "" {
		page.Profile, err = c.fetchProfile(ctx, target)
		if err != nil {
			return provider.TimelinePage{}, err
		}
	}
	return page, nil
}

func (c *Client) fetchProfile(ctx context.Context, target string) (*provider.AccountProfile, error) {
	data, err := c.get(ctx, "/2/profile/"+url.PathEscape(target), nil)
	if err != nil {
		return nil, fmt.Errorf("获取账号资料: %w", err)
	}
	var body struct {
		Code int     `json:"code"`
		User profile `json:"user"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, fmt.Errorf("解析账号资料: %w", err)
	}
	if body.Code != 200 || body.User.ID == "" || body.User.ScreenName == "" {
		return nil, fmt.Errorf("上游未返回完整账号资料: %w", domain.ErrUpstreamUnavailable)
	}
	return &provider.AccountProfile{PlatformID: body.User.ID, Username: body.User.ScreenName, DisplayName: body.User.Name}, nil
}

// FetchPost 获取单帖及完整正文。
func (c *Client) FetchPost(ctx context.Context, id string) (provider.FetchedPost, error) {
	if id == "" {
		return provider.FetchedPost{}, fmt.Errorf("帖子 ID 不能为空: %w", domain.ErrInvalidArgument)
	}
	data, err := c.get(ctx, "/2/status/"+url.PathEscape(id), nil)
	if err != nil {
		return provider.FetchedPost{}, err
	}
	var body struct {
		Code   int             `json:"code"`
		Status json.RawMessage `json:"status"`
	}
	if err = json.Unmarshal(data, &body); err != nil {
		return provider.FetchedPost{}, fmt.Errorf("解析单帖响应: %w", err)
	}
	p, err := decodePost(body.Status, 0)
	if err != nil {
		return provider.FetchedPost{}, err
	}
	if p == nil {
		return provider.FetchedPost{}, fmt.Errorf("帖子 %q 不可用: %w", id, domain.ErrNotFound)
	}
	return *p, nil
}
