# 后续规划与扩展约束

本文记录 `xwatch` 在 v1 之后的演进方向，帮助在当前开发做模块与接口决策时提前留好扩展空间，避免后期返工。

## 版本演进路线

- **v1（已完成）**：核心引擎（`app.Engine`）+ SQLite（`store/sqlite`）+ FxEmbed（`provider/fxembed`）+ CLI 适配器（`internal/cli`）。提供单次同步与无状态查询。
- **v2 方向 A — MCP Server 适配器（`internal/mcp`，核心已交付）**：
  - 已交付：13 个全量业务 Tools（含高频 `sync_and_query_timeline`）、`stdio` 与无状态 `Streamable HTTP`（支持 `2026-07-28` 及旧版兼容）、固定 Bearer Token 鉴权与反代安全防护，详见 [mcp.md](mcp.md)。
  - 后续可选增强：按需补充 MCP Resources / Prompts、外置 OAuth 2.1 IdP（RFC 9728）鉴权适配，以及超大规模监控场景下的 `io.modelcontextprotocol/tasks` 异步扩展。
- **v2 方向 B — RESTful API 适配器（`internal/httpapi`，待规划）**：
  - 将 `app.Engine` 映射为 REST 端点（`POST /sync`、`GET /posts`、`GET /posts/{id}`、`/groups`、`/accounts`），必要时从 `internal/mcp` 平抽公共 HTTP 宿主底座以实现单进程共存。
- **v3 可选扩展**：
  - 替换或并行接入其他 X 数据源（如官方 X API）实现 `provider.Provider`；
  - 接入其他数据库后端（如 PostgreSQL）实现 `store.Store`；
  - 视数据量增长为 `posts.content` 增加 SQLite FTS5 全文检索索引。

## 当前开发必须守住的扩展约束

为了保证未来接入 MCP / RESTful API 时只需编写薄适配层，v1 开发必须守住以下设计约束：

1. **DTO 传输层无关**：`internal/app` 的请求与响应 DTO 不得依赖 `cobra`、HTTP Header、CLI Flag 等特定入口概念，JSON tag 保持稳定一致。
2. **输出流严格分离**：`stdout` 永远只属于协议/业务数据，日志严格走 `stderr`，避免未来 MCP stdio 通信被日志破坏。
3. **无状态查询契约**：分页、时间区间、类型过滤全部由请求参数显式传入，确保 CLI、多个并发 MCP 会话与 HTTP 客户端互不干扰。
4. **错误语义统一抽象**：核心层只返回 `domain` 哨兵错误，由各适配器自行翻译为 CLI 退出码、MCP tool error 或 HTTP 状态码。
5. **不提前过度实现**：v1 不预写未使用的空包（如空的 `internal/mcp` 或 `internal/httpapi`），只通过守住接口边界为后续扩展铺路。
