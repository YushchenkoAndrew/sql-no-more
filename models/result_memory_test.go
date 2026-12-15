package models

import "testing"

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
