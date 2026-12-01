package components

import (
	"strings"
	"testing"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

func filterTestTree() (root *tview.TreeNode, found []*tview.TreeNode, names func() []string) {
	node := func(name string) *tview.TreeNode {
		return tview.NewTreeNode(name).SetReference(name)
	}

	root = tview.NewTreeNode("-")
	schemaA, schemaB := node("schema_a"), node("schema_b")
	example1, example2, target := node("example_1"), node("example2"), node("what_im_looking_for")
	other1, other2, other3 := node("example1"), node("i_still_havent_found"), node("example3")

	root.AddChild(schemaA).AddChild(schemaB)
	schemaA.AddChild(example1).AddChild(example2).AddChild(target)
	schemaB.AddChild(other1).AddChild(other2).AddChild(other3)

	schemaA.SetExpanded(false)
	schemaB.SetExpanded(false)

	found = []*tview.TreeNode{example1, example2, other1, other3}

	names = func() []string {
		var got []string

		for _, n := range visibleTreeNodes(root) {
			got = append(got, n.GetText())
		}

		return got
	}

	return root, found, names
}

func TestHideUnmatchedKeepsMatchesAndTheirParents(t *testing.T) {
	root, found, names := filterTestTree()

	hidden := hideUnmatched(root, found)

	want := "schema_a example_1 example2 schema_b example1 example3"
	if got := strings.Join(names(), " "); got != want {
		t.Errorf("after the filter: %q, want %q", got, want)
	}

	restoreHidden(hidden)

	if got := len(names()); got != 8 {
		t.Errorf("after restoring there are %d nodes, want 8: %v", got, names())
	}
}

func TestHideUnmatchedWithoutMatchesEmptiesTheTree(t *testing.T) {
	root, _, names := filterTestTree()

	hidden := hideUnmatched(root, nil)

	if got := names(); len(got) != 0 {
		t.Errorf("nodes were left: %v", got)
	}

	restoreHidden(hidden)

	if got := len(names()); got == 0 {
		t.Errorf("the tree was not given back")
	}
}

func TestSearchFiltersTheTreeWhenTheOptionIsOn(t *testing.T) {
	previous := app.App.Config().TreeFilter
	app.App.Config().TreeFilter = true

	t.Cleanup(func() { app.App.Config().TreeFilter = previous })

	tree := &Tree{TreeView: tview.NewTreeView(), state: &TreeState{}}
	root := tview.NewTreeNode("-").SetReference("-")
	tree.SetRoot(root)

	db := tview.NewTreeNode("mydb").SetReference("mydb")
	tables := tview.NewTreeNode("tables").SetReference("mydb.tables")
	users := tview.NewTreeNode("users").SetReference("mydb.tables.users")
	orders := tview.NewTreeNode("orders").SetReference("mydb.tables.orders")

	root.AddChild(db)
	db.AddChild(tables)
	tables.AddChild(users).AddChild(orders)

	tree.search("users")

	var got []string
	for _, n := range visibleTreeNodes(root) {
		got = append(got, n.GetText())
	}

	if strings.Join(got, " ") != "mydb tables users" {
		t.Errorf("the filtered tree is %v", got)
	}

	tree.search("")

	if len(tables.GetChildren()) != 2 || tree.state.hiddenNodes != nil {
		t.Errorf("the tree was not given back: %d tables, hidden %v", len(tables.GetChildren()), tree.state.hiddenNodes)
	}
}
