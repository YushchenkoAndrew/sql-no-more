package app

import (
	"testing"

	"github.com/gdamore/tcell/v2"

	cmd "github.com/jorgerojas26/lazysql/commands"
)

// A key does one thing in a group: Ctrl-O and Tab are the Jump Trail's, and the
// keys of the Inspector are each used once.
func TestNoKeyIsBoundTwiceInTheNewGroups(t *testing.T) {
	for _, name := range []string{InspectorGroup, PlanGroup, ParamsGroup, DiffGroup, TxGroup, ObjectsGroup, GuardGroup, PeekGroup, ProfileGroup, YankGroup, TableGroup} {
		seen := map[string]cmd.Command{}

		for _, bind := range Keymaps.Group(name) {
			if bind.Cmd.String() == "Unknown" {
				t.Errorf("%s: a command has no name (%d)", name, bind.Cmd)
			}

			if bind.Description == "" {
				t.Errorf("%s: %s has no description for the help", name, bind.Cmd)
			}

			key := bind.Key.String()
			if previous, ok := seen[key]; ok && previous != bind.Cmd {
				t.Errorf("%s: %s is bound to %s and to %s", name, key, previous, bind.Cmd)
			}

			seen[key] = bind.Cmd
		}
	}
}

func TestJumpTrailKeys(t *testing.T) {
	want := map[cmd.Command]tcell.Key{cmd.JumpBack: tcell.KeyCtrlO, cmd.JumpForward: tcell.KeyTab}

	for command, code := range want {
		found := false

		for _, bind := range Keymaps.Group(TableGroup) {
			if bind.Cmd == command {
				found = true

				if bind.Key.Code != code {
					t.Errorf("%s is on %v, want %v", command, bind.Key, code)
				}
			}
		}

		if !found {
			t.Errorf("%s is not in the table group", command)
		}
	}

	// the keys of a group resolve to the command
	event := tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModNone)
	if got := Keymaps.Group(TableGroup).Resolve(event); got != cmd.JumpBack {
		t.Errorf("Ctrl-O resolves to %s", got)
	}

	event = tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)
	if got := Keymaps.Group(TableGroup).Resolve(event); got != cmd.JumpForward {
		t.Errorf("Tab resolves to %s", got)
	}

	// and they can be rebound by name like any other key
	saved := saveKeymaps()
	defer restoreKeymaps(saved)

	if err := ApplyKeymapConfig(map[string]map[string]string{"table": {"JumpBack": "Alt-o", "JumpForward": "Alt-i"}}); err != nil {
		t.Fatalf("the Jump Trail keys cannot be rebound: %v", err)
	}
}

func TestParamsGroupKeys(t *testing.T) {
	binds := Keymaps.Group(ParamsGroup)
	if len(binds) == 0 {
		t.Fatal("the params group has no keys")
	}

	seen := map[string]cmd.Command{}
	for _, b := range binds {
		if b.Cmd.String() == "Unknown" || b.Description == "" {
			t.Errorf("%v is not named or described", b.Cmd)
		}
		key := b.Key.String()
		if other, ok := seen[key]; ok && other != b.Cmd {
			t.Errorf("%s is bound to %v and to %v", key, other, b.Cmd)
		}
		seen[key] = b.Cmd
	}

	for key, want := range map[tcell.Key]cmd.Command{
		tcell.KeyCtrlJ:   cmd.ParamRun,
		tcell.KeyF5:      cmd.ParamRun,
		tcell.KeyCtrlR:   cmd.ParamRun,
		tcell.KeyTab:     cmd.ParamNext,
		tcell.KeyBacktab: cmd.ParamPrev,
		tcell.KeyCtrlY:   cmd.ParamKind,
		tcell.KeyCtrlN:   cmd.ParamNull,
	} {
		if got := Keymaps.Group(ParamsGroup).Resolve(tcell.NewEventKey(key, 0, tcell.ModNone)); got != want {
			t.Errorf("%v resolves to %v, want %v", key, got, want)
		}
	}

	// Enter is a line break in a value, so it is not a key that runs; Alt-Enter is.
	if got := Keymaps.Group(ParamsGroup).Resolve(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)); got == cmd.ParamRun {
		t.Errorf("a plain Enter resolves to %v: it has to be a line break", got)
	}

	if got := Keymaps.Group(ParamsGroup).Resolve(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModAlt)); got != cmd.ParamRun {
		t.Errorf("Alt-Enter resolves to %v, want %v", got, cmd.ParamRun)
	}

	// Typing is not taken: no letter is bound in this group.
	for _, b := range binds {
		if b.Key.Char != 0 {
			t.Errorf("%q would be taken from the text being typed", b.Key.Char)
		}
	}
}

func TestDiffGroupAndTheKeysThatOpenIt(t *testing.T) {
	for key, want := range map[rune]cmd.Command{
		'm': cmd.SnapshotTake,
		'M': cmd.SnapshotCompare,
	} {
		if got := Keymaps.Group(TableGroup).Resolve(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone)); got != want {
			t.Errorf("%q in the table resolves to %v, want %v", key, got, want)
		}
	}

	for key, want := range map[rune]cmd.Command{
		'M': cmd.SnapshotCompare, // the key that opens the view closes it
		'[': cmd.DiffOlder,
		']': cmd.DiffNewer,
		'K': cmd.DiffKey,
		' ': cmd.DiffPick,
		'r': cmd.DiffRestore,
		'x': cmd.DiffDrop,
	} {
		if got := Keymaps.Group(DiffGroup).Resolve(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone)); got != want {
			t.Errorf("%q in the comparison resolves to %v, want %v", key, got, want)
		}
	}

	if got := Keymaps.Group(DiffGroup).Resolve(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)); got != cmd.DiffApply {
		t.Errorf("Enter resolves to %v", got)
	}

	if got := Keymaps.Group(DiffGroup).Resolve(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)); got != cmd.DiffMode {
		t.Errorf("Tab resolves to %v", got)
	}

	// K sorts in the table; in the comparison it is the key chooser.
	if got := Keymaps.Group(TableGroup).Resolve(tcell.NewEventKey(tcell.KeyRune, 'K', tcell.ModNone)); got == cmd.DiffKey {
		t.Error("K in the table must not open the key chooser")
	}
}

func TestTxGroupAndTheKeyThatOpensIt(t *testing.T) {
	want := map[rune]cmd.Command{
		'b': cmd.TxBegin,
		'c': cmd.TxCommit,
		'r': cmd.TxRollback,
		'j': cmd.MoveDown,
		'k': cmd.MoveUp,
		'g': cmd.GotoTop,
		'G': cmd.GotoBottom,
		'y': cmd.Copy,
	}

	for key, command := range want {
		if got := Keymaps.Group(TxGroup).Resolve(tcell.NewEventKey(tcell.KeyRune, key, tcell.ModNone)); got != command {
			t.Errorf("%c in the transaction panel is %s, want %s", key, got, command)
		}
	}

	// F6 opens the panel from the editor and the results, and closes it again.
	for _, group := range []string{HomeGroup, TxGroup} {
		if got := Keymaps.Group(group).Resolve(tcell.NewEventKey(tcell.KeyF6, 0, tcell.ModNone)); got != cmd.OpenTransaction {
			t.Errorf("F6 in %s is %s", group, got)
		}
	}

	// And nothing else in the groups that share the screen takes F6.
	for _, group := range []string{EditorGroup, TableGroup, TreeGroup} {
		if got := Keymaps.Group(group).Resolve(tcell.NewEventKey(tcell.KeyF6, 0, tcell.ModNone)); got != cmd.Noop {
			t.Errorf("F6 in %s is %s: it would shadow the panel", group, got)
		}
	}
}

func TestObjectsGroupAndTheKeyThatOpensIt(t *testing.T) {
	keys := map[tcell.Key]cmd.Command{
		tcell.KeyEnter:   cmd.ObjectOpen,
		tcell.KeyCtrlL:   cmd.ObjectQuery,
		tcell.KeyCtrlF:   cmd.ObjectPin,
		tcell.KeyCtrlX:   cmd.ObjectForget,
		tcell.KeyDown:    cmd.MoveDown,
		tcell.KeyCtrlN:   cmd.MoveDown,
		tcell.KeyUp:      cmd.MoveUp,
		tcell.KeyCtrlP:   cmd.MoveUp,
		tcell.KeyBacktab: cmd.MoveUp,
		tcell.KeyPgDn:    cmd.PageNext,
		tcell.KeyPgUp:    cmd.PagePrev,
		tcell.KeyF3:      cmd.OpenObjects,
	}

	for key, command := range keys {
		if got := Keymaps.Group(ObjectsGroup).Resolve(tcell.NewEventKey(key, 0, tcell.ModNone)); got != command {
			t.Errorf("%v in the palette is %s, want %s", key, got, command)
		}
	}

	// The field takes every printable key: the palette binds none of them.
	for _, bind := range Keymaps.Group(ObjectsGroup) {
		if bind.Key.Char != 0 {
			t.Errorf("%s is a printable key, which the search field needs", bind.Key)
		}
	}

	if got := Keymaps.Group(HomeGroup).Resolve(tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModNone)); got != cmd.OpenObjects {
		t.Errorf("F3 in the home group is %s", got)
	}

	for _, group := range []string{EditorGroup, TableGroup, TreeGroup} {
		if got := Keymaps.Group(group).Resolve(tcell.NewEventKey(tcell.KeyF3, 0, tcell.ModNone)); got != cmd.Noop {
			t.Errorf("F3 in %s is %s: it would shadow the palette", group, got)
		}
	}
}

func TestGuardGroupAnswersWithYAndEscapeOnly(t *testing.T) {
	for event, want := range map[*tcell.EventKey]cmd.Command{
		tcell.NewEventKey(tcell.KeyRune, 'y', tcell.ModNone): cmd.GuardRun,
		tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone): cmd.GuardCancel,
		tcell.NewEventKey(tcell.KeyRune, 'n', tcell.ModNone): cmd.GuardCancel,
	} {
		if got := Keymaps.Group(GuardGroup).Resolve(event); got != want {
			t.Errorf("%v is %s, want %s", event.Name(), got, want)
		}
	}

	// Nothing answers by default: Enter, Space and the other letters are not an answer.
	for _, event := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, 'Y', tcell.ModNone),
		tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone),
	} {
		if got := Keymaps.Group(GuardGroup).Resolve(event); got != cmd.Noop {
			t.Errorf("%v is %s: only y runs it", event.Name(), got)
		}
	}
}

// K is one key for two things: it sorts ascending, except on a foreign key that
// has a value, where the table shows the row it points to (the table decides).
// So K has to stay a sort key in the table, and close the peek in the peek.
func TestKSortsInTheTableAndClosesThePeek(t *testing.T) {
	k := tcell.NewEventKey(tcell.KeyRune, 'K', tcell.ModNone)

	if got := Keymaps.Group(TableGroup).Resolve(k); got != cmd.SortAsc {
		t.Errorf("K in the table is %s, want SortAsc (the peek is decided by the cell)", got)
	}

	if got := Keymaps.Group(PeekGroup).Resolve(k); got != cmd.PeekClose {
		t.Errorf("K in the peek is %s, want PeekClose", got)
	}

	enter := tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)
	if got := Keymaps.Group(PeekGroup).Resolve(enter); got != cmd.PeekGo {
		t.Errorf("Enter in the peek is %s, want PeekGo", got)
	}
}
