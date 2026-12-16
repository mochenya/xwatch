package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/store"
)

func (e *engine) UpsertAccount(ctx context.Context, r UpsertAccountRequest) (AccountDTO, error) {
	return e.store.UpsertAccount(ctx, store.UpsertAccountParams{Username: r.Username, Groups: r.Groups, Active: r.Active, Now: e.opts.Now().UTC()})
}
func (e *engine) ListAccounts(ctx context.Context, r ListAccountsRequest) ([]AccountDTO, error) {
	if r.Group != "" {
		if err := e.requireGroup(ctx, r.Group); err != nil {
			return nil, err
		}
	}
	return e.store.ListAccounts(ctx, store.AccountListFilter{Group: r.Group, IncludeInactive: r.IncludeInactive})
}
func (e *engine) DeleteAccount(ctx context.Context, key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("账号标识不能为空: %w", domain.ErrInvalidArgument)
	}
	return e.store.DeleteAccount(ctx, key)
}
func (e *engine) ImportAccounts(ctx context.Context, r AccountsImportDTO) (ImportAccountsResult, error) {
	result := ImportAccountsResult{}
	for _, g := range r.Groups {
		if _, err := e.UpsertGroup(ctx, UpsertGroupRequest{Name: g.Name, Description: g.Description}); err != nil {
			return result, fmt.Errorf("导入分组 %q: %w", g.Name, err)
		}
		result.Groups++
	}
	for _, a := range r.Accounts {
		if _, err := e.store.UpsertAccount(ctx, store.UpsertAccountParams{Username: a.Username, PlatformID: a.PlatformID, Now: e.opts.Now().UTC(), Groups: a.Groups, Active: a.Active}); err != nil {
			return result, fmt.Errorf("导入账号 %q（已处理 %d 个账号）: %w", a.Username, result.Accounts, err)
		}
		result.Accounts++
	}
	return result, nil
}
func (e *engine) ExportAccounts(ctx context.Context) (AccountsImportDTO, error) {
	out := AccountsImportDTO{Groups: []ImportGroup{}, Accounts: []ImportAccount{}}
	groups, err := e.store.ListGroups(ctx)
	if err != nil {
		return out, err
	}
	accounts, err := e.store.ListAccounts(ctx, store.AccountListFilter{IncludeInactive: true})
	if err != nil {
		return out, err
	}
	for _, g := range groups {
		out.Groups = append(out.Groups, ImportGroup{Name: g.Name, Description: g.Description})
	}
	for _, a := range accounts {
		out.Accounts = append(out.Accounts, ImportAccount{Username: a.Username, PlatformID: a.PlatformID, Groups: a.Groups, Active: a.Active})
	}
	return out, nil
}
