package objnav

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func table(db, schema, name string) Object { return Object{Database: db, Schema: schema, Name: name} }

func paths(items []Item) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Group.String()[:1] + ":" + item.Label()
	}

	return out
}

func schema() []Object {
	return []Object{
		table("shop", "public", "orders"),
		table("shop", "public", "order_items"),
		table("shop", "public", "users"),
		{Database: "shop", Schema: "public", Name: "active_users", View: true},
		table("shop", "audit", "users"),
		table("shop", "public", "carts"),
	}
}

func TestObjectNames(t *testing.T) {
	o := table("shop", "public", "users")

	if o.Label() != "public.users" || o.Path() != "shop.public.users" || o.Qualified() != "public.users" {
		t.Fatalf("%q %q", o.Label(), o.Path())
	}

	flat := Object{Database: "shop", Name: "users"}
	if flat.Label() != "users" || flat.Path() != "shop.users" {
		t.Fatalf("%q %q", flat.Label(), flat.Path())
	}

	if (Object{Name: "users"}).Path() != "users" {
		t.Fatal("no database")
	}

	if table("a", "b", "c").Key() == table("a", "bc", "").Key() || table("a", "", "bc").Key() == table("a", "b", "c").Key() {
		t.Fatal("keys must not run together")
	}

	// A table made a view is the same object.
	if o.Key() != (Object{Database: "shop", Schema: "public", Name: "users", View: true}).Key() {
		t.Fatal("the kind is not in the key")
	}
}

func TestNothingTypedListsFavoritesRecentFrequentThenAll(t *testing.T) {
	entries := []Entry{
		{Object: table("shop", "public", "carts"), Count: 1, Last: now.Add(-time.Hour), Pinned: true},
		{Object: table("shop", "public", "orders"), Count: 9, Last: now.Add(-48 * time.Hour)},
		{Object: table("shop", "public", "users"), Count: 2, Last: now.Add(-time.Minute)},
		{Object: table("shop", "audit", "users"), Count: 1, Last: now.Add(-2 * time.Minute)},
	}

	got := paths(Rank("", schema(), entries, Options{Now: now, RecentLimit: 2, FrequentLimit: 5}))
	want := []string{
		"F:public.carts", // favorites first
		"R:public.users", // the last two opened
		"R:audit.users",
		"F:public.orders", // then the most opened of the others
		"A:public.active_users",
		"A:public.order_items",
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestNothingTypedAndNothingUsedIsEveryObjectByName(t *testing.T) {
	got := paths(Rank("  ", schema(), nil, Options{Now: now}))
	want := []string{"A:audit.users", "A:public.active_users", "A:public.carts", "A:public.order_items", "A:public.orders", "A:public.users"}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestMatchesBestFirstAndWhatIsUsedLeadsOnATie(t *testing.T) {
	items := Rank("users", schema(), nil, Options{Now: now})
	if len(items) < 2 || items[0].Label() != "audit.users" && items[0].Label() != "public.users" {
		t.Fatalf("%v", paths(items))
	}

	first := items[0].Label()

	// Opened and pinned: ahead of the one it ties with.
	entries := []Entry{{Object: table("shop", "audit", "users"), Count: 3, Last: now.Add(-time.Minute), Pinned: true}}
	items = Rank("users", schema(), entries, Options{Now: now})

	if items[0].Label() != "audit.users" || !items[0].Pinned {
		t.Fatalf("a favorite leads: %v (it was %s)", paths(items), first)
	}

	// A good match is not beaten by a bad one that is used a lot.
	entries = []Entry{{Object: table("shop", "public", "carts"), Count: 50, Last: now, Pinned: true}}
	items = Rank("ord", schema(), entries, Options{Now: now})

	for _, item := range items {
		if item.Label() == "public.carts" {
			t.Fatalf("carts does not match ord at all: %v", paths(items))
		}
	}

	if items[0].Group != GroupMatch {
		t.Fatalf("group %v", items[0].Group)
	}
}

func TestPositionsAreInTheLabelNotInTheDatabaseName(t *testing.T) {
	items := Rank("shop ord", schema(), nil, Options{Now: now})
	if len(items) == 0 {
		t.Fatal("no match")
	}

	for _, item := range items {
		if !strings.HasPrefix(item.Name, "ord") && !strings.Contains(item.Name, "ord") {
			continue
		}

		label := []rune(item.Label())

		for _, p := range item.Positions {
			if p < 0 || p >= len(label) {
				t.Fatalf("%s: position %d is outside the label", item.Label(), p)
			}
		}
	}

	// "shop" matched the database only: nothing of it is in the label.
	only := Rank("shop", schema(), nil, Options{Now: now})
	if len(only) != len(schema()) {
		t.Fatalf("every object is in shop: %d", len(only))
	}

	if len(only[0].Positions) != 0 {
		t.Fatalf("positions of the database name: %v", only[0].Positions)
	}
}

func TestADroppedOrRenamedObjectIsMarkedAndNotOpened(t *testing.T) {
	entries := []Entry{
		{Object: table("shop", "public", "customers"), Count: 4, Last: now.Add(-time.Hour), Pinned: true}, // gone
		{Object: table("other", "public", "events"), Count: 4, Last: now.Add(-time.Hour)},                 // database not loaded
		{Object: table("shop", "public", "users"), Count: 1, Last: now.Add(-2 * time.Hour)},               // there
	}

	known := func(db string) bool { return db == "shop" }
	items := Rank("", schema(), entries, Options{Now: now, Known: known})

	byLabel := map[string]Item{}
	for _, item := range items {
		byLabel[item.Path()] = item
	}

	if !byLabel["shop.public.customers"].Missing {
		t.Fatal("a favorite that the loaded schema does not have is missing")
	}

	if byLabel["other.public.events"].Missing {
		t.Fatal("an object of a database that is not loaded is not known to be gone")
	}

	if byLabel["shop.public.users"].Missing {
		t.Fatal("it is there")
	}

	// It stays among the favorites so that it can be forgotten, and matches by name,
	// below the objects that are there.
	if items[0].Path() != "shop.public.customers" || items[0].Group != GroupPinned {
		t.Fatalf("%v", paths(items))
	}

	matches := Rank("cust", schema(), entries, Options{Now: now, Known: known})
	if len(matches) != 1 || !matches[0].Missing {
		t.Fatalf("%v", paths(matches))
	}

	// Without a way to know, nothing is missing.
	for _, item := range Rank("", schema(), entries, Options{Now: now}) {
		if item.Missing {
			t.Fatalf("%s", item.Path())
		}
	}

	// A dropped object that was only opened is not listed when nothing is typed.
	loose := []Entry{{Object: table("shop", "public", "old"), Count: 1, Last: now.Add(-time.Hour)}}
	for _, item := range Rank("", schema(), loose, Options{Now: now, Known: known}) {
		if item.Name == "old" && item.Group == GroupAll {
			t.Fatalf("a dropped object among the others")
		}
	}
}

func TestRankIsDeterministic(t *testing.T) {
	entries := []Entry{
		{Object: table("shop", "public", "orders"), Count: 2, Last: now},
		{Object: table("shop", "public", "carts"), Count: 2, Last: now},
	}

	first := paths(Rank("", schema(), entries, Options{Now: now}))

	for i := 0; i < 20; i++ {
		if !reflect.DeepEqual(first, paths(Rank("", schema(), entries, Options{Now: now}))) {
			t.Fatal("the order changed")
		}
	}

	q := paths(Rank("o", schema(), entries, Options{Now: now}))

	for i := 0; i < 20; i++ {
		if !reflect.DeepEqual(q, paths(Rank("o", schema(), entries, Options{Now: now}))) {
			t.Fatal("the matches changed order")
		}
	}
}

func TestRankLimitsMatches(t *testing.T) {
	objects := make([]Object, 50)
	for i := range objects {
		objects[i] = table("d", "s", "t"+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}

	if got := Rank("t", objects, nil, Options{Now: now, Limit: 10}); len(got) != 10 {
		t.Fatalf("%d", len(got))
	}
}

func TestRankIgnoresObjectsWithoutAName(t *testing.T) {
	got := Rank("", []Object{{Database: "d"}, table("d", "s", "t"), table("d", "s", "t")}, nil, Options{Now: now})
	if len(got) != 1 {
		t.Fatalf("%v", paths(got))
	}
}

func TestStoreKeepsUsePinsAndForgets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "objects.json")
	s := OpenStore(path)

	users := table("shop", "public", "users")

	for i := 0; i < 3; i++ {
		if err := s.Touch(users, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.SetPinned(table("shop", "public", "carts"), true, now); err != nil {
		t.Fatal(err)
	}

	// Another process of the program: what was written is read back.
	again := OpenStore(path).Entries()
	if len(again) != 2 {
		t.Fatalf("%v", again)
	}

	by := map[string]Entry{}
	for _, e := range again {
		by[e.Name] = e
	}

	if by["users"].Count != 3 || !by["users"].Last.Equal(now.Add(2*time.Minute)) || by["users"].Pinned {
		t.Fatalf("%+v", by["users"])
	}

	if !by["carts"].Pinned || by["carts"].Count != 0 {
		t.Fatalf("%+v", by["carts"])
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}

	// Unpinning something that was never opened leaves nothing behind.
	if err := s.SetPinned(table("shop", "public", "carts"), false, now); err != nil {
		t.Fatal(err)
	}

	if got := OpenStore(path).Entries(); len(got) != 1 {
		t.Fatalf("%v", got)
	}

	if err := s.Forget(users.Key()); err != nil {
		t.Fatal(err)
	}

	if got := OpenStore(path).Entries(); len(got) != 0 {
		t.Fatalf("%v", got)
	}

	if err := s.Forget("never there"); err != nil {
		t.Fatal(err)
	}
}

func TestStoreWithoutAFileIsInMemory(t *testing.T) {
	s := OpenStore("")

	if err := s.Touch(table("d", "s", "t"), now); err != nil {
		t.Fatal(err)
	}

	if len(s.Entries()) != 1 {
		t.Fatal("kept in memory")
	}

	if err := s.Touch(Object{Database: "d"}, now); err != nil || len(s.Entries()) != 1 {
		t.Fatal("an object without a name is ignored")
	}
}

func TestStoreReadsAFileThatIsPartlyWrong(t *testing.T) {
	path := filepath.Join(t.TempDir(), "o.json")

	raw := `{"version":1,"objects":[
		{"database":"d","schema":"s","name":"good","count":2,"pinned":true},
		{"database":"d","name":""},
		{"database":"d","schema":"s","name":"good","count":99},
		{"database":"d","name":"neg","count":-5}
	]}`

	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	got := OpenStore(path).Entries()
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}

	for _, e := range got {
		if e.Name == "good" && (e.Count != 2 || !e.Pinned) {
			t.Fatalf("the first of two equal keys is kept: %+v", e)
		}

		if e.Name == "neg" && e.Count != 0 {
			t.Fatalf("%+v", e)
		}
	}

	for _, bad := range []string{"not json", "", `{"objects":"x"}`, `[1,2]`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}

		s := OpenStore(path)
		if len(s.Entries()) != 0 {
			t.Fatalf("%q", bad)
		}

		if err := s.Touch(table("d", "s", "t"), now); err != nil {
			t.Fatalf("the next write replaces a file that was bad: %v", err)
		}

		if len(OpenStore(path).Entries()) != 1 {
			t.Fatalf("%q was not replaced", bad)
		}
	}
}

func TestStoreKeepsFavoritesWhenItTrims(t *testing.T) {
	s := OpenStore("")

	if err := s.SetPinned(table("d", "s", "favorite"), true, now.Add(-1000*time.Hour)); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < MaxEntries+50; i++ {
		o := table("d", "s", "t"+strings.Repeat("x", i%7)+string(rune('A'+i%26))+string(rune('a'+(i/26)%26))+string(rune('a'+(i/676)%26)))
		if err := s.Touch(o, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}

	entries := s.Entries()
	if len(entries) > MaxEntries {
		t.Fatalf("%d entries", len(entries))
	}

	found := false

	for _, e := range entries {
		if e.Name == "favorite" {
			found = true
		}
	}

	if !found {
		t.Fatal("a favorite is never trimmed, however old")
	}
}

func TestStoreLimitsFavorites(t *testing.T) {
	s := OpenStore("")

	for i := 0; i < MaxPinned; i++ {
		if err := s.SetPinned(table("d", "s", "t"+string(rune('A'+i%26))+string(rune('a'+i/26))), true, now); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.SetPinned(table("d", "s", "one more"), true, now); err != ErrTooManyPinned {
		t.Fatalf("%v", err)
	}

	// Pinning one that is already a favorite is not "one more".
	if err := s.SetPinned(table("d", "s", "tAa"), true, now); err != nil {
		t.Fatal(err)
	}
}

func TestStoreIsSafeForManyGoroutines(t *testing.T) {
	s := OpenStore(filepath.Join(t.TempDir(), "o.json"))
	done := make(chan struct{})

	for g := 0; g < 4; g++ {
		go func(g int) {
			defer func() { done <- struct{}{} }()

			for i := 0; i < 25; i++ {
				_ = s.Touch(table("d", "s", "t"+string(rune('a'+g))), now)
				_ = s.Entries()
			}
		}(g)
	}

	for g := 0; g < 4; g++ {
		<-done
	}

	total := 0
	for _, e := range s.Entries() {
		total += e.Count
	}

	if total != 100 {
		t.Fatalf("total %d", total)
	}
}
