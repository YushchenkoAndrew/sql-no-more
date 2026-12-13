package vimedit

import "testing"

func TestEscapeAlwaysLeavesInsertMode(t *testing.T) {
	e := New()
	press(t, e, "SELECT")
	wantMode(t, e, Insert)

	res := e.Handle(Key{Code: KeyEsc})
	wantMode(t, e, Normal)
	if res.Leave {
		t.Fatal("Esc in Insert mode must switch to Normal mode, not leave the editor")
	}
	// The cursor steps back onto the last character, like vim.
	wantCursor(t, e, 0, 5)

	res = e.Handle(Key{Code: KeyEsc})
	if !res.Leave {
		t.Fatal("Esc in Normal mode with nothing pending must ask to leave")
	}
}

func TestEscapeCancelsPendingBeforeLeaving(t *testing.T) {
	e := newNormal("abc")
	press(t, e, "2d")
	if e.Pending() != "2d" {
		t.Fatalf("pending = %q, want %q", e.Pending(), "2d")
	}
	if res := e.Handle(Key{Code: KeyEsc}); res.Leave {
		t.Fatal("Esc with a pending operator must cancel it, not leave the editor")
	}
	if e.Pending() != "" {
		t.Fatalf("pending = %q after Esc, want empty", e.Pending())
	}
	if res := e.Handle(Key{Code: KeyEsc}); !res.Leave {
		t.Fatal("second Esc should leave the editor")
	}
}

func TestTabInsertsTwoSpaces(t *testing.T) {
	e := New()
	press(t, e, "a<Tab>b")
	if got := e.Text(); got != "a  b" {
		t.Fatalf("text = %q, want %q", got, "a  b")
	}
	press(t, e, "<Tab>")
	if got := e.Text(); got != "a  b  " {
		t.Fatalf("text = %q, want two more spaces", got)
	}
}

func TestShiftTabDedents(t *testing.T) {
	e := New()
	press(t, e, "<Tab><Tab>x")
	if got := e.Text(); got != "    x" {
		t.Fatalf("text = %q", got)
	}
	press(t, e, "<S-Tab>")
	if got := e.Text(); got != "  x" {
		t.Fatalf("text = %q, want one level removed", got)
	}
	wantCursor(t, e, 0, 3)
	press(t, e, "<S-Tab><S-Tab>")
	if got := e.Text(); got != "x" {
		t.Fatalf("text = %q, want fully dedented", got)
	}
}

func TestBackspaceUndoesTab(t *testing.T) {
	e := New()
	press(t, e, "<Tab>")
	press(t, e, "<BS>")
	if got := e.Text(); got != "" {
		t.Fatalf("text = %q, want the whole indent unit removed", got)
	}
	press(t, e, " <BS>")
	if got := e.Text(); got != "" {
		t.Fatalf("text = %q, want single space removed", got)
	}
}

func TestBackspaceIsRuneAware(t *testing.T) {
	e := New()
	press(t, e, "añ😀")
	press(t, e, "<BS>")
	if got := e.Text(); got != "añ" {
		t.Fatalf("text = %q, want %q", got, "añ")
	}
	press(t, e, "<BS>")
	if got := e.Text(); got != "a" {
		t.Fatalf("text = %q, want %q", got, "a")
	}
}

func TestMultibyteMotions(t *testing.T) {
	e := newNormal("héllo wörld")
	press(t, e, "lll")
	wantCursor(t, e, 0, 4) // h(1) é(2) then two l: col 4 is the second one...
	press(t, e, "x")
	if got := e.Text(); got != "hélo wörld" {
		t.Fatalf("text = %q", got)
	}
	press(t, e, "$")
	r, c := e.Cursor()
	if r != 0 || e.Lines()[0][c:] != "d" {
		t.Fatalf("$ landed at %d: %q", c, e.Lines()[0][c:])
	}
}

func TestAutoIndentOnEnter(t *testing.T) {
	e := New()
	press(t, e, "<Tab>SELECT<CR>x")
	if got := e.Text(); got != "  SELECT\n  x" {
		t.Fatalf("text = %q", got)
	}
}

func TestAutoIndentDroppedWhenNothingTyped(t *testing.T) {
	e := New()
	press(t, e, "<Tab>a<CR><Esc>")
	if got := e.Text(); got != "  a\n" {
		t.Fatalf("text = %q, want untouched auto indent removed", got)
	}
}

func TestEnterSplitsLine(t *testing.T) {
	e := New()
	press(t, e, "abcd<Left><Left><CR>")
	if got := e.Text(); got != "ab\ncd" {
		t.Fatalf("text = %q", got)
	}
	wantCursor(t, e, 1, 0)
}

func TestInsertSessionIsOneUndoStep(t *testing.T) {
	e := newNormal("")
	press(t, e, "ihello world<Esc>")
	if got := e.Text(); got != "hello world" {
		t.Fatalf("text = %q", got)
	}
	press(t, e, "u")
	if got := e.Text(); got != "" {
		t.Fatalf("one undo should remove the whole insert session, got %q", got)
	}
	press(t, e, "<C-r>")
	if got := e.Text(); got != "hello world" {
		t.Fatalf("redo = %q", got)
	}
}

func TestUndoRestoresCursor(t *testing.T) {
	e := newNormal("one two")
	press(t, e, "wdw")
	press(t, e, "u")
	if got := e.Text(); got != "one two" {
		t.Fatalf("text = %q", got)
	}
	wantCursor(t, e, 0, 4)
}

func TestWordDeleteInInsert(t *testing.T) {
	e := New()
	press(t, e, "select * from users<C-w>")
	if got := e.Text(); got != "select * from " {
		t.Fatalf("text = %q", got)
	}
	press(t, e, "<C-u>")
	if got := e.Text(); got != "" {
		t.Fatalf("text = %q", got)
	}
}

func TestInsertArrowsAndHomeEnd(t *testing.T) {
	e := New()
	press(t, e, "abc<Home>X<End>Y")
	if got := e.Text(); got != "XabcY" {
		t.Fatalf("text = %q", got)
	}
	press(t, e, "<Left><Left><Left>")
	press(t, e, "-")
	if got := e.Text(); got != "Xa-bcY" {
		t.Fatalf("text = %q", got)
	}
}

func TestAutoCaseHook(t *testing.T) {
	e := New()
	e.SetAutoCase(func(word string) (string, bool) {
		switch word {
		case "select", "from":
			return "SELECT", true
		}
		return "", false
	})
	press(t, e, "select ")
	if got := e.Text(); got != "SELECT " {
		t.Fatalf("text = %q", got)
	}
}

func TestAutoCaseSkipsStringsAndComments(t *testing.T) {
	up := func(word string) (string, bool) {
		if word == "select" {
			return "SELECT", true
		}
		return "", false
	}
	e := New()
	e.SetAutoCase(up)
	press(t, e, "x = 'select ")
	if got := e.Text(); got != "x = 'select " {
		t.Fatalf("keyword inside a string literal must stay untouched, got %q", got)
	}

	e = New()
	e.SetAutoCase(up)
	press(t, e, "-- select ")
	if got := e.Text(); got != "-- select " {
		t.Fatalf("keyword inside a comment must stay untouched, got %q", got)
	}
}

func TestPasteIsVerbatimAndOneUndoStep(t *testing.T) {
	e := New()
	e.SetAutoCase(func(string) (string, bool) { return "X", true })
	e.Paste("select 1;\r\nselect 2;")
	if got := e.Text(); got != "select 1;\nselect 2;" {
		t.Fatalf("text = %q", got)
	}
	wantCursor(t, e, 1, 9)
	press(t, e, "<Esc>u")
	if got := e.Text(); got != "" {
		t.Fatalf("paste should undo in one step, got %q", got)
	}
}

func TestSetTextCursorAndUndo(t *testing.T) {
	e := New()
	e.SetText("a\nbc", true)
	wantCursor(t, e, 1, 2)
	e.SetText("zzz", false)
	wantCursor(t, e, 0, 0)
	press(t, e, "<Esc>u")
	if got := e.Text(); got != "a\nbc" {
		t.Fatalf("undo after SetText = %q", got)
	}
}

func TestRevisionOnlyChangesWithText(t *testing.T) {
	e := newNormal("abc")
	rev := e.Revision()
	press(t, e, "lll")
	if e.Revision() != rev {
		t.Fatal("motions must not bump the revision")
	}
	res := press(t, e, "x")
	if e.Revision() == rev || !res.Changed {
		t.Fatal("x must bump the revision and report Changed")
	}
}

func TestYankHook(t *testing.T) {
	var got []string
	e := newNormal("one\ntwo")
	e.SetYankHook(func(s string) { got = append(got, s) })
	press(t, e, "yiw")
	press(t, e, "yy")
	if len(got) != 2 || got[0] != "one" || got[1] != "one\n" {
		t.Fatalf("yank hook = %q", got)
	}
	press(t, e, "xdd")
	if len(got) != 2 {
		t.Fatalf("deleting must not reach the yank hook, got %q", got)
	}
}

func TestAltSequenceDoesNotLeak(t *testing.T) {
	// Unknown keys in Normal mode are swallowed, not inserted.
	e := newNormal("abc")
	press(t, e, "Q<Tab>")
	if got := e.Text(); got != "abc" {
		t.Fatalf("text = %q", got)
	}
	wantMode(t, e, Normal)
}

func TestComplete(t *testing.T) {
	t.Run("replaces the word before the cursor", func(t *testing.T) {
		e := New()
		press(t, e, "SELECT us")
		e.Complete(2, "users")
		if got := e.Text(); got != "SELECT users" {
			t.Fatalf("text = %q", got)
		}
		wantCursor(t, e, 0, 12)
	})
	t.Run("inserts at the cursor without a prefix", func(t *testing.T) {
		e := New()
		press(t, e, "users.")
		e.Complete(0, "id")
		if got := e.Text(); got != "users.id" {
			t.Fatalf("text = %q", got)
		}
	})
	t.Run("keeps the text after the cursor and never splits a rune", func(t *testing.T) {
		e := New()
		press(t, e, "éa b")
		press(t, e, "<Left><Left>")
		e.Complete(1, "x")
		if got := e.Text(); got != "éx b" {
			t.Fatalf("text = %q", got)
		}
		e.Complete(99, "z")
		if got := e.Text(); got != "z b" {
			t.Fatalf("text after oversized n = %q", got)
		}
	})
	t.Run("undoes together with the insert that led to it", func(t *testing.T) {
		e := New()
		e.SetText("", false)
		press(t, e, "se<Esc>")
		press(t, e, "a")
		e.Complete(0, "lect")
		press(t, e, "<Esc>u")
		if got := e.Text(); got != "se" {
			t.Fatalf("text after undo = %q", got)
		}
	})
	t.Run("does nothing outside Insert mode", func(t *testing.T) {
		e := newNormal("abc")
		e.Complete(1, "x")
		if got := e.Text(); got != "abc" {
			t.Fatalf("text = %q", got)
		}
	})
}

func TestEnterNormal(t *testing.T) {
	e := New()
	press(t, e, "select")
	wantMode(t, e, Insert)

	e.EnterNormal()
	wantMode(t, e, Normal)

	// A half typed command is dropped and Normal mode stays Normal.
	press(t, e, "d")
	e.EnterNormal()
	wantMode(t, e, Normal)
	if e.Pending() != "" {
		t.Errorf("pending after EnterNormal = %q, want none", e.Pending())
	}

	press(t, e, "v")
	wantMode(t, e, Visual)
	e.EnterNormal()
	wantMode(t, e, Normal)
}

func TestSetCursorMovesWithoutChangingText(t *testing.T) {
	e := newNormal("SELECT 1\nFROM users\nWHERE id = 3")
	rev := e.Revision()
	text := e.Text()

	e.SetCursor(1, 5)
	wantCursor(t, e, 1, 5)

	if e.Revision() != rev || e.Text() != text {
		t.Fatal("SetCursor changed the buffer")
	}

	// Out of the buffer: brought back to the nearest place in it. In Normal
	// mode the cursor sits on a character, not after the last one.
	e.SetCursor(99, 99)
	wantCursor(t, e, 2, len("WHERE id = 3")-1)

	e.SetCursor(-4, -4)
	wantCursor(t, e, 0, 0)
}

func TestSetCursorKeepsTheCursorOnWholeCharacters(t *testing.T) {
	e := newNormal("a日b")

	// Byte 2 is the middle of the 3 byte character that starts at byte 1.
	e.SetCursor(0, 2)
	wantCursor(t, e, 0, 1)

	// The column that j and k remember follows the new place.
	e2 := newNormal("abcdef\nxy\nabcdef")
	e2.SetCursor(0, 4)
	press(t, e2, "j")
	wantCursor(t, e2, 1, 1)
	press(t, e2, "j")
	wantCursor(t, e2, 2, 4)
}

func TestSetCursorInInsertModeMayStandAfterTheLastCharacter(t *testing.T) {
	e := New()
	e.SetText("abc", false)
	wantMode(t, e, Insert)

	e.SetCursor(0, 3)
	wantCursor(t, e, 0, 3)
}
