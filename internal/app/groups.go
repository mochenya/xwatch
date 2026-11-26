package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/mochenya/xwatch/internal/domain"
)

func (e *engine) UpsertGroup(ctx context.Context, r UpsertGroupRequest) (GroupDTO, error) {
	return e.store.UpsertGroup(ctx, r.Name, r.Description, e.opts.Now().UTC())
}
func (e *engine) ListGroups(ctx context.Context) ([]GroupDTO, error) { return e.store.ListGroups(ctx) }
func (e *engine) DeleteGroup(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("分组名不能为空: %w", domain.ErrInvalidArgument)
	}
	return e.store.DeleteGroup(ctx, name)
}
func (e *engine) requireGroup(ctx context.Context, name string) error {
	groups, err := e.store.ListGroups(ctx)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if strings.EqualFold(g.Name, name) {
			return nil
		}
	}
	return fmt.Errorf("分组 %q 不存在，请先创建: %w", name, domain.ErrNotFound)
}
