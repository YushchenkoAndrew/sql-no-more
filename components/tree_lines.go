package components

import "github.com/gdamore/tcell/v2"

// cellScreen is the part of a screen that the lines of the tree need.
type cellScreen interface {
	GetContent(x, y int) (rune, []rune, tcell.Style, int)
	SetContent(x, y int, primary rune, combining []rune, style tcell.Style)
}

// Draw draws the tree and then tidies the lines of its branches.
func (tree *Tree) Draw(screen tcell.Screen) {
	tree.surface.Screen = screen
	tree.surface.active = false

	tree.TreeView.Draw(&tree.surface)

	tree.surface.active = false
	tree.contentWidth = tree.surface.extent

	x, y, width, height := tree.view[0], tree.view[1], tree.view[2], tree.view[3]
	tidyTreeLines(screen, x, y, width, height)
}

// tidyTreeLines makes the branches of the tree read like the output of tree(1):
//
//	├── tables
//	│   ├── users
//	│   ╰── orders
//
// The tree view draws a branch as a corner and as many dashes as the indent of
// the node, so a branch of three dashes is drawn and the last of them is
// blanked: the name is then a space away from its branch. It also joins the
// branches: the tree view draws every branch with the corner of a last child
// when the borders are rounded, so a corner that has a branch or a line under
// it, which means that the node has a sibling below, becomes a tee. The row
// under the screen is taken to hold a sibling.
func tidyTreeLines(screen cellScreen, x, y, width, height int) {
	for row := y; row < y+height; row++ {
		for col := x; col < x+width; col++ {
			corner, _, cornerStyle, _ := screen.GetContent(col, row)
			if corner != '├' && corner != '╰' && corner != '└' {
				continue
			}

			if corner != '├' && (row+1 >= y+height || continuesDown(screen, col, row+1)) {
				screen.SetContent(col, row, '├', nil, cornerStyle)
			}

			end := col + 1
			for ; end < x+width; end++ {
				if dash, _, _, _ := screen.GetContent(end, row); dash != '─' {
					break
				}
			}

			if end-col-1 >= treeBranchDashes {
				_, _, style, _ := screen.GetContent(end-1, row)
				screen.SetContent(end-1, row, ' ', nil, style)
			}

			col = end - 1
		}
	}
}

// treeBranchDashes is the indent of a node: the dashes of its branch, the last
// of which is blanked by tidyTreeLines.
const treeBranchDashes = 3

// continuesDown tells whether the cell holds a line or a branch that goes on
// from the corner above it.
func continuesDown(screen cellScreen, x, y int) bool {
	below, _, _, _ := screen.GetContent(x, y)

	switch below {
	case '│', '├', '╰', '└', '╭', '┌':
		return true
	}

	return false
}
