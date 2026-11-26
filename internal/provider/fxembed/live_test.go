//go:build live

package fxembed_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/mochenya/xwatch/internal/provider"
	"github.com/mochenya/xwatch/internal/provider/fxembed"
)

func TestLiveTimeline(t *testing.T) {
	name := os.Getenv("XWATCH_LIVE_ACCOUNT")
	if name == "" {
		t.Skip("请通过 XWATCH_LIVE_ACCOUNT 指定公开账号")
	}
	c := fxembed.New("https://api.fxtwitter.com", "xwatch/0.1", 15*time.Second, 200*time.Millisecond)
	page, err := c.FetchTimeline(context.Background(), provider.FetchTimelineRequest{Username: name})
	if err != nil {
		t.Fatal(err)
	}
	if page.Profile == nil {
		t.Fatal("未能解析账号身份")
	}
	t.Logf("获取 %d 条记录", len(page.Records))
	for _, r := range page.Records {
		if r.Post.NeedsPostHydrate {
			p, err := c.FetchPost(context.Background(), r.Post.Post.ID)
			if err != nil {
				t.Fatal(err)
			}
			if p.NeedsPostHydrate {
				t.Error("单帖仍缺少文章正文")
			}
			break
		}
	}
}
