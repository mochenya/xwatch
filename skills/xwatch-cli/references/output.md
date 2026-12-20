# xwatch 查询输出说明

CLI 把业务结果以 JSON 写到 `stdout`，日志只写 `stderr`。时间字段均为 UTC 的 RFC3339 字符串（通常以 `Z` 结尾）。被省略的可选字段（如空的 `media`、无引用时的 `quoted_post`、未绑定时的 `platform_id`）不是错误；空列表通常输出 `[]`。

## posts list

`xwatch posts list` 返回一个对象：

```json
{
  "query": {
    "group": "ai-companies",
    "event_types": ["quote"],
    "time_field": "published",
    "from": "2026-12-13T00:00:00Z",
    "keyword": "M4",
    "include_media": false,
    "limit": 20,
    "offset": 0
  },
  "total": 3,
  "count": 1,
  "items": [
    {
      "id": 21,
      "type": "quote",
      "account": {"platform_id": "1875078099538423808", "username": "MiniMax_AI", "display_name": "MiniMax (official)"},
      "discovered_at": "2026-12-04T01:00:57Z",
      "post": {
        "id": "2128626728973271071",
        "url": "https://x.com/MiniMax_AI/status/2128626728973271071",
        "author": {"platform_id": "1875078099538423808", "username": "MiniMax_AI", "display_name": "MiniMax (official)"},
        "content": "M4 is now live ...",
        "published_at": "2026-12-03T23:05:34Z",
        "quoted_post": {
          "id": "2128580385726677045",
          "url": "https://x.com/openart_ai/status/2128580385726677045",
          "author": {"platform_id": "1558480016286965762", "username": "openart_ai", "display_name": "OpenArt"},
          "content": "Introducing ...",
          "published_at": "2026-12-03T20:01:25Z"
        }
      }
    }
  ]
}
```

字段解读：

- `query` 是实际执行的过滤条件；未设置的条件会省略，`limit`、`offset`、`time_field` 总是出现。
- `total` 是满足全部过滤条件的时间线事件总数（分页之前）；`count` 等于 `len(items)`。`total > count` 表示还有后续页，用 `offset += count` 继续取。
- `items[].id` 是本地时间线事件 ID；`items[].post.id` 才是 X 帖子 ID。同一帖子被多个账号转发或重复出现在不同账号的时间线时，会对应多个事件。
- `account` 是产生该事件的监控账号；`post.author` 是帖子作者。`repost` 时 `post.author` 通常不是 `account`；`quote` 时 `post` 是监控账号的评论帖，原帖在 `quoted_post`。
- `type` 为 `original`（原创）、`quote`（引用）、`repost`（纯转发）、`reply`（回复）。`reply` 的 `post.reply_to_post_id` 给出被回复帖 ID，但响应不包含被回复帖的正文。
- `post.media` 默认存在才出现，元素为 `{"type": "...", "url": "..."}`；`--no-media` 时主帖和引用链都不含媒体。
- `quoted_post` 最多两层；没有引用时省略。`items` 按所选时间字段倒序排列。
- `content` 是归一化后的可读正文，可能包含链接或话题文本；做回答时优先引用它和 `url`，不要把 `repost` 的原帖误说成监控账号自己写的。

## posts get / posts fetch

`xwatch posts get` 与 `xwatch posts fetch` 直接返回单个帖子对象（没有 `query`/`items` 包装）：

```json
{
  "id": "2128626728973271071",
  "url": "https://x.com/MiniMax_AI/status/2128626728973271071",
  "author": {"platform_id": "1875078099538423808", "username": "MiniMax_AI", "display_name": "MiniMax (official)"},
  "content": "M4 is now live ...",
  "published_at": "2026-12-03T23:05:34Z",
  "media": [{"type": "photo", "url": "https://..."}],
  "quoted_post": {"id": "...", "url": "...", "author": {}, "content": "...", "published_at": "..."}
}
```

- `posts get` 只读本地数据库；找不到时退出码 `3`，说明本地库没有这条帖子，不能推断它在 X 上不存在。
- `posts fetch` 先访问上游并返回最新拉取结果，默认落库；`--no-save` 只输出不保存。`--no-hydrate-articles` 会跳过被引用文章正文补全，此时正文可能是截断预览。
- `reply_to_post_id` 仅在帖子是回复时出现。

## 名单查询

### group list

返回分组数组（按名称排序）：

```json
[
  {"id": 1, "name": "ai-companies", "description": "AI 公司官方账号", "created_at": "2026-12-01T06:58:28Z", "account_count": 10}
]
```

`account_count` 统计该分组下全部账号，包含停用账号。列表为空时输出 `[]`。

### account list

返回账号数组（按用户名排序）：

```json
[
  {
    "id": 10,
    "platform_id": "1753339277386342400",
    "username": "Alibaba_Qwen",
    "display_name": "Qwen",
    "active": true,
    "last_synced_at": "2026-12-04T01:00:57Z",
    "created_at": "2026-12-01T07:20:48Z",
    "updated_at": "2026-12-04T01:00:57Z",
    "groups": ["ai-companies"]
  }
]
```

- `platform_id` 是稳定的平台数字 ID，未绑定时省略；`username` 是当前用户名，用户可能改名，跨时间辨认账号优先用 `platform_id`。
- 默认只返回 `active: true` 的账号；用户问全部或停用账号时加 `--all`。`--group` 排除不在该分组的账号。
- 从未同步过时没有 `last_synced_at`；`groups` 为 `[]` 表示尚未加入任何分组。

## config show 与 version

`xwatch config show` 返回合并后的最终配置对象，顶层包含 `config_path`、`db`、`provider`、`teapawt`、`fxembed`、`sync`、`log`、`mcp`。`mcp.token` 非空时被替换为 `[REDACTED]`，不要尝试还原或向用户索要原值；回答“实际用的库/配置”时直接引用 `config_path` 与 `db`。

`xwatch version` 返回：

```json
{"version": "v0.1.0", "commit": "abc1234", "date": "2026-12-16T13:38:03Z"}
```

## 写入命令的结果

- `group add` 返回分组对象；`account add` 返回账号对象（字段同上）。
- `group rm`、`account rm` 返回 `{"deleted": "<传入的标识>"}`。
- `account export` 返回 `{"groups": [...], "accounts": [...]}`；`account import` 成功时返回 `{"groups": N, "accounts": N}` 计数。导入中途失败时只输出错误到 `stderr`，但此前成功处理的条目已经保留。
- `sync` 返回同步汇总：`scope`（`all`、`group:<name>` 或 `account:<标识>`）、`status`（`completed`、`partial`、`failed`）、开始/结束时间、`accounts_total`/`accounts_succeeded`/`accounts_failed`、`new_posts`、`new_events`，以及每个账号的 `results`（含 `account`、`status`、`pages`、`new_posts`、`new_events`、`error`）。`partial` 时退出码为 `4` 但 `stdout` 已给出完整结果；`failed` 时退出码为 `1`。
