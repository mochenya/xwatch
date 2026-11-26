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
