package components

import (
	"testing"

	"github.com/rivo/tview"
)

func TestVisibleTreeNodes(t *testing.T) {
	node := func(name string) *tview.TreeNode {
		return tview.NewTreeNode(name).SetReference(name)
	}

	root := tview.NewTreeNode("-")
	first, second := node("first"), node("second")
	inner, hidden := node("inner"), node("hidden")
	spacer := tview.NewTreeNode("spacer")

	root.AddChild(first).AddChild(spacer).AddChild(second)
	second.AddChild(inner)
	inner.AddChild(hidden)

	second.SetExpanded(true)
	inner.SetExpanded(false)

	var got []string
	for _, n := range visibleTreeNodes(root) {
		got = append(got, n.GetText())
	}

	want := []string{"first", "second", "inner"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	if visibleTreeNodes(nil) != nil {
		t.Errorf("no root should give no nodes")
	}
}
