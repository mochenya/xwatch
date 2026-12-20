package cli

import (
	"github.com/spf13/cobra"

	"github.com/mochenya/xwatch/internal/version"
)

func (r *runner) versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "输出当前构建的版本信息",
		Long:  "输出当前构建的版本、提交哈希与构建时间（JSON），不读取配置、不打开数据库。",
		Args:  exact(0),
		RunE: func(_ *cobra.Command, _ []string) error {
			return r.write(version.Current())
		},
	}
}
