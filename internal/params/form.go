package params

// A Form is what the prompt for the values of a statement holds: a row for each
// parameter with its value and kind, and the row that has the keyboard. It has
// no screen in it; the prompt shows it and passes the keys to it.
type Form struct {
	Rows   []Row
	Active int
}

// A Row is a parameter with the value being typed for it.
type Row struct {
	Param Param
	Value Value
	// Problem says why the value does not fit its kind, and is empty when it fits.
	Problem string

	// before is the kind that a NULL took the place of.
	before Kind
}

// NewForm makes the form of the parameters of a statement. remembered gives
// the values to start from (the ones typed the last time); a remembered value
// of a parameter that the statement does not have is ignored, and one that does
// not fit its kind is shown with its problem.
func NewForm(found Found, remembered map[string]Value) *Form {
	form := &Form{Rows: make([]Row, len(found.Params))}

	for i, p := range found.Params {
		row := Row{Param: p, Value: Value{Kind: Auto}}
		if v, ok := remembered[p.Key]; ok {
			row.Value = v
		}
		row.before = row.Value.Kind
		row.validate()
		form.Rows[i] = row
	}

	return form
}

func (r *Row) validate() {
	r.Problem = ""
	if err := r.Value.Valid(); err != nil {
		r.Problem = err.Error()
	}
}

// Move gives the keyboard to the next row (delta 1) or the one before (-1),
// going round at the ends.
func (f *Form) Move(delta int) {
	if len(f.Rows) == 0 {
		return
	}

	f.Active = ((f.Active+delta)%len(f.Rows) + len(f.Rows)) % len(f.Rows)
}

// SetText sets the text of a row.
func (f *Form) SetText(i int, text string) {
	if i < 0 || i >= len(f.Rows) {
		return
	}

	f.Rows[i].Value.Text = text
	f.Rows[i].validate()
}

// CycleKind goes to the next kind of a row, from NULL back to the first.
func (f *Form) CycleKind(i int) {
	if i < 0 || i >= len(f.Rows) {
		return
	}

	row := &f.Rows[i]
	row.Value.Kind = Kind((int(row.Value.Kind) + 1) % len(kindNames))
	row.before = row.Value.Kind
	row.validate()
}

// ToggleNull makes the value of a row NULL, and, when it already is, gives
// back the kind it had.
func (f *Form) ToggleNull(i int) {
	if i < 0 || i >= len(f.Rows) {
		return
	}

	row := &f.Rows[i]
	if row.Value.Kind == Null {
		row.Value.Kind = row.before
		if row.Value.Kind == Null {
			row.Value.Kind = Auto
		}
	} else {
		row.before = row.Value.Kind
		row.Value.Kind = Null
	}
	row.validate()
}

// FirstInvalid is the first row whose value does not fit its kind, or -1.
func (f *Form) FirstInvalid() int {
	for i, row := range f.Rows {
		if row.Problem != "" {
			return i
		}
	}

	return -1
}

// Values are what was typed, by the key of each parameter.
func (f *Form) Values() map[string]Value {
	values := make(map[string]Value, len(f.Rows))
	for _, row := range f.Rows {
		values[row.Param.Key] = row.Value
	}

	return values
}
