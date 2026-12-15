package app

import (
	"encoding/base64"
	"os"
	"sync"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/internal/keyproto"
)

// plainKeysEnv turns off the extended keyboard protocols when it is set. Ctrl-Enter
// then is the same key as Enter again, whatever the terminal can do.
const plainKeysEnv = "SQL_NO_MORE_PLAIN_KEYS"

// keyTty is the terminal with the keys of the extended protocols turned into
// the keys the terminal library knows (see package keyproto), so that
// Ctrl-Enter reaches the application as Alt-Enter.
type keyTty struct {
	tcell.Tty

	mu      sync.Mutex
	engaged bool

	// onWheel gets the turns of the wheel to the side, which the terminal
	// library does not know. It runs on the goroutine that reads the terminal.
	onWheel func(keyproto.Wheel)
}

// Read implements io.Reader.
func (t *keyTty) Read(p []byte) (int, error) {
	return keyproto.ReadWheel(t.Tty, p, t.onWheel)
}

// engage asks the terminal to report the keys. It runs after the first frame:
// the kitty protocol keeps its state apart for the main and the alternate
// screen, and has to be switched on in the one that is shown.
func (t *keyTty) engage() {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.engaged {
		return
	}

	t.engaged = true
	_, _ = t.Tty.Write([]byte(keyproto.Enable))
}

// disengage gives the keys back. It has to run while the alternate screen is
// still shown, before the application leaves it or is suspended.
func (t *keyTty) disengage() {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.engaged {
		return
	}

	t.engaged = false
	_, _ = t.Tty.Write([]byte(keyproto.Disable))
}

// useExtendedKeys gives the application a terminal that can tell Ctrl-Enter
// from Enter. When the terminal cannot be opened this way, the application
// keeps the screen tview makes by itself. Either way the screen is paced (see
// package framepace).
func (a *Application) useExtendedKeys() {
	var (
		screen tcell.Screen
		tty    *keyTty
	)

	if os.Getenv(plainKeysEnv) == "" {
		if dev, err := tcell.NewDevTty(); err == nil {
			candidate := &keyTty{Tty: dev, onWheel: a.sidewaysWheel}

			if made, err := tcell.NewTerminfoScreenFromTty(candidate); err == nil {
				screen, tty = made, candidate
			} else {
				_ = dev.Close()
			}
		}
	}

	if screen == nil {
		made, err := tcell.NewScreen()
		if err != nil {
			return
		}

		screen = made
	}

	// tview starts the screen it is given, but turns the mouse and bracketed
	// paste on only for the ones it makes itself.
	a.Application.SetScreen(a.pace(screen))
	screen.EnableMouse()
	screen.EnablePaste()

	if tty == nil {
		return
	}

	a.keyTty = tty
	a.SetAfterDrawFunc(func(screen tcell.Screen) {
		afterDraw(screen)
		tty.engage()
	})
}

// sidewaysWheel hands a turn of the wheel to the side to OnSidewaysWheel, on
// the UI event loop.
func (a *Application) sidewaysWheel(wheel keyproto.Wheel) {
	name := "scroll-left"
	if wheel.Right {
		name = "scroll-right"
	}

	// The code is the one of the terminal: 66 and 67 are a sideways wheel, 80
	// and 81 the up and down wheel with Ctrl held.
	LogMouse(name+"-raw", wheel.X, wheel.Y, wheel.Button)

	handler := a.OnSidewaysWheel
	if handler == nil {
		return
	}

	// The ticks wait in a queue and are taken in the order they came, all that
	// are there at once, for one frame. A goroutine for each of them could
	// run out of order, and the view would jitter.
	a.wheelMu.Lock()
	a.wheelQueue = append(a.wheelQueue, wheel)
	schedule := !a.wheelScheduled
	a.wheelScheduled = true
	a.wheelMu.Unlock()

	if !schedule {
		return
	}

	go a.QueueUpdateDraw(func() {
		a.wheelMu.Lock()
		ticks := a.wheelQueue
		a.wheelQueue = nil
		a.wheelScheduled = false
		a.wheelMu.Unlock()

		for _, tick := range ticks {
			handler(tick.X, tick.Y, tick.Right)
		}
	})
}

// CopyToTerminal asks the terminal to put the text on the clipboard (the OSC 52
// sequence), for when no clipboard tool is installed. It reports whether the
// request was written; a terminal that does not take it ignores it.
func (a *Application) CopyToTerminal(text string) bool {
	if a.keyTty == nil {
		return false
	}

	sequence := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07"
	_, err := a.keyTty.Tty.Write([]byte(sequence))

	return err == nil
}
