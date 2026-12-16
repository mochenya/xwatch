# Agent 文档索引

按当前任务只阅读对应文档，避免加载无关上下文。

| 当前任务 | 必读文档 | 说明 |
| --- | --- | --- |
| 理解模块边界、数据库表、同步逻辑 | [architecture.md](architecture.md) | 架构入口与核心模块树，并链接到 CLI 与后续规划 |
| 编写或审查 Go 代码、写注释 | [go-style.md](go-style.md) | Go 语言规范、中文 Go Doc Comments、错误处理与测试风格 |
| 实现同步、存储、数据源或日志输出 | [project-rules.md](project-rules.md) | 输出流纪律、上游隔离、账号标识、SQLite 事务与测试替身约定 |
| 排查 RSS 同步或切换数据源 | [teapawt.md](teapawt.md) | 免费接口、身份校验、分页和数据差异 |
| 新增或修改 CLI 命令、参数与帮助文案 | [cli.md](cli.md) | 命令树、参数与时间格式、退出码与 Cobra 描述规范 |
| 开发或维护 MCP Server、工具契约与远程 HTTP 传输 | [mcp.md](mcp.md) | stdio / 无状态 Streamable HTTP、鉴权与反代安全、13 个 Tool 契约 |
| 评估接口扩展性（兼容 MCP / RESTful） | [roadmap.md](roadmap.md) | 后续演进规划及对当前模块边界的约束 |
| 推进开发、运行命令、提交 Git Commit | [workflow.md](workflow.md) | 开发顺序、常用 `Makefile` 命令、Conventional Commits 规范 |
| 新增或维护项目文档 | [doc-standards.md](doc-standards.md) | 简约核心、单一事实源、渐进式披露与同步保鲜原则 |
| 确认业务概念与字段命名 | [GLOSSARY.md](../../GLOSSARY.md) | 全项目统一领域术语表 |
