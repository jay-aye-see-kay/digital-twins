// Package stepping has the projection rebuilt after every event of a story in which
// the clock moves a second for each event (docs/projection.md#the-tests-in-shards).
package stepping

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
)

func TestMain(m *testing.M) { prtest.Main(m) }

func TestIncrementalAndRebuildAgree(t *testing.T) { prtest.IncrementalAndRebuildAgree(t, time.Second) }
