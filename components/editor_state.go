package components

import (
	"strings"
	"sync/atomic"
)

// What the tab of an editor says about its query. Nothing of an editor is
// written to disk (a query is kept only when it is saved by hand), so these
// are about what would be lost with the tab, and about the last run:
//
//   - modified: the text was changed by typing after it was loaded or run
//   - running:  a query of the tab is being executed
//   - failed:   the last run ended in an error and the text is still the one
//     that failed (any change to the text clears it)
//
// Loading a text (from the history, a duplicate, a generated UPDATE) is not a
// change, and neither is running the text: both leave the tab clean.

// noRevision is the value of a revision that is never the one of a buffer.
const noRevision int64 = -1

// textTracker follows the revisions of a buffer, which grow with every change
// of its text. The results of a run arrive from other goroutines, so the
// revisions that they touch are atomic.
type textTracker struct {
	clean     atomic.Int64
	runRev    atomic.Int64
	failedRev atomic.Int64
}

func newTextTracker() *textTracker {
	tracker := &textTracker{}
	tracker.failedRev.Store(noRevision)

	return tracker
}

// markClean says that the text as it is at revision rev is not a loss to close:
// it came from somewhere else, or it was run.
func (tracker *textTracker) markClean(rev int) {
	tracker.clean.Store(int64(rev))
}

// modified tells whether the text was typed in since it was loaded or run. A
// text with nothing but blanks has nothing to lose.
func (tracker *textTracker) modified(rev int, lines []string) bool {
	if int64(rev) == tracker.clean.Load() {
		return false
	}

	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			return true
		}
	}

	return false
}

// runStarted is called when the text at revision rev is sent to run.
func (tracker *textTracker) runStarted(rev int) {
	tracker.markClean(rev)
	tracker.runRev.Store(int64(rev))
}

// noteResult records how the run that was started last ended.
func (tracker *textTracker) noteResult(failed bool) {
	if failed {
		tracker.failedRev.Store(tracker.runRev.Load())

		return
	}

	tracker.failedRev.Store(noRevision)
}

// failed tells whether the last run failed and the text, now at revision rev,
// is still the text that failed.
func (tracker *textTracker) failed(rev int) bool {
	return tracker.failedRev.Load() == int64(rev)
}

// markClean marks the text of the editor, as it is now, as not a loss to close.
func (e *SQLEditor) markClean() { e.tracker.markClean(e.ed.Revision()) }

// Modified tells whether the text was typed in since it was loaded or run.
func (e *SQLEditor) Modified() bool {
	return e.tracker.modified(e.ed.Revision(), e.ed.Lines())
}

// markRunStarted is called when the text is sent to run.
func (e *SQLEditor) markRunStarted() { e.tracker.runStarted(e.ed.Revision()) }

// NoteRunResult records how the run that was started last ended. It may be
// called from any goroutine.
func (e *SQLEditor) NoteRunResult(failed bool) { e.tracker.noteResult(failed) }

// RunFailed tells whether the last run failed and the text has not been
// touched since. It must be called on the UI goroutine.
func (e *SQLEditor) RunFailed() bool { return e.tracker.failed(e.ed.Revision()) }

// Cursor is the place of the cursor: the line and the byte column, from 0.
func (e *SQLEditor) Cursor() (row, col int) {
	return e.ed.Cursor()
}

// SetCursor moves the cursor, keeping it inside the text.
func (e *SQLEditor) SetCursor(row, col int) {
	e.ed.SetCursor(row, col)
	e.syncMode()
}
