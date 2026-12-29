---
name: xwatch-cli
description: 安装或更新 xwatch CLI，以及使用 xwatch CLI 查询本地采集的 X 帖子、时间线事件、监控账号与分组，查看最终生效配置，并执行同步或监控名单维护。用户要求安装或更新 xwatch，或问某个分组或账号最近采集了什么、本地库里有没有某条帖子或链接、某个账号为什么出现在时间线里、xwatch 实际使用哪个数据库或配置，或者要同步、导入导出监控名单时，都应使用这个 skill；不用于直接抓取 X 网页、通用 SQLite 排障或内容分析。
---

# xwatch CLI

仓库：[github.com/mochenya/xwatch](https://github.com/mochenya/xwatch)

xwatch 把监控中的 X 账号时间线采集到本地 SQLite，CLI 提供无状态查询和监控名单维护。查询命令只读本地库；`sync` 与 `posts fetch` 会访问上游网络。

## 安装与更新

Linux/macOS 用官方脚本安装最新正式版，重复执行同一命令即可更新：

```sh
curl -fsSL https://github.com/mochenya/xwatch/raw/refs/heads/main/install.sh | sh
```

默认安装到 `$HOME/.local/bin/xwatch`；可用 `--install-dir <dir>` 改目录，`--version vX.Y.Z` 安装指定版本。Windows 请从 [Releases](https://github.com/mochenya/xwatch/releases) 下载归档并使用 `checksums.txt` 校验。

## 运行前

- 先找可执行文件：`command -v xwatch`。找不到时按上文安装，或在 xwatch 源码仓库根目录执行 `make build` 后改用 `./bin/xwatch`。
- 业务结果只写 `stdout`（JSON），诊断信息写 `stderr`。只解析 `stdout`，不要把 `stderr` 混进结果，也不要把非零退出当成空结果。需要管道处理时可加全局参数 `--compact` 输出单行 JSON。
- 非零退出先看 `stderr`：`2` 是参数或配置错误，`3` 是目标不存在，`4` 是 `sync` 部分账号失败（此时 `stdout` 仍有完整 JSON），`1` 是其他执行错误。

## 场景路由

| 用户想要 | 命令 | 细节 |
| --- | --- | --- |
| 按分组、账号、类型、时间或关键词筛选帖子 | `xwatch posts list ...` | [参数](references/commands.md#帖子查询) · [输出](references/output.md#posts-list) |
| 按帖子 ID 或 X 链接查本地库里有没有 | `xwatch posts get <id\|url> [--no-media]` | 只读本地，不联网 |
| 查看监控分组与账号名单 | `xwatch group list`、`xwatch account list [--group <g>] [--all]` | [输出](references/output.md#名单查询) |
| 查看实际生效的配置、数据库与配置文件路径 | `xwatch config show` | [参数与优先级](references/commands.md#全局参数与配置) |
| 从上游同步最新帖子入库 | `xwatch sync ...` | 需联网；写入前确认范围 |
| 从上游直拉单条帖子 | `xwatch posts fetch <id\|url>` | 需联网；默认写入 `posts` 表 |
| 增删分组或账号、导入导出名单 | `group add/rm`、`account add/rm/import/export` | 见 [写入类命令](references/commands.md#写入与联网命令) |

## 查询时容易弄错

- 默认按帖子发布时间 `published` 倒序；要按首次采集入库时间筛，传 `--time-field discovered`。`--from`/`--to` 作用于所选时间字段。
- `--type` 取 `original`、`quote`、`repost`、`reply`，多个用逗号组合表示“或”；`--group`、`--account`、`--keyword`、时间范围之间是“且”。
- `posts list` 按时间线事件计数：同一帖子被多个监控账号转发会产生多条事件。`total` 是过滤后的总事件数，`count` 是当前页条数，用 `--limit`（1–200，默认 50）和 `--offset` 翻页。
- `repost` 事件的 `post` 是被转发的原帖，`account` 是执行转发的监控账号；`quote` 事件的 `post.content` 是监控账号的评论，被引用原帖在 `post.quoted_post`（最多两层）；`reply` 只提供 `reply_to_post_id`，不展开被回复帖。
- `posts list` 与 `posts get` 默认包含 `media`；不需要媒体时加 `--no-media`，它会同时去掉引用上下文中的媒体链接。
- `posts get` 找不到本地记录时以退出码 `3` 结束。这只说明库里没有，不代表该帖子在 X 上不存在或未被采集过。

## 数据源

- 默认 `provider = "teapawt"`，即 Teapawt RSS（默认实例 `https://nitter.cf`，无需登录或 API Key）；`fxembed` 是为兼容旧配置保留的旧源，需显式配置才启用，RSS 失败不会自动回退。
- 实际生效值看 `xwatch config show` 的 `provider` 与对应源字段；切换实例或调整超时可改配置文件或环境变量（如 `XWATCH_TEAPAWT_BASE_URL`）。
- 同步或抓取异常先看 `stderr` 日志（可加 `--log-level debug`）和 `sync` 的 `results[].error`。Teapawt RSS 对回复覆盖、视频媒体和文章正文完整性有已知限制，详见 [references/providers.md](references/providers.md)。

## 写入与联网

只有用户明确要求了动作和范围时才执行写库或联网命令，完成后向用户说明实际影响范围。主要副作用：

- `sync`：访问上游并写入帖子与时间线事件；部分账号失败时退出码为 `4`，仍需解析 `stdout` 中的 `status` 与 `results`。
- `posts fetch`：默认写入一条规范 `posts` 记录，不新增监控账号，也不写时间线事件；`--no-save` 只拉取并输出，不落库。
- `account rm`：删除账号及其时间线事件，保留规范帖子；`group rm`：删除分组及成员关系，保留账号和帖子。
- `account import` 中途失败时，之前已处理的分组和账号仍会保留，但命令报错，不输出成功结果 JSON。

全部参数、时间语法与全局配置优先级见 [references/commands.md](references/commands.md)；JSON 响应字段与解读见 [references/output.md](references/output.md)；数据源、Sync/抓取异常排查与上游限制见 [references/providers.md](references/providers.md)。在 xwatch 源码仓库内工作时，CLI 契约以仓库的 `docs/agents/interfaces.md` 为准。
