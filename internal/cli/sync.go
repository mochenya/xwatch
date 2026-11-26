package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/domain"
)

func (r *runner) syncCmd() *cobra.Command {
	var account, group string
	var pages int
	var noHydrate bool
	c := &cobra.Command{Use: "sync", Short: "同步监控账号的最新帖子", Long: "同步单个账号、指定分组或全部启用账号；--account 与 --group 互斥。首次默认一页，增量默认最多五页；结果输出为 JSON，部分失败退出码为 4。", Example: "  xwatch sync --account example\n  xwatch sync --group ai --max-pages 3", Args: exact(0), RunE: func(cmd *cobra.Command, _ []string) error {
		if account != "" && group != "" {
			return fmt.Errorf("--account 与 --group 不能同时指定: %w", domain.ErrInvalidArgument)
		}
		req := app.SyncRequest{Account: account, Group: group, MaxPages: pages}
		if cmd.Flags().Changed("no-hydrate-articles") {
			v := !noHydrate
			req.HydrateArticles = &v
		}
		v, err := r.engine.Sync(cmd.Context(), req)
		if err != nil {
			return err
		}
		if err = r.write(v); err != nil {
			return err
		}
		if v.Status == "partial" {
			return fmt.Errorf("%w，请检查结果中的账号错误", errPartial)
		}
		if v.Status == "failed" {
			return fmt.Errorf("%w，请检查结果中的账号错误", errFailed)
		}
		return nil
	}}
	c.Flags().StringVar(&account, "account", "", "按用户名或平台 ID 同步，与 --group 互斥")
	c.Flags().StringVar(&group, "group", "", "同步指定分组的启用账号，与 --account 互斥")
	c.Flags().IntVar(&pages, "max-pages", 0, "每账号最大页数；0 按首次一页、增量配置值执行")
	c.Flags().BoolVar(&noHydrate, "no-hydrate-articles", false, "跳过文章正文补全（默认补全）")
	return c
}
