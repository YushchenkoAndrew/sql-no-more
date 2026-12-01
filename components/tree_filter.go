package components

import (
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

// treeFilterEnabled tells whether a search in the tree shows only the nodes
// that match, with the nodes above them, instead of walking from match to match
// (the option TreeFilter of the configuration).
func treeFilterEnabled() bool {
	return app.App != nil && app.App.Config() != nil && app.App.Config().TreeFilter
}

// hideUnmatched takes the nodes that do not match out of the tree: only the
// nodes that were found and the ones above them stay, so that the way to a
// match is clear. The nodes above are opened. It returns what was taken out,
// to give it back with restoreHidden.
func hideUnmatched(root *tview.TreeNode, found []*tview.TreeNode) map[*tview.TreeNode][]*tview.TreeNode {
	parents := make(map[*tview.TreeNode]*tview.TreeNode)

	root.Walk(func(node, parent *tview.TreeNode) bool {
		parents[node] = parent
		return true
	})

	keep := make(map[*tview.TreeNode]bool, len(found))

	for _, node := range found {
		keep[node] = true

		for ancestor := parents[node]; ancestor != nil && ancestor != root && !keep[ancestor]; ancestor = parents[ancestor] {
			keep[ancestor] = true

			ancestor.SetExpanded(true)
		}
	}

	hidden := make(map[*tview.TreeNode][]*tview.TreeNode)

	var parentsOfHidden []*tview.TreeNode

	root.Walk(func(node, _ *tview.TreeNode) bool {
		for _, child := range node.GetChildren() {
			if !keep[child] {
				parentsOfHidden = append(parentsOfHidden, node)
				break
			}
		}

		return true
	})

	for _, node := range parentsOfHidden {
		children := node.GetChildren()
		hidden[node] = append([]*tview.TreeNode(nil), children...)

		kept := make([]*tview.TreeNode, 0, len(children))

		for _, child := range children {
			if keep[child] {
				kept = append(kept, child)
			}
		}

		node.SetChildren(kept)
	}

	return hidden
}

// restoreHidden gives back what hideUnmatched took out.
func restoreHidden(hidden map[*tview.TreeNode][]*tview.TreeNode) {
	for node, children := range hidden {
		node.SetChildren(children)
	}
}

// restoreFilter shows the whole tree again.
func (tree *Tree) restoreFilter() {
	restoreHidden(tree.state.hiddenNodes)

	tree.state.hiddenNodes = nil
}
