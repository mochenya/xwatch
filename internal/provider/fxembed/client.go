// Package fxembed 将 FxEmbed 的 HTTP 结果转换为数据源无关的领域模型。
package fxembed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"net/url"

	"time"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/provider/internal/httpclient"
)

// Client 将上游响应转换为时间线与帖子。
type Client struct{ http *httpclient.Client }

// New 构建共享请求间隔的客户端。
func New(baseURL, userAgent string, timeout, interval time.Duration) *Client {
	return &Client{http: httpclient.New(baseURL, userAgent, timeout, interval)}
}

// Name 返回数据源名称。
func (c *Client) Name() string { return "fxembed" }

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
	data, err := c.http.Get(ctx, "/2/profile/"+url.PathEscape(target)+"/statuses", q)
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
	data, err := c.http.Get(ctx, "/2/profile/"+url.PathEscape(target), nil)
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
func (c *Client) FetchPost(ctx context.Context, id string) (domain.Post, error) {
	if id == "" {
		return domain.Post{}, fmt.Errorf("帖子 ID 不能为空: %w", domain.ErrInvalidArgument)
	}
	data, err := c.http.Get(ctx, "/2/status/"+url.PathEscape(id), nil)
	if err != nil {
		return domain.Post{}, err
	}
	var body struct {
		Code   int             `json:"code"`
		Status json.RawMessage `json:"status"`
	}
	if err = json.Unmarshal(data, &body); err != nil {
		return domain.Post{}, fmt.Errorf("解析单帖响应: %w", err)
	}
	p, err := decodePost(body.Status, 0)
	if err != nil {
		return domain.Post{}, err
	}
	if p == nil {
		return domain.Post{}, fmt.Errorf("帖子 %q 不可用: %w", id, domain.ErrNotFound)
	}
	return *p, nil
}
