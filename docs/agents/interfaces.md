# CLI 与 MCP 契约

## CLI 契约

CLI 基于 `github.com/spf13/cobra`，面向 Agent 与脚本消费：默认向 `stdout` 输出 JSON，所有日志走 `stderr`。

### 全局参数

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `--config <path>` | `XWATCH_CONFIG` | `~/.config/xwatch/config.toml` | TOML 配置文件路径 |
| `--db <path>` | `XWATCH_DB` | `~/.local/share/xwatch/xwatch.db` | SQLite 数据库路径 |
| `--log-level <lvl>` | `XWATCH_LOG_LEVEL` | `info` | `debug\|info\|warn\|error` |
| `--log-format <fmt>` | `XWATCH_LOG_FORMAT` | `text` | `text\|json`（输出到 `stderr`） |
| `--compact` | - | `false` | 输出紧凑单行 JSON（默认缩进） |

### 命令树与参数

| 命令 | 核心参数 | 说明 |
| --- | --- | --- |
| `xwatch group add <name>` | `--desc <text>` | 创建或更新分组 |
| `xwatch group list` | 无 | 列出全部分组及账号数 |
| `xwatch group rm <name>` | 无 | 删除分组（保留账号与历史帖子） |
| `xwatch account add <username>` | `--group <g1,g2>` `--inactive` | 添加/更新监控账号并绑定分组（自动去 `@`） |
| `xwatch account list` | `--group <name>` `--all` | 列出监控账号（默认仅启用，`--all` 含停用） |
| `xwatch account rm <username\|id>` | 无 | 移除监控账号 |
| `xwatch account import <file\|->` | 无 | 从 JSON 文件或 `stdin` 幂等导入分组与账号 |
| `xwatch account export` | 无 | 导出分组与账号 JSON，含已绑定的 `platform_id` |
| `xwatch sync` | `--account <u\|id>` `--group <name>` `--max-pages <N>` `--no-hydrate-articles` | 单次同步指定账号、分组或全部启用账号（`--account` 与 `--group` 互斥） |
| `xwatch posts list` | `--group` `--account` `--type <original,quote,repost,reply>` `--time-field <published\|discovered>` `--from` `--to` `--keyword` `--no-media` `--limit <50>` `--offset <0>` | 无状态查询更新（默认 `--time-field published`），返回正文与引用上下文 |
| `xwatch posts get <post-id\|url>` | `--no-media` | 按帖子 ID 或 `/status/<id>` 链接查本地单条帖子及引用上下文 |
| `xwatch posts fetch <post-id\|url>` | `--no-save` `--no-media` `--no-hydrate-articles` | 从上游直拉单帖与文章正文（默认写入 `posts` 表，不写时间线事件） |
| `xwatch config show` | 无 | 输出合并后的最终配置（非空 `mcp.token` 脱敏为 `[REDACTED]`） |
| `xwatch version` | 无 | 输出构建版本、提交哈希与构建时间，不读配置、不开数据库 |
| `xwatch update` | `--check` | 检查并更新到 GitHub 最新正式版（仅 Linux/macOS），校验 `checksums.txt` 后原子替换 |
| `xwatch mcp stdio` | 无 | 以本地 stdio 模式启动 MCP Server |
| `xwatch mcp http` | `--listen` `--path` `--token` `--trusted-proxy` `--allowed-hosts` `--allowed-origins` `--allow-insecure-no-auth` | 启动无状态 Streamable HTTP MCP Server（默认 `127.0.0.1:8080/mcp`，附 `/healthz`） |

### 时间参数解析规则（`--from` / `--to`）

- **RFC3339**：如 `2026-11-26T08:00:00+08:00`
- **日期**：`YYYY-MM-DD`（`--from` 补当天 `00:00:00`，`--to` 补当天 `23:59:59`，按 UTC 解释）
- **相对时长**：如 `24h`、`7d`（基于当前时间向前推算）

### 退出码约定

- `0`：执行成功
- `1`：运行时或内部错误；同步范围内所有账号失败时输出结果后也返回 `1`
- `2`：参数、时间格式或配置校验错误（`domain.ErrInvalidArgument`）
- `3`：目标分组、账号或帖子不存在（`domain.ErrNotFound`）
- `4`：`sync` 部分失败（`status = "partial"`，`stdout` 已输出完整结果）

### 帮助与错误提示

- `Use` 标明位置参数与可选形式；`Short` 中文一句话说明动作与对象；`Long` 说明默认行为、互斥关系和特殊退出码；核心命令给出可执行示例；Flag 描述写明枚举值、时间格式与默认值。
- 错误写 `stderr`，指明错在哪及修正方式；根命令启用 `SilenceUsage: true`，避免报错时刷屏打印 Usage。

## MCP 契约

`internal/mcp` 基于官方 Go SDK（`github.com/modelcontextprotocol/go-sdk`）实现，仅依赖 `internal/app`、`internal/domain` 与 `internal/config`。

### 传输与安全

- **stdio**（`xwatch mcp stdio`）：JSON-RPC 走 `stdin/stdout`，运行日志走 `stderr`。
- **Streamable HTTP**（`xwatch mcp http`）：启用 `Stateless: true`，支持 `2026-07-28` 无状态协议并兼容旧版客户端；默认 `JSONResponse: false` 与 `PropagateRequestCancellation: true`，客户端携带 `progressToken` 时可通过当次 POST 的 SSE 流接收同步进度，断连自动取消后端同步；内置无鉴权探活 `GET /healthz`。
- **默认绑定本机**：`mcp.listen` 默认 `127.0.0.1:8080`，`mcp.path` 默认 `/mcp`（禁止与 `/healthz` 冲突）。
- **鉴权**：固定 Bearer Token（常量时间比较）；非本机监听或开启 `trusted_proxy` 时强制配置 `mcp.token`（`XWATCH_MCP_TOKEN`），除非显式开启 `allow_insecure_no_auth`。
- **反代防护**：经反代转发外部域名时须同时开启 `trusted_proxy = true` 与精确的 `allowed_hosts` 白名单；跨站调试可配置 `allowed_origins`（默认由标准库 `http.CrossOriginProtection` 拦截）。Nginx 反代 `/mcp` 时关闭 `proxy_buffering` 以保证 SSE 及时到达。
- **密钥脱敏**：`config show` 将非空 `mcp.token` 替换为 `[REDACTED]`；HTTP 访问日志禁止记录 `Authorization` 头。

### 暴露的 13 个 Tools

全部工具通过泛型 `mcp.AddTool` 自动声明 `InputSchema` / `OutputSchema`（同时返回 `StructuredContent` 与文本 JSON），并标注 `ToolAnnotations`；业务失败返回 `CallToolResult{IsError: true}` 与中文修正提示。

| 分类 | 工具 |
| --- | --- |
| 分组管理 | `list_groups` / `upsert_group` / `delete_group` |
| 账号管理 | `list_accounts` / `upsert_account` / `delete_account` / `import_accounts` / `export_accounts`（`upsert_account` 默认 `active=true`） |
| 同步 | `sync_timeline`、`sync_and_query_timeline`（默认 `from="24h"`，支持 `only_new=true`；部分失败仍返回成功动态与失败明细） |
| 查询 | `query_timeline`（默认 `limit=20`、`include_media=false`、`max_content_chars=1500`，返回 `has_more`、`next_offset`、`server_time`）、`get_post`、`fetch_post`（不截断正文） |

### 行为约束

- **同步防重入**：进程内同一时刻仅允许一个同步任务；并发触发立即拒绝并提示稍后重试或改调 `query_timeline`。
- **长文截断**：列表查询正文超过 `max_content_chars` 时按 UTF-8 字符边界截断，并标注 `content_truncated` 与 `content_length`；传 `0` 或调用 `get_post` 可读全文。
- **无环引用 Schema**：输出采用最多两层非循环结构（`PostOutput -> QuotedPostOutput -> LeafPostOutput`），满足 JSON Schema 2020-12 校验。
