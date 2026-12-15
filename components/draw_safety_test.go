package components

import (
	"os"
	"strings"
	"testing"
)

// Draw runs with the lock of the application held (tview takes it before it
// draws and keeps it until the screen is done). Everything that draws must
// therefore not ask the application for anything that takes that lock again,
// because that waits for itself for ever and the whole program stops: no keys,
// no Ctrl-C, nothing. GetFocus is one of those calls; a primitive asks itself
// with HasFocus instead.
//
// The code that makes the bar at the bottom and the marks of the tabs is run by
// Draw, so it is kept away from them here.
func TestDrawnCodeDoesNotTakeTheLockOfTheApplication(t *testing.T) {
	files := []string{"status_bar.go", "status_home.go", "tab_badge.go", "tab_names.go"}
	forbidden := []string{"App.GetFocus(", "App.SetFocus(", "App.QueueUpdate(", "App.QueueUpdateDraw(", "App.Draw(", "App.ForceDraw(", "App.Suspend("}

	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}

		for number, line := range strings.Split(string(data), "\n") {
			code, _, _ := strings.Cut(line, "//")
			for _, call := range forbidden {
				if strings.Contains(code, call) {
					t.Errorf("%s:%d calls %s, which waits for the lock that Draw holds", file, number+1, call)
				}
			}
		}
	}
}
