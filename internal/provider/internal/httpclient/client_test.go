package httpclient_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/mochenya/xwatch/internal/provider/internal/httpclient"
)

func TestGetRateLimitAndCancelWithoutBlocking(t *testing.T) {
	var mu sync.Mutex
	var hits []time.Time
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, time.Now())
		mu.Unlock()
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(s.Close)

	const interval = 60 * time.Millisecond
	c := httpclient.New(s.URL, "test", time.Second, interval)

	// 首个请求立即发出并预约下一个时间槽，第二个请求取消等待不应阻塞第三个请求正常推进。
	if _, err := c.Get(t.Context(), "/1", nil); err != nil {
		t.Fatalf("first request: %v", err)
	}
	cancelCtx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	startCancel := time.Now()
	_, cancelErr := c.Get(cancelCtx, "/cancel", nil)
	if !errors.Is(cancelErr, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", cancelErr)
	}
	if time.Since(startCancel) >= interval {
		t.Fatalf("cancelled request waited too long: %v", time.Since(startCancel))
	}
	if _, err := c.Get(t.Context(), "/2", nil); err != nil {
		t.Fatalf("third request: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected 2 upstream hits, got %d", len(hits))
	}
	if gap := hits[1].Sub(hits[0]); gap < interval-10*time.Millisecond {
		t.Fatalf("expected spacing >= %v, got %v", interval, gap)
	}
}
