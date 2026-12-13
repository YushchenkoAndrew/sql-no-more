package components

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// connState is what the bar says about the link to the database.
type connState int32

const (
	connConnected connState = iota
	connDisconnected
	connReconnecting
)

func (state connState) String() string {
	switch state {
	case connDisconnected:
		return "disconnected"
	case connReconnecting:
		return "reconnecting"
	}

	return "connected"
}

// connectionLostMessages are the texts of the errors of the drivers that mean
// the link is gone, for the errors that carry no type to ask for.
var connectionLostMessages = []string{
	"connection refused",
	"connection reset",
	"broken pipe",
	"bad connection",
	"server closed the connection",
	"connection lost",
	"no connection to the server",
	"driver: bad connection",
	"unexpected eof",
	"use of closed network connection",
	"connection is already closed",
	"sql: database is closed",
	"i/o timeout",
	"no route to host",
	"network is unreachable",
	"server has gone away",
	"terminating connection",
}

// isConnectionError tells whether an error says that the link to the server is
// down, as opposed to a query that is wrong or was stopped. A query that ran
// out of time (or that the user canceled) is not a lost connection.
func isConnectionError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}

	switch {
	case errors.Is(err, driver.ErrBadConn),
		errors.Is(err, sql.ErrConnDone),
		errors.Is(err, io.EOF),
		errors.Is(err, io.ErrUnexpectedEOF),
		errors.Is(err, net.ErrClosed),
		errors.Is(err, syscall.ECONNREFUSED),
		errors.Is(err, syscall.ECONNRESET),
		errors.Is(err, syscall.EPIPE):
		return true
	}

	var netErr *net.OpError
	if errors.As(err, &netErr) {
		return true
	}

	message := strings.ToLower(err.Error())
	for _, text := range connectionLostMessages {
		if strings.Contains(message, text) {
			return true
		}
	}

	return false
}

// connMonitor follows the state of the link from what the app finds out when it
// uses it: an error that says the link is down makes the state disconnected,
// and from then on a small query is tried now and then until it works.
//
// database/sql dials again by itself when a connection of its pool is bad, so
// there is no event to wait for: the state is what the last use showed.
type connMonitor struct {
	state atomic.Int32
	// probing is set while the goroutine of the probe is alive.
	probing atomic.Bool

	// probe makes one small request to the database.
	probe func(ctx context.Context) error
	// changed is called after every change of the state, from any goroutine.
	changed func()

	interval, timeout time.Duration

	closeOnce sync.Once
	done      chan struct{}
}

func newConnMonitor(probe func(ctx context.Context) error, changed func()) *connMonitor {
	return &connMonitor{
		probe:    probe,
		changed:  changed,
		interval: 5 * time.Second,
		timeout:  3 * time.Second,
		done:     make(chan struct{}),
	}
}

// State is the state of the link.
func (monitor *connMonitor) State() connState {
	if monitor == nil {
		return connConnected
	}

	return connState(monitor.state.Load())
}

func (monitor *connMonitor) set(state connState) {
	if connState(monitor.state.Swap(int32(state))) != state && monitor.changed != nil {
		monitor.changed()
	}
}

// Note tells the monitor how a use of the database ended. Any error that is not
// about the link, and any success, show that the link works.
func (monitor *connMonitor) Note(err error) {
	if monitor == nil {
		return
	}

	if !isConnectionError(err) {
		// A canceled query says nothing either way.
		if err == nil || !errors.Is(err, context.Canceled) {
			monitor.set(connConnected)
		}

		return
	}

	monitor.set(connDisconnected)
	monitor.startProbe()
}

// Close stops the probe.
func (monitor *connMonitor) Close() {
	if monitor == nil {
		return
	}

	monitor.closeOnce.Do(func() { close(monitor.done) })
}

func (monitor *connMonitor) startProbe() {
	if monitor.probe == nil || !monitor.probing.CompareAndSwap(false, true) {
		return
	}

	go func() {
		defer monitor.probing.Store(false)

		for {
			select {
			case <-monitor.done:
				return
			case <-time.After(monitor.interval):
			}

			// Another use of the database may have shown that the link is back.
			if monitor.State() == connConnected {
				return
			}

			monitor.set(connReconnecting)

			ctx, cancel := context.WithTimeout(context.Background(), monitor.timeout)
			err := monitor.probe(ctx)
			cancel()

			if err == nil {
				monitor.set(connConnected)

				return
			}

			monitor.set(connDisconnected)
		}
	}()
}
