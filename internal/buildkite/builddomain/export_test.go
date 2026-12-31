package builddomain

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

var errStale = errors.New("what is kept of a build isn't what its rows say")

// CheckLately compares the jobs that are kept of builds with their rows, and is of how many
// builds there are any.
func CheckLately(db statedb.DB) (builds int, err error) {
	return builds, statedb.KeptBy(db, latelyKey, newLately, func(l *lately) error {
		n := 0
		for id, kept := range l.builds {
			if rows := jobsOf(db, id); !reflect.DeepEqual(rows, kept.jobs) {
				err = fmt.Errorf("%w: %d:\n%+v\nand not\n%+v", errStale, id, kept.jobs, rows)
			}
			n += len(kept.jobs)
		}
		if builds = len(l.builds); n != l.jobs {
			err = fmt.Errorf("%w: %d jobs, and not %d", errStale, l.jobs, n)
		}
		return err
	})
}
