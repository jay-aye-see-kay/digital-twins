// Package still has the projection rebuilt after every event of a story in which
// every event is of the same second (docs/projection.md#the-tests-in-shards).
package still

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
)

func TestMain(m *testing.M) { prtest.Main(m) }

func TestIncrementalAndRebuildAgree(t *testing.T) { prtest.IncrementalAndRebuildAgree(t, 0) }
