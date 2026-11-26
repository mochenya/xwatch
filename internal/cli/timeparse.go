package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
)

func parseTime(value string, end bool, now time.Time) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		v := t.UTC()
		return &v, nil
	}
	if t, err := time.Parse("2006-01-02", value); err == nil {
		if end {
			t = t.Add(24*time.Hour - time.Second)
		}
		return &t, nil
	}
	var d time.Duration
	var err error
	if strings.HasSuffix(value, "d") {
		var n int64
		n, err = strconv.ParseInt(strings.TrimSuffix(value, "d"), 10, 32)
		if err == nil && n > 0 && n <= int64((1<<63-1)/int64(24*time.Hour)) {
			d = time.Duration(n) * 24 * time.Hour
		} else {
			err = fmt.Errorf("天数无效")
		}
	} else {
		d, err = time.ParseDuration(value)
	}
	if err == nil && d > 0 {
		v := now.UTC().Add(-d)
		return &v, nil
	}
	return nil, fmt.Errorf("时间 %q 格式无效：支持 RFC3339、YYYY-MM-DD、24h 或 7d: %w", value, domain.ErrInvalidArgument)
}
