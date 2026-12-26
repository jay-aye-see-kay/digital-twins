package projection

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// ErrImage means an image isn't one of this projection's: it was made by other
// modules, or isn't what Image returned.
var ErrImage = errors.New("not an image of this projection")

// Image is a projection's database as it stood, to start another from
// (FromImage): SQLite's own serialisation, the bytes a backup to a file would
// hold. It is how a test gets a world that was built once (twin.Config.From)
// without the ticks that built it. An image is never changed, so any number of
// projections can be made from one.
type Image struct {
	db      []byte
	applied int64
	schema  string
	// reuse is whether the databases made from it are used again (Reusing).
	reuse bool
}

// Applied is the sequence number of the last event the image has, 0 for none.
func (i *Image) Applied() int64 { return i.applied }

// serializer is the part of modernc's connection an image is made and read
// with.
type serializer interface {
	Serialize() ([]byte, error)
	Deserialize(buf []byte) error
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

// schemaText is the modules' whole schema, which an image must have been made
// with.
func (p *Projection) schemaText() string {
	var text strings.Builder
	for _, m := range p.modules {
		for _, s := range m.Schema() {
			text.WriteString(s + ";\n")
		}
	}
	return text.String()
}

// Image is the database as it is now: every table, and so the last event
// applied. The read clock is a temporary table, and not in it. Like every
// method, it isn't to be called during a tick.
func (p *Projection) Image(ctx context.Context) (*Image, error) {
	img := &Image{applied: p.applied, schema: p.schemaText()}
	var err error
	if img.db, err = serialise(ctx, p.db); err != nil {
		return nil, err
	}
	return img, nil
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

// FromImage is New with the database an image has in place of an empty one:
// the projection a rebuild from the image's events would give, without the
// ticks. The modules must be the image's (ErrImage). Subscribe it to a log that
// holds exactly the events the image has applied (Image.Applied).
func FromImage(img *Image, modules ...Module) (*Projection, error) {
	p, err := unopened(modules)
	if err != nil {
		return nil, err
	}
	if img == nil || len(img.db) == 0 || img.schema != p.schemaText() {
		return nil, fmt.Errorf("%w: the modules' schema isn't the image's", ErrImage)
	}
	open := p.restore
	if img.reuse {
		open = p.reused
	}
	db, err := open(context.Background(), img)
	if err != nil {
		return nil, err
	}
	p.db, p.reads, p.applied = db, newStmtCache(db, p.slot), img.applied
	return p, nil
}

// restore opens a database that has what the image has.
func (p *Projection) restore(ctx context.Context, img *Image) (*sql.DB, error) {
	db := p.connect()
	err := raw(ctx, db, func(s serializer) error {
		if err := s.Deserialize(img.db); err != nil {
			return fmt.Errorf("%w: deserialise: %w", ErrDatabase, err)
		}
		return nil
	})
	if err == nil {
		err = readClockTable(ctx, db)
	}
	if err == nil {
		var applied int64
		if qerr := db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'applied_seq'`).Scan(&applied); qerr != nil {
			err = fmt.Errorf("%w: applied sequence: %w", ErrImage, qerr)
		} else if applied != img.applied {
			err = fmt.Errorf("%w: it holds event %d, and says %d", ErrImage, applied, img.applied)
		}
	}
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// blanks are the images of the empty tables, by the schema's text: one for each
// set of modules the process has made a projection of, so one in the command.
var blanks = struct { //nolint:gochecknoglobals // immutable images of what the modules' own text says, made once a process
	mu sync.Mutex
	by map[string]*Image
}{by: map[string]*Image{}}

// empty opens a database with every module's schema and no event, for New and
// for a rebuild. The first of a process is made table by table, and leaves its
// image for the ones after: making the tables is most of what a small test's
// projection, or a short rebuild, costs.
func (p *Projection) empty(ctx context.Context) (*sql.DB, error) {
	schema := p.schemaText()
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
	blank := &Image{schema: schema}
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
