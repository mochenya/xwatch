# 开发工作流与常用命令

## 推荐开发顺序（纵向切片）

1. `internal/domain` + `internal/config`：确定核心模型、哨兵错误与 TOML/ENV/Flag 配置加载。
2. `internal/store` + `internal/store/sqlite`：落地 5 张表迁移、单事务写入与查询 SQL，配 `:memory:` SQLite 单测。
3. `internal/provider` + `internal/provider/teapawt`：落地 HTTP 抓取、内容归一化与 `httptest` 契约测试。
4. `internal/app`：落地 `Engine`（分组、账号与 JSON 导入、同步翻页算法、查询组装），配内存 SQLite + `FakeProvider` 集成测试。
5. `internal/cli` + `cmd/xwatch`：落地 Cobra 命令树、JSON 输出、退出码映射与端到端冒烟测试。

## 单次任务闭环

1. 动代码前，通过 [INDEX.md](INDEX.md) 确认受影响的接口与规范。
2. 按模块/纵向切片实现功能并补充离线测试；排障或核验真实接口响应时，允许使用真实账号运行 `make test-live` 或以临时 `XWATCH_DB` 跑真实 CLI 冒烟。
3. 每个模块完成后先通过格式化、静态检查与离线测试，再**按模块单独创建 Git Commit**（避免把多个模块揉成一个大提交）。
4. 全部变更收尾前执行 `make check`；若变更了接口契约、Schema、CLI 参数或核心规则，按 [doc-standards.md](doc-standards.md) 顺手更新对应文档。

## 常用命令（`Makefile`）

| 命令 | 实际执行 | 用途 |
| --- | --- | --- |
| `make fmt` | `gofmt -w .` | 格式化全部 Go 源码 |
| `make vet` | `go vet ./...` | 运行 Go 静态检查 |
| `make test` | `go test -race ./...` | 运行全部离线测试并启用竞态检测 |
| `make test-live` | `go test -tags=live -v ./internal/provider/fxembed/...` | 仅探测旧版 FxEmbed，不验证当前默认的 Teapawt RSS |
| `make build` | `go build -o bin/xwatch ./cmd/xwatch` | 构建本地可执行文件 |
| `make check` | `fmt-check + vet + test + build` | **开发/提交前必跑的一键门禁** |

## 版本发布

- 版本号的唯一来源是 Git tag（`vX.Y.Z`），不在仓库内维护版本文件；GoReleaser 通过 `-ldflags` 将 tag、提交哈希与提交时间注入 `internal/version`。未注入时 `xwatch version` 回退读取 Go 模块构建信息（无可用信息时显示 `dev`），`go install ...@vX.Y.Z` 因此也能显示正确版本。
- 推送代码到 `main` 或创建 Pull Request 时，`.github/workflows/ci.yml` 自动执行 `make check`。
- 推送 `v*` tag 时，`.github/workflows/release.yml` 先执行 `make check`，再由 GoReleaser 构建 Linux/macOS 的 `amd64`、`arm64` 与 Windows 的 `amd64` 归档、`checksums.txt` 并创建 GitHub Release。已推送的 tag 不再移动，修复问题发布新的补丁版本。
- 本地预演发布产物可运行 `go run github.com/goreleaser/goreleaser/v2@latest release --snapshot --clean`，产物位于 `dist/`（已忽略）。
- 根目录 `install.sh` 与 `xwatch update` 都依赖 Release 归档命名 `xwatch_<version>_<os>_<arch>.tar.gz` 与 `checksums.txt`，修改 GoReleaser 归档规则时必须同步检查两者。可用 `sh install.sh --version <tag> --install-dir <临时目录>` 离线验证安装脚本的下载、校验与安装流程（会访问真实 GitHub Release）。

## Conventional Commits 规范

提交信息统一格式：

```text
<type>(<scope>): <subject>
```

- **常用 `type`**：
  - `feat`：新增功能
  - `fix`：修复缺陷
  - `refactor`：不改变外部行为的重构
  - `test`：补充或调整测试
  - `docs`：更新文档
  - `chore`：构建脚本、依赖或工程杂项
- **常用 `scope`**：`domain`、`config`、`store`、`fxembed`、`sync`、`query`、`cli`、`docs`、`build`
- **书写要求**：`<subject>` 简洁明确、使用祈使语义、末尾不加句号；单次提交只聚焦一件事。
- **示例**：
  - `feat(sync): add cursor pagination with per-run dedup`
  - `fix(fxembed): hydrate full article blocks via status endpoint`
  - `docs(cli): document relative duration syntax for time flags`
