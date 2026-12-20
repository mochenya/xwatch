# CLI 契约与规范

CLI 是 `xwatch` 首版交付的下游适配器，基于 `github.com/spf13/cobra` 实现，面向 Agent 与脚本消费（默认向 `stdout` 输出结构化 JSON，所有日志走 `stderr`）。

## 全局参数

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `--config <path>` | `XWATCH_CONFIG` | `~/.config/xwatch/config.toml` | TOML 配置文件路径 |
| `--db <path>` | `XWATCH_DB` | `~/.local/share/xwatch/xwatch.db` | SQLite 数据库路径 |
| `--log-level <lvl>` | `XWATCH_LOG_LEVEL` | `info` | `debug\|info\|warn\|error` |
| `--log-format <fmt>` | `XWATCH_LOG_FORMAT` | `text` | `text\|json`（输出到 `stderr`） |
| `--compact` | - | `false` | 输出紧凑单行 JSON（默认缩进格式） |

## 命令树与参数

| 命令 | 核心参数 | 说明 |
| --- | --- | --- |
| `xwatch group add <name>` | `--desc <text>` | 创建或更新分组 |
| `xwatch group list` | 无 | 列出全部分组及账号数 |
| `xwatch group rm <name>` | 无 | 删除分组（保留账号与历史帖子） |
| `xwatch account add <username>` | `--group <g1,g2>` `--inactive` | 添加/更新监控账号并绑定分组（自动去 `@`） |
| `xwatch account list` | `--group <name>` `--all` | 列出监控账号（默认仅启用，`--all` 含停用） |
| `xwatch account rm <username\|id>` | 无 | 移除监控账号 |
| `xwatch account import <file\|->` | 无 | 从 JSON 文件或 `stdin` 幂等导入分组与账号 |
| `xwatch account export` | 无 | 导出当前分组与账号为标准 JSON，含已绑定的 `platform_id` |
| `xwatch sync` | `--account <u\|id>` `--group <name>` `--max-pages <N>` `--no-hydrate-articles` | 单次同步：按个人、按分组或全部启用账号（`--account` 与 `--group` 互斥） |
| `xwatch posts list` | `--group` `--account` `--type <original,quote,repost,reply>` `--time-field <published\|discovered>` `--from` `--to` `--keyword` `--no-media` `--limit <50>` `--offset <0>` | 无状态查询更新（默认 `--time-field published`），返回正文与完整引用上下文 |
| `xwatch posts get <post-id\|url>` | `--no-media` | 按帖子 ID 或 `/status/<id>` 链接查本地单条帖子及其引用上下文 |
| `xwatch posts fetch <post-id\|url>` | `--no-save` `--no-media` `--no-hydrate-articles` | 按帖子 ID 或 `/status/<id>` 链接直接从上游拉取单帖与完整文章正文（默认写入 `posts` 表，不写入时间线事件） |
| `xwatch config show` | 无 | 输出合并后的最终生效配置（自动将非空 `mcp.token` 脱敏为 `[REDACTED]`） |
| `xwatch version` | 无 | 输出构建版本、提交哈希与构建时间（JSON），不读取配置、不打开数据库 |
| `xwatch update` | `--check` | 检查并更新到 GitHub 最新正式版（仅 Linux/macOS）；校验 `checksums.txt` 后原子替换当前可执行文件，`--check` 只检查不替换 |
| `xwatch mcp stdio` | 无 | 以本地 stdio 模式启动 MCP Server（JSON-RPC 走 `stdin/stdout`，日志走 `stderr`） |
| `xwatch mcp http` | `--listen` `--path` `--token` `--trusted-proxy` `--allowed-hosts` `--allowed-origins` `--allow-insecure-no-auth` | 启动远程无状态 Streamable HTTP MCP Server（默认 `127.0.0.1:8080/mcp`，附 `/healthz`） |

## 时间参数解析规则（`--from` / `--to`）

同时支持三种格式：
- **RFC3339**：如 `2026-11-26T08:00:00+08:00`
- **日期**：`YYYY-MM-DD`（`--from` 补齐当天 `00:00:00`，`--to` 补齐当天 `23:59:59`，按 UTC 解释）
- **相对时长**：如 `24h`、`7d`（基于当前时间向前推算）

## 退出码约定

- `0`：执行成功
- `1`：运行时或内部错误；同步范围内所有账号失败时输出结果后也返回 `1`
- `2`：参数、时间格式或配置校验错误（`domain.ErrInvalidArgument`）
- `3`：目标分组、账号或帖子不存在（`domain.ErrNotFound`）
- `4`：`sync` 部分失败（`status = "partial"`，`stdout` 已输出完整结果 JSON）

## Cobra 帮助与错误提示规范

CLI 的 `--help` 与错误提示同时服务人类与 Agent，所有命令必须满足：

- **`Use` 占位符清晰**：明确标出位置参数与可选形式（如 `add <username>`、`import <file|->`、`get <post-id>`）。
- **`Short` 简洁直白**：中文一句话说清「动作 + 目标对象」，不加句号（如 `同步监控账号的最新帖子`）。
- **`Long` 讲清边界**：说明默认行为、参数互斥关系、默认 `stdout` JSON 输出及特殊退出码（如 `sync` 部分失败返回 `4`）。
- **`Example` 可直接执行**：核心命令（`account add/import`、`sync`、`posts list`）给出 1~2 条最小可运行示例。
- **Flag 描述完整**：说明用途、允许枚举值（如 `published|discovered`）、时间格式提示（`RFC3339 / YYYY-MM-DD / 24h / 7d`）与默认值。
- **错误提示可操作（输出到 `stderr`）**：
  - 必须指明「错在哪 + 期望格式或修正方式」（如 `--account 与 --group 不能同时指定`、`--from 格式无效：支持 RFC3339、YYYY-MM-DD 或 24h/7d`），避免裸抛底层堆栈；
  - 根命令启用 `SilenceUsage: true`，避免业务或网络报错时刷屏打印整页 Usage。
