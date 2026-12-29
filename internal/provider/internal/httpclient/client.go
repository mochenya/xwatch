// Package httpclient 统一数据源请求的限速、响应大小与错误映射。
package httpclient

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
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

// Get 从实例读取有大小限制的响应，所有调用共享请求间隔。
func (c *Client) Get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	// 仅在锁内预约发送时间槽，睡眠放在锁外，避免并发请求与取消操作串行阻塞在互斥锁上。
	c.mu.Lock()
	now := time.Now()
	slot := c.next
	if now.After(slot) {
		slot = now
	}
	c.next = slot.Add(c.interval)
	c.mu.Unlock()
	if wait := time.Until(slot); wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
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
		return nil, fmt.Errorf("请求数据源: %w: %w", domain.ErrUpstreamUnavailable, err)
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
