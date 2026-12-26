package rest

import (
	"fmt"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
)

// configurations remembers what is shown of the configurations that were read last, as the
// same few are read again for each pipeline and each webhook that is answered with one. It is
// a function of the text alone, so nothing is ever out of date. The zero value is ready, and
// is safe for concurrent use.
type configurations struct {
	mu   sync.Mutex
	seen map[string]configured
}

// configured is a configuration's steps and variables, as REST shows them. Nobody may
// change them.
type configured struct {
	steps []object
	env   any
}

// maxConfigurations is how many are remembered: all are forgotten when there are more.
const maxConfigurations = 256

func (c *configurations) read(text string) (configured, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if got, ok := c.seen[text]; ok {
		return got, nil
	}
	read, refusals := steps.Read([]byte(text))
	if len(refusals) > 0 {
		return configured{}, fmt.Errorf("%w: %s", ErrConfiguration, refusals[0])
	}
	got := configured{steps: make([]object, len(read.Steps)), env: env(read.Kept)}
	for i, s := range read.Steps {
		got.steps[i] = step(s)
	}
	if c.seen == nil || len(c.seen) >= maxConfigurations {
		c.seen = map[string]configured{}
	}
	c.seen[text] = got
	return got, nil
}
