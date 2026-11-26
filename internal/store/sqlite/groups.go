package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
)

// UpsertGroup 创建分组或更新其描述。
func (s *DB) UpsertGroup(ctx context.Context, name, description string, now time.Time) (domain.Group, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.Group{}, fmt.Errorf("分组名不能为空: %w", domain.ErrInvalidArgument)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO groups(name,description,created_at) VALUES (?,?,?) ON CONFLICT(name) DO UPDATE SET description=excluded.description`, name, description, now.UTC().Unix())
	if err != nil {
		return domain.Group{}, fmt.Errorf("保存分组: %w", err)
	}
	var g domain.Group
	var created int64
	err = s.db.QueryRowContext(ctx, `SELECT g.id,g.name,g.description,g.created_at,count(ga.account_id) FROM groups g LEFT JOIN group_accounts ga ON ga.group_id=g.id WHERE g.name=? GROUP BY g.id`, name).Scan(&g.ID, &g.Name, &g.Description, &created, &g.AccountCount)
	g.CreatedAt = time.Unix(created, 0).UTC()
	return g, err
}

// ListGroups 返回所有分组及其账号数。
func (s *DB) ListGroups(ctx context.Context) ([]domain.Group, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.id,g.name,g.description,g.created_at,count(ga.account_id) FROM groups g LEFT JOIN group_accounts ga ON ga.group_id=g.id GROUP BY g.id ORDER BY g.name`)
	if err != nil {
		return nil, fmt.Errorf("查询分组: %w", err)
	}
	defer rows.Close()
	out := []domain.Group{}
	for rows.Next() {
		var g domain.Group
		var ts int64
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &ts, &g.AccountCount); err != nil {
			return nil, err
		}
		g.CreatedAt = time.Unix(ts, 0).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}

// DeleteGroup 删除分组但保留账号和帖子。
func (s *DB) DeleteGroup(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM groups WHERE name=?`, name)
	if err != nil {
		return fmt.Errorf("删除分组: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("分组 %q: %w", name, domain.ErrNotFound)
	}
	return nil
}
