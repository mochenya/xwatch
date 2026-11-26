# xwatch Agent 指南

Go 本地单机 X（Twitter）账号分组监控与内容更新采集工具（Go + SQLite + Cobra，首版交付 Core + CLI，后续扩展 MCP 与 RESTful API）。

## 始终适用的核心红线

- **严格单向依赖**：`internal/app` 只依赖接口（`store.Store`、`provider.Provider`），禁止直接依赖 `store/sqlite`、`provider/fxembed` 或 `cli`。
- **输出流纪律**：业务结果（默认 JSON）只写 `stdout`；所有日志（`log/slog`）只写 `stderr`。
- **注释自包含**：使用中文注释，行内只写原因（Why），禁止在代码注释中引用外部文档标识或路径。
- **离线验证门禁**：变更完成后运行 `make check`（`gofmt` + `go vet` + `go test -race` + `go build`）；默认测试禁止访问公网。

## 按需阅读（渐进式披露）

- 开始任何开发、修改或查阅规范前，先读 [docs/agents/INDEX.md](docs/agents/INDEX.md) 按任务定位对应文档。
- 涉及业务名词命名、表字段或接口字段前，读 [GLOSSARY.md](GLOSSARY.md) 对齐统一术语。
- 涉及架构、模块边界、数据模型或后续扩展规划时，读 [docs/agents/architecture.md](docs/agents/architecture.md)。

## 保持文档同步

当接口契约、SQLite 表结构、CLI 参数、核心规则或领域术语发生变化时，按 [docs/agents/doc-standards.md](docs/agents/doc-standards.md) 在同一次变更中更新对应文档。
