package command

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// World is all that stands on one database: the twin, and who serves it. A restore makes a
// whole new one in its place, so none of it has to know that there are any.
type World struct {
	*engine.Shell

	// Origins are the handlers of the command's origins, that of /__control/ first.
	Origins []http.Handler
	// KeepDelivering sends the webhooks (outbox.Outbox.KeepDelivering), nil for a twin with none.
	KeepDelivering func(ctx context.Context) error
}

// Place is where a world is made, and of what.
type Place struct {
	// Dir is the world's own directory, for what it keeps in files. It goes with the world.
	Dir string
	// DBFile is where its database is, "" for in memory.
	DBFile string
	// From is the snapshot that it is made of, whose clock and random source it goes on with.
	// Nil is for the world that the command's flags tell of.
	From *statedb.Image
}

// Worlds are the worlds of a command, one at a time: the one that it starts with, and then
// each that PUT /__control/snapshot has take the place of the one before
// (docs/server.md#snapshots). A request is seen through by the world that it came to, which
// is closed once it has no more of them.
type Worlds struct {
	flags  *From
	make   func(at Place) (World, error)
	dir    string
	failed chan error     // the first failure of who sends webhooks
	ending sync.WaitGroup // the worlds that aren't closed yet

	mu  sync.Mutex
	now *world
}

type world struct {
	World

	users sync.WaitGroup // the requests in progress, and who sends the webhooks
	// over ends with the world's time, though it may still have users.
	over context.Context //nolint:containedctx // it is what the world is, not a call's
	end  context.CancelCauseFunc
}

var errReplaced = errors.New("a snapshot has taken the place of the twin's world")

// Begin makes the first world of the command called name, with a function that makes each
// later one too. Close them once nothing serves them.
func Begin(name string, flags *From, build func(at Place) (World, error)) (*Worlds, error) {
	var from *statedb.Image
	if flags.FromSnapshot != "" {
		if _, err := os.Stat(flags.FromSnapshot); err != nil { // SQLite wouldn't say what is wrong
			return nil, fmt.Errorf("--from-snapshot: %w", err)
		}
		var err error
		if from, err = saved(flags.FromSnapshot); err != nil {
			return nil, err
		}
	}
	dir, err := os.MkdirTemp(flags.DBDir, name+"-")
	if err != nil {
		return nil, fmt.Errorf("a directory for the twin's files: %w", err)
	}
	w := &Worlds{flags: flags, make: build, dir: dir, failed: make(chan error, 1)}
	if err := w.begin(from); err != nil {
		return nil, errors.Join(err, os.RemoveAll(dir))
	}
	return w, nil
}

// begin has a new world, of a snapshot or of nil, take the place of the one there is. If it
// fails that one stays as it is.
func (w *Worlds) begin(from *statedb.Image) error {
	at := Place{From: from}
	var err error
	if at.Dir, err = os.MkdirTemp(w.dir, "world-"); err != nil {
		return fmt.Errorf("a directory for the twin's files: %w", err)
	}
	if !w.flags.DBInMemory {
		at.DBFile = filepath.Join(at.Dir, "twin.db")
	}
	next := &world{}
	if next.World, err = w.make(at); err != nil {
		return errors.Join(err, os.RemoveAll(at.Dir))
	}
	next.over, next.end = context.WithCancelCause(context.Background())
	w.mu.Lock()
	defer w.mu.Unlock()
	w.leave()
	w.now = next
	if next.KeepDelivering != nil {
		next.users.Go(func() {
			if err := next.KeepDelivering(next.over); err != nil && next.over.Err() == nil {
				select {
				case w.failed <- fmt.Errorf("send webhooks: %w", err):
				default: // one is enough to end the command
				}
			}
		})
	}
	w.ending.Go(func() {
		<-next.over.Done()
		next.users.Wait()
		_ = next.Close() // nobody can do anything about a failure
		_ = os.RemoveAll(at.Dir)
	})
	return nil
}

// leave ends the world there is, if there is one. The caller holds the lock.
func (w *Worlds) leave() {
	if w.now != nil {
		w.now.end(errReplaced)
	}
}

// Close ends the last world, and removes all that any of them had in files.
func (w *Worlds) Close() error {
	w.mu.Lock()
	w.leave()
	w.mu.Unlock()
	w.ending.Wait()
	return os.RemoveAll(w.dir) //nolint:wrapcheck // it says what it is
}

// Failed has what ended the sending of webhooks, but the end of a world, for Serve.
func (w *Worlds) Failed() <-chan error { return w.failed }

// Status is that of the world there is.
func (w *Worlds) Status() (engine.Status, error) {
	now := w.enter()
	defer now.users.Done()
	return now.Status()
}

// enter is the world there is, which stays open until its users.Done.
func (w *Worlds) enter() *world {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now.users.Add(1)
	return w.now
}

// ReadClock implements dated.Clock.
func (w *Worlds) ReadClock() engine.ClockState {
	now := w.enter()
	defer now.users.Done()
	return now.ReadClock()
}

// Origin is the handler of the n'th origin.
func (w *Worlds) Origin(n int) http.Handler {
	worlds := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		now := w.enter()
		defer now.users.Done()
		if strings.HasPrefix(r.URL.Path, "/__control/webhooks/") {
			// Who sends these or waits for them mustn't go on once their world is over.
			ctx, cancel := context.WithCancelCause(r.Context())
			defer cancel(nil)
			defer context.AfterFunc(now.over, func() { cancel(context.Cause(now.over)) })() //nolint:contextcheck // it is the end of the world, beside the request's
			r = r.WithContext(ctx)
		}
		now.Origins[n].ServeHTTP(rw, r)
	})
	if n > 0 {
		return worlds
	}
	snapshot := dated.Handler(w, http.HandlerFunc(w.snapshot))
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if strings.TrimSuffix(r.URL.Path, "/") == control.SnapshotPath {
			snapshot.ServeHTTP(rw, r)
			return
		}
		worlds.ServeHTTP(rw, r)
	})
}

// snapshot answers a GET with the world as it is, and has a PUT's take its place, which is
// answered as GET /__control/status then is.
func (w *Worlds) snapshot(rw http.ResponseWriter, r *http.Request) {
	do := map[string]func(rw http.ResponseWriter, r *http.Request, file *os.File) error{http.MethodGet: w.dump, http.MethodPut: w.restore}[r.Method]
	if do == nil {
		rw.Header().Set("Allow", "GET, PUT")
		control.FailWith(rw, http.StatusMethodNotAllowed, fmt.Errorf("%w: %s is not allowed here; use GET or PUT", control.ErrBadRequest, r.Method))
		return
	}
	file, err := os.CreateTemp(w.dir, "snapshot-") // whole, so that no client holds the twin
	if err == nil {
		defer os.Remove(file.Name()) //nolint:errcheck // its directory goes too
		defer file.Close()           //nolint:errcheck // as above
		err = do(rw, r, file)
	}
	if err != nil {
		control.Fail(rw, err)
	}
}

func (w *Worlds) dump(rw http.ResponseWriter, _ *http.Request, file *os.File) error {
	build, err := thisBuild()
	if err != nil {
		return err
	}
	now := w.enter()
	err = now.Save(file.Name(), build)
	now.users.Done()
	if err != nil {
		return err
	}
	is, err := file.Stat()
	if err != nil {
		return err //nolint:wrapcheck // as above
	}
	rw.Header().Set("Content-Type", "application/vnd.sqlite3")
	rw.Header().Set("Content-Length", strconv.FormatInt(is.Size(), 10))
	_, _ = io.Copy(rw, file) // one that is cut off is too short for its client
	return nil
}

func (w *Worlds) restore(rw http.ResponseWriter, r *http.Request, file *os.File) error {
	if _, err := io.Copy(file, r.Body); err != nil {
		return fmt.Errorf("%w: %w", control.ErrBadRequest, err)
	}
	from, err := saved(file.Name())
	if err == nil {
		err = w.begin(from)
	}
	if err != nil {
		return err
	}
	status := r.Clone(r.Context())
	status.Method, status.URL.Path, status.Body, status.ContentLength = http.MethodGet, "/__control/status", http.NoBody, 0
	w.Origin(0).ServeHTTP(rw, status)
	return nil
}

func saved(file string) (*statedb.Image, error) {
	build, err := thisBuild()
	return statedb.Saved(file, build), err
}

// thisBuild is Build of the command itself.
var thisBuild = sync.OnceValues(func() (string, error) { //nolint:gochecknoglobals // one answer for a process
	const self = "/proc/self/exe" // Linux's name for it, which stays its own if it is built anew meanwhile
	if _, err := os.Stat(self); err == nil {
		return Build(self)
	}
	name, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("which build this is: %w", err)
	}
	return Build(name)
})

// Build tells one build of a twin's command from any other, as its version doesn't: that is dev
// for each that isn't a release. It is the build ID that the go command writes, which is a hash of
// all that it was built from, or of a command that was linked without one a hash of all of it,
// which takes longer than the rest of a start. A program that saves a snapshot for a command is
// of the same version.
func Build(executable string) (string, error) {
	f, err := os.Open(executable) //nolint:gosec // G304: the caller's own command
	if err != nil {
		return "", fmt.Errorf("which build it is: %w", err)
	}
	defer f.Close() //nolint:errcheck // it was only read
	h := sha256.New()
	id, err := buildID(f)
	if err == nil && id != nil {
		_, _ = h.Write(id) // a hash's Write never fails
	} else if err == nil {
		_, err = io.Copy(h, f)
	}
	if err != nil {
		return "", fmt.Errorf("which build it is: %w", err)
	}
	return fmt.Sprintf("version %s (build %.6x)", engine.Version, h.Sum(nil)), nil
}

// goBuildID is a build ID as `go tool buildid` says it: hashes of what the command was linked
// from and of what came of it. One that somebody made up with -buildid looks otherwise.
var goBuildID = regexp.MustCompile(`[\w-]{20}(/[\w-]{20}){3}`)

// buildID is an executable's, or nil for one without. It leaves the file at its start. The ID is
// at the start of the file on every platform.
func buildID(f io.ReadSeeker) ([]byte, error) {
	head, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	return goBuildID.Find(head), err
}
