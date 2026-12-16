# 项目专属规范

本文件记录 `xwatch` 特有的工程约束，Go 通用编码风格见 [go-style.md](go-style.md)。

## 输出流纪律

- 业务结果（默认 JSON）**只写 `stdout`**。
- 所有运行日志（`log/slog`）与诊断信息**只写 `stderr`**，禁止使用 `fmt.Println` 输出日志。
- 该纪律为 CLI 管道消费及后续 MCP stdio 协议（占用 `stdout` 传输 JSON-RPC）提供硬保障。

## 上游数据源隔离

- [Teapawt RSS](teapawt.md) 的 XML、HTML、嵌入元数据与事件识别规则只在 `internal/provider/teapawt` 内处理。
- FxEmbed 专有原语（`reposted_by`、`is_note_tweet`、`article.content.blocks`、`tombstone`、`raw_text`）**必须完全消化在 `internal/provider/fxembed` 内部**，不得出现在 `domain`、`store`、`app` 或输出 DTO 中。
- 长帖与 X Article 在数据源层统一归一化为可读纯文本 `Content`；上游原始内容仅以 JSON（非 JSON 片段包在对象中）保存在 `posts.raw_json` 中留底。

## 监控账号标识与改名同步

- 写入监控账号时自动去除 `username` 前导 `@`。
- `accounts` 表仅保存主动监控的目标账号（不存头像、简介等展示冗余字段，不混入被引用/被转发帖子的外部作者）。
- 首次同步成功后必须持久化不可变的 `platform_id`；时间线没有可用账号资料时查询资料接口，后续同步优先用 `platform_id` 查询，发现 `username` 或 `display_name` 变更时自动更新。

## 配置优先级

- 应用配置使用 TOML（遵循 XDG 默认路径：`~/.config/xwatch/config.toml`、`~/.local/share/xwatch/xwatch.db`）。
- 覆盖优先级固定为：`CLI 参数 > 环境变量 (XWATCH_*) > TOML 配置文件 > 默认值`。

## SQLite 实现约定

- 使用纯 Go 驱动 `modernc.org/sqlite`（零 CGO），原生 SQL + `database/sql`，不引入 ORM。
- 连接初始化统一设置：`journal_mode = WAL`、`foreign_keys = ON`、`busy_timeout = 5000`、`synchronous = NORMAL`，并设置 `SetMaxOpenConns(1)`。
- 迁移脚本通过 `embed.FS` 内置，**只增不改**（新变更追加新序号文件，不修改已发布的迁移脚本）。
- 写入带引用的时间线记录必须在单事务内完成：先幂等写入被引用 `Post`，再写入主 `Post`，最后 `INSERT OR IGNORE` 写 `timeline_events`。
- 数据库时间列统一存 Unix 秒 `INTEGER`；无状态查询不在数据库内保存消费已读位点。

## 测试策略与隔离

- 核心业务逻辑测试（`internal/app`）直接注入真实内存 SQLite（`:memory:`）与内存 `FakeProvider`，不为 `store.Store` 编写假 Map Mock。
- 数据源适配器测试使用 `httptest.Server` + 本地 JSON、XML 或 HTML 样本，保证默认 `go test ./...` 100% 离线可复现。
- 访问真实公网接口的探测测试使用 `//go:build live` 标签与默认门禁隔离；**允许在开发与排障期间主动运行 `make test-live`（通过环境变量指定测试账号）或用临时数据库路径（`XWATCH_DB=/tmp/...`）对公开 X 账号发起真实请求以验证字段解析与边界行为**，排查完成后不污染默认本地库。
