package components

import (
	"reflect"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/keymap"
)

func TestHelpRowsMergeKeysOfTheSameCommand(t *testing.T) {
	rows := helpRows([]keymap.Bind{
		{Key: keymap.Key{Char: 'j'}, Cmd: commands.MoveDown, Description: "Go down"},
		{Key: keymap.Key{Char: 'q'}, Cmd: commands.Quit, Description: "Quit"},
		{Key: keymap.Key{Code: tcell.KeyDown}, Cmd: commands.MoveDown, Description: "Go down"},
	})

	want := []helpRow{
		{keys: []string{"j", "<Down>"}, description: "Go down"},
		{keys: []string{"q"}, description: "Quit"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %#v, want %#v", rows, want)
	}
}
