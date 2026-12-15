package components

import (
	"reflect"
	"testing"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

func infoOf(pairs ...string) []coltype.Column {
	columns := make([]coltype.Column, 0, len(pairs)/2)

	for i := 0; i+1 < len(pairs); i += 2 {
		columns = append(columns, coltype.Column{Name: pairs[i], TypeName: pairs[i+1], Type: coltype.Parse(pairs[i+1])})
	}

	return columns
}

func TestColumnInfoForIsOnlyForItsOwnHeader(t *testing.T) {
	info := infoOf("id", "int4", "name", "text")

	if got := columnInfoFor(info, []string{"id", "name"}); !reflect.DeepEqual(got, info) {
		t.Errorf("the header of the info gets the info: %+v", got)
	}

	for name, header := range map[string][]string{
		"another name":       {"id", "title"},
		"the same, swapped":  {"name", "id"},
		"a column too many":  {"id", "name", "x"},
		"a column too few":   {"id"},
		"no header at all":   nil,
		"the case of a name": {"ID", "name"},
	} {
		if got := columnInfoFor(info, header); got != nil {
			t.Errorf("%s: info for another result was believed: %+v", name, got)
		}
	}

	if got := columnInfoFor(nil, []string{"id"}); got != nil {
		t.Errorf("nothing known stays nothing: %+v", got)
	}

	if got := columnInfoFor(nil, nil); got != nil {
		t.Errorf("no columns, no info: %+v", got)
	}
}

func TestColumnInfoForTwoColumnsOfTheSameName(t *testing.T) {
	// SELECT a.id, b.id: the same name twice. The position decides, not the name.
	info := infoOf("id", "int4", "id", "text")

	got := columnInfoFor(info, []string{"id", "id"})
	if kindAt(got, 0) != coltype.KindInt || kindAt(got, 1) != coltype.KindText {
		t.Errorf("each of the two has its own kind: %+v", got)
	}
}

func TestKindAtOutOfRange(t *testing.T) {
	info := infoOf("id", "int4")

	for _, column := range []int{-1, 1, 99} {
		if got := kindAt(info, column); got != coltype.KindUnknown {
			t.Errorf("kindAt(%d) = %v", column, got)
		}
	}

	if got := kindAt(nil, 0); got != coltype.KindUnknown {
		t.Errorf("kindAt(nil) = %v", got)
	}
}

func TestAlignOf(t *testing.T) {
	for kind, want := range map[coltype.Kind]int{
		coltype.KindInt:       tview.AlignRight,
		coltype.KindDecimal:   tview.AlignRight,
		coltype.KindFloat:     tview.AlignRight,
		coltype.KindString:    tview.AlignLeft,
		coltype.KindText:      tview.AlignLeft,
		coltype.KindBool:      tview.AlignLeft,
		coltype.KindTimestamp: tview.AlignLeft,
		coltype.KindUUID:      tview.AlignLeft,
		coltype.KindUnknown:   tview.AlignLeft,
	} {
		if got := alignOf(kind); got != want {
			t.Errorf("alignOf(%v) = %d, want %d", kind, got, want)
		}
	}
}

func TestSizerTypesFor(t *testing.T) {
	if got := sizerTypesFor(infoOf("a", "mystery", "b", "")); got != nil {
		t.Errorf("when nothing is known the sizer keeps what it had: %+v", got)
	}

	if got := sizerTypesFor(nil); got != nil {
		t.Errorf("no info: %+v", got)
	}

	got := sizerTypesFor(infoOf("id", "int8", "note", "mystery", "price", "numeric(10,2)", "id2", "uuid"))

	want := []columnType{
		{kind: kindInt},
		{},
		{kind: kindDecimal, length: 10, scale: 2},
		{kind: kindUUID},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestColumnTypeOfMatchesParseColumnType(t *testing.T) {
	// The sizer reads a type through the shared classifier, so the two ways
	// to it can never disagree.
	for _, name := range []string{
		"uuid", "int(11) unsigned", "numeric(12,4)", "double precision", "varchar(40)",
		"timestamp with time zone", "BLOB", "bytea", "varbinary(16)", "interval", "jsonb", "mystery", "",
	} {
		if got, want := columnTypeOf(coltype.Parse(name)), parseColumnType(name); got != want {
			t.Errorf("%q: %+v != %+v", name, got, want)
		}
	}
}

func TestSizerTypesByPosition(t *testing.T) {
	s := newColumnSizer([]string{"id", "id"}, 0, 0)

	// The same name twice: by name the two could not be told apart.
	grown := s.setTypesByPosition([]columnType{{kind: kindUUID}, {kind: kindTimestamp}})
	if len(grown) != 2 {
		t.Fatalf("a uuid and a timestamp are wider than their header: %v", grown)
	}

	if s.width(0) != uuidWidth || s.width(1) != 19 {
		t.Errorf("widths = %d, %d, want %d, 19", s.width(0), s.width(1), uuidWidth)
	}

	// The same again changes nothing.
	if again := s.setTypesByPosition([]columnType{{kind: kindUUID}, {kind: kindTimestamp}}); again != nil {
		t.Errorf("the same types are not news: %v", again)
	}

	// A list for another result is not used.
	if wrong := s.setTypesByPosition([]columnType{{kind: kindBool}}); wrong != nil || s.width(0) != uuidWidth {
		t.Errorf("a list of the wrong length was used: %v", wrong)
	}

	if (*columnSizer)(nil).setTypesByPosition([]columnType{{}}) != nil {
		t.Errorf("a nil sizer has nothing to tell")
	}
}
