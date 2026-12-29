# xwatch

[![Release](https://img.shields.io/github/v/release/mochenya/xwatch)](https://github.com/mochenya/xwatch/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/mochenya/xwatch/ci.yml?branch=main)](https://github.com/mochenya/xwatch/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/mochenya/xwatch)](go.mod)
[![License: MITNC-1.0](https://img.shields.io/badge/License-MITNC--1.0-red.svg)](LICENSE)

本地单机的 X（Twitter）账号分组监控工具。从公开账号采集时间线到 SQLite，通过 CLI 与 MCP Server 提供无状态查询和多端接入。

## 特性

- **分组监控**：一个账号可以属于多个分组，支持按分组、账号、类型、时间与关键词筛选。
- **事件区分**：原创、引用、纯转发和回复分别记录为时间线事件，同一帖子在库中只存一份。
- **完整上下文**：引用帖与转发原帖作为独立帖子入库，长帖与 X Article 自动补全正文。
- **多端接入**：CLI 默认输出 JSON；内置 MCP Server，支持本地 stdio 与远程 Streamable HTTP。
- **本地优先**：纯 Go 编译的单二进制，内嵌 SQLite，无需 CGO、登录或 API Key。

## 安装

Linux / macOS 推荐使用安装脚本，默认安装到 `~/.local/bin/xwatch`，无需 `sudo`：

```bash
curl -fsSL https://raw.githubusercontent.com/mochenya/xwatch/main/install.sh | sh
```

指定版本或安装目录：

```bash
curl -fsSL https://raw.githubusercontent.com/mochenya/xwatch/main/install.sh \
  | sh -s -- --version v0.1.1 --install-dir "$HOME/.local/bin"
```

安装脚本会校验 Release 中的 `checksums.txt` 并原子替换目标文件；若安装目录不在 `PATH` 中，会提示需要添加的环境变量。

其他安装方式：

- **源码安装**：需要 Go 1.27.4 或更高版本，在源码目录执行 `go install ./cmd/xwatch`，或用 `make build` 生成 `bin/xwatch`。
- **手动下载**：从 [GitHub Releases](https://github.com/mochenya/xwatch/releases) 下载对应平台归档（Linux/macOS 的 `amd64`、`arm64`，Windows 的 `amd64`），用 `checksums.txt` 校验后解压使用。

运行 `xwatch version` 查看版本、提交与构建时间；运行 `xwatch --help` 或 `xwatch <命令> --help` 查看参数。

### Agent 安装

把下面这句话发给 Agent 即可：

> 阅读 [README.md](https://github.com/mochenya/xwatch/blob/main/README.md) 和 [SKILL.md](https://github.com/mochenya/xwatch/blob/main/skills/xwatch-cli/SKILL.md)，帮我安装 xwatch。

## 升级

`v0.1.1` 起内置 `xwatch update`，仅支持 Linux/macOS：

```bash
xwatch update --check   # 只检查是否有新版本
xwatch update           # 校验下载归档的 SHA-256 并原子替换当前可执行文件
```

正在运行的 MCP Server 需要重启后才会使用新版本。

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

业务结果以 JSON 输出到标准输出，诊断和日志输出到标准错误；`--compact` 可输出单行 JSON。同步部分账号失败时仍输出完整结果并返回退出码 `4`，其他退出码见 [CLI 契约](docs/agents/interfaces.md)。

## MCP Server

内置 Model Context Protocol 服务，支持本地 `stdio` 与远程无状态 `Streamable HTTP`（兼容 MCP `2026-07-28` 及 `2025-11-25` 等旧版客户端），详见 [MCP 契约](docs/agents/interfaces.md)。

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

## 数据源

默认使用 Teapawt RSS（默认实例 `https://nitter.cf`），无需登录、API Key 或付费订阅。运行 `xwatch config show` 可确认生效的 `provider`。

- **未指定数据源**：无需修改配置；单独保留旧的 `[fxembed]` 配置段不会启用旧源。
- **显式指定旧源**：请把 TOML 顶层的 `provider = "fxembed"` 改为 `provider = "teapawt"`。若设置了环境变量 `XWATCH_PROVIDER=fxembed`，请移除它或改为 `teapawt`（环境变量优先于配置文件）。

切换数据源无需迁移数据库或重新添加账号。FxEmbed 适配器仅为兼容旧配置而保留，RSS 请求失败时不会自动回退到旧源。RSS 的回复覆盖、视频、翻页和文章补全限制见 [Teapawt 数据源](docs/agents/architecture.md#teapawt-rss-数据源)。

## 配置

默认配置文件为 `~/.config/xwatch/config.toml`，默认数据库为 `~/.local/share/xwatch/xwatch.db`；设置 `XDG_CONFIG_HOME` 和 `XDG_DATA_HOME` 可更改默认目录。配置文件可省略；`xwatch config show` 查看合并结果。

优先级：**命令行参数 > 环境变量（`XWATCH_*`）> 配置文件 > 内置默认值**。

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

<details>
<summary>环境变量列表</summary>

- **全局**：`XWATCH_CONFIG`、`XWATCH_DB`、`XWATCH_PROVIDER`、`XWATCH_LOG_LEVEL`、`XWATCH_LOG_FORMAT`
- **Teapawt**：`XWATCH_TEAPAWT_BASE_URL`、`XWATCH_TEAPAWT_USER_AGENT`、`XWATCH_TEAPAWT_TIMEOUT`、`XWATCH_TEAPAWT_REQUEST_INTERVAL`
- **FxEmbed**：`XWATCH_FXEMBED_BASE_URL`、`XWATCH_FXEMBED_USER_AGENT`、`XWATCH_FXEMBED_TIMEOUT`、`XWATCH_FXEMBED_REQUEST_INTERVAL`
- **同步**：`XWATCH_SYNC_CONCURRENCY`、`XWATCH_SYNC_DEFAULT_MAX_PAGES`、`XWATCH_SYNC_HYDRATE_ARTICLES`
- **MCP**：`XWATCH_MCP_LISTEN`、`XWATCH_MCP_PATH`、`XWATCH_MCP_TOKEN`、`XWATCH_MCP_TRUSTED_PROXY`、`XWATCH_MCP_ALLOWED_HOSTS`、`XWATCH_MCP_ALLOWED_ORIGINS`、`XWATCH_MCP_ALLOW_INSECURE_NO_AUTH`

只校验所选数据源的连接配置。全局参数包括 `--config`、`--db`、`--log-level`、`--log-format` 和 `--compact`。

</details>

## 导入与导出

导入文件格式与 `account export` 一致：

```json
{
  "groups": [{"name": "ai", "description": "AI 相关账号"}],
  "accounts": [{"username": "example", "groups": ["ai"], "active": true}]
}
```

已绑定账号导出时包含可选的字符串字段 `platform_id`。请只从可信名单恢复该字段，后续同步将按此 ID 跟踪账号；省略时保留已有绑定，用户名与已有 ID 冲突时拒绝导入该账号。

导入会先处理分组，再逐个处理账号；如中途失败，之前成功处理的内容仍会保留。对已有账号再次导入会更新启用状态并追加分组关系。

## 开发验证

`make check` 执行格式检查、静态检查、离线竞态测试和构建。`make test-live` 仅探测旧版 FxEmbed（需 `XWATCH_LIVE_ACCOUNT=<公开账号>`），不在默认门禁中；验证当前默认 Teapawt 请用临时数据库路径运行真实 CLI。

## 文档

- [架构、数据源与演进方向](docs/agents/architecture.md)
- [CLI 与 MCP 契约](docs/agents/interfaces.md)
- [开发规范与流程](docs/agents/development.md)
- [Agent Skill](skills/xwatch-cli/SKILL.md)
- [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE)
