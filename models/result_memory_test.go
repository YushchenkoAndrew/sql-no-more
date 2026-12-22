package models

import (
	"math"
	"strconv"
	"testing"
)

func TestResultMemoryBudget(t *testing.T) {
	tests := []struct {
		mb   int
		want int64
	}{{64, 64 << 20}, {1, 1 << 20}, {0, DefaultMaxResultMemoryMB << 20}, {-1, DefaultMaxResultMemoryMB << 20}}
	for _, tt := range tests {
		if got := (AppConfig{MaxResultMemoryMB: tt.mb}).ResultMemoryBudget(); got != tt.want {
			t.Errorf("%d MB = %d, want %d", tt.mb, got, tt.want)
		}
	}
}

// A size that does not fit in bytes is the largest there is: it used to wrap into
// a negative limit, which refused every row after the first.
func TestResultMemoryBudgetDoesNotOverflow(t *testing.T) {
	if strconv.IntSize < 64 {
		t.Skip("an int of 32 bits cannot hold a size that overflows")
	}

	for _, mb := range []int{math.MaxInt, math.MaxInt >> 20, math.MaxInt>>20 + 1, 1 << 50} {
		if got := (AppConfig{MaxResultMemoryMB: mb}).ResultMemoryBudget(); got <= 0 {
			t.Errorf("%d MB = %d: not positive", mb, got)
		}
	}

	if got := (AppConfig{MaxResultMemoryMB: math.MaxInt}).ResultMemoryBudget(); got != math.MaxInt64 {
		t.Errorf("the largest size = %d, want %d", got, int64(math.MaxInt64))
	}
}
