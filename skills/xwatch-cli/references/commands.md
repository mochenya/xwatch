# xwatch 命令参考

## 全局参数与配置

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `--config <path>` | `XWATCH_CONFIG` | `~/.config/xwatch/config.toml` | TOML 配置文件；默认目录受 `XDG_CONFIG_HOME` 影响 |
| `--db <path>` | `XWATCH_DB` | `~/.local/share/xwatch/xwatch.db` | SQLite 数据库；默认目录受 `XDG_DATA_HOME` 影响 |
| `--log-level <lvl>` | `XWATCH_LOG_LEVEL` | `info` | `debug\|info\|warn\|error`，作用于 `stderr` |
| `--log-format <fmt>` | `XWATCH_LOG_FORMAT` | `text` | `text\|json`，作用于 `stderr` |
| `--compact` | 无 | 关闭 | 输出紧凑单行 JSON（默认缩进） |

- 合并优先级：命令行参数 > 环境变量 > 配置文件 > 内置默认值。TOML 顶层 `db` 也能覆盖数据库路径，但会被 `XWATCH_DB` 和 `--db` 覆盖。
- `xwatch config show` 输出合并后的最终配置，包含实际生效的 `config_path` 和 `db`，不打开数据库；非空的 `mcp.token` 显示为 `[REDACTED]`。排查“为什么查到的不是这个库”时先看它。
- `config show` 只反映当前进程看到的配置：刚在别的终端改过 `XDG_DATA_HOME` 时，确认变量已导出，或临时指定后再查（`XDG_DATA_HOME=/path xwatch config show`）。`config_path` 指向的文件不存在时，生效的是内置默认值叠加环境变量与参数。
- `xwatch version` 输出构建版本、提交和构建时间，不读取配置，也不打开数据库。

数据源选择、实例切换和同步排障见 [providers.md](providers.md)。

## 查询命令

### 帖子查询

`xwatch posts list [flags]` 无状态查询已采集的时间线事件：

| 参数 | 取值与行为 |
| --- | --- |
| `--group <name>` | 按分组过滤；分组不存在时退出码 `3` |
| `--account <username\|platform_id>` | 按监控账号过滤 |
| `--type <list>` | `original,quote,repost,reply` 的逗号组合；不传不过滤类型 |
| `--time-field <field>` | `published`（默认，帖子发布时间）或 `discovered`（首次采集入库时间） |
| `--from <time>` / `--to <time>` | 生效时间字段的闭区间；两种都支持 RFC3339、`YYYY-MM-DD`、`24h`、`7d`。日期按 UTC 解释：`--from` 补当天 `00:00:00`，`--to` 补当天 `23:59:59`；相对时长从当前时间向前推算 |
| `--keyword <text>` | 只在帖子正文 `post.content` 中做忽略大小写的子串匹配，不匹配作者名或被引用帖正文 |
| `--no-media` | 不返回 `media`，同时作用于引用链上的帖子 |
| `--limit <N>` | 每页条数，1–200，默认 50 |
| `--offset <N>` | 跳过的事件数，默认 0；与 `--limit` 配合翻页 |

时间和类型过滤只针对该时间线事件；`quote` 事件不会因为被引用原帖的发布时间落进区间而被命中。`--from` 晚于 `--to` 是参数错误（退出码 `2`）。

```bash
xwatch posts list --group ai-companies --from 7d --type quote,repost --keyword M4 --no-media --limit 20 --compact
xwatch posts list --account MiniMax_AI --time-field discovered --from 2026-12-01 --to 2026-12-03
```

`xwatch posts get <post-id|url> [--no-media]` 从本地库读取单条规范帖子及最多两层引用上下文：

- 接受纯数字帖子 ID，或含 `/status/<id>` 的 X/Twitter 状态链接（也接受 `fxtwitter.com`、`vxtwitter.com`、`fixupx.com`、`fixvx.com`）。
- 不要求帖子来自监控账号的时间线；只要 `posts` 表里存在就能取到。
- 不支持 `/i/article/<id>` 链接，此时是参数错误（退出码 `2`）；本地不存在时退出码 `3`。
- `--no-media` 递归去掉主帖与引用链的 `media`。

```bash
xwatch posts get https://x.com/MiniMax_AI/status/2128626728973271071 --no-media
```

### 名单查询

```bash
xwatch group list
xwatch account list --group ai-companies
xwatch account list --all
```

- `group list` 列出全部分组和 `account_count`（包含停用账号）。
- `account list` 默认只列启用账号，`--all` 包含停用账号，`--group` 按分组过滤；分组不存在时退出码 `3`。
- `config show` 用于核对最终配置和实际路径。

## 写入与联网命令

这些命令会修改本地数据库或访问上游，按 `SKILL.md` 的授权边界使用。

| 命令 | 核心参数 | 副作用与注意事项 |
| --- | --- | --- |
| `xwatch sync` | `--account <u\|id>`、`--group <name>`、`--max-pages <N>`、`--no-hydrate-articles` | 不指定范围时同步全部启用账号；`--group` 只选该分组的启用账号；`--account` 指定单个账号；`--account` 与 `--group` 互斥。首次同步默认只拉 1 页，增量默认最多 5 页；`--max-pages 0` 表示按该默认规则执行。需要网络 |
| `xwatch posts fetch <id\|url>` | `--no-save`、`--no-media`、`--no-hydrate-articles` | 需要网络，直接向上游拉取单帖。默认写入/升级 `posts` 表，不添加监控账号，也不写时间线事件；`--no-save` 不落库 |
| `xwatch group add <name> --desc <text>` | `--desc` 可选 | 新建分组或更新已有分组描述 |
| `xwatch group rm <name>` | 无 | 删除分组及其成员关系，保留账号与帖子；不存在时退出码 `3` |
| `xwatch account add <username>` | `--group <g1,g2>`、`--inactive` | 新建或更新账号并追加分组（不移除已有分组）；已有账号会同时更新启用状态；用户名允许带前导 `@`；不传 `--inactive` 即启用；引用的分组必须已存在 |
| `xwatch account rm <username\|platform_id>` | 无 | 删除账号及全部时间线事件，保留规范帖子；不存在时退出码 `3` |
| `xwatch account import <file\|->` | 无 | 从文件或 `stdin` 读取 `{groups, accounts}`；先处理分组再逐个处理账号。重复导入是幂等的并追加分组关系；中途失败时此前已处理的条目保留，命令报错且不输出结果 JSON |
| `xwatch account export` | 无 | 导出全部（含停用）分组与账号，格式可直接再导入；不含时间线内容和帖子 |

`account import` 与 `account export` 的 JSON 形状：

```json
{
  "groups": [{"name": "ai", "description": "AI 相关账号"}],
  "accounts": [{"platform_id": "1234567890", "username": "example", "groups": ["ai"], "active": true}]
}
```

`platform_id` 是可选的平台数字 ID，导出时仅在账号已绑定时出现；只从可信名单恢复。省略它不会覆盖已有绑定；用户名或 ID 与已有绑定冲突时该账号导入失败。
