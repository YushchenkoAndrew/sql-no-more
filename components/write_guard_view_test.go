package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

type guardHarness struct {
	t      *testing.T
	view   *WriteGuardView
	pages  *tview.Pages
	screen tcell.SimulationScreen
	runs   int
	nos    int
}

func newGuardHarness(t *testing.T, sql string, ctx writeguard.Context) *guardHarness {
	t.Helper()

	verdict := writeguard.Decide(sqlstmt.Postgres, sql, ctx)
	if verdict.Action == writeguard.Allow {
		t.Fatalf("%q is not asked about", sql)
	}

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}

	screen.SetSize(120, 36)
	t.Cleanup(screen.Fini)

	h := &guardHarness{t: t, screen: screen, pages: tview.NewPages()}
	h.view = NewWriteGuardView(h.pages, guardSource{
		verdict: verdict,
		env:     ctx.Env,
		run:     func() { h.runs++ },
		cancel:  func() { h.nos++ },
	})
	h.view.Show(tview.NewBox())

	return h
}

func (h *guardHarness) draw() string {
	h.t.Helper()

	h.screen.Clear()
	h.view.Grid.SetRect(0, 0, 120, 36)
	h.view.Grid.Draw(h.screen)
	h.screen.Show()

	cells, width, height := h.screen.GetContents()

	var out strings.Builder

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if runes := cells[y*width+x].Runes; len(runes) > 0 {
				out.WriteRune(runes[0])
			} else {
				out.WriteByte(' ')
			}
		}

		out.WriteByte('\n')
	}

	return out.String()
}

func (h *guardHarness) mustShow(wants ...string) string {
	h.t.Helper()

	screen := h.draw()

	for _, want := range wants {
		if !strings.Contains(screen, want) {
			h.t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}

	return screen
}

// press gives keys to what has the focus, which is what the screen would do.
func (h *guardHarness) press(keys ...any) {
	h.t.Helper()

	for _, key := range keys {
		switch k := key.(type) {
		case rune:
			h.send(tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone))
		case tcell.Key:
			h.send(tcell.NewEventKey(k, 0, tcell.ModNone))
		case string:
			for _, r := range k {
				h.press(r)
			}
		}
	}
}

func (h *guardHarness) send(event *tcell.EventKey) {
	focus := tview.Primitive(h.view.text)
	if h.view.typed {
		focus = h.view.input
	}

	focus.InputHandler()(event, func(tview.Primitive) {})
}

func (h *guardHarness) open() bool { return h.pages.HasPage(pageNameWriteGuard) }

var prodCtx = writeguard.Context{Env: writeguard.Env{Kind: writeguard.Production}, Connection: "shop-prod"}

func TestTheQuestionSaysWhatIsWrongAndWhere(t *testing.T) {
	h := newGuardHarness(t, "UPDATE a SET x = 1 WHERE id = 1;\nDELETE FROM orders;\nDROP TABLE old_orders", writeguard.Context{})

	h.mustShow("Write guard", "Run these 3 statements", "It can destroy data",
		"2/3  DELETE without WHERE: every row of orders is changed", "DELETE FROM orders",
		"3/3  DROP TABLE old_orders removes it for good", "y run", "n or Esc cancel")

	if h.view.typed {
		t.Fatal("outside production the question is a yes or a no")
	}
}

func TestYRunsAndNOrEscapeDoNot(t *testing.T) {
	h := newGuardHarness(t, "DELETE FROM t", writeguard.Context{})

	h.press(tcell.KeyEnter, tcell.KeyDown, 'x', tcell.KeyTab, 'Y', ' ')

	if h.runs != 0 || h.nos != 0 || !h.open() {
		t.Fatalf("only y answers (Enter and the others do not): runs %d, nos %d", h.runs, h.nos)
	}

	h.press('y')

	if h.runs != 1 || h.nos != 0 || h.open() {
		t.Fatalf("y runs it and closes the question: runs %d open %v", h.runs, h.open())
	}

	h.press('y', tcell.KeyEscape)

	if h.runs != 1 {
		t.Fatal("it is answered once")
	}

	for _, key := range []any{tcell.KeyEscape, 'n'} {
		h := newGuardHarness(t, "DELETE FROM t", writeguard.Context{})
		h.press(key)

		if h.runs != 0 || h.nos != 1 || h.open() {
			t.Fatalf("%v cancels: runs %d nos %d open %v", key, h.runs, h.nos, h.open())
		}
	}
}

func TestOnProductionTheNameOfTheConnectionIsTyped(t *testing.T) {
	h := newGuardHarness(t, "DROP TABLE users", prodCtx)

	if !h.view.typed {
		t.Fatal("a typed question")
	}

	h.mustShow("PRODUCTION", "Type shop-prod to run it", "Enter run (when the name is right)", "Write guard · PROD")

	// The letters are the field's, whatever they are bound to elsewhere.
	h.press("yn")

	if h.runs != 0 || h.nos != 0 || h.view.input.GetText() != "yn" {
		t.Fatalf("y and n are typed: runs %d nos %d text %q", h.runs, h.nos, h.view.input.GetText())
	}

	h.press(tcell.KeyEnter)

	if h.runs != 0 || !h.open() {
		t.Fatal("a wrong name does not run it")
	}

	h.mustShow("That is not the name of the connection")

	h.press(tcell.KeyBackspace2, tcell.KeyBackspace2)
	h.press("shop-prod")
	h.mustShow("Enter run")

	if strings.Contains(h.draw(), "That is not") {
		t.Fatal("typing clears the complaint")
	}

	h.press(tcell.KeyEnter)

	if h.runs != 1 || h.open() {
		t.Fatalf("the right name runs it: %d", h.runs)
	}
}

func TestTheTypedNameMustBeExact(t *testing.T) {
	for _, typed := range []string{"Shop-prod", "shop-pro", "shop-prod2", "shop prod", ""} {
		h := newGuardHarness(t, "DROP TABLE users", prodCtx)
		h.press(typed, tcell.KeyEnter)

		if h.runs != 0 {
			t.Fatalf("%q is not the name", typed)
		}
	}

	h := newGuardHarness(t, "DROP TABLE users", prodCtx)
	h.press("  shop-prod ", tcell.KeyEnter)

	if h.runs != 1 {
		t.Fatal("blanks around it do not matter")
	}
}

func TestTypedQuestionEscapeCancels(t *testing.T) {
	h := newGuardHarness(t, "DROP TABLE users", prodCtx)
	h.press("shop-prod", tcell.KeyEscape)

	if h.runs != 0 || h.nos != 1 || h.open() {
		t.Fatalf("runs %d nos %d", h.runs, h.nos)
	}
}

func TestAConnectionNameCannotBreakTheLabel(t *testing.T) {
	ctx := prodCtx
	ctx.Connection = "[red]shop"

	h := newGuardHarness(t, "DROP TABLE users", ctx)
	h.mustShow("Type [red]shop to run it")

	h.press("[red]shop", tcell.KeyEnter)

	if h.runs != 1 {
		t.Fatal("it can be typed as it is written")
	}
}

func TestTheQuestionListsAtMostSixAndCountsTheRest(t *testing.T) {
	h := newGuardHarness(t, strings.Repeat("DELETE FROM t;\n", 10), writeguard.Context{})
	h.mustShow("…and 4 statements more")
}

func TestTheQuestionSaysWhenATransactionCanUndoIt(t *testing.T) {
	h := newGuardHarness(t, "DELETE FROM t", writeguard.Context{InTransaction: true})
	h.mustShow("in a transaction", "roll it back")
}

func TestAnExcerptWithBracketsIsNotColored(t *testing.T) {
	h := newGuardHarness(t, "DELETE FROM [dbo].[t]", writeguard.Context{})
	h.mustShow("DELETE FROM [dbo].[t]")
}

func TestTheQuestionSurvivesATinyWindow(t *testing.T) {
	h := newGuardHarness(t, "DROP TABLE users", prodCtx)
	h.screen.SetSize(12, 3)
	h.view.Grid.SetRect(0, 0, 12, 3)
	h.view.Grid.Draw(h.screen) // must not panic
}
