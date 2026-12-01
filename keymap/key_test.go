package keymap

import (
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/commands"
)

func TestParse(t *testing.T) {
	tests := []struct {
		input   string
		want    Key
		wantErr bool
	}{
		{input: "q", want: Key{Char: 'q'}},
		{input: "?", want: Key{Char: '?'}},
		{input: "<Space>", want: Key{Char: ' '}},
		{input: "Space", want: Key{Char: ' '}},
		{input: "Ctrl-S", want: Key{Code: tcell.KeyCtrlS}},
		{input: "ctrl-s", want: Key{Code: tcell.KeyCtrlS}},
		{input: "Ctrl-H", want: Key{Code: tcell.KeyCtrlH}},
		{input: "C-l", want: Key{Code: tcell.KeyCtrlL}},
		{input: "Ctrl-Space", want: Key{Code: tcell.KeyCtrlSpace}},
		{input: "Alt-x", want: Key{Char: 'x', Mod: tcell.ModAlt}},
		{input: "M-j", want: Key{Char: 'j', Mod: tcell.ModAlt}},
		{input: "Shift-Tab", want: Key{Code: tcell.KeyBacktab}},
		{input: "Alt-Enter", want: Key{Code: tcell.KeyEnter, Mod: tcell.ModAlt}},
		{input: "Enter", want: Key{Code: tcell.KeyEnter}},
		{input: "Esc", want: Key{Code: tcell.KeyEscape}},
		{input: "Escape", want: Key{Code: tcell.KeyEscape}},
		{input: "F10", want: Key{Code: tcell.KeyF10}},
		{input: "NonExistentKey", wantErr: true},
		{input: "Hyper-x", wantErr: true},
		{input: "Ctrl-", wantErr: true},
		{input: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := Parse(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Parse(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.input, got, tt.want)
			}
		})
	}
}

func TestResolve(t *testing.T) {
	m := Map{
		{Key: Key{Char: 'h'}, Cmd: commands.MoveLeft},
		{Key: Key{Code: tcell.KeyCtrlH}, Cmd: commands.MoveRight},
		{Key: Key{Code: tcell.KeyCtrlSpace}, Cmd: commands.OpenInExternalEditor},
		{Key: Key{Code: tcell.KeyUp}, Cmd: commands.MoveUp},
		{Key: Key{Char: 'x', Mod: tcell.ModAlt}, Cmd: commands.Quit},
	}

	tests := []struct {
		name  string
		event *tcell.EventKey
		want  commands.Command
	}{
		{"plain rune", tcell.NewEventKey(tcell.KeyRune, 'h', tcell.ModNone), commands.MoveLeft},
		{"alt rune is not the plain rune", tcell.NewEventKey(tcell.KeyRune, 'h', tcell.ModAlt), commands.Noop},
		{"alt binding", tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModAlt), commands.Quit},
		{"plain rune is not the alt binding", tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone), commands.Noop},
		{"ctrl-h is not the letter h", tcell.NewEventKey(tcell.KeyCtrlH, 0, tcell.ModCtrl), commands.MoveRight},
		{"ctrl-space does not hit a rune binding", tcell.NewEventKey(tcell.KeyCtrlSpace, 0, tcell.ModCtrl), commands.OpenInExternalEditor},
		{"shift-up still moves up", tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModShift), commands.MoveUp},
		{"alt-up is not up", tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModAlt), commands.Noop},
		{"unbound key", tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone), commands.Noop},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := m.Resolve(tt.event); got != tt.want {
				t.Errorf("Resolve() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestKeyString(t *testing.T) {
	tests := []struct {
		key  Key
		want string
	}{
		{Key{Char: 'q'}, "q"},
		{Key{Char: ' '}, "<Space>"},
		{Key{Char: 'x', Mod: tcell.ModAlt}, "<Alt-x>"},
		{Key{Code: tcell.KeyCtrlS}, "<Ctrl-S>"},
		{Key{Code: tcell.KeyCtrlH}, "<Ctrl-H>"},
		{Key{Code: tcell.KeyBacktab}, "<Backtab>"},
	}
	for _, tt := range tests {
		if got := tt.key.String(); got != tt.want {
			t.Errorf("Key%+v.String() = %q, want %q", tt.key, got, tt.want)
		}
	}
}
