# xwatch

一个本地单机的 X（Twitter）账号分组监控与内容更新采集系统，负责将关注账号的时间线动态采集入库，并为 CLI、MCP、RESTful API 等多种消费端提供统一查询能力。

## Language

**Group（分组）**:
用于按主题或用途组织多个 **Watched Account** 的命名集合；一个 **Watched Account** 可以同时属于多个 **Group**。
_Avoid_: Category, tag, list, folder

**Watched Account（监控账号）**:
用户主动加入监控范围的 X 账号，以不可变的平台数字用户 ID（`platform_id`）作为稳定标识，并记录当前 `@` 后的用户名（`username`）与展示昵称（`display_name`）。被转发或被引用帖子的外部作者若未加入监控，不属于 **Watched Account**。
_Avoid_: User, author, profile, target, handle

**Post（帖子）**:
X 平台上由唯一帖子 ID 标识的独立内容实体，包含归一化后的完整可读正文、作者信息快照、可选媒体链接，以及指向被引用或被回复 **Post** 的关联关系。同一条 **Post** 在库中只保存一份规范实体。
_Avoid_: Tweet, status, message, item

**Timeline Event（时间线事件）**:
某个 **Watched Account** 在其时间线上呈现出某条 **Post** 的一次具体动作记录（包括原创、引用、纯转发或回复）及被系统首次发现的时间。同一条 **Post** 可对应多条不同的 **Timeline Event**。
_Avoid_: Feed item, activity, update record

**Original Post（原创帖）**:
由 **Watched Account** 本人直接发布、非回复且不带引用的 **Post**（普通短帖、长帖及文章在归一化后均视为 **Original Post**）。
_Avoid_: Normal post, self post, note tweet

**Quote Post（引用帖）**:
**Watched Account** 在转发某条原 **Post** 时附带自己评论而生成的全新独立 **Post**，同时承载监控账号的评论正文与指向被引用原 **Post** 的关联。
_Avoid_: Retweet with comment, comment repost

**Repost（纯转发）**:
**Watched Account** 不附带个人评论、直接将他人或自己历史 **Post** 推送到本人时间线的行为；不会产生新的 **Post**，仅产生一条指向原 **Post** 的 **Timeline Event**。
_Avoid_: Retweet, forward, share

**Provider（数据源）**:
向上游平台获取 **Watched Account** 时间线与完整 **Post** 数据的可替换数据来源（默认 Teapawt RSS，保留旧版 FxEmbed 适配器），负责将上游协议细节归一化为数据源无关的领域数据。
_Avoid_: Scraper, crawler, fetcher, client
