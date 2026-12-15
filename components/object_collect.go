package components

import (
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/objnav"
)

// collectObjects walks the nodes, closed ones too, and gives the objects that
// classify names. A database whose objects have been read has at least one of them;
// one with none is not known to be loaded, so nothing that was used there is
// called gone.
func collectObjects(root *tview.TreeNode, classify func(*tview.TreeNode) (objnav.Object, bool)) ([]objnav.Object, func(string) bool) {
	var objects []objnav.Object

	loaded := map[string]bool{}
	seen := map[string]bool{}

	var walk func(node *tview.TreeNode)

	walk = func(node *tview.TreeNode) {
		if o, ok := classify(node); ok && !seen[o.Key()] {
			seen[o.Key()] = true
			loaded[o.Database] = true

			objects = append(objects, o)
		}

		for _, child := range node.GetChildren() {
			walk(child)
		}
	}

	if root != nil {
		walk(root)
	}

	return objects, func(database string) bool { return loaded[database] }
}
