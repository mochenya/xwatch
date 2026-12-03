package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mochenya/xwatch/internal/app"
)

func (s *service) registerGroupTools(srv *sdkmcp.Server) error {
	listIn, err := schemaFor[ListGroupsInput]()
	if err != nil {
		return err
	}
	listOut, err := schemaFor[ListGroupsOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "list_groups",
		Title:        "列出监控分组",
		Description:  "列出所有已配置的监控分组名称、说明及包含的账号数量。只读本地数据库，适合在不确定分组名称时首先调用。",
		InputSchema:  listIn,
		OutputSchema: listOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:         "列出监控分组",
			ReadOnlyHint:  true,
			OpenWorldHint: boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ ListGroupsInput) (*sdkmcp.CallToolResult, ListGroupsOutput, error) {
		groups, err := s.engine.ListGroups(ctx)
		if err != nil {
			return nil, ListGroupsOutput{}, formatToolError("列出分组", err)
		}
		out := ListGroupsOutput{Count: len(groups), Groups: make([]GroupOutput, 0, len(groups))}
		for _, g := range groups {
			out.Groups = append(out.Groups, toGroupOutput(g))
		}
		return nil, out, nil
	})

	upsertIn, err := schemaFor[UpsertGroupInput]()
	if err != nil {
		return err
	}
	upsertOut, err := schemaFor[GroupOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "upsert_group",
		Title:        "创建或更新监控分组",
		Description:  "按名称幂等创建新监控分组，或更新已有分组的说明。",
		InputSchema:  upsertIn,
		OutputSchema: upsertOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           "创建或更新监控分组",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in UpsertGroupInput) (*sdkmcp.CallToolResult, GroupOutput, error) {
		g, err := s.engine.UpsertGroup(ctx, app.UpsertGroupRequest{Name: in.Name, Description: in.Description})
		if err != nil {
			return nil, GroupOutput{}, formatToolError("创建或更新分组", err)
		}
		return nil, toGroupOutput(g), nil
	})

	delIn, err := schemaFor[DeleteGroupInput]()
	if err != nil {
		return err
	}
	delOut, err := schemaFor[DeleteGroupOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "delete_group",
		Title:        "删除监控分组",
		Description:  "按名称删除监控分组。仅解除分组与账号的关联，会保留监控账号与已采集的历史帖子。",
		InputSchema:  delIn,
		OutputSchema: delOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           "删除监控分组",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in DeleteGroupInput) (*sdkmcp.CallToolResult, DeleteGroupOutput, error) {
		if err := s.engine.DeleteGroup(ctx, in.Name); err != nil {
			return nil, DeleteGroupOutput{}, formatToolError("删除分组", err)
		}
		return nil, DeleteGroupOutput{Deleted: true, Name: in.Name}, nil
	})

	return nil
}
