# 数据源与同步排障

CLI 当前可用的数据源只有两种：默认的 Teapawt RSS，以及为兼容旧配置保留的 FxEmbed。以 `xwatch config show` 的 `provider` 字段为准，不要因为配置里同时出现 `teapawt` 和 `fxembed` 两段就认为两者都在使用。

## 默认：Teapawt RSS（`provider = "teapawt"`）

- 默认实例 `https://nitter.cf`，无需登录、API Key 或付费订阅。实例故障时可切换公共实例，例如设置环境变量 `XWATCH_TEAPAWT_BASE_URL=https://teapaw.org`，或在配置文件 `[teapawt]` 中改 `base_url`；环境变量优先于配置文件。
- 时间线同步读取账号资料页和 `/{username}/rss` 并沿游标翻页；单帖与文章通过 `/i/status/{id}`、同实例嵌入接口和公开文章页补全。首次绑定依赖公开资料页或可验证的本人帖子来确认平台数字 ID，无法验证身份的账号可能绑定失败；已有 `platform_id` 可从可信导出文件恢复。
- 默认配置：每客户端请求间隔 1 秒（`teapawt.request_interval`）、超时 15 秒（`teapawt.timeout`）、同步并发 2（`sync.concurrency`）。遇到上游限流时错误会直接返回，不会静默重试到成功。
- 已知内容限制：
  - RSS 可能包含回复，但不保证覆盖全部回复；
  - 外部作者的平台 ID 和昵称可能缺失；RSS 通常没有父帖 ID，单帖查询可从可见对话上下文推断；
  - 媒体只保留上游暴露的地址，视频通常只有缩略图；
  - 长帖、外链或文章正文可能不完整；文章正文按 `hydrate_articles` 策略补全，同步补全失败时保留预览，旧库误标为完整的残缺正文可用 `posts fetch` 修复。
- 这些限制解释“为什么某条回复没查到”“为什么视频只有缩略图”“为什么正文是预览”；回答时应如实说明，不要断言上游不存在该内容。

## 旧版：FxEmbed（`provider = "fxembed"`）

- 原 FxEmbed 时间线接口已失效，默认值已切换为 `teapawt`。只有显式配置顶层 `provider = "fxembed"` 或环境变量 `XWATCH_PROVIDER=fxembed` 才会选用旧源；单独保留 `[fxembed]` 配置段不会启用它。
- RSS 请求失败时不会自动回退到 FxEmbed，也不会自动切换实例。需要切回时改配置或环境变量，再用 `config show` 确认。

## 排障顺序

1. `xwatch config show --compact`：核对实际 `provider`、对应源的 `base_url`/`timeout`/`request_interval`，以及 `db` 和 `config_path`。`mcp.token` 脱敏显示为 `[REDACTED]`，不代表配置错误。
2. 复现失败命令时加 `--log-level debug`（日志只在 `stderr`，需要机器解析可加 `--log-format json`）；`stdout` 的 JSON 仍是业务结果。
3. `sync` 失败时同时看 `stdout` 的 `status`、`results[].error` 和退出码：退出码 `4` 是部分账号失败（`partial`），`1` 可能是全部失败或其他运行错误；失败账号的其它账号结果仍然有效。
4. 只验证单帖上游抓取、不想写入本地库时用 `xwatch posts fetch <id|url> --no-save --no-media`。它仍会联网，且不写入 `posts`、监控名单或时间线事件。
5. 若是实例不可用或限流，按第 1 步切换 `XWATCH_TEAPAWT_BASE_URL` 后重试；不要改用自动回退或未配置的数据源。

协议细节和实例切换背景见仓库文档 [Teapawt 数据源](https://github.com/mochenya/xwatch/blob/main/docs/agents/architecture.md#teapawt-rss-数据源) 与 [README 配置](https://github.com/mochenya/xwatch/blob/main/README.md#配置)。
