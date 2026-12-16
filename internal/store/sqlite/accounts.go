package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/store"
)

var platformIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,31}$`)

// UpsertAccount 创建或更新账号，并追加已有分组关系。
func (s *DB) UpsertAccount(ctx context.Context, p store.UpsertAccountParams) (domain.Account, error) {
	name, err := domain.NormalizeUsername(p.Username)
	if err != nil {
		return domain.Account{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Account{}, err
	}
	defer tx.Rollback()
	if p.PlatformID != "" {
		if !platformIDPattern.MatchString(p.PlatformID) {
			return domain.Account{}, fmt.Errorf("平台账号 ID 格式无效: %w", domain.ErrInvalidArgument)
		}
		// 迁移名单不能覆盖已有绑定，也不能把旧账号的事件转给同名的新用户。
		var conflict bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM accounts WHERE
 (username=? AND platform_id IS NOT NULL AND platform_id<>?) OR
 (platform_id=? AND username<>?))`, name, p.PlatformID, p.PlatformID, name).Scan(&conflict)
		if err != nil {
			return domain.Account{}, err
		}
		if conflict {
			return domain.Account{}, fmt.Errorf("账号 @%s 与已有平台 ID 绑定冲突: %w", name, domain.ErrInvalidArgument)
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO accounts(username,platform_id,active,created_at,updated_at)
 VALUES(?,NULLIF(?,''),?,?,?) ON CONFLICT(username) DO UPDATE SET
 platform_id=COALESCE(accounts.platform_id,excluded.platform_id),
 active=excluded.active,updated_at=excluded.updated_at`, name, p.PlatformID, p.Active, p.Now.UTC().Unix(), p.Now.UTC().Unix())
	if err != nil {
		return domain.Account{}, fmt.Errorf("保存账号: %w", err)
	}
	var id int64
	if err = tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE username=?`, name).Scan(&id); err != nil {
		return domain.Account{}, err
	}
	for _, group := range p.Groups {
		group = strings.TrimSpace(group)
		var gid int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM groups WHERE name=?`, group).Scan(&gid)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Account{}, fmt.Errorf("分组 %q 不存在，请先创建: %w", group, domain.ErrNotFound)
		}
		if err != nil {
			return domain.Account{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO group_accounts(group_id,account_id,created_at) VALUES(?,?,?)`, gid, id, p.Now.UTC().Unix()); err != nil {
			return domain.Account{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return domain.Account{}, fmt.Errorf("提交账号: %w", err)
	}
	return s.GetAccount(ctx, name)
}
func scanAccount(scan func(...any) error) (domain.Account, error) {
	var a domain.Account
	var created, updated int64
	var last sql.NullInt64
	err := scan(&a.ID, &a.PlatformID, &a.Username, &a.DisplayName, &a.Active, &last, &created, &updated)
	if err != nil {
		return a, err
	}
	a.CreatedAt = time.Unix(created, 0).UTC()
	a.UpdatedAt = time.Unix(updated, 0).UTC()
	if last.Valid {
		t := time.Unix(last.Int64, 0).UTC()
		a.LastSyncedAt = &t
	}
	a.Groups = []string{}
	return a, nil
}

const accountColumns = `a.id,COALESCE(a.platform_id,''),a.username,a.display_name,a.active,a.last_synced_at,a.created_at,a.updated_at`

func (s *DB) accountGroups(ctx context.Context, a *domain.Account) error {
	rows, err := s.db.QueryContext(ctx, `SELECT g.name FROM groups g JOIN group_accounts ga ON ga.group_id=g.id WHERE ga.account_id=? ORDER BY g.name`, a.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		a.Groups = append(a.Groups, name)
	}
	return rows.Err()
}

// GetAccount 通过用户名或平台 ID 查找账号。
func (s *DB) GetAccount(ctx context.Context, key string) (domain.Account, error) {
	key = strings.TrimPrefix(strings.TrimSpace(key), "@")
	a, err := scanAccount(s.db.QueryRowContext(ctx, `SELECT `+accountColumns+` FROM accounts a WHERE a.username=? OR a.platform_id=?`, key, key).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return a, fmt.Errorf("账号 %q: %w", key, domain.ErrNotFound)
	}
	if err != nil {
		return a, fmt.Errorf("查询账号: %w", err)
	}
	if err = s.accountGroups(ctx, &a); err != nil {
		return a, err
	}
	return a, nil
}

// ListAccounts 按分组及启用状态列出账号。
func (s *DB) ListAccounts(ctx context.Context, f store.AccountListFilter) ([]domain.Account, error) {
	q := `SELECT ` + accountColumns + ` FROM accounts a WHERE 1=1`
	args := []any{}
	if !f.IncludeInactive {
		q += ` AND a.active=1`
	}
	if f.Group != "" {
		q += ` AND EXISTS(SELECT 1 FROM group_accounts ga JOIN groups g ON g.id=ga.group_id WHERE ga.account_id=a.id AND g.name=?)`
		args = append(args, f.Group)
	}
	q += ` ORDER BY a.username`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	out := []domain.Account{}
	for rows.Next() {
		a, e := scanAccount(rows.Scan)
		if e != nil {
			rows.Close()
			return nil, e
		}
		out = append(out, a)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err = s.accountGroups(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// DeleteAccount 删除账号及其时间线事件，保留规范帖子。
func (s *DB) DeleteAccount(ctx context.Context, key string) error {
	key = strings.TrimPrefix(strings.TrimSpace(key), "@")
	r, err := s.db.ExecContext(ctx, `DELETE FROM accounts WHERE username=? OR platform_id=?`, key, key)
	if err != nil {
		return fmt.Errorf("删除账号: %w", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("账号 %q: %w", key, domain.ErrNotFound)
	}
	return nil
}

// UpdateAccountIdentity 保存平台稳定标识和最近同步的账号资料。
func (s *DB) UpdateAccountIdentity(ctx context.Context, id int64, platformID, username, displayName string, syncedAt time.Time) error {
	name, err := domain.NormalizeUsername(username)
	if err != nil {
		return err
	}
	if platformID == "" {
		return fmt.Errorf("平台账号 ID 不能为空: %w", domain.ErrInvalidArgument)
	}
	r, err := s.db.ExecContext(ctx, `UPDATE accounts SET platform_id=?,username=?,display_name=?,last_synced_at=?,updated_at=? WHERE id=?`, platformID, name, displayName, syncedAt.UTC().Unix(), syncedAt.UTC().Unix(), id)
	if err != nil {
		return fmt.Errorf("更新账号身份: %w", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("账号 ID %d: %w", id, domain.ErrNotFound)
	}
	return nil
}

// HasTimelineHistory 判断账号是否已有时间线基线。
func (s *DB) HasTimelineHistory(ctx context.Context, id int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM timeline_events WHERE account_id=?)`, id).Scan(&exists)
	return exists, err
}
