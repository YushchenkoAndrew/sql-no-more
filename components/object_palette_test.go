package components

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/objnav"
)

var paletteNow = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

type paletteHarness struct {
	t       *testing.T
	palette *ObjectPalette
	screen  tcell.SimulationScreen
	objects []objnav.Object
	entries []objnav.Entry
	loaded  map[string]bool
	opened  []string
	pinned  []string
	forgot  []string
	pinErr  error
}

func tbl(schema, name string) objnav.Object {
	return objnav.Object{Database: "shop", Schema: schema, Name: name}
}

func newPaletteHarness(t *testing.T) *paletteHarness {
	t.Helper()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}

	screen.SetSize(120, 34)
	t.Cleanup(screen.Fini)

	h := &paletteHarness{
		t: t, screen: screen, loaded: map[string]bool{"shop": true},
		objects: []objnav.Object{
			tbl("public", "orders"), tbl("public", "order_items"), tbl("public", "users"),
			{Database: "shop", Schema: "public", Name: "active_users", View: true},
			tbl("audit", "users"), tbl("public", "carts"),
		},
	}

	h.build()

	return h
}

func (h *paletteHarness) build() {
	src := paletteSource{
		objects: func() ([]objnav.Object, func(string) bool) {
			return h.objects, func(db string) bool { return h.loaded[db] }
		},
		entries: func() []objnav.Entry { return h.entries },
		open: func(o objnav.Object, asSelect bool) {
			kind := "open"
			if asSelect {
				kind = "select"
			}

			h.opened = append(h.opened, kind+" "+o.Path())
		},
		pin: func(o objnav.Object, pinned bool) error {
			if h.pinErr != nil {
				return h.pinErr
			}

			state := "pin"
			if !pinned {
				state = "unpin"
			}

			h.pinned = append(h.pinned, state+" "+o.Path())

			// What the store would hold now.
			for i, e := range h.entries {
				if e.Key() == o.Key() {
					h.entries[i].Pinned = pinned

					return nil
				}
			}

			h.entries = append(h.entries, objnav.Entry{Object: o, Pinned: pinned, Last: paletteNow})

			return nil
		},
		forget: func(key string) error {
			h.forgot = append(h.forgot, key)

			var left []objnav.Entry

			for _, e := range h.entries {
				if e.Key() != key {
					left = append(left, e)
				}
			}

			h.entries = left

			return nil
		},
	}

	h.palette = NewObjectPalette(tview.NewPages(), src)
	h.palette.now = func() time.Time { return paletteNow }
	h.palette.refresh(false)
	h.palette.Show(tview.NewBox())
}

func (h *paletteHarness) draw() string {
	h.t.Helper()

	h.screen.Clear()
	h.palette.Grid.SetRect(0, 0, 120, 34)
	h.palette.Grid.Draw(h.screen)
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

func (h *paletteHarness) press(keys ...any) {
	h.t.Helper()

	for _, key := range keys {
		var event *tcell.EventKey

		switch k := key.(type) {
		case rune:
			event = tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone)
		case tcell.Key:
			event = tcell.NewEventKey(k, 0, tcell.ModNone)
		case string:
			for _, r := range k {
				h.press(r)
			}

			continue
		}

		// The field gets the keys the palette does not take, as it would.
		if captured := h.palette.key(event); captured != nil {
			h.palette.input.InputHandler()(captured, func(tview.Primitive) {})
		}
	}
}

func (h *paletteHarness) mustShow(wants ...string) string {
	h.t.Helper()

	screen := h.draw()

	for _, want := range wants {
		if !strings.Contains(screen, want) {
			h.t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}

	return screen
}

func (h *paletteHarness) chosenLabel() string {
	item, ok := h.palette.chosen()
	if !ok {
		return ""
	}

	return item.Path()
}

func TestPaletteListsEverythingByNameWhenNothingWasUsed(t *testing.T) {
	h := newPaletteHarness(t)

	screen := h.mustShow("All objects · 6", "audit.users", "public.carts", "active_users", "6 objects in the schema")

	if !strings.Contains(screen, "view") {
		t.Fatalf("a view says so:\n%s", screen)
	}

	if got := h.chosenLabel(); got != "shop.audit.users" {
		t.Fatalf("the first one is chosen: %q", got)
	}
}

func TestPaletteTypingFindsByCharactersInOrderAndChoosesTheBestMatch(t *testing.T) {
	h := newPaletteHarness(t)

	h.press("ordit")
	h.mustShow("order_items")

	if h.chosenLabel() != "shop.public.order_items" {
		t.Fatalf("%q", h.chosenLabel())
	}

	h.press(tcell.KeyCtrlU) // the field's own editing still works
	h.press("zzz")
	h.mustShow("Nothing matches", "6 objects")

	if h.chosenLabel() != "" {
		t.Fatal("nothing is chosen where nothing matches")
	}

	h.press(tcell.KeyEnter)

	if len(h.opened) != 0 {
		t.Fatalf("Enter on nothing opens nothing: %v", h.opened)
	}
}

func TestPaletteShowsFavoritesRecentAndFrequentFirst(t *testing.T) {
	h := newPaletteHarness(t)
	h.entries = []objnav.Entry{
		{Object: tbl("public", "carts"), Pinned: true, Count: 1, Last: paletteNow.Add(-time.Hour)},
		{Object: tbl("public", "users"), Count: 12, Last: paletteNow.Add(-5 * time.Minute)},
	}
	h.palette.refresh(true)

	screen := h.mustShow("Favorites · 1", "Recent · 1", "All objects · 4", "★", "12× · 5 min ago")

	if h.chosenLabel() != "shop.public.carts" {
		t.Fatalf("the first favorite is chosen: %q", h.chosenLabel())
	}

	if strings.Index(screen, "Favorites") > strings.Index(screen, "Recent") || strings.Index(screen, "Recent") > strings.Index(screen, "All objects") {
		t.Fatalf("order:\n%s", screen)
	}
}

func TestPaletteMovesOverHeadingsAndDoesNotWrap(t *testing.T) {
	h := newPaletteHarness(t)
	h.entries = []objnav.Entry{{Object: tbl("public", "carts"), Pinned: true, Count: 1, Last: paletteNow}}
	h.palette.refresh(true)

	h.press(tcell.KeyDown)

	if got := h.chosenLabel(); got == "shop.public.carts" || got == "" {
		t.Fatalf("down goes over the heading to the next object: %q", got)
	}

	h.press(tcell.KeyUp, tcell.KeyUp, tcell.KeyUp)

	if h.chosenLabel() != "shop.public.carts" {
		t.Fatalf("up stops at the first: %q", h.chosenLabel())
	}

	for i := 0; i < 20; i++ {
		h.press(tcell.KeyCtrlN)
	}

	last := h.chosenLabel()
	h.press(tcell.KeyTab)

	if h.chosenLabel() != last {
		t.Fatal("down stops at the last")
	}

	h.press(tcell.KeyPgUp)

	if h.chosenLabel() == last {
		t.Fatal("a page up moves")
	}
}

func TestPaletteEnterOpensCtrlLOpensASelect(t *testing.T) {
	h := newPaletteHarness(t)

	h.press("carts", tcell.KeyEnter)

	if len(h.opened) != 1 || h.opened[0] != "open shop.public.carts" {
		t.Fatalf("%v", h.opened)
	}

	if h.palette.pages.HasPage(pageNameObjects) {
		t.Fatal("it closes when something is opened")
	}

	h = newPaletteHarness(t)
	h.press("carts", tcell.KeyCtrlL)

	if len(h.opened) != 1 || h.opened[0] != "select shop.public.carts" {
		t.Fatalf("%v", h.opened)
	}
}

func TestPaletteEscapeAndItsKeyClose(t *testing.T) {
	h := newPaletteHarness(t)

	if !h.palette.pages.HasPage(pageNameObjects) {
		t.Fatal("open")
	}

	h.press(tcell.KeyEscape)

	if h.palette.pages.HasPage(pageNameObjects) || len(h.opened) != 0 {
		t.Fatal("Esc closes without opening")
	}

	h.palette.Show(tview.NewBox())
	h.press(tcell.KeyF3)

	if h.palette.pages.HasPage(pageNameObjects) {
		t.Fatal("F3 closes it too")
	}
}

func TestPaletteFavoritesCanBeToggledAndKeepTheChoice(t *testing.T) {
	h := newPaletteHarness(t)

	h.press("carts", tcell.KeyCtrlF)

	if len(h.pinned) != 1 || h.pinned[0] != "pin shop.public.carts" {
		t.Fatalf("%v", h.pinned)
	}

	h.mustShow("public.carts is a favorite", "★")

	// Cleared field: it is first, under Favorites, and chosen.
	h.press(tcell.KeyCtrlU)
	h.palette.refresh(true)

	if h.chosenLabel() != "shop.public.carts" {
		t.Fatalf("%q", h.chosenLabel())
	}

	h.press(tcell.KeyCtrlF)

	if len(h.pinned) != 2 || h.pinned[1] != "unpin shop.public.carts" {
		t.Fatalf("%v", h.pinned)
	}

	h.mustShow("is not a favorite any more")

	h.pinErr = errors.New("disk full")
	h.press(tcell.KeyCtrlF)
	h.mustShow("Not saved: disk full")
}

func TestPaletteForgetsOnlyWhatIsKept(t *testing.T) {
	h := newPaletteHarness(t)

	h.press("carts", tcell.KeyCtrlX)
	h.mustShow("Nothing is kept of public.carts")

	if len(h.forgot) != 0 {
		t.Fatal("nothing to forget")
	}

	h.entries = []objnav.Entry{{Object: tbl("public", "carts"), Count: 3, Last: paletteNow}}
	h.palette.refresh(true)
	h.press(tcell.KeyCtrlX)

	if len(h.forgot) != 1 || h.forgot[0] != tbl("public", "carts").Key() {
		t.Fatalf("%v", h.forgot)
	}

	h.mustShow("Forgot public.carts")
}

func TestPaletteADroppedObjectIsShownAndNotOpened(t *testing.T) {
	h := newPaletteHarness(t)
	h.entries = []objnav.Entry{
		{Object: tbl("public", "customers"), Pinned: true, Count: 4, Last: paletteNow.Add(-time.Hour)},
		{Object: objnav.Object{Database: "other", Name: "events"}, Count: 2, Last: paletteNow.Add(-time.Hour)},
	}
	h.palette.refresh(true)

	h.mustShow("customers", "not in the schema", "Ctrl-X forgets", "events")

	if h.chosenLabel() != "shop.public.customers" {
		t.Fatalf("%q", h.chosenLabel())
	}

	h.press(tcell.KeyEnter)

	if len(h.opened) != 0 || !h.palette.pages.HasPage(pageNameObjects) {
		t.Fatalf("a dropped table is not opened, and the palette stays: %v", h.opened)
	}

	h.mustShow("is not in the schema any more")

	h.press(tcell.KeyCtrlX)

	if len(h.forgot) != 1 {
		t.Fatal("it can be forgotten")
	}

	// The one on a database that is not loaded is not called gone, and opens.
	h.press("events", tcell.KeyEnter)

	if len(h.opened) != 1 || h.opened[0] != "open other.events" {
		t.Fatalf("%v", h.opened)
	}
}

func TestPaletteWithNothingLoadedSaysSo(t *testing.T) {
	h := newPaletteHarness(t)
	h.objects = nil
	h.palette.refresh(true)

	h.mustShow("still reading the schema")
	h.press(tcell.KeyEnter, tcell.KeyDown, tcell.KeyCtrlF, tcell.KeyCtrlX, tcell.KeyCtrlL) // nothing to act on

	if len(h.opened)+len(h.pinned)+len(h.forgot) != 0 {
		t.Fatal("no object, no action")
	}
}

func TestPaletteScrollsALongList(t *testing.T) {
	h := newPaletteHarness(t)

	h.objects = nil
	for i := 0; i < 300; i++ {
		h.objects = append(h.objects, tbl("public", "table_"+string(rune('a'+i%26))+string(rune('a'+(i/26)%26))+string(rune('a'+i/676))))
	}

	h.palette.refresh(true)

	for i := 0; i < 150; i++ {
		h.press(tcell.KeyDown)
	}

	item, ok := h.palette.chosen()
	if !ok {
		t.Fatal("something is chosen")
	}

	h.mustShow(item.Label())

	h.press(tcell.KeyUp)
	item, _ = h.palette.chosen()
	h.mustShow(item.Label())
}

func TestPaletteDoesNotDrawInATinyWindow(t *testing.T) {
	h := newPaletteHarness(t)
	h.screen.SetSize(14, 4)
	h.palette.Grid.SetRect(0, 0, 14, 4)
	h.palette.Grid.Draw(h.screen) // must not panic
}

func TestCollectObjectsWalksClosedNodesAndSaysWhatIsLoaded(t *testing.T) {
	root := tview.NewTreeNode("root")
	shop := tview.NewTreeNode("shop").SetExpanded(false).SetReference("shop")
	other := tview.NewTreeNode("other").SetReference("other")
	section := tview.NewTreeNode("tables").SetReference("shop.public.tables")
	users := tview.NewTreeNode("users").SetReference("shop.public.users")
	again := tview.NewTreeNode("users").SetReference("shop.public.users")
	placeholder := tview.NewTreeNode("loading…")

	root.AddChild(shop)
	root.AddChild(other)
	shop.AddChild(section)
	section.AddChild(users)
	section.AddChild(again)
	other.AddChild(placeholder)

	classify := func(node *tview.TreeNode) (objnav.Object, bool) {
		ref, ok := node.GetReference().(string)
		if !ok || !strings.HasSuffix(ref, ".users") {
			return objnav.Object{}, false
		}

		return objnav.Object{Database: "shop", Schema: "public", Name: "users"}, true
	}

	objects, known := collectObjects(root, classify)

	if len(objects) != 1 || objects[0].Name != "users" {
		t.Fatalf("a closed node is walked, and the same object is listed once: %v", objects)
	}

	if !known("shop") || known("other") {
		t.Fatal("only a database that gave an object is known to be loaded")
	}

	if objects, known := collectObjects(nil, classify); len(objects) != 0 || known("shop") {
		t.Fatal("no tree, nothing")
	}
}
