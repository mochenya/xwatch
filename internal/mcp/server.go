// Package mcp 实现面向 AI Agent 的 Model Context Protocol 适配器（支持 stdio 与无状态 Streamable HTTP）。
package mcp

import (
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mochenya/xwatch/internal/app"
)

const serverInstructions = `xwatch 是 X（Twitter）监控账号分组采集与无状态时间线查询服务。使用建议：
1. 查看最新动态（如“最近 24 小时有什么新帖子”或“同步并看刚发的新内容”）优先调用 sync_and_query_timeline，一次完成同步与查询。
2. 不确定有哪些分组或监控账号时，先调用 list_groups 或 list_accounts。
3. 对已有结果进行翻页、关键词搜索或二次筛选时，直接调用 query_timeline 查询本地数据库，无需重复同步。
4. 列表查询默认将单条超长正文截断为 1500 字符；当 content_truncated 为 true 且内容重要时，调用 get_post 获取完整正文。
5. 时间参数优先传相对时长（如 24h、7d）或带时区偏移的 RFC3339（如 2026-12-01T00:00:00+08:00）；纯日期 YYYY-MM-DD 按 UTC 解释。`

// Options 配置 MCP Server 依赖与默认行为。
type Options struct {
	Engine                 app.Engine
	Version                string
	Now                    func() time.Time
	Logger                 *slog.Logger
	DefaultMaxContentChars int
}

type service struct {
	engine                 app.Engine
	now                    func() time.Time
	logger                 *slog.Logger
	defaultMaxContentChars int
	guard                  syncGuard
}

type syncGuard struct {
	mu        sync.Mutex
	running   bool
	scope     string
	startedAt time.Time
}

func (g *syncGuard) tryAcquire(scope string, now time.Time) (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running {
		return nil, fmt.Errorf("当前已有同步任务正在执行（范围：%s，开始于 %s），请稍后重试；如需查看已采集内容可直接调用 query_timeline", g.scope, g.startedAt.UTC().Format(time.RFC3339))
	}
	g.running = true
	g.scope = scope
	g.startedAt = now.UTC()
	return func() {
		g.mu.Lock()
		g.running = false
		g.scope = ""
		g.startedAt = time.Time{}
		g.mu.Unlock()
	}, nil
}

// NewServer 构建传输无关的 MCP Server 并注册全部业务工具。
func NewServer(opts Options) (*sdkmcp.Server, error) {
	if opts.Engine == nil {
		return nil, fmt.Errorf("MCP Server 缺少 app.Engine 依赖")
	}
	if opts.Version == "" {
		opts.Version = "0.1.0"
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.DefaultMaxContentChars <= 0 {
		opts.DefaultMaxContentChars = defaultMaxContentChars
	}

	svc := &service{
		engine:                 opts.Engine,
		now:                    opts.Now,
		logger:                 opts.Logger,
		defaultMaxContentChars: opts.DefaultMaxContentChars,
	}

	srv := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "xwatch",
		Title:   "xwatch X 账号监控与时间线查询",
		Version: opts.Version,
	}, &sdkmcp.ServerOptions{
		Instructions: serverInstructions,
		Logger:       opts.Logger,
	})

	if err := svc.registerGroupTools(srv); err != nil {
		return nil, err
	}
	if err := svc.registerAccountTools(srv); err != nil {
		return nil, err
	}
	if err := svc.registerPostTools(srv); err != nil {
		return nil, err
	}
	if err := svc.registerSyncTools(srv); err != nil {
		return nil, err
	}
	return srv, nil
}
