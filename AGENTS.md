# xwatch Agent 指南

Go 本地单机 X（Twitter）账号分组监控与内容采集工具（Go + SQLite + Cobra），提供 CLI 与 MCP 两种消费入口。

## 核心红线

- **严格单向依赖**：`internal/app` 只依赖接口（`store.Store`、`provider.Provider`），禁止直接依赖 `store/sqlite`、`provider/fxembed` 或 `cli`。
- **输出流纪律**：业务结果（默认 JSON）只写 `stdout`；所有日志（`log/slog`）只写 `stderr`。
- **注释自包含**：使用中文注释，行内只写原因（Why），禁止在代码注释中引用外部文档标识或路径。
- **离线验证门禁**：变更完成后运行 `make check`（`gofmt` + `go vet` + `go test -race` + `go build`）；默认测试禁止访问公网。

## 按需阅读

| 当前任务 | 文档 |
| --- | --- |
| 模块边界、数据库表、同步逻辑、数据源限制、后续方向 | [docs/agents/architecture.md](docs/agents/architecture.md) |
| CLI 命令参数、退出码、MCP 传输与工具契约 | [docs/agents/interfaces.md](docs/agents/interfaces.md) |
| Go 规范、工程约束、测试、构建发布与文档维护 | [docs/agents/development.md](docs/agents/development.md) |
| 业务名词命名、表字段或接口字段 | [GLOSSARY.md](GLOSSARY.md) |

接口契约、SQLite 表结构、CLI 参数、核心规则或领域术语发生变化时，在同一次变更中更新对应文档（同步规则见 [docs/agents/development.md](docs/agents/development.md#文档维护)）。
