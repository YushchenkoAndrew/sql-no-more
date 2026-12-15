package components

import (
	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/keymap"
)

// inspectorBinds is the keys of the Inspector as they are now, with the changes
// of the configuration.
func inspectorBinds() []keymap.Bind {
	return app.Keymaps.Group(app.InspectorGroup)
}
