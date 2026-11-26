# Go 语言规范

本文件只定义本项目遵循的 Go 语言编码与注释习惯，不包含项目业务规则（见 [project-rules.md](project-rules.md)）。

## 注释规范（中文 Go Doc Comments）

- **统一使用简体中文**，语法遵循 Go 官方 `go doc` 规范（紧贴声明上方、不空行）。
- **导出声明（package / type / func / const）**：以被注释符号名开头，写清用途与关键调用契约（并发安全、错误条件、边界限制），不复述显而易见的签名。
  ```go
  // Engine 协调监控分组、单次同步与无状态时间线查询。
  type Engine interface { ... }

  // Sync 对指定范围执行单次同步，单账号失败不会中断同批次其余账号。
  func (e *engine) Sync(ctx context.Context, req SyncRequest) (SyncResult, error)
  ```
- **行内实现注释只写 Why**：只解释为什么这样设计、防什么边界问题或依赖什么不变量，不描述代码字面动作。
- **严格自包含**：注释内容必须让读者仅凭代码就能理解，**禁止在注释中引用任何外部文档标识、编号或路径**。
  ```go
  // 记录本次同步已见过的事件键，因为上游时间线第二页与第一页存在大量帖子重叠，
  // 避免将本次刚写入的记录误判为历史水位而提前终止翻页。
  ```

## 错误处理

- 跨函数或跨层传递错误时，使用 `fmt.Errorf("操作描述: %w", err)` 保留原始错误链。
- 业务判断使用 `errors.Is` / `errors.As` 匹配 `domain` 哨兵错误，禁止通过比对错误字符串做分支判断。
- `internal/` 下禁止调用 `os.Exit`，也禁止用 `panic` 处理可预期的运行时错误；进程退出码统一在 `cmd/xwatch/main.go` 映射。

## Context、时间与并发

- 所有涉及 I/O、网络或数据库的方法，首参必须是 `ctx context.Context`，不得将 `context` 存入结构体字段。
- 内部时间处理统一使用 UTC `time.Time`；需要测试可控时间时通过函数字段（如 `now func() time.Time`）注入，而非直接硬编码 `time.Now()`。
- 并发任务必须有界且监听 `ctx.Done()`，避免启动无取消机制的 goroutine。

## 测试写法

- 多场景用例优先采用表驱动测试（table-driven tests）配合 `t.Run` 子测试。
- 通过对外暴露的接口断言可观测行为与返回结果，不测试私有辅助函数的内部细节。
- 临时目录或清理动作使用 `t.TempDir()` 与 `t.Cleanup(...)`。
