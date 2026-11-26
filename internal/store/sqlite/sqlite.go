// Package sqlite 实现基于纯 Go SQLite 的存储适配器。
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// DB 持有单连接数据库，并发调用由 database/sql 串行化。
type DB struct{ db *sql.DB }

// Open 创建父目录、设置连接参数并执行尚未应用的迁移。
func Open(ctx context.Context, path string) (*DB, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, fmt.Errorf("创建数据库目录: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开数据库: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &DB{db: db}
	for _, q := range []string{"PRAGMA journal_mode=WAL", "PRAGMA foreign_keys=ON", "PRAGMA busy_timeout=5000", "PRAGMA synchronous=NORMAL"} {
		if _, err = db.ExecContext(ctx, q); err != nil {
			db.Close()
			return nil, fmt.Errorf("设置数据库参数: %w", err)
		}
	}
	if err = s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
func (s *DB) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return fmt.Errorf("创建迁移记录: %w", err)
	}
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("读取迁移文件: %w", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	for _, f := range files {
		n, _, ok := strings.Cut(f.Name(), "_")
		if !ok {
			return fmt.Errorf("迁移文件名无效: %s", f.Name())
		}
		version, err := strconv.Atoi(n)
		if err != nil {
			return fmt.Errorf("迁移版本无效: %w", err)
		}
		data, err := migrations.ReadFile("migrations/" + f.Name())
		if err != nil {
			return err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		var exists int
		err = tx.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations WHERE version=?", version).Scan(&exists)
		if err == nil && exists == 0 {
			_, err = tx.ExecContext(ctx, string(data))
			if err == nil {
				_, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations(version,applied_at) VALUES (?,?)", version, time.Now().UTC().Unix())
			}
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("执行迁移 %s: %w", f.Name(), err)
		}
		if err = tx.Commit(); err != nil {
			return fmt.Errorf("提交迁移: %w", err)
		}
	}
	return nil
}

// Close 释放数据库连接。
func (s *DB) Close() error { return s.db.Close() }
