package mcp

import (
	"context"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mochenya/xwatch/internal/app"
)

func (s *service) registerAccountTools(srv *sdkmcp.Server) error {
	listIn, err := schemaFor[ListAccountsInput]()
	if err != nil {
		return err
	}
	listOut, err := schemaFor[ListAccountsOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "list_accounts",
		Title:        "列出监控账号",
		Description:  "查询已配置的 X 监控账号及其所属分组、启用状态和最近同步时间。默认仅返回启用中的账号，可按 group 过滤或开启 include_inactive。",
		InputSchema:  listIn,
		OutputSchema: listOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:         "列出监控账号",
			ReadOnlyHint:  true,
			OpenWorldHint: boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in ListAccountsInput) (*sdkmcp.CallToolResult, ListAccountsOutput, error) {
		accounts, err := s.engine.ListAccounts(ctx, app.ListAccountsRequest{
			Group:           in.Group,
			IncludeInactive: in.IncludeInactive,
		})
		if err != nil {
			return nil, ListAccountsOutput{}, formatToolError("列出监控账号", err)
		}
		out := ListAccountsOutput{Count: len(accounts), Accounts: make([]AccountOutput, 0, len(accounts))}
		for _, a := range accounts {
			out.Accounts = append(out.Accounts, toAccountOutput(a))
		}
		return nil, out, nil
	})

	upsertIn, err := schemaFor[UpsertAccountInput]()
	if err != nil {
		return err
	}
	upsertOut, err := schemaFor[AccountOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "upsert_account",
		Title:        "添加或更新监控账号",
		Description:  "添加新的 X 监控账号或更新已有账号的启用状态与分组关联（追加分组关系，不存在的分组会自动创建）。用户名自动去除前导 @，默认 active=true。",
		InputSchema:  upsertIn,
		OutputSchema: upsertOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           "添加或更新监控账号",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in UpsertAccountInput) (*sdkmcp.CallToolResult, AccountOutput, error) {
		active := true
		if in.Active != nil {
			active = *in.Active
		}
		a, err := s.engine.UpsertAccount(ctx, app.UpsertAccountRequest{
			Username: in.Username,
			Groups:   in.Groups,
			Active:   active,
		})
		if err != nil {
			return nil, AccountOutput{}, formatToolError("添加或更新监控账号", err)
		}
		return nil, toAccountOutput(a), nil
	})

	delIn, err := schemaFor[DeleteAccountInput]()
	if err != nil {
		return err
	}
	delOut, err := schemaFor[DeleteAccountOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "delete_account",
		Title:        "移除监控账号",
		Description:  "按用户名或 platform_id 移除监控账号。会删除该账号的时间线事件记录，但保留帖子正文数据。",
		InputSchema:  delIn,
		OutputSchema: delOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           "移除监控账号",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in DeleteAccountInput) (*sdkmcp.CallToolResult, DeleteAccountOutput, error) {
		if err := s.engine.DeleteAccount(ctx, in.Account); err != nil {
			return nil, DeleteAccountOutput{}, formatToolError("移除监控账号", err)
		}
		return nil, DeleteAccountOutput{Deleted: true, Account: in.Account}, nil
	})

	importIn, err := schemaFor[ImportAccountsInput]()
	if err != nil {
		return err
	}
	importOut, err := schemaFor[ImportAccountsOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "import_accounts",
		Title:        "批量导入监控名单",
		Description:  "幂等批量导入分组与监控账号配置。先创建或更新分组，再逐个处理账号（已有账号更新启用状态并追加分组）；格式与 export_accounts 输出一致。",
		InputSchema:  importIn,
		OutputSchema: importOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:           "批量导入监控名单",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, in ImportAccountsInput) (*sdkmcp.CallToolResult, ImportAccountsOutput, error) {
		dto := app.AccountsImportDTO{
			Groups:   make([]app.ImportGroup, 0, len(in.Groups)),
			Accounts: make([]app.ImportAccount, 0, len(in.Accounts)),
		}
		for _, g := range in.Groups {
			dto.Groups = append(dto.Groups, app.ImportGroup{Name: g.Name, Description: g.Description})
		}
		for _, a := range in.Accounts {
			active := true
			if a.Active != nil {
				active = *a.Active
			}
			dto.Accounts = append(dto.Accounts, app.ImportAccount{Username: a.Username, PlatformID: a.PlatformID, Groups: a.Groups, Active: active})
		}
		res, err := s.engine.ImportAccounts(ctx, dto)
		if err != nil {
			return nil, ImportAccountsOutput{}, formatToolError("批量导入监控名单", err)
		}
		return nil, ImportAccountsOutput{Groups: res.Groups, Accounts: res.Accounts}, nil
	})

	exportIn, err := schemaFor[ExportAccountsInput]()
	if err != nil {
		return err
	}
	exportOut, err := schemaFor[ExportAccountsOutput]()
	if err != nil {
		return err
	}
	sdkmcp.AddTool(srv, &sdkmcp.Tool{
		Name:         "export_accounts",
		Title:        "导出监控名单",
		Description:  "导出当前全部分组与监控账号配置（含停用账号），返回结构可直接传给 import_accounts 备份或迁移。",
		InputSchema:  exportIn,
		OutputSchema: exportOut,
		Annotations: &sdkmcp.ToolAnnotations{
			Title:         "导出监控名单",
			ReadOnlyHint:  true,
			OpenWorldHint: boolPtr(false),
		},
	}, func(ctx context.Context, _ *sdkmcp.CallToolRequest, _ ExportAccountsInput) (*sdkmcp.CallToolResult, ExportAccountsOutput, error) {
		res, err := s.engine.ExportAccounts(ctx)
		if err != nil {
			return nil, ExportAccountsOutput{}, formatToolError("导出监控名单", err)
		}
		out := ExportAccountsOutput{
			Groups:   make([]ExportGroupOutput, 0, len(res.Groups)),
			Accounts: make([]ExportAccountOutput, 0, len(res.Accounts)),
		}
		for _, g := range res.Groups {
			out.Groups = append(out.Groups, ExportGroupOutput{Name: g.Name, Description: g.Description})
		}
		for _, a := range res.Accounts {
			groups := a.Groups
			if groups == nil {
				groups = []string{}
			}
			out.Accounts = append(out.Accounts, ExportAccountOutput{Username: a.Username, PlatformID: a.PlatformID, Groups: groups, Active: a.Active})
		}
		return nil, out, nil
	})

	return nil
}
