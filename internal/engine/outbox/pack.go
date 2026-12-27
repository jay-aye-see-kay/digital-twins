package outbox

import (
	"bytes"
	"compress/flate"
	"fmt"
	"io"
)

// packer makes the bodies small of calls that are over: there is one for each call that a
// long-lived twin ever made, and hardly one is asked for again. A webhook's JSON, most of it
// URLs, comes to about a tenth.
type packer struct{ w *flate.Writer } // kept, as a new one is a megabyte

// small is the size of a body not worth it.
const small = 512

// pack has a call that isn't to be sent keep its body in a smaller form, which Make makes it
// of again. One that keeps what its body is made of stays as it is.
func (p *packer) pack(c *Call) {
	if len(c.Body) < small || c.Make != nil {
		return
	}
	var to bytes.Buffer
	if p.w == nil {
		w, err := flate.NewWriter(&to, flate.BestSpeed)
		if err != nil {
			return // there is such a level
		}
		p.w = w
	} else {
		p.w.Reset(&to)
	}
	if _, err := p.w.Write(c.Body); err != nil {
		return // a buffer takes it all
	}
	if err := p.w.Close(); err != nil {
		return
	}
	packed, size := bytes.Clone(to.Bytes()), len(c.Body)
	c.Body, c.Make = nil, func() ([]byte, error) {
		body := make([]byte, size)
		if _, err := io.ReadFull(flate.NewReader(bytes.NewReader(packed)), body); err != nil {
			return nil, fmt.Errorf("unpack: %w", err)
		}
		return body, nil
	}
}
