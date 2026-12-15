package models

import (
	"testing"
	"time"
)

func TestSnapshotLimitsFallBackToTheDefaults(t *testing.T) {
	perTab, bytes := AppConfig{}.SnapshotLimits()
	if perTab != DefaultSnapshotsPerTab || bytes != int64(DefaultSnapshotMemoryMB)<<20 {
		t.Fatalf("zero is the default: %d, %d", perTab, bytes)
	}

	perTab, bytes = AppConfig{SnapshotsPerTab: 2, SnapshotMemoryMB: 8}.SnapshotLimits()
	if perTab != 2 || bytes != 8<<20 {
		t.Fatalf("set: %d, %d", perTab, bytes)
	}

	perTab, bytes = AppConfig{SnapshotsPerTab: -1, SnapshotMemoryMB: -5}.SnapshotLimits()
	if perTab != DefaultSnapshotsPerTab || bytes != int64(DefaultSnapshotMemoryMB)<<20 {
		t.Fatalf("not positive is the default: %d, %d", perTab, bytes)
	}
}

func TestTransactionIdleWarning(t *testing.T) {
	cases := map[int]time.Duration{
		0:   DefaultTransactionIdleWarningSeconds * time.Second,
		90:  90 * time.Second,
		-1:  0,
		-30: 0,
	}

	for seconds, want := range cases {
		if got := (AppConfig{TransactionIdleWarningSeconds: seconds}).TransactionIdleWarning(); got != want {
			t.Errorf("%d seconds: %v, want %v", seconds, got, want)
		}
	}
}
