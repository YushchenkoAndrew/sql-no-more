package components

import (
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/schemadrift"
)

// schemaWatch holds the two descriptions of one table that are set against each
// other to find out that the cached schema is out of date: the columns of the
// rows that came from the table now, and the columns that were cached for it.
// Each is kept with the table it is of, and they are compared only when they are
// of the same one, so a table that was opened in place of another is never
// compared with the columns of the other.
type schemaWatch struct {
	liveFor, cachedFor string
	live               []coltype.Column
	cached             []schemadrift.Column
	drift              schemadrift.Drift
}

// tableIdentity is what says which table a description is of.
func tableIdentity(database, table string) string {
	return database + "\x00" + table
}

// setLive notes the columns of the rows that came from a table.
func (w *schemaWatch) setLive(identity string, header []string, info []coltype.Column) {
	w.liveFor = identity
	w.live = columnInfoFor(info, header)

	// A driver that did not say the types still says the names.
	if w.live == nil {
		w.live = coltype.NamedAll(header)
	}
}

// setCached notes the cached description of the columns of a table. A
// description that cannot be read leaves nothing to compare with.
func (w *schemaWatch) setCached(identity string, rows [][]string) {
	w.cachedFor = identity
	w.cached, _ = schemadrift.Columns(rows)
}

// evaluate sets the two against each other for a table and says whether what is
// known of the drift changed.
func (w *schemaWatch) evaluate(identity string) (changed bool) {
	was := w.drift

	w.drift = schemadrift.Drift{}
	if w.liveFor == identity && w.cachedFor == identity {
		w.drift = schemadrift.Compare(w.cached, w.live)
	}

	return !was.Equal(w.drift)
}

// schemaChangedText is what the bar says of a table whose schema is out of date:
// the numbers of columns that came, went and changed type, and the key that reads
// it again. Nothing when the schema is not.
func schemaChangedText(short string) string {
	if short == "" {
		return ""
	}

	return "schema changed " + short + " · R"
}
