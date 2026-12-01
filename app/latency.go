package app

import (
	"os"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/helpers/logger"
)

// latencyLogEnv switches on key latency logging. It is meant for finding out
// where a slow key press spends its time: the log line holds how long it took
// from the key arriving to the next frame being on screen.
const latencyLogEnv = "SQL_NO_MORE_LATENCY_LOG"

// keyLogEnv switches on logging of every key the application receives. It
// shows what a terminal really sends for a key such as Ctrl-Enter.
const keyLogEnv = "SQL_NO_MORE_KEY_LOG"

var keyLogEnabled = os.Getenv(keyLogEnv) != ""

// logKey writes the key as tcell decoded it.
func logKey(event *tcell.EventKey) {
	if !keyLogEnabled {
		return
	}

	logger.Debug("key", map[string]any{
		"name":      event.Name(),
		"key":       int(event.Key()),
		"rune":      string(event.Rune()),
		"modifiers": int(event.Modifiers()),
	})
}

// LogMouse writes the mouse action as tview decoded it, to find out what a
// touchpad or a mouse sends.
func LogMouse(action string, x, y, modifiers int) {
	if !keyLogEnabled {
		return
	}

	logger.Debug("mouse", map[string]any{
		"action":    action,
		"x":         x,
		"y":         y,
		"modifiers": modifiers,
	})
}

// slowKeyThreshold is the delay above which a key is logged as slow.
const slowKeyThreshold = 16 * time.Millisecond

var (
	latencyLogEnabled = os.Getenv(latencyLogEnv) != ""
	lastKeyAt         atomic.Int64 // UnixNano of the oldest key without a frame
)

// markKeyArrived remembers when a key press reached the application.
func markKeyArrived() {
	if latencyLogEnabled {
		lastKeyAt.CompareAndSwap(0, time.Now().UnixNano())
	}
}

// afterDraw runs after every frame.
func afterDraw(screen tcell.Screen) {
	if latencyLogEnabled {
		if started := lastKeyAt.Swap(0); started != 0 {
			elapsed := time.Since(time.Unix(0, started))
			data := map[string]any{"ms": float64(elapsed.Microseconds()) / 1000}
			if elapsed >= slowKeyThreshold {
				logger.Debug("slow key to frame", data)
			} else {
				logger.Debug("key to frame", data)
			}
		}
	}

	themeRenderer.recolor(screen)
}
