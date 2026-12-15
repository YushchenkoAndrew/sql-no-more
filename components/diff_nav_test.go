package components

import "testing"

func TestListCursorStaysInTheListAndFollows(t *testing.T) {
	var c listCursor

	c.setCount(0)
	c.move(5)
	c.follow(3)

	if c.at != 0 || c.top != 0 {
		t.Fatalf("an empty list: %+v", c)
	}

	c.setCount(10)
	c.move(-3)

	if c.at != 0 {
		t.Fatalf("not above the first: %+v", c)
	}

	c.move(4)
	c.follow(3)

	if c.at != 4 || c.top != 2 {
		t.Fatalf("scrolled so that 4 is the last shown: %+v", c)
	}

	c.last()
	c.follow(3)

	if c.at != 9 || c.top != 7 {
		t.Fatalf("last: %+v", c)
	}

	c.move(100)

	if c.at != 9 {
		t.Fatalf("not below the last: %+v", c)
	}

	c.first()
	c.follow(3)

	if c.at != 0 || c.top != 0 {
		t.Fatalf("first: %+v", c)
	}

	c.last()
	c.setCount(4)

	if c.at != 3 {
		t.Fatalf("a shorter list pulls the cursor in: %+v", c)
	}

	c.follow(100)

	if c.top != 0 {
		t.Fatalf("a window longer than the list shows it from the top: %+v", c)
	}
}
