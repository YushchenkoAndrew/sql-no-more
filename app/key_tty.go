package app

import (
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
}

// Read implements io.Reader.
func (t *keyTty) Read(p []byte) (int, error) {
	return keyproto.Read(t.Tty, p)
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
// keeps the screen tview makes by itself.
func (a *Application) useExtendedKeys() {
	if os.Getenv(plainKeysEnv) != "" {
		return
	}

	dev, err := tcell.NewDevTty()
	if err != nil {
		return
	}

	tty := &keyTty{Tty: dev}

	screen, err := tcell.NewTerminfoScreenFromTty(tty)
	if err != nil {
		_ = dev.Close()
		return
	}

	// tview starts the screen it is given, but turns the mouse and bracketed
	// paste on only for the ones it makes itself.
	a.SetScreen(screen)
	screen.EnableMouse()
	screen.EnablePaste()

	a.keyTty = tty
	a.SetAfterDrawFunc(func(screen tcell.Screen) {
		afterDraw(screen)
		tty.engage()
	})
}
