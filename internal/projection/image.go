package projection

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

// ErrImage means an image isn't one of this projection's: it was made by other
// modules, or isn't what Image returned.
var ErrImage = errors.New("not an image of this projection")

// Image is a whole state as it stood, to start another from (FromImage): the bytes of a
// SQLite database, whose meta table says of which modules it is, what the last write was,
// and where the clock stood. An image is never changed, so any number of projections can
// be made from one.
type Image struct {
	db []byte
	// reuse is whether the databases made from it are used again (Reusing).
	reuse bool
}

// ImageOf is the image that has these bytes, and Bytes gives them. Whether they are one is
// FromImage's to say.
func ImageOf(db []byte) *Image { return &Image{db: db} }
func (i *Image) Bytes() []byte { return i.db }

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

// Image is the state as it is, for one that goes on from now, the clock's time. It isn't to
// be called during a write.
func (p *Projection) Image(ctx context.Context, now time.Time) (*Image, error) {
	if _, err := p.db.ExecContext(ctx, `UPDATE meta SET last_at = ?`, FormatTime(now)); err != nil {
		return nil, fmt.Errorf("%w: where the clock stands: %w", ErrDatabase, err)
	}
	p.last = now
	db, err := serialise(ctx, p.db)
	if err != nil {
		return nil, err
	}
	return ImageOf(db), nil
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
	p, err := unopened(modules)
	if err != nil {
		return nil, err
	}
	if img == nil || len(img.db) == 0 {
		return nil, fmt.Errorf("%w: it is empty", ErrImage)
	}
	open := p.restore
	if img.reuse {
		open = p.reused
	}
	db, err := open(context.Background(), img)
	if err != nil {
		return nil, err
	}
	return p.opened(db)
}

// restore opens a database that has what the image has.
func (p *Projection) restore(ctx context.Context, img *Image) (*sql.DB, error) {
	db := p.connect()
	err := raw(ctx, db, func(s serializer) error {
		if err := s.Deserialize(img.db); err != nil {
			return fmt.Errorf("%w: deserialise: %w", ErrImage, err)
		}
		return nil
	})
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
