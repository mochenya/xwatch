package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/domain"
)

func (s *service) registerSyncTools(srv *sdkmcp.Server) error {
	syncIn, err := schemaFor[SyncTimelineInput](func(sc *jsonschema.Schema) {
		setIntRange(sc, "max_pages", floatPtr(0), nil)
	})
	if err != nil {
		return err
	}
	syncOut, err := schemaFor[SyncTimelineOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "sync_timeline",
		Title:        "同步监控账号时间线",
		Description:  "从上游数据源单次增量拉取全部、指定分组或单个监控账号的最新帖子并入库（group 与 account 互斥）。若已有同步任务正在执行会立即拒绝提示。同步仅返回统计摘要；若希望同步后直接浏览最新帖子，优先使用 sync_and_query_timeline。",
		InputSchema:  syncIn,
		OutputSchema: syncOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           "同步监控账号时间线",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(true),
		},
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in SyncTimelineInput) (*sdkmcp.CallToolResult, SyncTimelineOutput, error) {
		res, err := s.executeSync(ctx, req, app.SyncRequest{
			Account:         in.Account,
			Group:           in.Group,
			MaxPages:        in.MaxPages,
			HydrateArticles: in.HydrateArticles,
		})
		if err != nil {
			return nil, SyncTimelineOutput{}, err
		}
		return nil, toSyncOutput(res, s.now().UTC()), nil
	})

	comboIn, err := schemaFor[SyncAndQueryTimelineInput](func(sc *jsonschema.Schema) {
		setIntRange(sc, "max_pages", floatPtr(0), nil)
		setIntRange(sc, "limit", floatPtr(1), floatPtr(200))
		setIntRange(sc, "max_content_chars", floatPtr(0), nil)
	})
	if err != nil {
		return err
	}
	comboOut, err := schemaFor[SyncAndQueryTimelineOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "sync_and_query_timeline",
		Title:        "同步并查看最新时间线动态",
		Description:  "高频一键工具：先同步指定范围（全部、某分组或某账号，group 与 account 互斥）的最新帖子，再立即返回最新时间线结果。默认返回过去 24 小时按发布时间倒序的最多 20 条动态（正文超 1500 字截断）；设 only_new=true 可仅返回本次同步刚发现的新事件。即使部分账号同步失败也会返回其余已同步动态及失败明细；后续翻页或追问筛选请直接调用 query_timeline。",
		InputSchema:  comboIn,
		OutputSchema: comboOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           "同步并查看最新时间线动态",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(true),
		},
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, in SyncAndQueryTimelineInput) (*sdkmcp.CallToolResult, SyncAndQueryTimelineOutput, error) {
		if in.Account != "" && in.Group != "" {
			return nil, SyncAndQueryTimelineOutput{}, formatToolError("同步并查询时间线", fmt.Errorf("account 与 group 不能同时指定: %w", domain.ErrInvalidArgument))
		}
		if in.MaxContentChars != nil && *in.MaxContentChars < 0 {
			return nil, SyncAndQueryTimelineOutput{}, formatToolError("同步并查询时间线", fmt.Errorf("max_content_chars 不能小于 0: %w", domain.ErrInvalidArgument))
		}
		// 在触发外部同步前先校验查询时间表达式，避免跑完几十秒同步才发现 from/to 参数写错。
		now := s.now().UTC()
		if !in.OnlyNew {
			fromExpr := strings.TrimSpace(in.From)
			if fromExpr == "" {
				fromExpr = defaultSyncQueryFrom
			}
			if _, err := app.ParseTimeExpr(fromExpr, false, now); err != nil {
				return nil, SyncAndQueryTimelineOutput{}, formatToolError("解析起始时间 from", err)
			}
			if _, err := app.ParseTimeExpr(in.To, true, now); err != nil {
				return nil, SyncAndQueryTimelineOutput{}, formatToolError("解析结束时间 to", err)
			}
		}

		syncRes, err := s.executeSync(ctx, req, app.SyncRequest{
			Account:         in.Account,
			Group:           in.Group,
			MaxPages:        in.MaxPages,
			HydrateArticles: in.HydrateArticles,
		})
		if err != nil {
			return nil, SyncAndQueryTimelineOutput{}, err
		}
		if syncRes.AccountsTotal > 0 && syncRes.Status == "failed" {
			return nil, SyncAndQueryTimelineOutput{}, fmt.Errorf("同步范围内全部 %d 个账号均失败，未能更新数据（首条错误：%s）。如需先查看历史缓存，请调用 query_timeline", syncRes.AccountsTotal, firstSyncErr(syncRes.Results))
		}

		qIn := QueryTimelineInput{
			Group:           in.Group,
			Account:         in.Account,
			EventTypes:      in.EventTypes,
			Keyword:         in.Keyword,
			IncludeMedia:    in.IncludeMedia,
			MaxContentChars: in.MaxContentChars,
			Limit:           in.Limit,
		}
		if in.OnlyNew {
			qIn.TimeField = domain.Discovered
			// 使用 sync 开始时间作为下界，配合 >= 边界精准捞取本次同步期间新发现的事件。
			qIn.From = syncRes.StartedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
		} else {
			qIn.TimeField = domain.Published
			qIn.From = strings.TrimSpace(in.From)
			if qIn.From == "" {
				qIn.From = defaultSyncQueryFrom
			}
			qIn.To = in.To
		}

		timelineOut, err := s.executeQueryTimeline(ctx, qIn)
		if err != nil {
			return nil, SyncAndQueryTimelineOutput{}, err
		}
		finishedNow := s.now().UTC()
		return nil, SyncAndQueryTimelineOutput{
			ServerTime: finishedNow,
			Sync:       toSyncOutput(syncRes, finishedNow),
			Timeline:   timelineOut,
		}, nil
	})

	return nil
}

func (s *service) executeSync(ctx context.Context, req *sdkmcp.CallToolRequest, r app.SyncRequest) (app.SyncResult, error) {
	scope := "all"
	switch {
	case r.Account != "":
		scope = "account:" + r.Account
	case r.Group != "":
		scope = "group:" + r.Group
	}
	release, err := s.guard.tryAcquire(scope, s.now().UTC())
	if err != nil {
		return app.SyncResult{}, err
	}
	defer release()

	syncCtx := ctx
	if req != nil && req.Session != nil && req.Params != nil {
		if token := req.Params.GetProgressToken(); token != nil {
			syncCtx = app.WithSyncProgress(ctx, func(p app.SyncProgress) {
				msg := fmt.Sprintf("已同步 @%s (%d/%d): +%d 帖, +%d 事件", p.Account, p.Completed, p.Total, p.NewPosts, p.NewEvents)
				if p.Status != "completed" {
					msg = fmt.Sprintf("账号 @%s 同步失败 (%d/%d): %s", p.Account, p.Completed, p.Total, p.Error)
				}
				if notifyErr := req.Session.NotifyProgress(ctx, &sdkmcp.ProgressNotificationParams{
					ProgressToken: token,
					Progress:      float64(p.Completed),
					Total:         float64(p.Total),
					Message:       msg,
				}); notifyErr != nil {
					s.logger.Debug("发送 MCP 同步进度通知失败", "error", notifyErr)
				}
			})
		}
	}

	res, err := s.engine.Sync(syncCtx, r)
	if err != nil {
		return app.SyncResult{}, formatToolError("同步时间线", err)
	}
	return res, nil
}

func firstSyncErr(results []app.AccountSyncResult) string {
	for _, item := range results {
		if item.Error != "" {
			return item.Account + ": " + item.Error
		}
	}
	return "未知错误"
}
