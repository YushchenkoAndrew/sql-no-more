package components

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestIsConnectionError(t *testing.T) {
	lost := []error{
		driver.ErrBadConn,
		io.EOF,
		io.ErrUnexpectedEOF,
		syscall.ECONNREFUSED,
		fmt.Errorf("query: %w", syscall.ECONNRESET),
		errors.New("dial tcp 10.0.0.1:5432: connect: connection refused"),
		errors.New("FATAL: terminating connection due to administrator command"),
		errors.New("write: broken pipe"),
	}

	for _, err := range lost {
		if !isConnectionError(err) {
			t.Errorf("%v must count as a lost connection", err)
		}
	}

	fine := []error{
		nil,
		context.Canceled,
		context.DeadlineExceeded,
		fmt.Errorf("run: %w", context.Canceled),
		errors.New(`ERROR: relation "users" does not exist (SQLSTATE 42P01)`),
		errors.New("syntax error at or near \"FORM\""),
		errors.New("duplicate key value violates unique constraint"),
	}

	for _, err := range fine {
		if isConnectionError(err) {
			t.Errorf("%v must not count as a lost connection", err)
		}
	}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}

		time.Sleep(2 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for %s", what)
}

func fastMonitor(probe func(context.Context) error, changed func()) *connMonitor {
	monitor := newConnMonitor(probe, changed)
	monitor.interval = 5 * time.Millisecond
	monitor.timeout = 100 * time.Millisecond

	return monitor
}

func TestMonitorGoesDisconnectedAndComesBack(t *testing.T) {
	var up atomic.Bool

	var changes atomic.Int32

	monitor := fastMonitor(func(context.Context) error {
		if up.Load() {
			return nil
		}

		return errors.New("connection refused")
	}, func() { changes.Add(1) })
	defer monitor.Close()

	if monitor.State() != connConnected {
		t.Fatalf("a new monitor is %v, want connected", monitor.State())
	}

	monitor.Note(errors.New("write: broken pipe"))

	if monitor.State() == connConnected {
		t.Fatal("a lost connection did not change the state")
	}

	// While the server stays down the probe keeps trying and fails.
	waitUntil(t, "a failed probe", func() bool { return monitor.State() == connDisconnected && changes.Load() >= 3 })

	up.Store(true)
	waitUntil(t, "the probe to find the server again", func() bool { return monitor.State() == connConnected })
	waitUntil(t, "the probe goroutine to end", func() bool { return !monitor.probing.Load() })
}

func TestMonitorIgnoresQueryErrorsAndCancels(t *testing.T) {
	monitor := fastMonitor(nil, nil)
	defer monitor.Close()

	monitor.Note(errors.New(`relation "x" does not exist`))
	monitor.Note(context.Canceled)

	if monitor.State() != connConnected {
		t.Fatalf("state = %v after errors that are not about the link", monitor.State())
	}

	monitor.Note(driver.ErrBadConn)
	// A canceled query says nothing about the link, so it must not mask the loss.
	monitor.Note(context.Canceled)

	if monitor.State() != connDisconnected {
		t.Fatalf("a canceled query changed the state to %v", monitor.State())
	}

	// A query that works proves the link is back.
	monitor.Note(nil)

	if monitor.State() != connConnected {
		t.Fatalf("state = %v after a success", monitor.State())
	}
}

func TestMonitorStartsOneProbeOnly(t *testing.T) {
	var running, peak atomic.Int32

	monitor := fastMonitor(func(context.Context) error {
		n := running.Add(1)
		for {
			old := peak.Load()
			if n <= old || peak.CompareAndSwap(old, n) {
				break
			}
		}

		time.Sleep(10 * time.Millisecond)
		running.Add(-1)

		return errors.New("connection refused")
	}, nil)
	defer monitor.Close()

	for i := 0; i < 50; i++ {
		monitor.Note(driver.ErrBadConn)
	}

	time.Sleep(60 * time.Millisecond)

	if peak.Load() > 1 {
		t.Fatalf("%d probes ran at once", peak.Load())
	}
}

func TestNilMonitorIsSafe(t *testing.T) {
	var monitor *connMonitor

	monitor.Note(driver.ErrBadConn)
	monitor.Close()

	if monitor.State() != connConnected {
		t.Fatal("nil monitor must read as connected")
	}
}
