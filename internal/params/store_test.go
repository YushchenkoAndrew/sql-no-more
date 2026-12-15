package params

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "q.params.json")
	s := OpenStore(path)

	if got := s.Get("orders"); got != nil {
		t.Fatalf("an empty store gave %v", got)
	}
	want := map[string]Value{"$1": {Integer, "5"}, ":name": {Text, "O'Brien"}, "@n": {Null, ""}}
	if err := s.Put("orders", want); err != nil {
		t.Fatal(err)
	}

	again := OpenStore(path).Get("orders")
	if len(again) != 3 || again["$1"] != want["$1"] || again[":name"] != want[":name"] || again["@n"].Kind != Null {
		t.Fatalf("got %v", again)
	}

	// What is returned is a copy.
	again["$1"] = Value{Text, "changed"}
	if s.Get("orders")["$1"].Text != "5" {
		t.Fatal("Get must return a copy")
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v", info.Mode().Perm())
		}
		dir, _ := os.Stat(filepath.Dir(path))
		if dir.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode = %v", dir.Mode().Perm())
		}
	}

	left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".params-*"))
	if len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestStoreForgetAndEmptyPut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	s := OpenStore(path)
	_ = s.Put("a", map[string]Value{"$1": {Text, "x"}})
	_ = s.Put("b", map[string]Value{"$1": {Text, "y"}})

	if err := s.Forget("a"); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget("missing"); err != nil {
		t.Fatal(err)
	}
	if OpenStore(path).Get("a") != nil || OpenStore(path).Get("b") == nil {
		t.Fatal("only a is forgotten")
	}
	if err := s.Put("b", nil); err != nil {
		t.Fatal(err)
	}
	if OpenStore(path).Get("b") != nil {
		t.Fatal("putting nothing forgets")
	}
	if err := s.Put("", map[string]Value{"$1": {Text, "x"}}); err == nil {
		t.Fatal("a name is needed")
	}
}

func TestStoreDropsWhatIsWrongAndKeepsWhatIsRight(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	big := strings.Repeat("a", maxRememberedBytes+1)
	raw := fmt.Sprintf(`{"version":1,"queries":{
	  "good":{"$1":{"kind":"integer","text":"5"},"$2":{"kind":"nonsense","text":"x"},"$3":{"kind":"text","text":%q}},
	  "none":{"$1":{"kind":"bad","text":"x"}}}}`, big)
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	s := OpenStore(path)
	got := s.Get("good")
	if len(got) != 1 || got["$1"] != (Value{Integer, "5"}) {
		t.Fatalf("got %v", got)
	}
	if s.Get("none") != nil {
		t.Fatal("a query with nothing valid is not kept")
	}
}

func TestStoreIgnoresAFileThatIsNotOne(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"junk": "not json", "empty": "", "array": "[1,2]", "null": "null", "wrong": `{"queries":"x"}`} {
		path := filepath.Join(dir, name)
		_ = os.WriteFile(path, []byte(content), 0o600)
		s := OpenStore(path)
		if s.Get("x") != nil {
			t.Fatalf("%s: got values", name)
		}
		// And it can be written over.
		if err := s.Put("x", map[string]Value{"$1": {Text, "v"}}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if OpenStore(path).Get("x")["$1"].Text != "v" {
			t.Fatalf("%s: not written", name)
		}
	}

	// A directory where the file should be, and a missing path.
	if OpenStore(dir).Get("x") != nil || OpenStore(filepath.Join(dir, "nope", "x")).Get("x") != nil {
		t.Fatal("no values from a directory or a missing file")
	}
}

func TestStoreLimits(t *testing.T) {
	s := OpenStore(filepath.Join(t.TempDir(), "p.json"))

	many := map[string]Value{}
	for i := 0; i < maxRememberedParams+30; i++ {
		many[fmt.Sprintf("$%d", i+1)] = Value{Text, "x"}
	}
	many["$big"] = Value{Text, strings.Repeat("b", maxRememberedBytes+1)}
	if err := s.Put("q", many); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("q"); len(got) != maxRememberedParams {
		t.Fatalf("kept %d", len(got))
	}
	if _, kept := s.Get("q")["$big"]; kept {
		t.Fatal("a value over the limit is not kept")
	}

	for i := 0; i < maxRememberedQueries; i++ {
		if err := s.Put(fmt.Sprintf("n%d", i), map[string]Value{"$1": {Text, "x"}}); err != nil {
			if i == maxRememberedQueries-1 {
				break // q took one place
			}
			t.Fatal(err)
		}
	}
	if err := s.Put("one-too-many", map[string]Value{"$1": {Text, "x"}}); err == nil {
		t.Fatal("the number of queries is bounded")
	}
	if err := s.Put("q", map[string]Value{"$1": {Text, "y"}}); err != nil {
		t.Fatalf("a query that is there can still change: %v", err)
	}
}

func TestStoreIsSafeForConcurrentUse(t *testing.T) {
	s := OpenStore(filepath.Join(t.TempDir(), "p.json"))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := fmt.Sprintf("q%d", i%3)
			_ = s.Put(name, map[string]Value{"$1": {Integer, fmt.Sprint(i)}})
			_ = s.Get(name)
			if i%4 == 0 {
				_ = s.Forget(name)
			}
		}(i)
	}
	wg.Wait()
}
