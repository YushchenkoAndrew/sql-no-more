package jumptrail

import (
	"math/rand"
	"reflect"
	"slices"
	"testing"
)

type pos struct{ row int }

func newTrail() *Trail[string, pos] { return New[string, pos](0) }

func all(string) bool { return true }

func keys(t *Trail[string, pos]) []string {
	var out []string

	for _, entry := range t.Entries() {
		out = append(out, entry.Key)
	}

	return out
}

func TestAnEmptyTrailGoesNowhere(t *testing.T) {
	trail := newTrail()

	if _, _, ok := trail.Back("a", pos{1}, all); ok {
		t.Error("Back from nothing")
	}

	if _, _, ok := trail.Forward("a", pos{1}, all); ok {
		t.Error("Forward from nothing")
	}

	if trail.CanBack() || trail.CanForward() || trail.Position() != -1 || trail.Len() != 0 {
		t.Errorf("%+v", trail)
	}
}

func TestAJumpIsRememberedWithTheCursorItLeft(t *testing.T) {
	trail := newTrail()
	trail.Jump("orders", pos{7}, "users")

	if got := keys(trail); !reflect.DeepEqual(got, []string{"orders", "users"}) || trail.Position() != 1 {
		t.Fatalf("%v at %d", got, trail.Position())
	}

	entry, skipped, ok := trail.Back("users", pos{3}, all)
	if !ok || skipped != 0 || entry.Key != "orders" || entry.Pos.row != 7 || !entry.Saved {
		t.Fatalf("%+v %d %v", entry, skipped, ok)
	}

	// and forward finds the cursor that was left in users
	entry, _, ok = trail.Forward("orders", pos{9}, all)
	if !ok || entry.Key != "users" || entry.Pos.row != 3 {
		t.Fatalf("%+v %v", entry, ok)
	}

	// back again finds the position that Forward saved in orders
	entry, _, _ = trail.Back("users", pos{4}, all)
	if entry.Pos.row != 9 {
		t.Errorf("orders was left at row 9: %+v", entry)
	}
}

func TestChainedJumpsGoBackOneByOne(t *testing.T) {
	trail := newTrail()
	trail.Jump("a", pos{1}, "b")
	trail.Jump("b", pos{2}, "c")
	trail.Jump("c", pos{3}, "d")

	var seen []string

	current, row := "d", 4

	for {
		entry, _, ok := trail.Back(current, pos{row}, all)
		if !ok {
			break
		}

		seen = append(seen, entry.Key)
		current, row = entry.Key, entry.Pos.row
	}

	if !reflect.DeepEqual(seen, []string{"c", "b", "a"}) {
		t.Errorf("%v", seen)
	}

	// and forward the same way, with the rows they were left at
	var forward []pos

	for {
		entry, _, ok := trail.Forward(current, pos{row}, all)
		if !ok {
			break
		}

		forward = append(forward, entry.Pos)
		current, row = entry.Key, entry.Pos.row
	}

	if current != "d" || !reflect.DeepEqual(forward, []pos{{2}, {3}, {4}}) {
		t.Errorf("at %s, %v", current, forward)
	}
}

func TestAJumpAfterGoingBackDropsWhatWasAhead(t *testing.T) {
	trail := newTrail()
	trail.Jump("a", pos{1}, "b")
	trail.Jump("b", pos{2}, "c")
	trail.Back("c", pos{3}, all)

	trail.Jump("b", pos{5}, "x")

	if got := keys(trail); !reflect.DeepEqual(got, []string{"a", "b", "x"}) {
		t.Errorf("%v", got)
	}

	if _, _, ok := trail.Forward("x", pos{}, all); ok {
		t.Error("nothing is ahead of a new jump")
	}
}

func TestAClosedTabIsSkippedAndDropped(t *testing.T) {
	trail := newTrail()
	trail.Jump("a", pos{1}, "b")
	trail.Jump("b", pos{2}, "c")
	trail.Jump("c", pos{3}, "d")

	open := func(key string) bool { return key != "c" && key != "b" }

	entry, skipped, ok := trail.Back("d", pos{4}, open)
	if !ok || entry.Key != "a" || skipped != 2 {
		t.Fatalf("%+v skipped %d %v", entry, skipped, ok)
	}

	if got := keys(trail); !reflect.DeepEqual(got, []string{"a", "d"}) || trail.Position() != 0 {
		t.Errorf("%v at %d", got, trail.Position())
	}

	// nothing but closed tabs behind: no move, the dead ones are gone
	trail = newTrail()
	trail.Jump("a", pos{1}, "b")

	none := func(key string) bool { return key == "b" }

	if _, skipped, ok := trail.Back("b", pos{}, none); ok || skipped != 1 {
		t.Errorf("skipped %d ok %v", skipped, ok)
	}

	if got := keys(trail); !reflect.DeepEqual(got, []string{"b"}) || trail.CanBack() {
		t.Errorf("%v", got)
	}
}

func TestForwardSkipsClosedTabsToo(t *testing.T) {
	trail := newTrail()
	trail.Jump("a", pos{1}, "b")
	trail.Jump("b", pos{2}, "c")
	trail.Back("c", pos{3}, all)
	trail.Back("b", pos{2}, all)

	entry, skipped, ok := trail.Forward("a", pos{1}, func(key string) bool { return key != "b" })
	if !ok || entry.Key != "c" || skipped != 1 {
		t.Fatalf("%+v %d %v", entry, skipped, ok)
	}

	if got := keys(trail); !reflect.DeepEqual(got, []string{"a", "c"}) || trail.Position() != 1 {
		t.Errorf("%v at %d", got, trail.Position())
	}
}

func TestForgetJoinsWhatWasAroundATab(t *testing.T) {
	trail := newTrail()
	trail.Jump("a", pos{1}, "b")
	trail.Jump("b", pos{2}, "a")

	trail.Forget("b")

	// a, b, a: without b the two a are one place
	if got := keys(trail); !reflect.DeepEqual(got, []string{"a"}) || trail.Position() != 0 {
		t.Errorf("%v at %d", got, trail.Position())
	}

	trail.Forget("zzz")
	trail.Forget("a")

	if trail.Len() != 0 || trail.Position() != -1 {
		t.Errorf("%v", keys(trail))
	}
}

func TestATabIsOnePlaceNotTwoInARow(t *testing.T) {
	trail := newTrail()
	trail.Jump("a", pos{1}, "b")

	// a jump from b to b (a table that refers to itself, opened in the same tab)
	trail.Jump("b", pos{2}, "b")

	if got := keys(trail); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("%v", got)
	}

	trail.Jump("x", pos{1}, "x")

	if got := keys(trail); got[len(got)-1] != "x" || slices.Index(got, "x") != len(got)-1 {
		t.Errorf("%v", got)
	}
}

func TestLeavingTheTrailWithoutAJumpStartsANewPlace(t *testing.T) {
	trail := newTrail()
	trail.Jump("a", pos{1}, "b")
	trail.Back("b", pos{2}, all) // at a

	// the person goes to tab z on their own and jumps from there
	trail.Jump("z", pos{9}, "q")

	if got := keys(trail); !reflect.DeepEqual(got, []string{"a", "z", "q"}) {
		t.Errorf("%v", got)
	}

	// back from q goes to z, and back again to a
	entry, _, _ := trail.Back("q", pos{}, all)
	if entry.Key != "z" || entry.Pos.row != 9 {
		t.Errorf("%+v", entry)
	}

	entry, _, _ = trail.Back("z", pos{}, all)
	if entry.Key != "a" {
		t.Errorf("%+v", entry)
	}

	// Back from a tab that is not the trail's: it is added, then left
	trail = newTrail()
	trail.Jump("a", pos{1}, "b")

	entry, _, ok := trail.Back("elsewhere", pos{5}, all)
	if !ok || entry.Key != "b" {
		t.Errorf("%+v %v", entry, ok)
	}

	if got := keys(trail); !reflect.DeepEqual(got, []string{"a", "b", "elsewhere"}) || trail.Position() != 1 {
		t.Errorf("%v at %d", got, trail.Position())
	}

	// Forward from there is not offered; a new place has nothing ahead
	trail = newTrail()
	trail.Jump("a", pos{1}, "b")
	trail.Back("b", pos{}, all)

	if _, _, ok := trail.Forward("elsewhere", pos{}, all); ok {
		t.Error("forward from a place that is not the trail's")
	}
}

func TestTheTrailIsBounded(t *testing.T) {
	trail := New[int, pos](5)

	for i := 0; i < 100; i++ {
		trail.Jump(i, pos{i}, i+1)
	}

	if trail.Len() != 5 || trail.Position() != 4 {
		t.Fatalf("%d at %d", trail.Len(), trail.Position())
	}

	entries := trail.Entries()
	if entries[0].Key != 96 || entries[4].Key != 100 {
		t.Errorf("the newest places stay: %v", entries)
	}

	// going back is still right after trimming
	entry, _, ok := trail.Back(100, pos{}, func(int) bool { return true })
	if !ok || entry.Key != 99 || entry.Pos.row != 99 {
		t.Errorf("%+v", entry)
	}
}

func TestEntriesAreACopy(t *testing.T) {
	trail := newTrail()
	trail.Jump("a", pos{1}, "b")

	entries := trail.Entries()
	entries[0].Key = "changed"

	if keys(trail)[0] != "a" {
		t.Error("Entries gave the inside of the trail")
	}
}

// invariants checks what every sequence of operations must leave true.
func invariants(t *testing.T, trail *Trail[int, pos], limit int) {
	t.Helper()

	entries := trail.Entries()

	if len(entries) > limit {
		t.Fatalf("%d places, the limit is %d", len(entries), limit)
	}

	if len(entries) == 0 {
		if trail.Position() != -1 {
			t.Fatalf("empty trail at %d", trail.Position())
		}

		return
	}

	if trail.Position() < 0 || trail.Position() >= len(entries) {
		t.Fatalf("position %d of %d", trail.Position(), len(entries))
	}

	for i := 1; i < len(entries); i++ {
		if entries[i].Key == entries[i-1].Key {
			t.Fatalf("the same tab twice in a row: %v", entries)
		}
	}
}

func TestRandomOperationsKeepTheTrailConsistent(t *testing.T) {
	random := rand.New(rand.NewSource(7))

	for round := 0; round < 300; round++ {
		const limit = 6

		trail := New[int, pos](limit)
		open := map[int]bool{}

		for tab := 0; tab < 8; tab++ {
			open[tab] = true
		}

		alive := func(key int) bool { return open[key] }
		current := 0

		for step := 0; step < 80; step++ {
			switch random.Intn(6) {
			case 0, 1:
				target := random.Intn(8)
				if !open[target] {
					continue
				}

				trail.Jump(current, pos{step}, target)

				current = target
			case 2:
				if entry, _, ok := trail.Back(current, pos{step}, alive); ok {
					if !open[entry.Key] {
						t.Fatalf("Back went to a closed tab %d", entry.Key)
					}

					current = entry.Key
				}
			case 3:
				if entry, _, ok := trail.Forward(current, pos{step}, alive); ok {
					if !open[entry.Key] {
						t.Fatalf("Forward went to a closed tab %d", entry.Key)
					}

					current = entry.Key
				}
			case 4:
				closed := random.Intn(8)
				open[closed] = random.Intn(3) == 0 // some come back, as a reopened table does

				if !open[closed] {
					trail.Forget(closed)
				}

				if !open[current] {
					for tab := range open {
						if open[tab] {
							current = tab

							break
						}
					}
				}
			case 5:
				// the person changes tab on their own
				for tab := range open {
					if open[tab] && random.Intn(2) == 0 {
						current = tab

						break
					}
				}
			}

			invariants(t, trail, limit)
		}
	}
}
