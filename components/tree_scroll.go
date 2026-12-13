package components

import (
	"github.com/gdamore/tcell/v2"
)

// The tree scrolls sideways by characters, for the names that are longer than
// the tree is wide. The tree view of tview has no such scroll, so it is told
// that it is wider than it is, and what it draws is moved to the left by
// scrollX characters and kept to the rectangle of the tree (treeSurface).

// treeOverscan is how much wider than itself the tree view draws.
const treeOverscan = 400

// treeScrollStep is how far a key or a tick of the wheel moves the tree.
const treeScrollStep = 4

// treeSurface moves what the tree draws to the left, and keeps it to the
// rectangle that the tree is shown in.
type treeSurface struct {
	tcell.Screen

	active                   bool
	left, right, top, bottom int
	shift                    int
	// extent is how far right the last frame drew something that is not blank,
	// counted from the left edge of the tree.
	extent int
}

func (s *treeSurface) begin(x, y, width, height, shift int) {
	s.active = true
	s.left, s.right, s.top, s.bottom = x, x+width, y, y+height
	s.shift = shift
	s.extent = 0
}

func (s *treeSurface) SetContent(x, y int, mainc rune, combc []rune, style tcell.Style) {
	if !s.active {
		s.Screen.SetContent(x, y, mainc, combc, style)

		return
	}

	if mainc != ' ' && y >= s.top && y < s.bottom {
		s.extent = max(s.extent, x-s.left+1)
	}

	x -= s.shift

	if x < s.left || x >= s.right || y < s.top || y >= s.bottom {
		return
	}

	s.Screen.SetContent(x, y, mainc, combc, style)
}

func (s *treeSurface) GetContent(x, y int) (rune, []rune, tcell.Style, int) {
	if !s.active {
		return s.Screen.GetContent(x, y)
	}

	x -= s.shift

	if x < s.left || x >= s.right || y < s.top || y >= s.bottom {
		return ' ', nil, tcell.StyleDefault, 1
	}

	return s.Screen.GetContent(x, y)
}

// setPaddingTop keeps the padding of the tree, which the draw function has to
// leave out of the rectangle that it gives.
func (tree *Tree) setPaddingTop(rows int) {
	tree.paddingTop = rows
	tree.SetBorderPadding(rows, 0, 0, 0)
}

// shiftView is the draw function of the tree view.
func (tree *Tree) shiftView(_ tcell.Screen, x, y, width, height int) (int, int, int, int) {
	y, height = y+tree.paddingTop, max(height-tree.paddingTop, 0)

	tree.scrollX = min(max(tree.scrollX, 0), max(tree.contentWidth-width, 0))
	tree.view = [4]int{x, y, width, height}
	tree.surface.begin(x, y, width, height, tree.scrollX)

	return x, y, width + treeOverscan, height
}

// scrollSidewaysChars moves the view of the tree by characters, to the right
// when positive.
func (tree *Tree) scrollSidewaysChars(delta int) {
	tree.scrollX = min(max(tree.scrollX+delta, 0), max(tree.contentWidth-tree.view[2], 0))
}
