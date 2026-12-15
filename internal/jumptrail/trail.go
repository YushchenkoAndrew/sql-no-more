// Package jumptrail is the list of places a person has been taken through
// Foreign Key Jumps, with a position in it: Back goes to the place a jump was
// made from, Forward comes back to where Back left. It knows nothing of tabs
// or tables: a place is a key (the tab) and a position in it (a value of the
// caller's type), so the rules can be tested alone.
//
// The rules are the ones of the back and forward buttons of a browser:
//
//   - A jump from the current place adds the target after it and drops
//     whatever Forward would have gone to.
//   - Going back or forward saves the position of the place that is left, so
//     coming back finds the row and the scroll where they were.
//   - A place that is gone (a closed tab) is skipped, and dropped from the trail.
//   - The same place is never twice in a row: a tab is one entry, and a jump to
//     a tab that is already the current entry only moves its position.
//   - The trail is bounded; the oldest places are forgotten first.
package jumptrail

// Limit is how many places a trail keeps unless it is made with another number.
const Limit = 64

// Entry is a place of the trail.
type Entry[K comparable, P any] struct {
	Key K
	// Pos is where the cursor was when the place was left. Saved is false for a
	// place that was never left (a jump target that is still loading): there is
	// nothing to restore.
	Pos   P
	Saved bool
}

// Trail is the places and the one the person is at. The zero value is not
// usable; make one with New. It is not safe for concurrent use.
type Trail[K comparable, P any] struct {
	entries []Entry[K, P]
	at      int
	limit   int
}

// New makes an empty trail that keeps at most limit places (Limit when limit is
// below 2: with fewer there is nothing to go back to).
func New[K comparable, P any](limit int) *Trail[K, P] {
	if limit < 2 {
		limit = Limit
	}

	return &Trail[K, P]{limit: limit}
}

// Len is how many places the trail has.
func (t *Trail[K, P]) Len() int { return len(t.entries) }

// Position is the number (from 0) of the place the person is at. It is -1 for
// an empty trail.
func (t *Trail[K, P]) Position() int {
	if len(t.entries) == 0 {
		return -1
	}

	return t.at
}

// CanBack and CanForward say whether there is a place before and after the
// current one. They do not know which of those are still alive: Back and
// Forward skip the ones that are gone.
func (t *Trail[K, P]) CanBack() bool    { return len(t.entries) > 0 && t.at > 0 }
func (t *Trail[K, P]) CanForward() bool { return len(t.entries) > 0 && t.at < len(t.entries)-1 }

// Entries is a copy of the places, oldest first.
func (t *Trail[K, P]) Entries() []Entry[K, P] {
	return append([]Entry[K, P](nil), t.entries...)
}

// Jump records a jump from the place origin, where the cursor is at pos, to the
// place target.
func (t *Trail[K, P]) Jump(origin K, pos P, target K) {
	t.anchor(origin, pos)

	// Whatever Forward would have gone to is another history now.
	t.entries = t.entries[:t.at+1]

	if t.entries[t.at].Key == target {
		// A jump to the place that is already current moves nothing: the
		// target is not a place of its own.
		t.trim()

		return
	}

	t.entries = append(t.entries, Entry[K, P]{Key: target})
	t.at = len(t.entries) - 1

	t.trim()
}

// anchor makes the current entry the place key, saving pos in it. When the
// person has gone somewhere else without a jump (another tab, the tree), the
// place is added after the current one instead, as a new navigation: what was
// ahead is dropped.
func (t *Trail[K, P]) anchor(key K, pos P) {
	if len(t.entries) > 0 && t.entries[t.at].Key == key {
		t.entries[t.at].Pos, t.entries[t.at].Saved = pos, true

		return
	}

	if len(t.entries) > 0 {
		t.entries = t.entries[:t.at+1]
	}

	t.entries = append(t.entries, Entry[K, P]{Key: key, Pos: pos, Saved: true})
	t.at = len(t.entries) - 1
}

// Back leaves the place key (where the cursor is at pos) for the previous place
// that is alive. skipped is how many places were passed over because they are
// gone; they are no longer in the trail. ok is false when there is no place
// to go to, and then nothing has changed except that the dead places are
// dropped.
func (t *Trail[K, P]) Back(key K, pos P, alive func(K) bool) (entry Entry[K, P], skipped int, ok bool) {
	if len(t.entries) == 0 {
		return entry, 0, false
	}

	// The person is not where the trail says: the place is added after the
	// current one, and Back goes to that one.
	if t.entries[t.at].Key != key {
		t.anchor(key, pos)
		t.trim()
	}

	for t.at > 0 {
		candidate := t.entries[t.at-1]

		if alive(candidate.Key) {
			t.entries[t.at].Pos, t.entries[t.at].Saved = pos, true
			t.at--

			return t.entries[t.at], skipped, true
		}

		t.remove(t.at - 1)

		skipped++
	}

	return entry, skipped, false
}

// Forward is Back the other way. It never adds the place the person is at: with
// the person somewhere that is not the current place there is nothing ahead.
func (t *Trail[K, P]) Forward(key K, pos P, alive func(K) bool) (entry Entry[K, P], skipped int, ok bool) {
	if len(t.entries) == 0 || t.entries[t.at].Key != key {
		return entry, 0, false
	}

	for t.at < len(t.entries)-1 {
		candidate := t.entries[t.at+1]

		if alive(candidate.Key) {
			t.entries[t.at].Pos, t.entries[t.at].Saved = pos, true
			t.at++

			return t.entries[t.at], skipped, true
		}

		t.remove(t.at + 1)

		skipped++
	}

	return entry, skipped, false
}

// Forget drops every place of key (a tab that was closed on purpose) and joins
// the places that were around it.
func (t *Trail[K, P]) Forget(key K) {
	for i := len(t.entries) - 1; i >= 0; i-- {
		if t.entries[i].Key == key {
			t.remove(i)
		}
	}
}

// remove drops the entry i, keeps the current place the same one (or the
// nearest, when it is the one that is dropped) and never leaves the same key
// twice in a row.
func (t *Trail[K, P]) remove(i int) {
	t.entries = append(t.entries[:i], t.entries[i+1:]...)

	switch {
	case len(t.entries) == 0:
		t.at = 0
	case i < t.at:
		t.at--
	case t.at >= len(t.entries):
		t.at = len(t.entries) - 1
	}

	// The two places around the gap may be one tab: they become one, with the
	// position of the one the person is at, or else of the one that was left.
	if i > 0 && i < len(t.entries) && t.entries[i-1].Key == t.entries[i].Key {
		survivor := i - 1

		switch {
		case t.at == i:
			survivor = i
		case t.at != i-1 && !t.entries[i-1].Saved && t.entries[i].Saved:
			survivor = i
		}

		t.entries[i-1] = t.entries[survivor]
		t.entries = append(t.entries[:i], t.entries[i+1:]...)

		if t.at >= i {
			t.at--
		}
	}
}

// trim forgets the oldest places once the trail is longer than its limit.
func (t *Trail[K, P]) trim() {
	extra := len(t.entries) - t.limit
	if extra <= 0 {
		return
	}

	t.entries = append(t.entries[:0], t.entries[extra:]...)
	t.at = max(t.at-extra, 0)
}
