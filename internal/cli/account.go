package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/domain"
)

func (r *runner) accountCmd() *cobra.Command {
	c := &cobra.Command{Use: "account", Short: "管理监控账号", Long: "维护监控账号及分组关系，支持 JSON 导入导出。"}
	var groups []string
	var inactive bool
	add := &cobra.Command{Use: "add <username>", Short: "添加或更新监控账号", Long: "按用户名添加或更新账号，可追加已有分组；用户名允许以 @ 开头，结果输出为 JSON。", Example: "  xwatch account add example --group ai,dev\n  xwatch account add example --inactive", Args: exact(1), RunE: func(cmd *cobra.Command, args []string) error {
		v, err := r.engine.UpsertAccount(cmd.Context(), app.UpsertAccountRequest{Username: args[0], Groups: groups, Active: !inactive})
		if err != nil {
			return err
		}
		return r.write(v)
	}}
	add.Flags().StringSliceVar(&groups, "group", nil, "已有分组名称，多个名称用逗号分隔")
	add.Flags().BoolVar(&inactive, "inactive", false, "将账号设为停用（默认启用）")
	var group string
	var all bool
	list := &cobra.Command{Use: "list", Short: "列出监控账号", Long: "默认仅列出启用的账号；使用 --all 包含停用账号，结果输出为 JSON。", Args: exact(0), RunE: func(cmd *cobra.Command, _ []string) error {
		v, err := r.engine.ListAccounts(cmd.Context(), app.ListAccountsRequest{Group: group, IncludeInactive: all})
		if err != nil {
			return err
		}
		return r.write(v)
	}}
	list.Flags().StringVar(&group, "group", "", "按已有分组过滤")
	list.Flags().BoolVar(&all, "all", false, "包含停用账号")
	rm := &cobra.Command{Use: "rm <username|platform_id>", Short: "移除监控账号", Long: "移除账号及其时间线事件，保留规范帖子，结果输出为 JSON。", Args: exact(1), RunE: func(cmd *cobra.Command, args []string) error {
		if err := r.engine.DeleteAccount(cmd.Context(), args[0]); err != nil {
			return err
		}
		return r.write(map[string]string{"deleted": args[0]})
	}}
	imp := &cobra.Command{Use: "import <file|->", Short: "从 JSON 导入监控名单", Long: "从文件或标准输入读取分组和账号，按名称幂等新增或更新；已处理的数据会保留，结果输出为 JSON。", Example: "  xwatch account import accounts.json\n  cat accounts.json | xwatch account import -", Args: exact(1), RunE: func(cmd *cobra.Command, args []string) error {
		var input io.Reader = r.in
		if args[0] != "-" {
			f, err := os.Open(args[0])
			if err != nil {
				return fmt.Errorf("打开导入文件: %w", err)
			}
			defer f.Close()
			input = f
		}
		dec := json.NewDecoder(input)
		dec.DisallowUnknownFields()
		var data app.AccountsImportDTO
		if err := dec.Decode(&data); err != nil {
			return fmt.Errorf("导入 JSON 格式无效：%v: %w", err, domain.ErrInvalidArgument)
		}
		var extra any
		if err := dec.Decode(&extra); err != io.EOF {
			return fmt.Errorf("导入文件必须只包含一个 JSON 对象: %w", domain.ErrInvalidArgument)
		}
		v, err := r.engine.ImportAccounts(cmd.Context(), data)
		if err != nil {
			return err
		}
		return r.write(v)
	}}
	exp := &cobra.Command{Use: "export", Short: "导出监控名单", Long: "导出全部分组和账号，包含停用账号；结果为可重新导入的 JSON。", Args: exact(0), RunE: func(cmd *cobra.Command, _ []string) error {
		v, err := r.engine.ExportAccounts(cmd.Context())
		if err != nil {
			return err
		}
		return r.write(v)
	}}
	c.AddCommand(add, list, rm, imp, exp)
	return c
}
