// Package teapawt 从公开 RSS 采集时间线，用公开页面解析账号身份、分页和单帖。
package teapawt

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/provider/internal/httpclient"
)

// Client 在并发同步的账号之间共享请求间隔。
type Client struct {
	http        *httpclient.Client
	proxyPrefix string
}

// New 构建无需凭证的 RSS 客户端。
func New(baseURL, userAgent string, timeout, interval time.Duration) *Client {
	return &Client{http: httpclient.New(baseURL, userAgent, timeout, interval), proxyPrefix: strings.TrimRight(baseURL, "/") + "/t.co/"}
}

// Name 返回配置使用的数据源名称。
func (c *Client) Name() string { return "teapawt" }

var bannerID = regexp.MustCompile("^/profile_banners/([0-9]+)/")
var shortLinkOnly = regexp.MustCompile(`^https?://t\.co/[a-zA-Z0-9]+$`)
var numeric = regexp.MustCompile("^[0-9]{1,32}$")

func invalid(msg string) error {
	return fmt.Errorf("Teapawt %s: %w", msg, domain.ErrUpstreamUnavailable)
}

func (c *Client) profile(ctx context.Context, r provider.FetchTimelineRequest, q url.Values) (provider.AccountProfile, string, error) {
	var p provider.AccountProfile
	var path string
	byID := r.PlatformID != "" && r.Cursor == ""
	if byID {
		if !numeric.MatchString(r.PlatformID) {
			return p, "", domain.ErrInvalidArgument
		}
		path = "/i/user/" + r.PlatformID
	} else {
		username, err := domain.NormalizeUsername(r.Username)
		if err != nil {
			return p, "", err
		}
		path = "/" + username
	}
	data, err := c.http.Get(ctx, path, q)
	if err != nil {
		return p, "", err
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return p, "", invalid("资料页解析失败")
	}
	card := class(doc, "profile-card")
	name, err := domain.NormalizeUsername(text(class(card, "profile-card-username")))
	if err != nil || (!byID && !strings.EqualFold("/"+name, path)) {
		return p, "", invalid("资料页账号不匹配")
	}
	p.Username = name
	p.DisplayName = text(class(card, "profile-card-fullname"))
	p.PlatformID = r.PlatformID
	// 头像路径中的数字是图片 ID，只有横幅路径包含账号 ID。
	banner, _ := url.Parse(attr(tag(class(doc, "profile-banner"), "img"), "src"))
	if banner != nil && banner.Hostname() == "pbs.twimg.com" {
		if m := bannerID.FindStringSubmatch(banner.Path); m != nil {
			if p.PlatformID != "" && p.PlatformID != m[1] {
				return p, "", invalid("账号 ID 不匹配")
			}
			p.PlatformID = m[1]
		}
	}
	var cursor string
	for n := range doc.Descendants() {
		if !hasClass(n, "show-more") {
			continue
		}
		u, err := url.Parse(attr(tag(n, "a"), "href"))
		if err == nil && strings.EqualFold(u.Path, "/"+name) && u.Query().Get("cursor") != "" {
			cursor = u.Query().Get("cursor")
		}
	}
	return p, cursor, nil
}

type feed struct {
	XMLName xml.Name `xml:"rss"`
	Title   string   `xml:"channel>title"`
	Items   []item   `xml:"channel>item"`
}

type item struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	Date        string `xml:"pubDate"`
	Raw         string `xml:",innerxml"`
}

// ResolveNextCursor 通过公开资料页补查下一页游标与最新账号身份。
func (c *Client) ResolveNextCursor(ctx context.Context, r provider.FetchTimelineRequest) (provider.AccountProfile, string, error) {
	q := url.Values{}
	if r.Cursor != "" {
		q.Set("cursor", r.Cursor)
	}
	return c.profile(ctx, r, q)
}

func (c *Client) fetchRSS(ctx context.Context, username string, q url.Values) (feed, error) {
	data, err := c.http.Get(ctx, "/"+username+"/rss", q)
	if err != nil {
		return feed{}, err
	}
	var f feed
	if err = xml.Unmarshal(data, &f); err != nil {
		return feed{}, invalid("RSS 格式错误")
	}
	return f, nil
}

// feedTitleMatches 校验 RSS 频道标题是否属于目标账号，并提取展示名与规范用户名大小写。
func feedTitleMatches(title, username string) (displayName, canonical string, ok bool) {
	suffix := " / @" + username
	if len(title) < len(suffix) || !strings.EqualFold(title[len(title)-len(suffix):], suffix) {
		return "", "", false
	}
	return strings.TrimSpace(title[:len(title)-len(suffix)]), title[len(title)-len(username):], true
}

func (c *Client) parseFeed(p provider.AccountProfile, next string, f feed, cursorDeferred bool) (provider.TimelinePage, error) {
	page := provider.TimelinePage{Profile: &p, NextCursor: next, CursorDeferred: cursorDeferred}
	for _, it := range f.Items {
		rec, err := it.record(p)
		if err != nil {
			return provider.TimelinePage{}, err
		}
		for post := &rec.Post; post != nil; post = post.QuotedPost {
			// 实例代理只负责跳转，正文应能在更换实例后继续使用。
			post.Content = strings.ReplaceAll(post.Content, c.proxyPrefix, "https://t.co/")
			// 仅含短链时 RSS 可能隐藏整篇文章，交由现有补全策略核实。
			if shortLinkOnly.MatchString(post.Content) {
				post.ContentIncomplete = true
			}
		}
		page.Records = append(page.Records, rec)
	}
	return page, nil
}

// FetchTimeline 用同一游标读取资料页与 RSS，按账号校验整页后交给同步引擎；
// 已绑定账号在允许延迟游标的首页优先直拉 RSS，未改名且无需翻页时省去一次资料页请求。
func (c *Client) FetchTimeline(ctx context.Context, r provider.FetchTimelineRequest) (provider.TimelinePage, error) {
	var page provider.TimelinePage
	q := url.Values{}
	if r.Cursor != "" {
		q.Set("cursor", r.Cursor)
	}
	if r.DeferCursor && r.PlatformID != "" && r.Cursor == "" && r.Username != "" {
		if !numeric.MatchString(r.PlatformID) {
			return page, domain.ErrInvalidArgument
		}
		username, err := domain.NormalizeUsername(r.Username)
		if err != nil {
			return page, err
		}
		f, rssErr := c.fetchRSS(ctx, username, q)
		if rssErr == nil {
			if displayName, canonical, ok := feedTitleMatches(f.Title, username); ok {
				p := provider.AccountProfile{PlatformID: r.PlatformID, Username: canonical, DisplayName: displayName}
				return c.parseFeed(p, "", f, true)
			}
			// 频道标题不匹配说明可能改名或重定向到异常页，回退到资料页按平台 ID 核验。
		} else if !errors.Is(rssErr, domain.ErrNotFound) {
			return page, rssErr
		}
	}
	p, next, err := c.profile(ctx, r, q)
	if err != nil {
		return page, err
	}
	f, err := c.fetchRSS(ctx, p.Username, q)
	if err != nil {
		return page, err
	}
	if _, _, ok := feedTitleMatches(f.Title, p.Username); !ok {
		return page, invalid("RSS 账号不匹配")
	}
	if p.PlatformID == "" {
		p.PlatformID, err = c.resolveID(ctx, p.Username, f.Items)
		if err != nil {
			return page, err
		}
	}
	return c.parseFeed(p, next, f, false)
}

// 无横幅时仅从本人帖子核对作者，转发链接指向的作者可能属于其他账号。
func (c *Client) resolveID(ctx context.Context, name string, items []item) (string, error) {
	for _, it := range items {
		post, err := linkedPost(it.Link)
		if err != nil || !strings.EqualFold(post.AuthorUsername, name) {
			continue
		}
		return c.postAuthorID(ctx, post)
	}
	return "", invalid("没有横幅或可验证的本人帖子，无法首次绑定 @" + name)
}

func (c *Client) postAuthorID(ctx context.Context, post domain.Post) (string, error) {
	data, err := c.http.Get(ctx, "/api/v1/statuses/"+post.ID, nil)
	if err != nil {
		return "", fmt.Errorf("获取本人帖子的公开嵌入信息: %w", err)
	}
	var status struct {
		ID      string `json:"id"`
		Account struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"account"`
	}
	if json.Unmarshal(data, &status) != nil || status.ID != post.ID || !strings.EqualFold(status.Account.Username, post.AuthorUsername) || !numeric.MatchString(status.Account.ID) {
		return "", invalid("嵌入信息与本人帖子不匹配")
	}
	return status.Account.ID, nil
}
