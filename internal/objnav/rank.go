package objnav

import (
	"sort"
	"time"
)

// Group is why an item is in the list when nothing has been typed.
type Group uint8

const (
	GroupMatch Group = iota
	GroupPinned
	GroupRecent
	GroupFrequent
	GroupAll
)

func (g Group) String() string {
	switch g {
	case GroupPinned:
		return "Favorites"
	case GroupRecent:
		return "Recent"
	case GroupFrequent:
		return "Frequent"
	case GroupAll:
		return "All objects"
	}

	return "Matches"
}

// Item is a line of the palette.
type Item struct {
	Object
	Group Group
	Score int
	// Positions are the runes of the label that matched what was typed.
	Positions []int
	Pinned    bool
	// Missing: the schema is loaded and the object is not in it. It was dropped or
	// renamed.
	Missing bool
	Count   int
	Last    time.Time
}

// Options say how to rank.
type Options struct {
	Now time.Time
	// Known says whether the objects of the database are loaded, so that an object
	// that is not among them is known to be gone and not merely not read yet. nil:
	// nothing is ever missing.
	Known func(database string) bool
	// RecentLimit and FrequentLimit are how many of each are listed when nothing
	// has been typed (zero is 8).
	RecentLimit, FrequentLimit int
	// Limit is how many matches are returned for a query (zero is 500).
	Limit int
}

const (
	defaultGroupLimit = 8
	defaultLimit      = 500
	// frequentFrom is how many times an object is opened to be called frequent.
	frequentFrom = 2
	missingScore = 20
	pinnedBonus  = 40
)

// Rank is the list the palette shows. With nothing typed it is the favorites, the
// objects opened last, those opened most, and then every object by name. With
// something typed it is the objects that match, best first, with the ones used
// before and the favorites a little ahead of the ones that match equally well.
// The same input always gives the same list.
func Rank(query string, objects []Object, entries []Entry, o Options) []Item {
	byKey := make(map[string]Entry, len(entries))
	for _, e := range entries {
		byKey[e.Key()] = e
	}

	present := make(map[string]bool, len(objects))
	items := make([]Item, 0, len(objects)+len(entries))

	for _, object := range objects {
		if !object.valid() || present[object.Key()] {
			continue
		}

		present[object.Key()] = true

		item := Item{Object: object}
		if e, ok := byKey[object.Key()]; ok {
			item.Count, item.Last, item.Pinned = e.Count, e.Last, e.Pinned
		}

		items = append(items, item)
	}

	// What was used but is not in the schema now: gone, or just not loaded.
	for _, e := range entries {
		if present[e.Key()] {
			continue
		}

		items = append(items, Item{
			Object: e.Object, Count: e.Count, Last: e.Last, Pinned: e.Pinned,
			Missing: o.Known != nil && o.Known(e.Database),
		})
	}

	if hasQuery(query) {
		return rankMatches(query, items, o)
	}

	return rankIdle(items, o)
}

func hasQuery(query string) bool {
	for _, r := range query {
		if r != ' ' && r != '\t' {
			return true
		}
	}

	return false
}

func byPath(a, b Item) bool { return a.Path() < b.Path() }

func rankIdle(items []Item, o Options) []Item {
	recentLimit, frequentLimit := o.RecentLimit, o.FrequentLimit
	if recentLimit <= 0 {
		recentLimit = defaultGroupLimit
	}

	if frequentLimit <= 0 {
		frequentLimit = defaultGroupLimit
	}

	var pinned, used []Item

	for _, item := range items {
		switch {
		case item.Pinned:
			pinned = append(pinned, item)
		case !item.Last.IsZero():
			used = append(used, item)
		}
	}

	sort.SliceStable(pinned, func(i, j int) bool {
		if !pinned[i].Last.Equal(pinned[j].Last) {
			return pinned[i].Last.After(pinned[j].Last)
		}

		return byPath(pinned[i], pinned[j])
	})

	recent := append([]Item(nil), used...)
	sort.SliceStable(recent, func(i, j int) bool {
		if !recent[i].Last.Equal(recent[j].Last) {
			return recent[i].Last.After(recent[j].Last)
		}

		return byPath(recent[i], recent[j])
	})

	recent = recent[:min(len(recent), recentLimit)]

	inRecent := map[string]bool{}
	for _, item := range recent {
		inRecent[item.Key()] = true
	}

	var frequent []Item

	for _, item := range used {
		if !inRecent[item.Key()] && item.Count >= frequentFrom {
			frequent = append(frequent, item)
		}
	}

	sort.SliceStable(frequent, func(i, j int) bool {
		if frequent[i].Count != frequent[j].Count {
			return frequent[i].Count > frequent[j].Count
		}

		if !frequent[i].Last.Equal(frequent[j].Last) {
			return frequent[i].Last.After(frequent[j].Last)
		}

		return byPath(frequent[i], frequent[j])
	})

	frequent = frequent[:min(len(frequent), frequentLimit)]

	shown := map[string]bool{}
	out := make([]Item, 0, len(items))

	add := func(group Group, list []Item) {
		for _, item := range list {
			item.Group = group
			shown[item.Key()] = true
			out = append(out, item)
		}
	}

	add(GroupPinned, pinned)
	add(GroupRecent, recent)
	add(GroupFrequent, frequent)

	// Every other object of the schema, by name. A dropped object that is not a
	// favorite or recent is not listed: nothing is gone from the list for it.
	var rest []Item

	for _, item := range items {
		if !shown[item.Key()] && !item.Missing {
			rest = append(rest, item)
		}
	}

	sort.SliceStable(rest, func(i, j int) bool { return byPath(rest[i], rest[j]) })

	add(GroupAll, rest)

	return out
}

func rankMatches(query string, items []Item, o Options) []Item {
	limit := o.Limit
	if limit <= 0 {
		limit = defaultLimit
	}

	out := make([]Item, 0, len(items))

	for _, item := range items {
		score, positions, ok := Match(query, item.Path())
		if !ok {
			continue
		}

		item.Score = score + usageBonus(item, o.Now)
		item.Positions = labelPositions(item.Object, positions)

		if item.Missing {
			item.Score -= missingScore
		}

		out = append(out, item)
	}

	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]

		switch {
		case a.Score != b.Score:
			return a.Score > b.Score
		case a.Pinned != b.Pinned:
			return a.Pinned
		case !a.Last.Equal(b.Last):
			return a.Last.After(b.Last)
		case len(a.Path()) != len(b.Path()):
			return len(a.Path()) < len(b.Path())
		}

		return a.Path() < b.Path()
	})

	return out[:min(len(out), limit)]
}

// usageBonus puts what the person uses a little ahead of what matches as well: not
// enough to lift a poor match over a good one.
func usageBonus(item Item, now time.Time) int {
	bonus := min(item.Count, 10) * 2

	if item.Pinned {
		bonus += pinnedBonus
	}

	if !item.Last.IsZero() && !now.IsZero() {
		switch age := now.Sub(item.Last); {
		case age < 0:
		case age <= time.Hour:
			bonus += 10
		case age <= 24*time.Hour:
			bonus += 6
		case age <= 7*24*time.Hour:
			bonus += 3
		}
	}

	return bonus
}

// labelPositions are the positions that are in the label, counted from its start:
// what matched in the name of the database is not drawn.
func labelPositions(o Object, positions []int) []int {
	offset := o.labelOffset()

	var out []int

	for _, p := range positions {
		if p >= offset {
			out = append(out, p-offset)
		}
	}

	return out
}
