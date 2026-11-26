package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/domain"
)

func stripMedia(p *app.PostDTO) {
	p.Media = nil
	if p.QuotedPost != nil {
		stripMedia(p.QuotedPost)
	}
}
func (r *runner) postsCmd() *cobra.Command {
	c := &cobra.Command{Use: "posts", Short: "查询已采集的帖子", Long: "无状态查询时间线事件，或按帖子 ID 获取引用上下文，结果输出为 JSON。"}
	var group, account, typ, field, from, to, keyword string
	var noMedia bool
	var limit, offset int
	list := &cobra.Command{Use: "list", Short: "查询时间线事件", Long: "按账号、分组、类型和时间过滤；默认按发布时间倒序，返回总数、当前页及引用上下文。", Example: "  xwatch posts list --group ai --from 7d\n  xwatch posts list --type quote,repost --time-field discovered --limit 20", Args: exact(0), RunE: func(cmd *cobra.Command, _ []string) error {
		if cmd.Flags().Changed("limit") && limit < 1 {
			return fmt.Errorf("--limit 必须为 1 至 200: %w", domain.ErrInvalidArgument)
		}
		now := time.Now().UTC()
		start, err := parseTime(from, false, now)
		if err != nil {
			return fmt.Errorf("--from: %w", err)
		}
		end, err := parseTime(to, true, now)
		if err != nil {
			return fmt.Errorf("--to: %w", err)
		}
		types := []domain.EventType{}
		if typ != "" {
			for _, s := range strings.Split(typ, ",") {
				types = append(types, domain.EventType(strings.TrimSpace(s)))
			}
		}
		include := !noMedia
		v, err := r.engine.QueryTimeline(cmd.Context(), app.QueryTimelineRequest{Group: group, Account: account, EventTypes: types, TimeField: domain.TimeField(field), From: start, To: end, Keyword: keyword, IncludeMedia: &include, Limit: limit, Offset: offset})
		if err != nil {
			return err
		}
		return r.write(v)
	}}
	f := list.Flags()
	f.StringVar(&group, "group", "", "按分组过滤")
	f.StringVar(&account, "account", "", "按用户名或平台 ID 过滤")
	f.StringVar(&typ, "type", "", "事件类型：original,quote,repost,reply，可用逗号组合")
	f.StringVar(&field, "time-field", "published", "时间字段：published|discovered（默认 published）")
	f.StringVar(&from, "from", "", "起始时间：RFC3339、YYYY-MM-DD、24h 或 7d")
	f.StringVar(&to, "to", "", "结束时间：RFC3339、YYYY-MM-DD、24h 或 7d")
	f.StringVar(&keyword, "keyword", "", "按正文包含的文本过滤")
	f.BoolVar(&noMedia, "no-media", false, "不返回媒体链接（默认包含）")
	f.IntVar(&limit, "limit", 50, "每页条数：1–200（默认 50）")
	f.IntVar(&offset, "offset", 0, "跳过的事件数（默认 0）")
	var getNoMedia bool
	get := &cobra.Command{Use: "get <post-id>", Short: "按 ID 获取单条帖子", Long: "按帖子 ID 获取正文及最多两层引用上下文，结果输出为 JSON。", Args: exact(1), RunE: func(cmd *cobra.Command, args []string) error {
		v, err := r.engine.GetPost(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if getNoMedia {
			stripMedia(&v)
		}
		return r.write(v)
	}}
	get.Flags().BoolVar(&getNoMedia, "no-media", false, "不返回媒体链接（默认包含）")
	c.AddCommand(list, get)
	return c
}
