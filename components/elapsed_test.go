package components

import (
	"testing"
	"time"
)

func TestFormatElapsed(t *testing.T) {
	tests := []struct {
		in   time.Duration
		want string
	}{
		{400 * time.Microsecond, "0.4 ms"},
		{83 * time.Millisecond, "83 ms"},
		{999 * time.Millisecond, "999 ms"},
		{2350 * time.Millisecond, "2.35 s"},
		{65 * time.Second, "1m 05s"},
		{3725 * time.Second, "62m 05s"},
	}

	for _, tt := range tests {
		if got := formatElapsed(tt.in); got != tt.want {
			t.Errorf("formatElapsed(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
