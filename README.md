# xwatch

xwatch 是本地单机的 X 账号分组监控工具：从公开账号采集时间线，将帖子与事件保存在 SQLite，并提供无状态查询。一个账号可以属于多个分组；原创、引用、纯转发和回复分别记录为时间线事件，同一帖子只存一份。

> [!IMPORTANT]
> **原 FxEmbed 时间线接口已失效，xwatch 已将默认数据源切换为 Teapawt RSS。**
> 新源无需登录、API Key 或付费订阅。升级后若仍指定了 FxEmbed，请按[数据源切换说明](#数据源)更新配置。

## 安装

Linux / macOS 推荐使用安装脚本，默认安装到 `~/.local/bin/xwatch`，无需 `sudo`：

```bash
curl -fsSL https://raw.githubusercontent.com/mochenya/xwatch/main/install.sh | sh
```

可指定版本或安装目录：

```bash
curl -fsSL https://raw.githubusercontent.com/mochenya/xwatch/main/install.sh \
  | sh -s -- --version v0.1.0 --install-dir "$HOME/.local/bin"
```

安装脚本会校验 Release 中的 `checksums.txt` 并原子替换目标文件；若安装目录不在 `PATH` 中，会提示需要添加的环境变量。

也可以使用 Go 1.27.4 或更高版本在源码目录执行 `go install ./cmd/xwatch`、`make build` 生成 `bin/xwatch`，或从 GitHub Releases 手动下载对应平台归档（Linux/macOS 的 `amd64`、`arm64` 与 Windows 的 `amd64`）。

运行 `xwatch version` 查看版本、提交与构建时间；运行 `xwatch --help` 或 `xwatch <命令> --help` 查看参数。

安装脚本可直接安装已发布的 `v0.1.0`；内置的 `xwatch update` 命令从下一个发布版本开始提供。升级时先检查再更新：

```bash
xwatch update --check
xwatch update
```

`xwatch update` 仅支持 Linux/macOS，会校验下载归档的 SHA-256 并原子替换当前可执行文件；正在运行的 MCP Server 需要重启后才会使用新版本。

### Agent 安装

把下面这句话发给 Agent 即可：

> 阅读 [README.md](https://github.com/mochenya/xwatch/blob/main/README.md) 和 [SKILL.md](https://github.com/mochenya/xwatch/blob/main/skills/xwatch-cli/SKILL.md)，帮我安装 xwatch。

## 快速开始

```bash
xwatch group add ai --desc 'AI 相关账号'
xwatch account add example --group ai
xwatch sync --group ai
xwatch posts list --group ai --from 7d
xwatch posts fetch https://x.com/example/status/1234567890
xwatch account export > accounts.json
xwatch account import accounts.json
```

将 `example` 替换为要监控的公开账号。同步需要网络；首次默认只抓取一页，增量默认最多五页，可通过 `--max-pages` 调整。查询、名单管理及导入导出使用本地数据库。删除分组会保留账号；删除账号会删除其时间线事件，但保留帖子。

业务结果以 JSON 输出到标准输出，诊断和日志输出到标准错误；`--compact` 可输出单行 JSON。同步部分账号失败时仍输出完整结果，并返回退出码 4；其他退出码见 [CLI 契约](docs/agents/cli.md)。

## 数据源

默认实例为 `https://nitter.cf`。升级后可运行 `xwatch config show`，确认生效的 `provider` 为 `teapawt`。

- **未指定数据源**的用户无需修改配置。单独保留旧的 `[fxembed]` 配置段不会启用旧源。
- **显式指定了旧源**的用户请把 TOML 顶层的 `provider = "fxembed"` 改为 `provider = "teapawt"`。若设置了环境变量 `XWATCH_PROVIDER=fxembed`，请移除它或改为 `teapawt`，环境变量优先于配置文件。

切换数据源无需迁移数据库或重新添加账号。FxEmbed 适配器仅为兼容旧配置而保留，RSS 请求失败时不会自动回退到旧源。

RSS 的回复覆盖、视频、翻页和文章补全存在限制，详见 [RSS 与 FxEmbed 的差异](docs/agents/teapawt.md)。

## 配置

默认配置文件为 `~/.config/xwatch/config.toml`，默认数据库为 `~/.local/share/xwatch/xwatch.db`；设置 `XDG_CONFIG_HOME` 和 `XDG_DATA_HOME` 可更改默认目录。配置文件可省略；`xwatch config show` 查看合并结果。优先级为命令行参数、环境变量、配置文件、内置默认值。

```toml
db = "~/.local/share/xwatch/xwatch.db"

provider = "teapawt"

[teapawt]
base_url = "https://nitter.cf"
user_agent = "xwatch/0.1"
timeout = "15s"
request_interval = "1s"

[sync]
concurrency = 2
default_max_pages = 5
hydrate_articles = true

[log]
level = "info"
format = "text"

[mcp]
listen = "127.0.0.1:8080"
path = "/mcp"
token = ""
trusted_proxy = false
allowed_hosts = []
allowed_origins = []
```

数据源可用 `XWATCH_PROVIDER` 选择。Teapawt 的环境变量为 `XWATCH_TEAPAWT_BASE_URL`、`XWATCH_TEAPAWT_USER_AGENT`、`XWATCH_TEAPAWT_TIMEOUT` 和 `XWATCH_TEAPAWT_REQUEST_INTERVAL`。只校验所选数据源的连接配置。

全局参数包括 `--config`、`--db`、`--log-level`、`--log-format` 和 `--compact`。对应环境变量分别为 `XWATCH_CONFIG`、`XWATCH_DB`、`XWATCH_LOG_LEVEL`、`XWATCH_LOG_FORMAT`；其他配置可用 `XWATCH_FXEMBED_BASE_URL`、`XWATCH_FXEMBED_USER_AGENT`、`XWATCH_FXEMBED_TIMEOUT`、`XWATCH_FXEMBED_REQUEST_INTERVAL`、`XWATCH_SYNC_CONCURRENCY`、`XWATCH_SYNC_DEFAULT_MAX_PAGES`、`XWATCH_SYNC_HYDRATE_ARTICLES` 及 `XWATCH_MCP_LISTEN`、`XWATCH_MCP_PATH`、`XWATCH_MCP_TOKEN`、`XWATCH_MCP_TRUSTED_PROXY`、`XWATCH_MCP_ALLOWED_HOSTS`、`XWATCH_MCP_ALLOWED_ORIGINS`、`XWATCH_MCP_ALLOW_INSECURE_NO_AUTH` 覆盖。

## MCP Server

`xwatch` 内置 Model Context Protocol 服务，支持本地 `stdio` 与远程无状态 `Streamable HTTP`（兼容 MCP `2026-07-28` 及 `2025-11-25` 等旧版客户端），详见 [MCP 契约](docs/agents/mcp.md)：

```bash
# 本地 Agent 通过 stdio 直连
xwatch mcp stdio

# 远程 Streamable HTTP（本机监听 + 固定 Bearer Token，供 Caddy/Nginx 反代到公网）
XWATCH_MCP_TOKEN="your-secret-token" xwatch mcp http \
  --listen 127.0.0.1:8080 \
  --trusted-proxy \
  --allowed-hosts mcp.example.com
```

远程客户端连接 `https://mcp.example.com/mcp` 时附带请求头 `Authorization: Bearer your-secret-token`；健康检查路由为 `GET /healthz`。使用 Nginx 反代时建议对 `/mcp` 配置 `proxy_buffering off;` 以保留同步时的 SSE 进度推送。

导入文件格式与 `account export` 一致：

```json
{
  "groups": [{"name": "ai", "description": "AI 相关账号"}],
  "accounts": [{"username": "example", "groups": ["ai"], "active": true}]
}
```

已绑定账号导出时包含可选的字符串字段 `platform_id`。请只从可信名单恢复该字段，后续同步将按此 ID 跟踪账号。省略时保留已有绑定，用户名与已有 ID 冲突时拒绝导入该账号。

导入会先处理分组，再逐个处理账号；如中途失败，之前成功处理的内容仍会保留。对已有账号再次导入会更新启用状态并追加分组关系。

## 开发验证

`make check` 执行格式检查、静态检查、离线竞态测试和构建。可通过 `XWATCH_LIVE_ACCOUNT=<公开账号> make test-live` 单独验证真实数据源；该测试不包含在默认门禁中。
