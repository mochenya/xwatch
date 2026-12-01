package domain_test

import (
	"errors"
	"testing"

	"github.com/mochenya/xwatch/internal/domain"
)

func TestNormalizeUsername(t *testing.T) {
	for _, tt := range []struct {
		input, want string
		valid       bool
	}{{" @Example_1 ", "Example_1", true}, {"", "", false}, {"@@a", "", false}, {"invalid-name", "", false}, {"1234567890123456", "", false}} {
		got, err := domain.NormalizeUsername(tt.input)
		if got != tt.want || (err == nil) != tt.valid || (!tt.valid && !errors.Is(err, domain.ErrInvalidArgument)) {
			t.Errorf("NormalizeUsername(%q) = %q, %v", tt.input, got, err)
		}
	}
}

func TestParsePostID(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
		valid bool
	}{
		{name: "纯数字 ID", input: " 2127233446582091963 ", want: "2127233446582091963", valid: true},
		{name: "标准 x.com 链接", input: "https://x.com/ChrisHKAI/status/2127233446582091963", want: "2127233446582091963", valid: true},
		{name: "带查询与后缀", input: "https://mobile.twitter.com/user/statuses/123456/photo/1?s=20", want: "123456", valid: true},
		{name: "web status 链接", input: "https://x.com/i/web/status/987654321/", want: "987654321", valid: true},
		{name: "fxtwitter 链接", input: "https://fxtwitter.com/user/status/42", want: "42", valid: true},
		{name: "空字符串", input: "   ", valid: false},
		{name: "单独 article 链接", input: "https://x.com/i/article/2127218354444447744", valid: false},
		{name: "非 X 域名", input: "https://example.com/user/status/123", valid: false},
		{name: "缺少 status ID", input: "https://x.com/ChrisHKAI", valid: false},
		{name: "非法文本", input: "abc123", valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := domain.ParsePostID(tt.input)
			if got != tt.want || (err == nil) != tt.valid || (!tt.valid && !errors.Is(err, domain.ErrInvalidArgument)) {
				t.Errorf("ParsePostID(%q) = %q, %v", tt.input, got, err)
			}
		})
	}
}
