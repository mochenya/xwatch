# MCP 适配器契约与规范

`internal/mcp` 是基于官方 Go SDK（`github.com/modelcontextprotocol/go-sdk`）实现的 Model Context Protocol 适配器，仅依赖 `internal/app`、`internal/domain` 与 `internal/config`，支持 `stdio` 与无状态 `Streamable HTTP` 两种传输模式。

## 传输模式与协议兼容性

- **本地 `stdio`（`xwatch mcp stdio`）**：通过 `stdin/stdout` 传输 JSON-RPC；所有 `log/slog` 运行日志严格写 `stderr`。
- **远程 `Streamable HTTP`（`xwatch mcp http`）**：
  - 启用 `Stateless: true`，原生支持 `2026-07-28` 无状态协议（单 `POST` 端点、`server/discover`、`Mcp-Method`/`Mcp-Name` 路由头）并向下兼容 `2025-11-25` / `2025-06-18` / `2025-03-26` 客户端。
  - 默认启用 `JSONResponse: false` 与 `PropagateRequestCancellation: true`：同步工具在客户端携带 `progressToken` 时可通过当次 POST 的 SSE 流逐账号推送进度，客户端断连时自动取消后端同步上下文。
  - 内置无鉴权探活路由 `GET /healthz`（返回 `{"status":"ok"}`）。

## 安全与公网反代约束

- **默认绑定本机**：`mcp.listen` 默认 `127.0.0.1:8080`，`mcp.path` 默认 `/mcp`（禁止与 `/healthz` 冲突）。
- **固定 Bearer Token 鉴权**：通过 `Authorization: Bearer <token>` 校验（常量时间比较）；非本机监听或开启 `trusted_proxy` 时强制要求配置 `mcp.token`（`XWATCH_MCP_TOKEN`），除非显式开启 `allow_insecure_no_auth`。
- **反代 Host / Origin 防护**：
  - 本地直连依赖 SDK 内置 loopback DNS Rebinding 保护。
  - 经 Nginx/Caddy 等反代转发外部域名时，必须同时开启 `trusted_proxy = true` 与精确的 `allowed_hosts` 白名单；浏览器跨站调试可额外配置 `allowed_origins` 白名单（默认由标准库 `http.CrossOriginProtection` 拦截非法跨站请求）。
  - Nginx 反代 `/mcp` 时应关闭代理缓冲（`proxy_buffering off;`）以保证 SSE 进度流及时到达。
- **密钥脱敏**：`xwatch config show` 自动将非空 `mcp.token` 替换为 `[REDACTED]`；HTTP 访问日志禁止记录 `Authorization` 头。

## 暴露的 13 个 Tools 契约

全部工具均通过泛型 `mcp.AddTool` 自动声明完整的 `InputSchema`（含枚举与数值范围）与 `OutputSchema`（同时返回 `StructuredContent` 与文本 JSON），并标注 `ToolAnnotations`；业务失败返回 `CallToolResult{IsError: true}` 与可操作的中文修正提示。

| 分类 | 工具名 | 说明 |
| --- | --- | --- |
| 分组管理 | `list_groups` / `upsert_group` / `delete_group` | 查询、幂等创建更新及删除分组 |
| 账号管理 | `list_accounts` / `upsert_account` / `delete_account` / `import_accounts` / `export_accounts` | 查询、维护、批量导入导出监控名单并保留可选的 `platform_id`（`upsert_account` 默认 `active=true`） |
| 同步与高频复合 | `sync_timeline` | 单次增量同步全部/分组/单账号（返回统计摘要） |
| | `sync_and_query_timeline` | 高频一键同步并查询最新动态；默认 `from="24h"`，支持 `only_new=true` 仅返本次新发现事件；部分账号失败时仍返回其余成功动态与失败明细 |
| 内容查询与直拉 | `query_timeline` | 无状态查询本地时间线；默认 `limit=20`、`include_media=false`、`max_content_chars=1500`，返回 `has_more`、`next_offset`、`server_time` |
| | `get_post` / `fetch_post` | 本地读取或上游直拉单条帖子完整正文及最多两层引用（不做正文截断） |

## 同步防重入与上下文保护

- **并发防重入**：进程内同一时刻仅允许一个同步任务（覆盖 `sync_timeline` 与 `sync_and_query_timeline`）；并发触发时立即拒绝并返回提示，引导调用方稍后重试或改调 `query_timeline`。
- **长文截断**：列表查询单帖正文超过 `max_content_chars`（默认 `1500` 字符）时按 UTF-8 字符边界安全截断，并标注 `content_truncated: true` 与 `content_length`；传入 `max_content_chars: 0` 或调用 `get_post` 可读取全文。
- **无环引用 Schema**：输出帖子采用最多两层非循环结构体（`PostOutput -> QuotedPostOutput -> LeafPostOutput`），同时满足领域不变量与 JSON Schema 2020-12 校验。
