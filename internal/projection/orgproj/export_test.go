package orgproj

import "github.com/jay-aye-see-kay/digital-twins/internal/eventlog"

// HandledTypes are those with a feature's handler.
func HandledTypes() map[eventlog.Type]bool {
	out := map[eventlog.Type]bool{}
	for typ := range wiring().Handlers {
		out[typ] = true
	}
	return out
}
