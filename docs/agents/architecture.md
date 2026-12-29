# 架构、数据源与演进方向

`xwatch` 按端口与适配器模式解耦，核心逻辑收敛在 `internal/app`。接口契约见 [interfaces.md](interfaces.md)，编码与流程规范见 [development.md](development.md)，术语见 [GLOSSARY.md](../../GLOSSARY.md)。

## 分层与核心接口

```text
  [ CLI ]      [ MCP (stdio / HTTP) ]
      \                  /
  ============== internal/app.Engine ==============
                         |
           +-------------+-------------+
           v                           v
   internal/store.Store      internal/provider.Provider
           |                           |
   internal/store/sqlite     internal/provider/{teapawt,fxembed}
```

- **`app.Engine`**：CLI 与 MCP 共享的核心接口和 DTO。
- **`provider.Provider`**：隔离上游数据源（默认 Teapawt RSS，保留旧版 FxEmbed），提供数据源无关的规范化帖子与时间线记录。
- **`store.Store`**：隔离存储实现（纯 Go SQLite + 原生 SQL）。

## 核心模块树

```text
cmd/xwatch/                # 依赖装配与退出码映射
internal/
├── cli/
├── mcp/
├── app/
├── store/
│   └── sqlite/            # 内置版本化迁移
├── provider/
│   ├── internal/
│   │   └── httpclient/    # 共用限速 HTTP 客户端
│   ├── teapawt/           # 默认源：公开资料 HTML + RSS + 单帖页
│   └── fxembed/           # 旧版保留（时间线接口已失效）
├── domain/                # 零依赖
├── config/
├── selfupdate/
└── version/
```

## 单向依赖规则

- `domain` 不依赖任何内部包；`config` 不依赖业务包。
- `store` 与 `provider` 仅依赖 `domain`；具体实现依赖父接口与 `domain`，数据源共用 `provider/internal/httpclient`。
- `app` 仅依赖 `domain`、`store`、`provider` 接口，禁止 import 具体实现或下游适配器。
- `cli` 与 `mcp` 平级，各自仅依赖 `app`、`domain`、`config`，由 `cmd/xwatch` 统一装配。

## 数据存储职责（SQLite 5 张表）

- **监控名单**：`groups`、`accounts`（仅存 `platform_id`、`username`、`display_name`、`active`、`last_synced_at` 等核心字段）、`group_accounts`。
- **采集内容**：
  - `posts`：按 X 帖子 ID 唯一存一份规范帖子，含归一化纯文本 `content`、作者轻量快照、`quoted_post_id` / `reply_to_post_id`、可选 `media_json`、`content_complete` 完整性与 `raw_json` 留底；残缺预览可在后续同步或 `posts fetch` 时升级为完整正文，作者及关联字段独立补缺。
  - `timeline_events`：记录监控账号的时间线动作（`original` / `quote` / `repost` / `reply`）与 `discovered_at`，以 `(account_id, post_id, event_type)` 唯一去重。

## 同步核心不变量

- **首次建基线**：新账号首次同步默认只拉 1 页（约 20 条），可通过参数回填多页。
- **增量翻页**：日常同步不传上游 `since`，从首页沿游标翻页；内存中的 `seenInThisRun` 屏蔽翻页重叠，仅对本次运行前已入库的旧记录命中 `>= 2` 条（跳过孤立置顶帖）、本页零新增、无下页游标或达到默认 5 页上限时停止。
- **内容上下文完整**：引用帖与被转发帖的原帖作为独立 `Post` 入库并关联；缺正文的 X Article 按需递归补全，失败时保留 `content_complete = 0` 的预览。
- **单账号容错**：批量同步时单账号失败不中断其余账号，结果标记 `partial`。

## Teapawt RSS 数据源

原 FxEmbed 时间线接口已失效，默认源为 `teapawt`，当前使用 [nitter.cf](https://nitter.cf)。遇到实例故障可设 `XWATCH_TEAPAWT_BASE_URL=https://teapaw.org` 手动切换。配置示例见 [README](../../README.md#配置)。

### 请求流程

1. 首次按用户名读取公开资料页，优先从个人横幅的 `profile_banners/{id}/` 提取数字 ID。无横幅时从普通 RSS 选取本人帖子，调用同一实例的 Mastodon 兼容嵌入接口 `/api/v1/statuses/{id}` 校验帖子 ID、用户名与作者数字 ID；无法验证身份的账号无法首次绑定。迁移时可从可信导出文件恢复已绑定的 `platform_id`。
2. 已绑定账号从 `/i/user/{id}` 跳转当前资料页，再用最新用户名翻页；同一轮发现账号 ID 冲突时停止该账号同步。
3. 已绑定 `platform_id` 的账号在首页支持延迟游标（`DeferCursor`）：先直拉 `/{username}/rss` 并校验频道标题后缀；若无需翻页（如单页同步或增量首页已命中旧记录），直接结束，请求量减半。需要翻页时再通过 `ResolveNextCursor` 补查资料页游标；若 RSS 返回 404 或标题不匹配，则回退到 `/i/user/{id}` 资料页核验并重拉 RSS。翻页共用同一 `cursor`；两份响应可能缓存于不同时刻，存在重叠或遗漏风险，引擎按事件键去重。注：RSS 本身不含数字 ID，极少数“改名且旧用户名立刻被他人抢注”的场景会在下次补查资料页时识别。
4. 单帖查询用 `/i/status/{id}` 并核对 ID，再请求同实例嵌入信息补作者 ID（失败则保留正文、省略 ID）；识别到文章链接时从公开文章页获取正文。不调用需要 Search Pass 的用户、搜索或帖子 JSON API。

### 数据差异与限制

| 项目 | 行为与限制 |
| --- | --- |
| 时间线 | 普通 RSS 可包含回复，但不保证覆盖全部回复；`with_replies/rss` 只返回回复，不混合分页。 |
| 事件 | 从标题的转发、回复前缀及正文引用块分类，优先级与 FxEmbed 相同；置顶标签可能掩盖回复前缀；转发从原帖链接取 ID，忽略 GUID 格式变化。 |
| 作者与时间 | 本人帖子复用账号资料；外部作者的数字 ID 与昵称可能缺失；主帖取 RSS 发布时间，引用块缺时间时从现代 X 帖子 ID 推导，无法推导的历史引用会报错。 |
| 回复 | RSS 通常没有父帖 ID；单帖页可从可见对话上文推断，缺失则留空。 |
| 内容 | 从 description 的 HTML 提取正文和最多两层引用；省略外链优先取完整 HTTP(S) 目标；当前实例代理短链还原为 `https://t.co/`，不访问外站。媒体只保留上游暴露的地址，视频通常只有缩略图。 |
| X Article | 识别到文章链接或正文仅含一条 t.co 短链时标记为待核实预览，按 `hydrate_articles` 策略补全；补全失败保留预览；带导语的普通短链不额外探测。 |
| 留底 | `posts.raw_json` 以 JSON 对象封装 RSS 条目内部 XML 或单帖 HTML 片段，嵌套引用共用外层片段。 |
| 请求成本 | 已绑定账号首页默认先拉 RSS（1 次请求），需要翻页或回退校验时再拉资料页；首次无横幅校验及文章补全会增加请求；每客户端默认 1 秒请求间隔，遇限流返回错误。 |

上游实现可查阅 [RSS 路由](https://github.com/4cuck/teapawt/blob/master/src/routes/rss.rs) 与 [RSS 渲染](https://github.com/4cuck/teapawt/blob/master/src/views/rss.rs)。页面结构变化时优先检查资料卡、游标链接、单帖主区域及 RSS 标题前缀。

## 后续演进方向

尚未实现、但设计上已预留的方向：

- **RESTful API 适配器**：将 `app.Engine` 映射为 REST 端点（`POST /sync`、`GET /posts`、`GET /posts/{id}`、`/groups`、`/accounts`）；必要时从 `internal/mcp` 抽出公共 HTTP 宿主以实现单进程共存。
- **MCP 可选增强**：补充 MCP Resources / Prompts、外置 OAuth 2.1 IdP（RFC 9728）鉴权，以及超大规模监控下的异步任务扩展。
- **其他数据源**：例如接入官方 X API，实现 `provider.Provider`。
- **其他存储后端**：例如 PostgreSQL，实现 `store.Store`。
- **全文检索**：数据量增长后为 `posts.content` 增加 SQLite FTS5 索引。

不为未确定的想法预写空包；新增适配器保持薄层，不改动 `app.Engine` 的 DTO 与无状态查询契约。
