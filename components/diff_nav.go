package components

// listCursor is a cursor in a list that is longer than the window: the one that
// is selected and the first that is shown.
type listCursor struct {
	count, at, top int
}

// setCount says how long the list is, and keeps the cursor in it.
func (c *listCursor) setCount(n int) {
	c.count = max(n, 0)
	c.at = min(c.at, max(c.count-1, 0))
	c.top = min(c.top, c.at)
}

func (c *listCursor) move(by int) {
	c.at = min(max(c.at+by, 0), max(c.count-1, 0))
}

func (c *listCursor) first() { c.at = 0 }

func (c *listCursor) last() { c.at = max(c.count-1, 0) }

// follow scrolls so that the selected line is in a window of height lines.
func (c *listCursor) follow(height int) {
	height = max(height, 1)

	if c.at < c.top {
		c.top = c.at
	}

	if c.at >= c.top+height {
		c.top = c.at - height + 1
	}

	c.top = min(max(c.top, 0), max(c.count-height, 0))
}
