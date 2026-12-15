package components

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/history"
	"github.com/jorgerojas26/lazysql/internal/objnav"
)

// objectUse is what is kept of the tables and views that were opened, for the
// connection: made when it is first wanted, in a file of its own (like the history,
// next to it, only the owner can read it).
type objectUse struct {
	once   sync.Once
	store  *objnav.Store
	failed sync.Once
}

func (home *Home) objectStore() *objnav.Store {
	home.objectUse.once.Do(func() {
		path := ""

		dir, err := history.GetAppConfigDir()
		if err != nil {
			// The palette still works for this run, and forgets at the end of it.
			logger.Error("Cannot keep the objects that were opened", map[string]any{"error": err.Error()})
		} else {
			path = filepath.Join(dir, "objects", history.SanitizeFilename(home.ConnectionIdentifier)+".json")
		}

		home.objectUse.store = objnav.OpenStore(path)
	})

	return home.objectUse.store
}

// objectOf is the object that a table of the tree is: the tree names it
// "schema.name" where the database has schemas.
func (home *Home) objectOf(database, name string, view bool) objnav.Object {
	o := objnav.Object{Database: database, Name: name, View: view}

	if home.DBDriver != nil && home.DBDriver.UseSchemas() {
		if schema, rest, ok := strings.Cut(name, "."); ok && rest != "" {
			o.Schema, o.Name = schema, rest
		}
	}

	return o
}

// noteObjectOpened counts a table that was opened, by any way there is: the tree,
// the palette, a foreign key. It writes a small file, so it is not for the
// goroutine of the screen.
func (home *Home) noteObjectOpened(o objnav.Object) {
	if err := home.objectStore().Touch(o, time.Now()); err != nil {
		home.objectUse.failed.Do(func() {
			logger.Error("Cannot keep the objects that were opened", map[string]any{"error": err.Error()})
		})
	}
}

// treeObjects are the tables and views that the tree has loaded, and whether all of
// the objects of a database are there. It reads the nodes, so it is on the goroutine
// of the screen; it asks the database nothing.
func (home *Home) treeObjects() ([]objnav.Object, func(string) bool) {
	return collectObjects(home.Tree.GetRoot(), func(node *tview.TreeNode) (objnav.Object, bool) {
		if !isDataNode(node) {
			return objnav.Object{}, false
		}

		data := home.Tree.GetTreeNodeData(node)
		if data.Type != NodeTypeTable && data.Type != NodeTypeView {
			return objnav.Object{}, false
		}

		return objnav.Object{Database: data.Database, Schema: data.Schema, Name: data.Name, View: data.Type == NodeTypeView}, true
	})
}

// showObjects opens the palette. It is on the goroutine of the screen.
func (home *Home) showObjects() {
	if mainPages == nil || mainPages.HasPage(pageNameObjects) {
		return
	}

	store := home.objectStore()

	src := paletteSource{
		objects: home.treeObjects,
		entries: store.Entries,
		open:    home.openObject,
		pin: func(o objnav.Object, pinned bool) error {
			return store.SetPinned(o, pinned, time.Now())
		},
		forget: store.Forget,
	}

	NewObjectPalette(mainPages, src).Show(App.GetFocus())
}

// openObject goes to the object chosen in the palette: a table opens as the tree
// opens it; a view, and any object when asSelect, opens as a SELECT in an editor
// tab, which is not run until it is looked at. The palette has closed already.
func (home *Home) openObject(o objnav.Object, asSelect bool) {
	if o.View || asSelect {
		go home.noteObjectOpened(o)

		reference := home.DBDriver.FormatReference(o.Name)
		if o.Schema != "" {
			reference = home.DBDriver.FormatReference(o.Schema) + "." + reference
		}

		home.openQueryTab("SELECT "+o.Name, "SELECT * FROM "+reference+";")

		return
	}

	// The tree publishes what is chosen; the table opens from there, on another
	// goroutine, as it does for a table chosen in the tree, and is counted there.
	home.Tree.SetSelectedDatabase(o.Database)
	home.Tree.SetSelectedTable(o.Label())
}
