# Teapawt RSS 与 FxEmbed 的差异

原 FxEmbed 时间线接口已失效，默认源已切换为 `teapawt`。当前使用 [nitter.cf](https://nitter.cf)。[上游 README](https://github.com/4cuck/teapawt#readme) 允许抓取列出的公共实例。[实例状态](https://status.d420.net/) 只能反映监控结果。遇到实例故障，可用 `XWATCH_TEAPAWT_BASE_URL=https://teapaw.org` 手动切换。配置示例见 [README](../../README.md#配置)。

## 请求流程

1. 首次按用户名读取公开资料页。优先从个人横幅的 `profile_banners/{id}/` 提取数字 ID。头像路径中的数字属于图片。无横幅时，从普通 RSS 选取本人帖子，调用同一实例公开的 [Mastodon 兼容嵌入接口](https://github.com/4cuck/teapawt/blob/master/src/routes/embed.rs) `/api/v1/statuses/{id}`，校验帖子 ID、作者用户名及作者数字 ID。无横幅且没有可验证本人帖子的账号无法首次绑定。迁移时可从可信的账号导出文件恢复已绑定的 `platform_id`，无需再次首次绑定。
2. 已绑定账号从 `/i/user/{id}` 跳转到当前资料页，随后使用最新用户名翻页。同一轮若发现账号 ID 冲突，停止该账号同步。
3. 每页请求资料 HTML 和 `/{username}/rss`，使用同一 `cursor`。下一页游标来自资料页的加载更多链接。两份响应可能缓存于不同时刻，存在重叠或遗漏的风险。无游标即停止。同步引擎按原有事件键去重。
4. 单帖查询用 `/i/status/{id}`，仅解析目标帖区域并核对 ID。额外请求一次同实例嵌入信息，校验帖子 ID 和用户名后补入作者 ID，失败时保留正文并省略 ID。识别到文章链接时从同一实例的公开文章页获取正文。以上流程不调用需要 Search Pass 的用户、搜索或帖子 JSON API。

## 数据差异

| 项目 | Teapawt RSS 的行为与限制 |
| --- | --- |
| 时间线 | 采用普通 RSS。它可包含回复，但无法保证覆盖全部回复。独立的 `with_replies/rss` 在实测中只返回回复，未与主时间线混合分页。 |
| 事件 | 从标题的转发、回复前缀及正文引用块分类，优先级与 FxEmbed 相同。置顶标签可能掩盖回复前缀。转发从原帖链接取 ID，忽略格式变化的 GUID。 |
| 作者与时间 | 本人帖子复用账号资料。外部作者的数字 ID 和昵称可能缺失。主帖取 RSS 的发布时间。引用块缺少时间时从现代 X 帖子 ID 推导，无法推导的历史引用会报错。 |
| 回复 | RSS 通常没有父帖 ID。单帖页可从可见对话上文推断，若上文缺失则留空。单帖查询可补齐缺失的父帖 ID。 |
| 内容 | 从 description 的 HTML 提取正文和最多两层引用。正文中的省略外链优先采用完整 HTTP(S) 目标。当前实例的 RSS 代理短链还原为 `https://t.co/`，不主动访问外站。媒体只保留上游暴露的地址，视频通常只有缩略图，无法保证原视频、外链展开或长帖完整。 |
| X Article | 识别到文章链接或 RSS 正文仅含一条 t.co 短链时标记为待核实预览，按现有 hydrate_articles 策略补全。同步补全失败时保留预览。带导语的普通短链不额外探测。旧库误标完整的文章可用 posts fetch 修复。 |
| 留底 | posts.raw_json 使用 JSON 对象封装 RSS 条目内部 XML 或单帖 HTML 片段，嵌套引用共用外层片段。 |
| 请求成本 | 每页两次逻辑请求，按 ID 跳转、首次无横幅校验及文章补全会增加请求。默认每个客户端共享 1 秒请求间隔，遇到限流时返回错误。 |

上游实现可查阅 [RSS 路由](https://github.com/4cuck/teapawt/blob/master/src/routes/rss.rs) 和 [RSS 渲染](https://github.com/4cuck/teapawt/blob/master/src/views/rss.rs)。公开页面结构变化时，优先检查资料卡、游标链接、单帖主区域及 RSS 标题前缀。离线测试使用本地 HTTP 服务，真实验证应指定临时数据库。
