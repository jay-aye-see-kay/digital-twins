package projection

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sync"

	"modernc.org/sqlite"
)

// ErrImage means an image isn't one of this projection's: it was made by other
// modules or by another build, or isn't what Image or Save made.
var ErrImage = errors.New("not a snapshot of this twin")

// Image is a whole state as it stood, to start another from (Make): the bytes of a
// SQLite database, whose meta table says of which modules it is and what the last write was,
// or the file that they are in, which a state larger than memory needs.
// An image is never changed, so any number of projections can be made from one.
type Image struct {
	db []byte
	// file is what Save made, in place of db, for this build.
	file, build string
	// reuse is whether the databases made from it are used again (Reusing).
	reuse bool
}

// ImageOf is the image that has these bytes, and Bytes gives them. Whether they are one is
// FromImage's to say.
func ImageOf(db []byte) *Image { return &Image{db: db} }
func (i *Image) Bytes() []byte { return i.db }

// Saved is the image in a file that Save made. Whether it is one, and of this build, is
// Make's to say.
func Saved(file, build string) *Image { return &Image{file: file, build: build} }

// serializer is the part of modernc's connection an image is made and read
// with.
type serializer interface {
	Serialize() ([]byte, error)
	Deserialize(buf []byte) error
	NewBackup(to string) (*sqlite.Backup, error)
	NewRestore(from string) (*sqlite.Backup, error)
}

// onConn runs fn on the database's one connection.
func onConn(ctx context.Context, db *sql.DB, fn func(*stmtConn) error) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("%w: connection: %w", ErrDatabase, err)
	}
	err = conn.Raw(func(dc any) error {
		sc, ok := dc.(*stmtConn)
		if !ok {
			return fmt.Errorf("%w: connection %T", ErrDriver, dc)
		}
		return fn(sc)
	})
	if cerr := conn.Close(); cerr != nil {
		err = errors.Join(err, fmt.Errorf("%w: release the connection: %w", ErrDatabase, cerr))
	}
	return err
}

// raw runs fn on the database's one connection, below the statements it keeps.
func raw(ctx context.Context, db *sql.DB, fn func(serializer) error) error {
	return onConn(ctx, db, func(sc *stmtConn) error {
		if err := sc.settle(ctx); err != nil {
			return err
		}
		s, ok := sc.inner.(serializer)
		if !ok {
			return fmt.Errorf("%w: connection %T can't serialise", ErrDriver, sc.inner)
		}
		return fn(s)
	})
}

// schemaHash is of the modules' whole schema, which an image must have been made
// with.
func (p *Projection) schemaHash() string {
	h := sha256.New()
	for _, m := range p.modules {
		for _, s := range m.Schema {
			_, _ = io.WriteString(h, s+";\n")
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Image is the state as it is, for another to go on from. It isn't to be called inside a
// transaction.
func (p *Projection) Image(ctx context.Context) (*Image, error) {
	db, err := serialise(ctx, p.db)
	if err != nil {
		return nil, err
	}
	return ImageOf(db), nil
}

// Save is Image into a file, which it makes or replaces, with no more of the state in memory
// than a page. It is for the build given alone.
func (p *Projection) Save(ctx context.Context, file, build string) error {
	return raw(ctx, p.db, func(s serializer) error {
		b, err := s.NewBackup(uri(file, "_pragma=synchronous(0)"))
		if err != nil {
			return fmt.Errorf("%w: save: %w", ErrDatabase, err)
		}
		if _, err := b.Step(-1); err != nil {
			return fmt.Errorf("%w: save: %w", ErrDatabase, errors.Join(err, b.Finish()))
		}
		saved, err := b.Commit()
		if err != nil {
			return fmt.Errorf("%w: save: %w", ErrDatabase, err)
		}
		return errors.Join(sign(ctx, saved, build), saved.Close())
	})
}

// sign has a saved database say which build it is for, and be one file, which one that comes
// from a write-ahead log (Make) isn't meant to be.
func sign(ctx context.Context, saved driver.Conn, build string) error {
	c, ok := saved.(driver.ExecerContext)
	if !ok {
		return fmt.Errorf("%w: connection %T", ErrDriver, saved)
	}
	if _, err := c.ExecContext(ctx, `PRAGMA journal_mode = DELETE`, nil); err != nil {
		return fmt.Errorf("%w: save: %w", ErrDatabase, err)
	}
	if _, err := c.ExecContext(ctx, `UPDATE meta SET build = ?`, []driver.NamedValue{{Ordinal: 1, Value: build}}); err != nil {
		return fmt.Errorf("%w: save: %w", ErrDatabase, err)
	}
	return nil
}

// uri is a file's name as SQLite takes it, with a query.
func uri(file, query string) string {
	return "file:" + (&url.URL{Path: file}).EscapedPath() + "?" + query
}

// serialise is the database's bytes.
func serialise(ctx context.Context, db *sql.DB) ([]byte, error) {
	var out []byte
	err := raw(ctx, db, func(s serializer) error {
		var err error
		if out, err = s.Serialize(); err != nil {
			return fmt.Errorf("%w: serialise: %w", ErrDatabase, err)
		}
		return nil
	})
	return out, err
}

// FromImage is New with the state that an image has in place of an empty one. The
// modules must be the image's (ErrImage).
func FromImage(img *Image, modules ...Module) (*Projection, error) {
	if img == nil {
		return nil, fmt.Errorf("%w: it is empty", ErrImage)
	}
	return Make("", img, modules...)
}

// restore opens a database that has what the image has.
func (p *Projection) restore(ctx context.Context, img *Image) (*sql.DB, error) {
	if p.file != "" && img.file == "" { // SQLite takes bytes into memory alone
		written := Saved(p.file+".from", "")
		defer os.Remove(written.file) //nolint:errcheck // its directory goes too
		if err := os.WriteFile(written.file, img.db, 0o600); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrImage, err)
		}
		img = written
	}
	db := p.connect()
	err := raw(ctx, db, func(s serializer) error {
		if img.file != "" {
			return copyIn(s, img.file)
		}
		if err := s.Deserialize(img.db); err != nil {
			return fmt.Errorf("%w: deserialise: %w", ErrImage, err)
		}
		return nil
	})
	if err == nil && img.file != "" {
		err = madeBy(ctx, db, img.build)
	}
	if err == nil {
		if err = readClockTable(ctx, db); err != nil {
			err = fmt.Errorf("%w: %w", ErrImage, err) // SQLite looks at the bytes only now
		}
	}
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// copyIn has a database be a copy of a file's, which is only read: many processes may at once.
func copyIn(s serializer, file string) error {
	b, err := s.NewRestore(uri(file, "mode=ro&immutable=1"))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrImage, err)
	}
	if _, err = b.Step(-1); err != nil {
		_ = b.Finish() // which says the same
		return fmt.Errorf("%w: it can't be read as a whole database: %w", ErrImage, err)
	}
	return b.Finish() //nolint:wrapcheck // there is nothing left to fail
}

// madeBy refuses what another build saved, whose rows may mean something else. That meta has a
// build is what each build relies on of the others.
func madeBy(ctx context.Context, db *sql.DB, build string) error {
	var by string
	if err := db.QueryRowContext(ctx, `SELECT build FROM meta`).Scan(&by); err != nil {
		return fmt.Errorf("%w: no twin made it: %w", ErrImage, err)
	}
	if by != build {
		return fmt.Errorf("%w: it was made by %s, and this is %s: a snapshot is only for the build that made it", ErrImage, by, build)
	}
	return nil
}

// blanks are the images of the empty tables, by the schema's hash: one for each
// set of modules the process has made a projection of, so one in the command.
var blanks = struct { //nolint:gochecknoglobals // immutable images of what the modules' own text says, made once a process
	mu sync.Mutex
	by map[string]*Image
}{by: map[string]*Image{}}

// empty opens a database with every module's schema and no write, for New. The first of a
// process is made table by table, and leaves its image for the ones after: making the
// tables is most of what a small test's projection costs.
func (p *Projection) empty(ctx context.Context) (*sql.DB, error) {
	if p.file != "" {
		return p.open(ctx)
	}
	schema := p.schemaHash()
	db, blank, err := p.firstEmpty(ctx, schema)
	if db != nil || err != nil {
		return db, err
	}
	return p.restore(ctx, blank)
}

// firstEmpty is the image of the empty tables if there is one, or else the
// database made to take it from. One that fails leaves no image.
func (p *Projection) firstEmpty(ctx context.Context, schema string) (*sql.DB, *Image, error) {
	blanks.mu.Lock()
	defer blanks.mu.Unlock()
	if blank := blanks.by[schema]; blank != nil {
		return nil, blank, nil
	}
	db, err := p.open(ctx)
	if err != nil {
		return nil, nil, err
	}
	blank := &Image{}
	if blank.db, err = serialise(ctx, db); err != nil {
		return nil, nil, errors.Join(err, db.Close())
	}
	blanks.by[schema] = blank
	return db, blank, nil
}

// readClockTable makes the read clock (open) outside a transaction, for a
// database that has its tables already.
func readClockTable(ctx context.Context, db *sql.DB) error {
	for _, s := range readClockSchema() {
		if _, err := db.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("%w: read clock: %w", ErrDatabase, err)
		}
	}
	return nil
}
