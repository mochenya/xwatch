package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mochenya/xwatch/internal/selfupdate"
	"github.com/mochenya/xwatch/internal/version"
)

func (r *runner) updateCmd() *cobra.Command {
	var check bool
	c := &cobra.Command{
		Use:   "update",
		Short: "更新 xwatch 到最新正式版",
		Long: "从 GitHub Releases 查询最新正式版本，下载当前平台归档并用 checksums.txt 校验后原子替换当前可执行文件。\n" +
			"使用 --check 仅检查是否有新版本。不读取配置、不打开数据库；运行中的 MCP Server 需要重启后才会使用新版本。",
		Example: "  xwatch update\n  xwatch update --check",
		Args:    exact(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			updater := selfupdate.New(version.Current().Version)
			var (
				result selfupdate.Result
				err    error
			)
			if check {
				result, err = updater.Check(cmd.Context())
			} else {
				result, err = updater.Update(cmd.Context())
			}
			if err != nil {
				return fmt.Errorf("更新 xwatch: %w", err)
			}
			return r.write(result)
		},
	}
	c.Flags().BoolVar(&check, "check", false, "仅检查是否有新版本，不下载或替换二进制")
	return c
}
