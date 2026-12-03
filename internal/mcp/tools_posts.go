package mcp

import (
	"context"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/domain"
)

func (s *service) registerPostTools(srv *sdkmcp.Server) error {
	queryIn, err := schemaFor[QueryTimelineInput](func(sc *jsonschema.Schema) {
		setIntRange(sc, "limit", floatPtr(1), floatPtr(200))
		setIntRange(sc, "offset", floatPtr(0), nil)
		setIntRange(sc, "max_content_chars", floatPtr(0), nil)
	})
	if err != nil {
		return err
	}
	queryOut, err := schemaFor[QueryTimelineOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "query_timeline",
		Title:        "查询本地时间线帖子",
		Description:  "无状态查询本地数据库已采集的时间线事件，不触发外部网络请求。支持按分组、账号、动作类型、时间范围与关键词组合筛选和分页。默认 limit=20、include_media=false、max_content_chars=1500 以节省上下文；翻页请使用返回的 next_offset，需要单帖完整长文请调用 get_post。",
		InputSchema:  queryIn,
		OutputSchema: queryOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:         "查询本地时间线帖子",
			ReadOnlyHint:  true,
			OpenWorldHint: boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in QueryTimelineInput) (*sdkmcp.CallToolResult, QueryTimelineOutput, error) {
		out, err := s.executeQueryTimeline(ctx, in)
		if err != nil {
			return nil, QueryTimelineOutput{}, err
		}
		return nil, out, nil
	})

	getIn, err := schemaFor[GetPostInput]()
	if err != nil {
		return err
	}
	postOut, err := schemaFor[PostOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "get_post",
		Title:        "获取本地单条帖子全文",
		Description:  "按纯数字帖子 ID 或 /status/<id> 链接从本地数据库获取单条帖子的完整正文及最多两层引用上下文（不做正文截断）。适合展开阅读列表中被截断的长文。",
		InputSchema:  getIn,
		OutputSchema: postOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:         "获取本地单条帖子全文",
			ReadOnlyHint:  true,
			OpenWorldHint: boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in GetPostInput) (*sdkmcp.CallToolResult, PostOutput, error) {
		p, err := s.engine.GetPost(ctx, in.Target)
		if err != nil {
			return nil, PostOutput{}, formatToolError("查询本地帖子", err)
		}
		includeMedia := in.IncludeMedia == nil || *in.IncludeMedia
		return nil, toPostOutput(p, includeMedia, 0), nil
	})

	fetchIn, err := schemaFor[FetchPostInput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "fetch_post",
		Title:        "实时拉取上游单条帖子",
		Description:  "按纯数字帖子 ID 或 /status/<id> 链接直接从上游数据源获取单条帖子与完整 X Article 正文及最多两层引用上下文（不做正文截断）。默认写入本地 posts 表缓存，不添加监控账号也不生成时间线事件。",
		InputSchema:  fetchIn,
		OutputSchema: postOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           "实时拉取上游单条帖子",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(true),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in FetchPostInput) (*sdkmcp.CallToolResult, PostOutput, error) {
		includeMedia := in.IncludeMedia == nil || *in.IncludeMedia
		p, err := s.engine.FetchPost(ctx, app.FetchPostRequest{
			Target:          in.Target,
			Save:            in.Save,
			HydrateArticles: in.HydrateArticles,
			IncludeMedia:    &includeMedia,
		})
		if err != nil {
			return nil, PostOutput{}, formatToolError("拉取上游帖子", err)
		}
		return nil, toPostOutput(p, includeMedia, 0), nil
	})

	return nil
}

func (s *service) executeQueryTimeline(ctx context.Context, in QueryTimelineInput) (QueryTimelineOutput, error) {
	now := s.now().UTC()
	from, err := app.ParseTimeExpr(in.From, false, now)
	if err != nil {
		return QueryTimelineOutput{}, formatToolError("解析起始时间 from", err)
	}
	to, err := app.ParseTimeExpr(in.To, true, now)
	if err != nil {
		return QueryTimelineOutput{}, formatToolError("解析结束时间 to", err)
	}
	limit := in.Limit
	if limit == 0 {
		limit = defaultQueryLimit
	}
	includeMedia := in.IncludeMedia != nil && *in.IncludeMedia
	maxChars := s.defaultMaxContentChars
	if in.MaxContentChars != nil {
		if *in.MaxContentChars < 0 {
			return QueryTimelineOutput{}, formatToolError("查询时间线", fmt.Errorf("max_content_chars 不能小于 0: %w", domain.ErrInvalidArgument))
		}
		maxChars = *in.MaxContentChars
	}
	res, err := s.engine.QueryTimeline(ctx, app.QueryTimelineRequest{
		Group:        in.Group,
		Account:      in.Account,
		EventTypes:   in.EventTypes,
		TimeField:    in.TimeField,
		From:         from,
		To:           to,
		Keyword:      in.Keyword,
		IncludeMedia: &includeMedia,
		Limit:        limit,
		Offset:       in.Offset,
	})
	if err != nil {
		return QueryTimelineOutput{}, formatToolError("查询时间线", err)
	}
	return toQueryTimelineOutput(res, includeMedia, maxChars, now), nil
}
