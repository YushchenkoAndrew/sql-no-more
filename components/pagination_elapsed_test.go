package components

import (
	"strings"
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

func TestPaginationShowsHowLongTheQueryTook(t *testing.T) {
	pagination := NewPagination()
	pagination.SetPageInfo(5, false)
	pagination.SetElapsed(83 * time.Millisecond)

	if !strings.Contains(pagination.GetText(), "· 83 ms") {
		t.Errorf("text = %q, want the time", pagination.GetText())
	}

	pagination.SetLoading(true)

	if strings.Contains(pagination.GetText(), "83 ms") {
		t.Errorf("text = %q, the old time stays while loading", pagination.GetText())
	}

	pagination.SetLoading(false)

	if strings.Contains(pagination.GetText(), "83 ms") {
		t.Errorf("text = %q, the old time came back", pagination.GetText())
	}
}
