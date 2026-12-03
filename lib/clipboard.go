package lib

import "github.com/atotto/clipboard"

// TerminalCopy asks the terminal to put the text on the clipboard (OSC 52). It
// is set by the application, which owns the terminal, and reports whether the
// request was written.
var TerminalCopy func(text string) bool

type Clipboard struct{}

func NewClipboard() *Clipboard {
	return &Clipboard{}
}

// Write puts the text on the clipboard. The clipboard tool of the system is
// used, and the terminal is asked as well: over ssh, in a session where the
// tool talks to a display that is not there, or where it is missing, only the
// terminal can do it. A terminal that does not know the request ignores it.
// Writing fails only when neither way worked.
func (c *Clipboard) Write(text string) error {
	asked := TerminalCopy != nil && TerminalCopy(text)

	err := clipboard.WriteAll(text)
	if err != nil && asked {
		return nil
	}

	return err
}

func (c *Clipboard) Read() (string, error) {
	return clipboard.ReadAll()
}
