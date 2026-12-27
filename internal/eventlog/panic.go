package eventlog

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// A panic in a domain or an observer is a fault of the twin's that leaves nobody knows
// what. Whoever serves the twin over HTTP recovers one, and would go on with a domain that
// has half an event. So the log recovers it first, wherever it is asked something, and is
// broken from then on: it says so, and still saves the events there were (Save).

// ErrPanic means that a domain or an observer panicked. The error says where.
var ErrPanic = errors.New("the twin panicked, which is a fault of the twin's")

// Panicked is what recover gave, as an error that says where it was. Call it in the
// function that recovers.
func Panicked(p any) error {
	calls := make([]uintptr, 64)
	frames := runtime.CallersFrames(calls[:runtime.Callers(1, calls)])
	at := make([]string, 0, 6)
	for thrown := false; len(at) < 6; {
		f, more := frames.Next()
		switch {
		case f.Function == "runtime.gopanic":
			thrown, at = true, at[:0]
		case thrown && !strings.HasPrefix(f.Function, "runtime."):
			file := f.File
			if _, inModule, ok := strings.Cut(file, "/digital-twins/"); ok {
				file = inModule
			}
			at = append(at, fmt.Sprintf("%s:%d", file, f.Line))
		}
		if !more {
			break
		}
	}
	return fmt.Errorf("%w: %v (%s)", ErrPanic, p, strings.Join(at, " < "))
}

// guard is deferred by what the log is asked: a panic below it breaks the log, whether it
// comes to here or was one of a rehearsal's or a dry run's, whose domains are the same code.
func (l *Log) guard(err *error) {
	if p := recover(); p != nil {
		*err = Panicked(p)
	}
	if !errors.Is(*err, ErrPanic) {
		return
	}
	if l.fatal == nil {
		l.fatal = *err
	}
	*err = l.broken()
}

// halfDone says that the log's own domains may have half an event, and can't be asked.
func (l *Log) halfDone() bool { return errors.Is(l.fatal, ErrPanic) }
