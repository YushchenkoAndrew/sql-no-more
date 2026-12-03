package keyproto

import (
	"io"
	"testing"
)

func TestTranslate(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain text", "select 1", "select 1"},
		{"plain escape", "\x1b", "\x1b"},
		{"legacy arrow", "\x1b[A", "\x1b[A"},
		{"legacy modified arrow", "\x1b[1;5A", "\x1b[1;5A"},
		{"mouse report", "\x1b[<0;10;5M", "\x1b[<0;10;5M"},
		{"kitty ctrl-enter", "\x1b[13;5u", "\x1b\r"},
		{"kitty alt-enter", "\x1b[13;3u", "\x1b\r"},
		{"kitty shift-enter", "\x1b[13;2u", "\r"},
		{"kitty enter", "\x1b[13u", "\r"},
		{"xterm ctrl-enter", "\x1b[27;5;13~", "\x1b\r"},
		{"kitty escape", "\x1b[27u", "\x1b"},
		{"kitty ctrl-a", "\x1b[97;5u", "\x01"},
		{"kitty ctrl-shift-a", "\x1b[97;6u", "\x01"},
		{"kitty ctrl-shift-v is left alone", "\x1b[118;6u", ""},
		{"kitty ctrl-shift-v with capital is left alone", "\x1b[86;6u", ""},
		{"xterm ctrl-shift-v is left alone", "\x1b[27;6;118~", ""},
		{"kitty ctrl-v", "\x1b[118;5u", "\x16"},
		{"kitty ctrl-slash", "\x1b[47;5u", "\x1f"},
		{"kitty ctrl-period", "\x1b[46;5u", "\x1b."},
		{"xterm ctrl-period", "\x1b[27;5;46~", "\x1b."},
		{"kitty alt-x", "\x1b[120;3u", "\x1bx"},
		{"kitty alt-shift-x", "\x1b[120:88;4u", "\x1bX"},
		{"kitty ctrl-alt-k", "\x1b[107;7u", "\x1b\x0b"},
		{"kitty shift-tab", "\x1b[9;2u", "\x1b[Z"},
		{"kitty ctrl-space", "\x1b[32;5u", "\x00"},
		{"kitty ctrl-backspace", "\x1b[127;5u", "\x1b\x7f"},
		{"kitty alt-backspace", "\x1b[127;3u", "\x1b\x7f"},
		{"kitty backspace", "\x1b[127u", "\x7f"},
		{"kitty unicode", "\x1b[1076;1u", "д"},
		{"kitty text with caps lock", "\x1b[97;65u", "a"},
		{"super key has no old form", "\x1b[97;9u", ""},
		{"keypad key has no old form", "\x1b[57399u", ""},
		{"ctrl-digit has no old form", "\x1b[49;5u", ""},
		{"several keys", "a\x1b[13;5ub\x1b[97;5u", "a\x1b\rb\x01"},
		{"cut sequence is kept", "\x1b[13;", "\x1b[13;"},
		{"other tilde keys", "\x1b[3~", "\x1b[3~"},
		{"bracketed paste", "\x1b[200~x\x1b[201~", "\x1b[200~x\x1b[201~"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Translate([]byte(tt.in))
			if string(got) != tt.want {
				t.Errorf("Translate(%q) = %q, want %q", tt.in, got, tt.want)
			}

			if len(got) > len(tt.in) {
				t.Errorf("the result is longer than the input")
			}
		})
	}
}

func FuzzTranslate(f *testing.F) {
	for _, seed := range []string{"\x1b[13;5u", "\x1b[27;5;13~", "\x1b[", "\x1b[;u", "\x1b[999999999999;5u", "\x1b[::u"} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, in []byte) {
		if got := Translate(in); len(got) > len(in) {
			t.Fatalf("Translate(%q) = %q is longer", in, got)
		}
	})
}

func TestReadRewritesInPlaceAndSkipsEmptyReads(t *testing.T) {
	r := &chunks{parts: []string{"\x1b[97;9u", "\x1b[13;5u"}}
	buf := make([]byte, 32)

	n, err := Read(r, buf)
	if err != nil || string(buf[:n]) != "\x1b\r" {
		t.Fatalf("Read = %q, %v; want the key after the one with no old form", buf[:n], err)
	}

	if n, err := Read(r, buf); n != 0 || err != io.EOF {
		t.Fatalf("Read = %d, %v; want the end of the input", n, err)
	}
}

type chunks struct{ parts []string }

func (c *chunks) Read(p []byte) (int, error) {
	if len(c.parts) == 0 {
		return 0, io.EOF
	}

	n := copy(p, c.parts[0])
	c.parts = c.parts[1:]

	return n, nil
}
