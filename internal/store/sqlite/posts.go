package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/store"
)

func savePost(ctx context.Context, tx *sql.Tx, p domain.Post, now time.Time, depth int) (bool, error) {
	if p.ID == "" || p.PublishedAt.IsZero() {
		return false, fmt.Errorf("帖子 ID 和发布时间不能为空: %w", domain.ErrInvalidArgument)
	}
	var quoted any
	if p.QuotedPost != nil && depth < 2 {
		if _, err := savePost(ctx, tx, *p.QuotedPost, now, depth+1); err != nil {
			return false, err
		}
		quoted = p.QuotedPost.ID
	}
	media, err := json.Marshal(p.Media)
	if err != nil {
		return false, err
	}
	raw := p.RawJSON
	if raw == "" {
		raw = "{}"
	}
	var reply any
	if p.ReplyToPostID != "" {
		reply = p.ReplyToPostID
	}
	var authorID, content string
	var complete bool
	err = tx.QueryRowContext(ctx, `SELECT author_id, content_complete, content FROM posts WHERE id=?`, p.ID).Scan(&authorID, &complete, &content)
	created := err == sql.ErrNoRows
	if err != nil && !created {
		return false, err
	}
	if authorID != "" && p.AuthorID != "" && authorID != p.AuthorID {
		return false, fmt.Errorf("帖子 %s 的作者 ID 冲突: %w", p.ID, domain.ErrInvalidArgument)
	}
	// 引用预览可能已有完整正文，但缺少本人时间线才提供的作者和关联。
	upgrade := !p.ContentIncomplete && (!complete || p.FullArticle && p.Content != "")
	replaceText := upgrade || !p.ContentIncomplete && domain.ImprovesPostLinks(content, p.Content)
	_, err = tx.ExecContext(ctx, `INSERT INTO posts(
		id,url,author_id,author_username,author_name,content,published_at,quoted_post_id,
		reply_to_post_id,media_json,raw_json,created_at,content_complete
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
		url=COALESCE(NULLIF(posts.url,''),excluded.url),
		author_id=COALESCE(NULLIF(posts.author_id,''),excluded.author_id),
		author_username=COALESCE(NULLIF(posts.author_username,''),excluded.author_username),
		author_name=COALESCE(NULLIF(posts.author_name,''),excluded.author_name),
		quoted_post_id=COALESCE(posts.quoted_post_id,excluded.quoted_post_id),
		reply_to_post_id=COALESCE(posts.reply_to_post_id,excluded.reply_to_post_id),
		content=CASE WHEN ? THEN excluded.content ELSE posts.content END,
		raw_json=CASE WHEN ? THEN excluded.raw_json ELSE posts.raw_json END,
		media_json=CASE WHEN (? OR COALESCE(posts.media_json,'null') IN ('null','[]'))
			AND excluded.media_json NOT IN ('null','[]') THEN excluded.media_json ELSE posts.media_json END,
		content_complete=MAX(posts.content_complete,excluded.content_complete)`,
		p.ID, p.URL, p.AuthorID, p.AuthorUsername, p.AuthorName, p.Content, p.PublishedAt.UTC().Unix(),
		quoted, reply, string(media), raw, now.UTC().Unix(), !p.ContentIncomplete, replaceText, replaceText, upgrade)
	return created, err
}

// SavePost 在单事务内保存帖子及其最多两层引用，不写入时间线事件。
func (s *DB) SavePost(ctx context.Context, p domain.Post, now time.Time) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	created, err := savePost(ctx, tx, p, now, 0)
	if err != nil {
		return false, fmt.Errorf("保存帖子: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return created, nil
}

// SaveTimelineRecord 在单事务内保存引用、帖子及其时间线事件。
func (s *DB) SaveTimelineRecord(ctx context.Context, p store.SaveRecordParams) (store.SaveRecordResult, error) {
	if !p.Type.Valid() {
		return store.SaveRecordResult{}, fmt.Errorf("事件类型无效: %w", domain.ErrInvalidArgument)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return store.SaveRecordResult{}, err
	}
	defer tx.Rollback()
	created, err := savePost(ctx, tx, p.Post, p.DiscoveredAt, 0)
	if err != nil {
		return store.SaveRecordResult{}, fmt.Errorf("保存帖子: %w", err)
	}
	r, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO timeline_events(account_id,post_id,event_type,discovered_at) VALUES(?,?,?,?)`, p.AccountID, p.Post.ID, p.Type, p.DiscoveredAt.UTC().Unix())
	if err != nil {
		return store.SaveRecordResult{}, fmt.Errorf("保存事件: %w", err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return store.SaveRecordResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return store.SaveRecordResult{}, err
	}
	return store.SaveRecordResult{PostCreated: created, EventCreated: n > 0}, nil
}

const postFields = `COALESCE(%s.id,''),COALESCE(%s.url,''),COALESCE(%s.author_id,''),COALESCE(%s.author_username,''),COALESCE(%s.author_name,''),COALESCE(%s.content,''),COALESCE(%s.published_at,0),COALESCE(%s.reply_to_post_id,''),COALESCE(%s.media_json,'null'),COALESCE(%s.raw_json,''),COALESCE(%s.content_complete,1)`

func fields(alias string) string {
	return fmt.Sprintf(postFields, alias, alias, alias, alias, alias, alias, alias, alias, alias, alias, alias)
}

type postScan struct {
	p        domain.Post
	ts       int64
	media    string
	complete int
}

func (p *postScan) dest() []any {
	return []any{&p.p.ID, &p.p.URL, &p.p.AuthorID, &p.p.AuthorUsername, &p.p.AuthorName, &p.p.Content, &p.ts, &p.p.ReplyToPostID, &p.media, &p.p.RawJSON, &p.complete}
}
func (p *postScan) finish() error {
	p.p.PublishedAt = time.Unix(p.ts, 0).UTC()
	p.p.ContentIncomplete = p.complete == 0
	return json.Unmarshal([]byte(p.media), &p.p.Media)
}
func finishPosts(p, q, r *postScan) (domain.Post, error) {
	if err := p.finish(); err != nil {
		return domain.Post{}, err
	}
	if q.p.ID != "" {
		if err := q.finish(); err != nil {
			return domain.Post{}, err
		}
		if r.p.ID != "" {
			if err := r.finish(); err != nil {
				return domain.Post{}, err
			}
			q.p.QuotedPost = &r.p
		}
		p.p.QuotedPost = &q.p
	}
	return p.p, nil
}

const postJoins = ` LEFT JOIN posts q ON q.id=p.quoted_post_id LEFT JOIN posts r ON r.id=q.quoted_post_id `

// GetPostWithContext 查询单个帖子和最多两层引用。
func (s *DB) GetPostWithContext(ctx context.Context, id string) (domain.Post, error) {
	var p, q, r postScan
	dest := append(append(p.dest(), q.dest()...), r.dest()...)
	err := s.db.QueryRowContext(ctx, `SELECT `+fields("p")+`,`+fields("q")+`,`+fields("r")+` FROM posts p `+postJoins+` WHERE p.id=?`, id).Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Post{}, fmt.Errorf("帖子 %q: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return domain.Post{}, fmt.Errorf("查询帖子: %w", err)
	}
	return finishPosts(&p, &q, &r)
}

// QueryTimeline 按事件过滤条件查询总数及带引用上下文的分页。
func (s *DB) QueryTimeline(ctx context.Context, f store.TimelineQueryFilter) ([]store.TimelineRow, int, error) {
	if f.Limit <= 0 || f.Offset < 0 || !f.TimeField.Valid() {
		return nil, 0, fmt.Errorf("查询时间字段、分页参数无效: %w", domain.ErrInvalidArgument)
	}
	where := ` WHERE 1=1`
	args := []any{}
	if f.Group != "" {
		where += ` AND EXISTS(SELECT 1 FROM group_accounts ga JOIN groups g ON g.id=ga.group_id WHERE ga.account_id=a.id AND g.name=?)`
		args = append(args, f.Group)
	}
	if f.Account != "" {
		where += ` AND (a.username=? OR a.platform_id=?)`
		key := strings.TrimPrefix(f.Account, "@")
		args = append(args, key, key)
	}
	if len(f.Types) > 0 {
		marks := []string{}
		for _, v := range f.Types {
			if !v.Valid() {
				return nil, 0, fmt.Errorf("事件类型 %q 无效: %w", v, domain.ErrInvalidArgument)
			}
			marks = append(marks, "?")
			args = append(args, string(v))
		}
		where += ` AND e.event_type IN (` + strings.Join(marks, ",") + ")"
	}
	col := "p.published_at"
	if f.TimeField == domain.Discovered {
		col = "e.discovered_at"
	}
	if f.From != nil {
		where += ` AND ` + col + `>=?`
		args = append(args, f.From.UTC().Unix())
	}
	if f.To != nil {
		where += ` AND ` + col + `<=?`
		args = append(args, f.To.UTC().Unix())
	}
	if f.Keyword != "" {
		where += ` AND instr(lower(p.content),lower(?))>0`
		args = append(args, f.Keyword)
	}
	base := ` FROM timeline_events e JOIN accounts a ON a.id=e.account_id JOIN posts p ON p.id=e.post_id `
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*)`+base+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计时间线: %w", err)
	}
	query := `SELECT e.id,e.event_type,e.discovered_at,a.id,COALESCE(a.platform_id,''),a.username,a.display_name,` + fields("p") + `,` + fields("q") + `,` + fields("r") + base + postJoins + where + ` ORDER BY ` + col + ` DESC,e.id DESC LIMIT ? OFFSET ?`
	args = append(args, f.Limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("查询时间线: %w", err)
	}
	defer rows.Close()
	out := []store.TimelineRow{}
	for rows.Next() {
		var item store.TimelineRow
		var ts int64
		var p, q, r postScan
		dest := []any{&item.Event.ID, &item.Event.Type, &ts, &item.Account.ID, &item.Account.PlatformID, &item.Account.Username, &item.Account.DisplayName}
		dest = append(dest, p.dest()...)
		dest = append(dest, q.dest()...)
		dest = append(dest, r.dest()...)
		if err = rows.Scan(dest...); err != nil {
			return nil, 0, err
		}
		item.Event.AccountID = item.Account.ID
		item.Event.PostID = p.p.ID
		item.Event.DiscoveredAt = time.Unix(ts, 0).UTC()
		item.Post, err = finishPosts(&p, &q, &r)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}
