package controltest

import (
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Events is a saved log without the line that says where its clock stood: what two twins
// have the same at different times.
func Events(saved string) string {
	var out strings.Builder
	for line := range strings.Lines(saved) {
		if _, ok := eventlog.Stood([]byte(line)); !ok {
			out.WriteString(line)
		}
	}
	return out.String()
}
