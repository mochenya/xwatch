package cli

import "github.com/spf13/cobra"

func (r *runner) configCmd() *cobra.Command {
	c := &cobra.Command{Use: "config", Short: "查看运行配置", Long: "查看默认值、配置文件、环境变量和命令行合并后的配置。"}
	c.AddCommand(&cobra.Command{Use: "show", Short: "输出最终生效配置", Long: "输出合并后的配置为 JSON，不打开数据库；敏感 Token 字段自动脱敏。", Args: exact(0), RunE: func(_ *cobra.Command, _ []string) error { return r.write(r.cfg.Redacted()) }})
	return c
}
