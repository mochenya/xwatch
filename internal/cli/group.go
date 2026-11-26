package cli

import (
	"github.com/spf13/cobra"

	"github.com/mochenya/xwatch/internal/app"
)

func (r *runner) groupCmd() *cobra.Command {
	c := &cobra.Command{Use: "group", Short: "管理监控分组", Long: "创建、列出或删除监控分组；结果输出为 JSON。"}
	var desc string
	add := &cobra.Command{Use: "add <name>", Short: "创建或更新分组", Long: "创建分组或更新已有分组的描述，结果输出为 JSON。", Args: exact(1), RunE: func(cmd *cobra.Command, args []string) error {
		v, err := r.engine.UpsertGroup(cmd.Context(), app.UpsertGroupRequest{Name: args[0], Description: desc})
		if err != nil {
			return err
		}
		return r.write(v)
	}}
	add.Flags().StringVar(&desc, "desc", "", "分组描述（默认空）")
	list := &cobra.Command{Use: "list", Short: "列出所有分组", Long: "列出所有分组及账号数，结果输出为 JSON。", Args: exact(0), RunE: func(cmd *cobra.Command, _ []string) error {
		v, err := r.engine.ListGroups(cmd.Context())
		if err != nil {
			return err
		}
		return r.write(v)
	}}
	rm := &cobra.Command{Use: "rm <name>", Short: "删除指定分组", Long: "删除分组及其关系，保留账号和帖子，结果输出为 JSON。", Args: exact(1), RunE: func(cmd *cobra.Command, args []string) error {
		if err := r.engine.DeleteGroup(cmd.Context(), args[0]); err != nil {
			return err
		}
		return r.write(map[string]string{"deleted": args[0]})
	}}
	c.AddCommand(add, list, rm)
	return c
}
