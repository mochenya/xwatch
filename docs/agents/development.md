# 开发规范与流程

适用于 `xwatch` 的 Go 编码习惯、工程约束、开发流程与文档维护规则。架构与数据模型见 [architecture.md](architecture.md)，接口契约见 [interfaces.md](interfaces.md)。

## Go 编码习惯

- 注释统一使用简体中文，Go Doc Comments 遵循 `go doc` 规范（紧贴声明上方）。
- 导出声明以符号名开头，写清用途与调用契约（并发安全、错误条件、边界限制），不复述签名。
- 行内注释只写 Why：说明设计原因、边界问题或依赖的不变量；注释必须自包含，禁止引用外部文档标识、编号或路径。

```go
// Sync 对指定范围执行单次同步，单账号失败不会中断同批次其余账号。
func (e *engine) Sync(ctx context.Context, req SyncRequest) (SyncResult, error)

// 记录本次同步已见过的事件键，因为上游时间线第二页与第一页存在大量帖子重叠，
// 避免将本次刚写入的记录误判为历史水位而提前终止翻页。
```

- 跨层传递错误使用 `fmt.Errorf("操作描述: %w", err)`；业务分支用 `errors.Is` / `errors.As` 匹配 `domain` 哨兵错误，禁止比对错误字符串。
- `internal/` 下禁止 `os.Exit` 和用 `panic` 处理可预期错误；退出码统一在 `cmd/xwatch/main.go` 映射。
- 涉及 I/O、网络或数据库的方法首参为 `ctx context.Context`，不得存入结构体字段；测试可控时间通过 `now func() time.Time` 等函数字段注入。
- 并发任务必须有界且监听 `ctx.Done()`。

## 项目专属约束

### 输出流纪律

- 业务结果（默认 JSON）只写 `stdout`；日志（`log/slog`）与诊断信息只写 `stderr`，禁止用 `fmt.Println` 输出日志。
- 该纪律同时保障 CLI 管道消费与 MCP stdio 协议（占用 `stdout` 传输 JSON-RPC）。

### 上游数据源隔离

- Teapawt 的 XML、HTML、嵌入元数据与事件识别规则只在 `internal/provider/teapawt` 内处理。
- FxEmbed 专有原语（`reposted_by`、`is_note_tweet`、`article.content.blocks`、`tombstone`、`raw_text`）必须完全消化在 `internal/provider/fxembed` 内，不得出现在 `domain`、`store`、`app` 或输出 DTO 中。
- 长帖与 X Article 在数据源层统一归一化为纯文本 `Content`；上游原始内容以 JSON 保存在 `posts.raw_json`。

### 监控账号标识与改名同步

- 写入 `username` 时自动去除前导 `@`。
- `accounts` 表仅保存主动监控的账号，不存头像、简介，也不混入被引用/转发帖子的外部作者。
- 首次同步成功后持久化不可变的 `platform_id`；后续同步优先按 `platform_id` 查询，发现 `username` 或 `display_name` 变更时自动更新。

### 配置优先级

优先级固定为：`CLI 参数 > 环境变量 (XWATCH_*) > TOML 配置文件 > 默认值`。默认路径遵循 XDG 规范（`~/.config/xwatch/config.toml`、`~/.local/share/xwatch/xwatch.db`）。

### SQLite 实现约定

- 使用纯 Go 驱动 `modernc.org/sqlite`（零 CGO）+ 原生 SQL，不引入 ORM。
- 连接初始化统一设置：`journal_mode = WAL`、`foreign_keys = ON`、`busy_timeout = 5000`、`synchronous = NORMAL`，并 `SetMaxOpenConns(1)`。
- 迁移脚本通过 `embed.FS` 内置，只增不改（已发布的迁移脚本不修改）。
- 写入带引用的时间线记录必须在单事务内完成：先幂等写入被引用 `Post`，再写主 `Post`，最后 `INSERT OR IGNORE` 写 `timeline_events`。
- 数据库时间列统一存 Unix 秒 `INTEGER`；无状态查询不在数据库保存已读位点。

### 测试策略与隔离

- `internal/app` 测试直接注入 `:memory:` SQLite 与内存 `FakeProvider`，不为 `store.Store` 编写假 Map Mock。
- 数据源适配器测试使用 `httptest.Server` + 本地样本，保证默认 `go test ./...` 离线可复现。
- 访公网的探测测试使用 `//go:build live` 隔离；`make test-live` 目前只探测旧版 FxEmbed（通过 `XWATCH_LIVE_ACCOUNT` 指定账号）。验证当前默认 Teapawt 时，用临时数据库（如 `XWATCH_DB=/tmp/xwatch.db`）运行真实 CLI 冒烟，不污染本地库。

## 开发流程

1. 动代码前先确认受影响的接口与规范（见 [AGENTS.md](../../AGENTS.md) 路由）。
2. 按模块实现功能并补充离线测试；排障或核验真实接口时可用临时 `XWATCH_DB` 跑真实 CLI 冒烟。
3. 按模块或单一目的创建 Git Commit；全部收尾前运行 `make check`。
4. 变更接口契约、Schema、CLI 参数、核心规则或术语时，按下文同步规则更新文档。

### 常用命令（`Makefile`）

| 命令 | 实际执行 | 用途 |
| --- | --- | --- |
| `make fmt` | `gofmt -w .` | 格式化全部 Go 源码 |
| `make vet` | `go vet ./...` | 静态检查 |
| `make test` | `go test -race ./...` | 运行全部离线测试并启用竞态检测 |
| `make test-live` | `go test -tags=live -v ./internal/provider/fxembed/...` | 仅探测旧版 FxEmbed（需 `XWATCH_LIVE_ACCOUNT`），不验证默认 Teapawt |
| `make build` | `go build -o bin/xwatch ./cmd/xwatch` | 构建本地可执行文件 |
| `make check` | `fmt-check + vet + test + build` | 提交前必跑门禁 |

### 版本发布

- 版本号唯一来源是 Git tag（`vX.Y.Z`）；GoReleaser 通过 `-ldflags` 注入 `internal/version`，未注入时回退 Go 构建信息（无可用信息时显示 `dev`）。
- 推送 `main` 或创建 PR 时 `.github/workflows/ci.yml` 执行 `make check`；推送 `v*` tag 时 `release.yml` 先跑 `make check`，再由 GoReleaser 构建 Linux/macOS `amd64`、`arm64` 与 Windows `amd64` 归档、`checksums.txt` 并创建 Release。已推送的 tag 不移动，修复问题发布新补丁版本。
- 本地预演发布产物：`go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean`，产物在 `dist/`（已忽略）。
- `install.sh` 与 `xwatch update` 依赖归档命名 `xwatch_<version>_<os>_<arch>.tar.gz` 与 `checksums.txt`，修改 GoReleaser 归档规则时必须同步检查两者。

### Conventional Commits

格式：`<type>(<scope>): <subject>`。常用 type：`feat`、`fix`、`refactor`、`test`、`docs`、`chore`；常用 scope：`domain`、`config`、`store`、`fxembed`、`sync`、`query`、`cli`、`docs`、`build`。subject 使用祈使语义、末尾不加句号，单次提交只聚焦一件事。

```text
feat(sync): add cursor pagination with per-run dedup
```

## 文档维护

- **只写硬约束**：记录会改变编码决策、架构边界或容易踩坑的规则；删掉通用常识与空洞铺垫。
- **单一事实源**：每条规则、术语或契约只在一个文档维护，其他位置用相对 Markdown 链接指向。
- **目录按主题聚合**：只保留 `architecture.md`、`interfaces.md`、`development.md` 三份维护文档，不再细分；目录树只展示核心模块，不列举单文件清单。
- **代码与文档解耦**：代码注释保持自包含，不引用文档路径或编号。

发生下列变化时，在同一次变更中更新对应文档：

| 变更内容 | 目标 |
| --- | --- |
| 模块边界、数据库表、同步逻辑、数据源行为或上游限制、后续方向 | [architecture.md](architecture.md) |
| CLI 命令、参数、时间语法、退出码、MCP 传输与工具契约 | [interfaces.md](interfaces.md) |
| Go 规范、工程约束、构建测试发布或提交流程 | [development.md](development.md) |
| 领域核心概念 | [GLOSSARY.md](../../GLOSSARY.md) |
| 用户可见命令、配置、安装或使用说明 | [README.md](../../README.md) 与 [skills/xwatch-cli](../../skills/xwatch-cli/SKILL.md) |

普通内部重构不更新文档；不为尚未确定的想法创建空占位文档。
