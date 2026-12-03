package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
)

// ParseTimeExpr 解析 RFC3339、UTC 日期（YYYY-MM-DD）或相对时长（如 24h、7d）。
// 当 end 为 true 且输入为日期时，会将时间补齐到当天 UTC 23:59:59。
func ParseTimeExpr(value string, end bool, now time.Time) (*time.Time, error) {
	s := strings.TrimSpace(value)
	if s == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		v := t.UTC()
		return &v, nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		if end {
			t = t.Add(24*time.Hour - time.Second)
		}
		return &t, nil
	}
	var d time.Duration
	var err error
	if strings.HasSuffix(s, "d") {
		var n int64
		n, err = strconv.ParseInt(strings.TrimSuffix(s, "d"), 10, 32)
		if err == nil && n > 0 && n <= int64((1<<63-1)/int64(24*time.Hour)) {
			d = time.Duration(n) * 24 * time.Hour
		} else {
			err = fmt.Errorf("天数无效")
		}
	} else {
		d, err = time.ParseDuration(s)
	}
	if err == nil && d > 0 {
		v := now.UTC().Add(-d)
		return &v, nil
	}
	return nil, fmt.Errorf("时间 %q 格式无效：支持 RFC3339、YYYY-MM-DD、24h 或 7d: %w", value, domain.ErrInvalidArgument)
}
