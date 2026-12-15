package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sample() Session {
	return Session{
		Current: 1,
		Tabs: []Tab{
			{Kind: KindTable, Name: "users", Database: "shop", Table: "users", Where: "id > 3", SortColumn: "name", SortDirection: "DESC"},
			{Kind: KindEditor, Name: "Editor", Database: "shop", Text: "select 1;\nselect 'é';", Row: 1, Col: 4},
		},
	}
}

func TestASessionIsKeptAndComesBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions", "a.json")

	if err := Save(path, sample()); err != nil {
		t.Fatal(err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}

	want := sample()
	if len(got.Tabs) != 2 || got.Tabs[0] != want.Tabs[0] || got.Tabs[1] != want.Tabs[1] || got.Current != 1 {
		t.Errorf("%+v", got)
	}

	if got.Saved.IsZero() || time.Since(got.Saved) > time.Minute {
		t.Errorf("the time of saving: %v", got.Saved)
	}
}

func TestTheFileIsForItsOwnerOnlyAndNoTemporaryFileIsLeft(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	path := filepath.Join(dir, "a.json")

	if err := Save(path, sample()); err != nil {
		t.Fatal(err)
	}

	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", info.Mode().Perm())
	}

	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v", info.Mode().Perm())
	}

	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("only the session is in the folder: %v", entries)
	}
}

func TestAFileThatIsNotThereIsAnEmptySession(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || len(got.Tabs) != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestADamagedOrForeignFileIsAnErrorAndNothingToRestore(t *testing.T) {
	dir := t.TempDir()

	for name, content := range map[string]string{
		"junk":     "not json {",
		"empty":    "",
		"version":  `{"version": 99, "tabs": []}`,
		"zero":     `{"tabs": []}`,
		"truncate": `{"version": 1, "tabs": [{"kind":"table"`,
	} {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := Load(path)
		if err == nil || len(got.Tabs) != 0 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestAFileThatIsTooBigIsNotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.json")

	if err := os.WriteFile(path, []byte(strings.Repeat(" ", MaxFileBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(path); err != ErrTooLarge {
		t.Errorf("%v", err)
	}
}

func TestCleanDropsWhatCannotBeRestored(t *testing.T) {
	dirty := Session{
		Current: 2,
		Tabs: []Tab{
			{Kind: "shell", Text: "rm -rf /"},
			{Kind: KindTable},
			{Kind: KindTable, Table: "t", SortColumn: "c", SortDirection: "sideways"},
			{Kind: KindEditor, Text: "a\x00b"},
			{Kind: KindEditor, Text: string([]byte{0xff, 0xfe})},
			{Kind: KindEditor, Text: "ok", Row: -3, Col: -1},
		},
	}

	got := dirty.Clean()

	if len(got.Tabs) != 2 {
		t.Fatalf("%+v", got.Tabs)
	}

	if got.Tabs[0].SortColumn != "" || got.Tabs[0].SortDirection != "" {
		t.Errorf("a sort with a direction that is not ASC or DESC is dropped: %+v", got.Tabs[0])
	}

	if got.Tabs[1].Text != "ok" || got.Tabs[1].Row != 0 || got.Tabs[1].Col != 0 {
		t.Errorf("%+v", got.Tabs[1])
	}

	// The front tab was the third one, which is dropped; the index follows.
	if got.Current < 0 || got.Current > 1 {
		t.Errorf("current %d", got.Current)
	}
}

func TestCurrentFollowsTheTabsThatAreDropped(t *testing.T) {
	s := Session{Current: 3, Tabs: []Tab{
		{Kind: "x"},
		{Kind: KindTable, Table: "a"},
		{Kind: "x"},
		{Kind: KindTable, Table: "b"},
	}}

	got := s.Clean()

	if len(got.Tabs) != 2 || got.Tabs[got.Current].Table != "b" {
		t.Errorf("the tab that was in front stays in front: %+v", got)
	}

	if (Session{Current: 9}).Clean().Current != 0 {
		t.Error("no tabs, no current")
	}
}

func TestATextThatIsTooLongIsDroppedAndNeverCut(t *testing.T) {
	long := strings.Repeat("a", MaxTextBytes+1)

	got := Session{Tabs: []Tab{{Kind: KindEditor, Text: long}}}.Clean()

	if len(got.Tabs) != 1 || got.Tabs[0].Text != "" || !got.Tabs[0].TextDropped {
		t.Errorf("%d bytes kept, dropped=%v", len(got.Tabs[0].Text), got.Tabs[0].TextDropped)
	}
}

func TestOnlyFiftyTabsAreKept(t *testing.T) {
	var s Session

	for range 80 {
		s.Tabs = append(s.Tabs, Tab{Kind: KindTable, Table: "t"})
	}

	if got := s.Clean(); len(got.Tabs) != MaxTabs {
		t.Errorf("%d", len(got.Tabs))
	}
}

func TestAFilterThatIsTooLongIsLeftOut(t *testing.T) {
	got := Session{Tabs: []Tab{{Kind: KindTable, Table: "t", Where: strings.Repeat("x", MaxWhere+1)}}}.Clean()

	if len(got.Tabs) != 1 || got.Tabs[0].Where != "" {
		t.Errorf("%+v", got.Tabs)
	}
}

func TestEncodeIsTheSameForTheSameSession(t *testing.T) {
	a, err := Encode(sample())
	if err != nil {
		t.Fatal(err)
	}

	later := sample()
	later.Saved = time.Now()

	b, _ := Encode(later)

	if string(a) != string(b) {
		t.Error("the time of saving is not part of what is compared")
	}

	changed := sample()
	changed.Tabs[1].Text += " "

	c, _ := Encode(changed)
	if string(a) == string(c) {
		t.Error("a change shows")
	}
}

func TestASessionThatIsTooLargeIsRefusedAndTheOldFileStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")

	if err := Save(path, sample()); err != nil {
		t.Fatal(err)
	}

	var huge Session

	for range MaxTabs {
		huge.Tabs = append(huge.Tabs, Tab{Kind: KindEditor, Text: strings.Repeat("x", MaxTextBytes)})
	}

	if err := Save(path, huge); err != ErrTooLarge {
		t.Fatalf("%v", err)
	}

	got, err := Load(path)
	if err != nil || len(got.Tabs) != 2 {
		t.Errorf("the session that was there is still there: %+v %v", got, err)
	}
}

func TestNameWithMultibyteIsCutOnACharacter(t *testing.T) {
	name := strings.Repeat("é", 200)

	got := Session{Tabs: []Tab{{Kind: KindEditor, Name: name}}}.Clean()

	if n := got.Tabs[0].Name; len(n) > MaxNameBytes || !strings.HasSuffix(name, "é") || strings.ContainsRune(n, '�') {
		t.Errorf("%d bytes %q", len(n), n)
	}
}

func FuzzLoadNeverPanics(f *testing.F) {
	f.Add([]byte(`{"version":1,"tabs":[{"kind":"editor","text":"x"}]}`))
	f.Add([]byte(`{"version":1,"current":-5,"tabs":[null]}`))
	f.Add([]byte("\x00\xff"))

	f.Fuzz(func(t *testing.T, data []byte) {
		path := filepath.Join(t.TempDir(), "f.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Skip()
		}

		got, err := Load(path)
		if err == nil {
			clean := got.Clean()
			if clean.Current < 0 || (len(clean.Tabs) > 0 && clean.Current >= len(clean.Tabs)) {
				t.Fatalf("current %d of %d tabs", clean.Current, len(clean.Tabs))
			}
		}
	})
}
