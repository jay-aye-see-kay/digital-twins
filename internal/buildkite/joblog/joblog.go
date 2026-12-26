// Package joblog writes a job's log in the forms that Buildkite's REST API has, as it
// reads it: a log can be 1 GiB, so none of them holds it in memory. The rules, and how
// sure each is, are in docs/buildkite.md, "A job's log".
package joblog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/opencontainers/go-digest"
)

// ErrLog means that a log couldn't be read or written to its end.
var ErrLog = errors.New("a job's log")

// Part is a piece of a log, and when it was told.
type Part struct {
	Digest digest.Digest
	Size   int64
	At     time.Time
}

// Size is how many bytes parts have together.
func Size(parts []Part) int64 {
	var n int64
	for _, p := range parts {
		n += p.Size
	}
	return n
}

// Store is where the parts are: a blob.Store.
type Store interface {
	Open(d digest.Digest) (*os.File, error)
}

// Reader reads the parts of a log as one. It opens each as it comes to it, and has one
// open at a time.
type Reader struct {
	store Store
	parts []Part
	skip  int64 // of what is ahead
	open  *os.File
}

// NewReader reads parts from a store, from an offset on. Close it.
func NewReader(store Store, parts []Part, offset int64) *Reader {
	return &Reader{store: store, parts: parts, skip: offset}
}

// Read implements io.Reader.
func (r *Reader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if r.open == nil {
			for len(r.parts) > 0 && r.skip >= r.parts[0].Size {
				r.skip, r.parts = r.skip-r.parts[0].Size, r.parts[1:]
			}
			if len(r.parts) == 0 {
				return 0, io.EOF
			}
			f, err := r.store.Open(r.parts[0].Digest)
			if err != nil {
				return 0, fmt.Errorf("%w: %w", ErrLog, err)
			}
			r.open, r.parts = f, r.parts[1:]
			if _, err := f.Seek(r.skip, io.SeekStart); err != nil {
				return 0, fmt.Errorf("%w: %w", ErrLog, err)
			}
			r.skip = 0
		}
		n, err := r.open.Read(p)
		if errors.Is(err, io.EOF) {
			err = r.Close()
		}
		if n > 0 || err != nil {
			return n, err
		}
	}
}

// Close closes what is open.
func (r *Reader) Close() error {
	if r.open == nil {
		return nil
	}
	f := r.open
	r.open = nil
	if err := f.Close(); err != nil {
		return fmt.Errorf("%w: %w", ErrLog, err)
	}
	return nil
}

// WriteJSON writes the log as the API's JSON has it: its address, its content, its size
// in bytes and when each of its headers was written. log is all of the parts.
func WriteJSON(w io.Writer, url string, parts []Part, log io.Reader) error {
	address, err := json.Marshal(url)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLog, err)
	}
	out := bufio.NewWriterSize(w, bufferSize)
	headers := headerTimes{parts: parts, times: []int64{}}
	_, _ = fmt.Fprintf(out, `{"url":%s,"content":"`, address) // a bufio.Writer keeps its error
	if err := lines(log, headers.line, textWriter{out, writeJSONText}); err != nil {
		return err
	}
	times, err := json.Marshal(headers.times)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLog, err)
	}
	_, _ = fmt.Fprintf(out, `","size":%d,"header_times":%s}`, Size(parts), times)
	return flush(out)
}

const bufferSize = 64 << 10

func flush(w *bufio.Writer) error {
	if err := w.Flush(); err != nil {
		return fmt.Errorf("%w: %w", ErrLog, err)
	}
	return nil
}

// lines reads a log in pieces of a line or, of a long one, of the buffer's size. begin
// sees the first piece of each line, and its offset.
func lines(log io.Reader, begin func(line []byte, offset int64), out textWriter) error {
	in := bufio.NewReaderSize(log, bufferSize)
	var (
		offset int64
		within bool
		rest   []byte // of a character that the last piece cut
	)
	for {
		piece, err := in.ReadSlice('\n')
		if !within && len(piece) > 0 && begin != nil {
			begin(piece, offset)
		}
		offset += int64(len(piece))
		within = errors.Is(err, bufio.ErrBufferFull)
		if len(rest) > 0 {
			piece = append(rest, piece...)
		}
		cut := 0
		if within {
			cut = cutCharacter(piece)
		}
		out.write(piece[:len(piece)-cut])
		if _, err := out.out.Write(nil); err != nil { // the error that it keeps: whoever reads has gone
			return fmt.Errorf("%w: %w", ErrLog, err)
		}
		rest = append([]byte(nil), piece[len(piece)-cut:]...)
		switch {
		case errors.Is(err, io.EOF):
			return nil
		case err != nil && !within:
			return fmt.Errorf("%w: %w", ErrLog, err)
		}
	}
}

// cutCharacter is how many bytes at the end of a piece begin a character that isn't all
// there.
func cutCharacter(piece []byte) int {
	for n := 1; n < utf8.UTFMax && n <= len(piece); n++ {
		if b := piece[len(piece)-n]; utf8.RuneStart(b) {
			if !utf8.FullRune(piece[len(piece)-n:]) {
				return n
			}
			return 0
		}
	}
	return 0
}

// textWriter writes a text, of which a character that isn't UTF-8 is the one that stands
// for that (believed).
type textWriter struct {
	out *bufio.Writer
	// text writes what is UTF-8, as the form has it.
	text func(out *bufio.Writer, piece []byte)
}

func (t textWriter) write(piece []byte) {
	if utf8.Valid(piece) {
		t.text(t.out, piece)
		return
	}
	t.text(t.out, []byte(string([]rune(string(piece)))))
}

const hexDigits = "0123456789abcdef"

// writeJSONText writes a piece of a JSON text.
func writeJSONText(out *bufio.Writer, piece []byte) {
	plain := 0
	for i, b := range piece {
		if b >= 0x20 && b != '"' && b != '\\' {
			continue
		}
		_, _ = out.Write(piece[plain:i])
		plain = i + 1
		switch b {
		case '"', '\\':
			_ = out.WriteByte('\\')
			_ = out.WriteByte(b)
		case '\n':
			_, _ = out.WriteString(`\n`)
		case '\r':
			_, _ = out.WriteString(`\r`)
		case '\t':
			_, _ = out.WriteString(`\t`)
		default:
			_, _ = out.WriteString(`\u00`)
			_ = out.WriteByte(hexDigits[b>>4])
			_ = out.WriteByte(hexDigits[b&15])
		}
	}
	_, _ = out.Write(piece[plain:])
}

// headerTimes finds when each header of a log was written.
type headerTimes struct {
	parts []Part
	// before is the size of the parts before the first of parts.
	before int64
	times  []int64 // in nanoseconds
}

// The agent's timestamp, "an ANSI application program command that holds the Unix time in
// milliseconds": ESC _bk;t=<unix-ms> BEL.
const (
	stampStart = "\x1b_bk;t="
	stampEnd   = "\a"
)

// line looks at the beginning of a line, which is a header if it has one of the marks
// that start a group, after any timestamps. One that opens the group before it isn't one
// (believed). Its time is that of the last timestamp before the mark, or else when the
// log's part was told, as that is when the twin knows it was there by.
func (h *headerTimes) line(line []byte, offset int64) {
	at := int64(-1)
	for {
		rest, ok := bytes.CutPrefix(line, []byte(stampStart))
		if !ok {
			break
		}
		digits, after, ok := bytes.Cut(rest, []byte(stampEnd))
		if !ok {
			break
		}
		if ms, err := strconv.ParseInt(string(digits), 10, 64); err == nil && ms >= 0 && ms < 1<<43 {
			at = ms * int64(time.Millisecond)
		}
		line = after
	}
	if !header(line) {
		return
	}
	if at < 0 {
		for len(h.parts) > 1 && offset >= h.before+h.parts[0].Size {
			h.before, h.parts = h.before+h.parts[0].Size, h.parts[1:]
		}
		at = h.parts[0].At.UnixNano()
	}
	h.times = append(h.times, at)
}

func header(line []byte) bool {
	for _, mark := range []string{"--- ", "+++ ", "~~~ "} {
		if bytes.HasPrefix(line, []byte(mark)) {
			return true
		}
	}
	return false
}

// Control names the first thing in a log that a terminal does something for, beside
// ending a line and a tab, or is empty. What Buildkite's renderer makes of them no page
// says.
func Control(log io.Reader) (string, error) {
	in := bufio.NewReaderSize(log, bufferSize)
	returned := false // the last was a carriage return
	for {
		piece, err := in.Peek(1)
		if len(piece) == 0 {
			if errors.Is(err, io.EOF) {
				if returned {
					return overwrites, nil
				}
				return "", nil
			}
			return "", fmt.Errorf("%w: %w", ErrLog, err)
		}
		piece, _ = in.Peek(in.Buffered())
		for _, b := range piece {
			switch {
			case returned && b != '\r' && b != '\n':
				return overwrites, nil
			case b == 0x1b:
				return "an escape code, such as a colour's or the agent's timestamps", nil
			case b < 0x20 && b != '\n' && b != '\r' && b != '\t', b == 0x7f:
				return fmt.Sprintf("the control character %#02x", b), nil
			}
			returned = b == '\r'
		}
		_, _ = in.Discard(len(piece)) // what is there
	}
}

const overwrites = "a carriage return that writes over its line"

// WriteHTML writes a log that has no Control as HTML.
func WriteHTML(w io.Writer, log io.Reader) error {
	out := bufio.NewWriterSize(w, bufferSize)
	if err := lines(log, nil, textWriter{out, writeHTMLText}); err != nil {
		return err
	}
	return flush(out)
}

func writeHTMLText(out *bufio.Writer, piece []byte) {
	plain := 0
	for i, b := range piece {
		escaped := ""
		switch b {
		case '&':
			escaped = "&amp;"
		case '<':
			escaped = "&lt;"
		case '>':
			escaped = "&gt;"
		case '"':
			escaped = "&#34;"
		case '\'':
			escaped = "&#39;"
		case '\r': // of a line's end
		default:
			continue
		}
		_, _ = out.Write(piece[plain:i])
		_, _ = out.WriteString(escaped)
		plain = i + 1
	}
	_, _ = out.Write(piece[plain:])
}
