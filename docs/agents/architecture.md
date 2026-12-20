# 架构总览

本文是 `xwatch` 的架构入口，定义核心分层、模块依赖、数据存储职责与关键同步不变量。

## 分层与核心接口

系统按端口与适配器模式解耦，核心逻辑全部收敛在 `internal/app`：

```text
  [ CLI ]      [ MCP (stdio / HTTP) ]      [ RESTful API (后续) ]
      \                  |                          /
  ============== internal/app.Engine ==============
                         |
           +-------------+-------------+
           v                           v
   internal/store.Store      internal/provider.Provider
           |                           |
   internal/store/sqlite     internal/provider/{teapawt,fxembed}
```

- **下游入口接口（`app.Engine`）**：面向 CLI、MCP 与后续 RESTful API 共享的统一核心接口和 DTO，屏蔽内部实现细节。
- **上游数据源接口（`provider.Provider`）**：隔离外部数据源（默认 [Teapawt RSS](teapawt.md)，保留旧版 FxEmbed 适配器），向上仅提供数据源无关的规范化帖子与时间线记录。
- **持久化接口（`store.Store`）**：隔离存储实现（首版纯 Go SQLite `modernc.org/sqlite` + 原生 SQL），便于未来替换数据库后端。

## 核心模块树

只列出核心模块职责（不展开到单文件）：

```text
cmd/xwatch/            # 程序入口：加载配置、装配依赖、映射退出码（不含业务逻辑）
internal/
├── domain/            # 领域核心类型、枚举、哨兵错误（零外部依赖）
├── config/            # TOML + ENV(XWATCH_*) + CLI Flag 四层配置合并与校验
├── version/           # 构建版本信息（链接阶段注入，回退 Go 构建信息）
├── selfupdate/        # 基于 GitHub Releases 的自更新（下载、校验、原子替换）
├── store/             # Store 接口定义与 sqlite/ 实现（内置版本化 SQL 迁移）
├── provider/          # Provider 接口定义与 teapawt/、fxembed/ 实现（HTTP 抓取与内容归一化）
├── app/               # 核心 Engine 实现、同步算法、通用时间解析、无状态查询与共享 DTO
├── cli/               # Cobra CLI 适配器（解析参数 -> 调 Engine 或注入的 MCP Runner -> stdout 输出 JSON）
└── mcp/               # MCP 协议适配器（13 个 Tools、stdio 与无状态 Streamable HTTP、鉴权与反代防护）
```

## 单向依赖规则

- `domain` 不依赖任何内部包；`config` 不依赖业务包。
- `store` 与 `provider` 仅依赖 `domain`；具体实现依赖父接口与 `domain`，数据源共用 `provider/internal/httpclient` 处理限速和 HTTP 错误。
- `app` 仅依赖 `domain`、`store`、`provider` 接口，禁止 import `store/sqlite`、`provider/fxembed`、`provider/teapawt`、`cli`、`mcp`。
- `cli` 与 `mcp` 为平级下游适配器，各自仅依赖 `app`、`domain`、`config`，由 `cmd/xwatch` 统一装配。

## 数据存储职责（SQLite 5 张核心表）

- **监控名单（3 张表）**：`groups`（分组）、`accounts`（监控账号：仅存 `platform_id`、`username`、`display_name`、`active`、`last_synced_at` 等核心字段，不存头像/简介）、`group_accounts`（多对多关系）。
- **采集内容（2 张表）**：
  - `posts`：按 X 帖子 ID 唯一存一份规范帖子（含归一化纯文本 `content`、作者轻量快照、`quoted_post_id` / `reply_to_post_id` 关联、可选 `media_json`、`content_complete` 完整性标记及 `raw_json` 留底），允许残缺预览记录单向升级为完整正文。数据源确认提取到文章全文时可纠正误标完整的旧正文。正文其余文字一致时可将短链或省略链接升级为完整链接。作者及关联字段独立补缺，作者数字 ID 冲突时回滚。
  - `timeline_events`：记录监控账号的时间线动作（`original` / `quote` / `repost` / `reply`）与 `discovered_at`，以 `(account_id, post_id, event_type)` 唯一去重。

## 同步核心不变量

- **首次建基线**：库中无历史记录的新账号首次同步默认只拉 1 页（约 20 条）；可通过参数显式回填多页。首次回填允许跨过零新增页，在游标缺失、重复或达到页数上限时停止。
- **增量翻页与防误停**：日常同步不传上游 `since`，从首页沿下一页游标翻页；内存中维护 `seenInThisRun` 屏蔽翻页重叠，仅对本次运行前已入库的旧记录命中 `>= 2` 条（跳过孤立置顶帖）、本页零新增、无下页游标或达到默认 5 页上限时停止。
- **内容上下文完整**：引用帖（`quote`）与被转发帖均将嵌套的被引用原帖作为独立 `Post` 入库并通过 `quoted_post_id` 关联；对主帖及最多两层被引用帖中缺正文的 X Article 递归按需调用单帖接口补全（同时保留外层导语与封面图），若曾降级存为残缺预览（`content_complete = 0`），后续同步或 `posts fetch` 可自动补全升级。
- **单账号容错**：批量同步时单账号失败不中断其余账号，在结果中标注 `partial`。

## 相关架构文档（继续阅读）

- CLI 命令树、参数与退出码：[cli.md](cli.md)
- MCP Server 传输、鉴权与工具契约：[mcp.md](mcp.md)
- 后续扩展规划（MCP 进阶 / RESTful API / 多后端）：[roadmap.md](roadmap.md)
- 项目专属实现规范（输出流、上游隔离、SQLite 约定）：[project-rules.md](project-rules.md)
- 统一领域术语：[GLOSSARY.md](../../GLOSSARY.md)
