package domain

import "errors"

// 业务错误用于在适配层映射稳定的失败语义。
var (
	ErrInvalidArgument     = errors.New("无效参数")
	ErrNotFound            = errors.New("目标不存在")
	ErrRateLimited         = errors.New("上游请求受到限流")
	ErrUpstreamUnavailable = errors.New("上游服务不可用")
)
