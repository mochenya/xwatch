// Package cli 将命令行请求转换为应用服务调用。
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mochenya/xwatch/internal/app"
	"github.com/mochenya/xwatch/internal/config"
	"github.com/mochenya/xwatch/internal/domain"
)

// Factory 根据配置创建应用引擎及其清理函数。
type Factory func(context.Context, config.Config) (app.Engine, func() error, error)

// MCPRunner 启动不同传输模式的 MCP 服务，避免 cli 包直接耦合 MCP SDK 细节。
type MCPRunner interface {
	RunStdio(ctx context.Context, engine app.Engine, cfg config.Config, in io.Reader, out, stderr io.Writer) error
	RunHTTP(ctx context.Context, engine app.Engine, cfg config.Config, stderr io.Writer) error
}

var errPartial = errors.New("部分账号同步失败")
var errFailed = errors.New("所有账号同步失败")

type runner struct {
	configPath, db, level, format string
	compact                       bool
	mcpListen, mcpPath, mcpToken  string
	mcpTrustedProxy               bool
	mcpAllowedHosts               []string
	mcpAllowedOrigins             []string
	mcpAllowInsecureNoAuth        bool
	cfg                           config.Config
	engine                        app.Engine
	close                         func() error
	factory                       Factory
	mcpRunner                     MCPRunner
	out                           io.Writer
	stderr                        io.Writer
	in                            io.Reader
}

// Run 执行一次命令并将业务 JSON 与诊断信息写入独立输出流。
func Run(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer, factory Factory) int {
	return RunWithMCP(ctx, args, in, out, stderr, factory, nil)
}

// RunWithMCP 执行命令并注入可选的 MCP 服务运行器。
func RunWithMCP(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer, factory Factory, mcpRunner MCPRunner) int {
	r := &runner{factory: factory, mcpRunner: mcpRunner, out: out, stderr: stderr, in: in}
	root := r.root()
	root.SetArgs(args)
	root.SetIn(in)
	root.SetOut(out)
	root.SetErr(stderr)
	err := root.ExecuteContext(ctx)
	if r.close != nil {
		if e := r.close(); e != nil && err == nil {
			err = fmt.Errorf("关闭数据库: %w", e)
		}
	}
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, "错误:", err)
	switch {
	case errors.Is(err, errPartial):
		return 4
	case errors.Is(err, domain.ErrNotFound):
		return 3
	case errors.Is(err, domain.ErrInvalidArgument), errors.Is(err, config.ErrInvalidConfig), strings.HasPrefix(err.Error(), "unknown command "):
		return 2
	default:
		return 1
	}
}
func (r *runner) root() *cobra.Command {
	root := &cobra.Command{Use: "xwatch", Short: "采集和查询监控账号的帖子", Long: "管理监控账号与分组，单次同步时间线并查询本地帖子，或启动 MCP Server 供 AI Agent 调用。CLI 业务结果输出为 JSON。", SilenceUsage: true, SilenceErrors: true}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return fmt.Errorf("参数错误：%v；请查看 --help: %w", err, domain.ErrInvalidArgument)
	})
	f := root.PersistentFlags()
	f.StringVar(&r.configPath, "config", "", "配置文件路径（默认遵循 XDG_CONFIG_HOME）")
	f.StringVar(&r.db, "db", "", "SQLite 数据库路径（默认遵循 XDG_DATA_HOME）")
	f.StringVar(&r.level, "log-level", "", "日志级别：debug|info|warn|error（默认 info）")
	f.StringVar(&r.format, "log-format", "", "日志格式：text|json（默认 text）")
	f.BoolVar(&r.compact, "compact", false, "输出紧凑单行 JSON（默认缩进）")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		// version 与 update 不依赖本地配置和数据库，配置无效或数据库不可用时也应能执行。
		if cmd.CommandPath() == "xwatch version" || cmd.CommandPath() == "xwatch update" {
			return nil
		}
		var o config.Overrides
		flags := cmd.Flags()
		if flags.Changed("config") {
			o.ConfigPath = &r.configPath
		}
		if flags.Changed("db") {
			o.DB = &r.db
		}
		if flags.Changed("log-level") {
			o.LogLevel = &r.level
		}
		if flags.Changed("log-format") {
			o.LogFormat = &r.format
		}
		if flags.Changed("listen") {
			o.MCPListen = &r.mcpListen
		}
		if flags.Changed("path") {
			o.MCPPath = &r.mcpPath
		}
		if flags.Changed("token") {
			o.MCPToken = &r.mcpToken
		}
		if flags.Changed("trusted-proxy") {
			o.MCPTrustedProxy = &r.mcpTrustedProxy
		}
		if flags.Changed("allowed-hosts") {
			hosts := append([]string(nil), r.mcpAllowedHosts...)
			o.MCPAllowedHosts = &hosts
		}
		if flags.Changed("allowed-origins") {
			origins := append([]string(nil), r.mcpAllowedOrigins...)
			o.MCPAllowedOrigins = &origins
		}
		if flags.Changed("allow-insecure-no-auth") {
			o.MCPAllowInsecureNoAuth = &r.mcpAllowInsecureNoAuth
		}
		c, err := config.Load(o)
		if err != nil {
			return err
		}
		r.cfg = c
		if cmd.CommandPath() == "xwatch config show" {
			return nil
		}
		if cmd.CommandPath() == "xwatch mcp http" {
			// 在打开数据库前先检查 HTTP 安全前置条件，避免配置错误时提前初始化存储。
			if err := c.MCP.ValidateForHTTP(); err != nil {
				return err
			}
		}
		if r.factory == nil {
			return fmt.Errorf("应用引擎未配置")
		}
		r.engine, r.close, err = r.factory(cmd.Context(), c)
		return err
	}
	root.AddCommand(r.groupCmd(), r.accountCmd(), r.syncCmd(), r.postsCmd(), r.configCmd(), r.mcpCmd(), r.versionCmd(), r.updateCmd())
	return root
}
func (r *runner) write(v any) error {
	enc := json.NewEncoder(r.out)
	enc.SetEscapeHTML(false)
	if !r.compact {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("写入 JSON: %w", err)
	}
	return nil
}
func exact(n int) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) != n {
			return fmt.Errorf("需要 %d 个位置参数，请查看 --help: %w", n, domain.ErrInvalidArgument)
		}
		return nil
	}
}
