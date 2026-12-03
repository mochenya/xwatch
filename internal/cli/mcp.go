package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func (r *runner) mcpCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "mcp",
		Short: "启动 MCP Server 供 AI Agent 调用",
		Long:  "以 Model Context Protocol 暴露 xwatch 全部监控与查询能力，支持本地 stdio 与远程无状态 Streamable HTTP 两种传输模式。日志始终输出到 stderr。",
	}

	stdio := &cobra.Command{
		Use:     "stdio",
		Short:   "以 stdio 模式启动本地 MCP Server",
		Long:    "通过 stdin/stdout 传输 JSON-RPC 供本地 Agent 客户端直连，所有运行日志输出到 stderr。",
		Example: "  xwatch mcp stdio",
		Args:    exact(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if r.mcpRunner == nil {
				return fmt.Errorf("MCP 运行器未配置")
			}
			return r.mcpRunner.RunStdio(cmd.Context(), r.engine, r.cfg, r.in, r.out, r.stderr)
		},
	}

	httpCmd := &cobra.Command{
		Use:   "http",
		Short: "以 Streamable HTTP 模式启动远程 MCP Server",
		Long:  "启动无状态 Streamable HTTP 服务（默认监听 127.0.0.1:8080，MCP 端点 /mcp，健康检查 GET /healthz）。支持固定 Bearer Token 鉴权与反代场景下的 Host/Origin 白名单防护；公网反代时请配合 --token、--trusted-proxy 与 --allowed-hosts 使用。",
		Example: "  xwatch mcp http --token <secret>\n" +
			"  xwatch mcp http --listen 127.0.0.1:8080 --token <secret> --trusted-proxy --allowed-hosts mcp.example.com",
		Args: exact(0),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if r.mcpRunner == nil {
				return fmt.Errorf("MCP 运行器未配置")
			}
			return r.mcpRunner.RunHTTP(cmd.Context(), r.engine, r.cfg, r.stderr)
		},
	}

	f := httpCmd.Flags()
	f.StringVar(&r.mcpListen, "listen", "", "监听地址 host:port（默认 127.0.0.1:8080，环境变量 XWATCH_MCP_LISTEN）")
	f.StringVar(&r.mcpPath, "path", "", "MCP HTTP 端点路径（默认 /mcp，不能为 /healthz，环境变量 XWATCH_MCP_PATH）")
	f.StringVar(&r.mcpToken, "token", "", "固定 Bearer Token（建议优先通过 XWATCH_MCP_TOKEN 或配置文件设置）")
	f.BoolVar(&r.mcpTrustedProxy, "trusted-proxy", false, "部署在 Nginx/Caddy 等可信反向代理之后时开启（须同时配置 --allowed-hosts，环境变量 XWATCH_MCP_TRUSTED_PROXY）")
	f.StringSliceVar(&r.mcpAllowedHosts, "allowed-hosts", nil, "允许访问的 Host 白名单，逗号分隔或重复传入（如 mcp.example.com，环境变量 XWATCH_MCP_ALLOWED_HOSTS）")
	f.StringSliceVar(&r.mcpAllowedOrigins, "allowed-origins", nil, "允许跨站访问的浏览器 Origin 白名单，如 https://app.example.com（环境变量 XWATCH_MCP_ALLOWED_ORIGINS）")
	f.BoolVar(&r.mcpAllowInsecureNoAuth, "allow-insecure-no-auth", false, "显式允许在非本机或反代模式下不启用 Token 鉴权（仅限受信内网调试）")

	c.AddCommand(stdio, httpCmd)
	return c
}
