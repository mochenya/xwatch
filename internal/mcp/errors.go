package mcp

import (
	"errors"
	"fmt"

	"github.com/mochenya/xwatch/internal/domain"
)

// formatToolError 将领域哨兵错误转换为对 Agent 可操作的中文提示。
// 返回普通 Go error 后，MCP SDK 会将其封装为 CallToolResult{IsError: true}。
func formatToolError(action string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, domain.ErrInvalidArgument):
		return fmt.Errorf("%s失败（参数无效）：%v。请根据工具参数说明修正入参后重试", action, err)
	case errors.Is(err, domain.ErrNotFound):
		return fmt.Errorf("%s失败（目标不存在）：%v。可先调用 list_groups、list_accounts 或 query_timeline 确认目标标识", action, err)
	case errors.Is(err, domain.ErrRateLimited):
		return fmt.Errorf("%s失败（上游触发限流）：%v。请稍后重试，或缩小同步范围（指定单个 group 或 account）", action, err)
	case errors.Is(err, domain.ErrUpstreamUnavailable):
		return fmt.Errorf("%s失败（上游数据源暂不可用）：%v。如需查看历史内容，可直接调用 query_timeline 或 get_post 查询本地缓存", action, err)
	default:
		return fmt.Errorf("%s失败：%v", action, err)
	}
}
