package orgdb

import "github.com/jay-aye-see-kay/digital-twins/internal/write"

// HandledTypes are those with a feature's handler.
func HandledTypes() map[write.Type]bool {
	out := map[write.Type]bool{}
	for typ := range wiring().Writes {
		out[typ] = true
	}
	return out
}
