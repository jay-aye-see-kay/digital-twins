package joblog_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"unicode/utf8"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func at(second int) time.Time { return time.Unix(int64(second), 0) }

// written puts a log in a store in parts, told a second apart.
func written(tb testing.TB, parts ...string) (*blob.Store, []joblog.Part) {
	tb.Helper()
	store, err := blob.New(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = store.Close() })
	out := make([]joblog.Part, len(parts))
	for i, p := range parts {
		out[i] = joblog.Part{Digest: digest.FromString(p), Size: int64(len(p)), At: at(i + 1)}
		if err := store.Put(out[i].Digest, out[i].Size, strings.NewReader(p)); err != nil {
			tb.Fatal(err)
		}
	}
	return store, out
}

type body struct {
	URL     string  `json:"url"`
	Content string  `json:"content"`
	Size    int64   `json:"size"`
	Times   []int64 `json:"header_times"`
}

func decoded(t *testing.T, store *blob.Store, parts []joblog.Part) body {
	t.Helper()
	var out bytes.Buffer
	if err := joblog.WriteJSON(&out, `http://x/"&`, parts, joblog.NewReader(store, parts, 0)); err != nil {
		t.Fatal(err)
	}
	var got body
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.URL != `http://x/"&` {
		t.Fatalf("%v in %.200s", err, out.Bytes())
	}
	return got
}

func TestHeaderTimes(t *testing.T) {
	t.Parallel()
	const stamp = "\x1b_bk;t=%d\x07"
	for name, c := range map[string]struct {
		parts []string
		want  []int64 // in milliseconds
	}{
		"none":                         {nil, nil},
		"each mark":                    {[]string{"--- a\n+++ b\n~~~ c\n"}, []int64{1000, 1000, 1000}},
		"not at the start, nor marks":  {[]string{" --- a\n---a\n----\n--\n---\n^^^ +++\n^^^ +++ b\nx --- y\n"}, nil},
		"the agent's own times":        {[]string{fmt.Sprintf(stamp+"--- a\n"+stamp+"b\n"+stamp+stamp+"--- c\n", 5, 6, 7, 8)}, []int64{5, 8}},
		"a time that isn't one":        {[]string{"\x1b_bk;t=x\x07--- a\n\x1b_bk;t=--- b\n\x1b_bk;t=99999999999999999999\x07--- c"}, []int64{1000, 1000}},
		"a colour before it":           {[]string{"\x1b[31m--- a\n"}, nil},
		"by the part it begins in":     {[]string{"--- a\n", "", "x\n--- b\n-", "-- c\n--- d"}, []int64{1000, 3000, 3000, 4000}},
		"in the middle of a long line": {[]string{strings.Repeat("x", 200_000) + "--- a\n--- b"}, []int64{1000}},
	} {
		store, parts := written(t, c.parts...)
		got := decoded(t, store, parts)
		want := make([]int64, len(c.want))
		for i, ms := range c.want {
			want[i] = ms * int64(time.Millisecond)
		}
		if !slices.Equal(got.Times, want) || got.Content != strings.Join(c.parts, "") {
			t.Errorf("%s: %v, want %v", name, got.Times, want)
		}
	}
}

// TestAnyLog: random bytes, cut anywhere, are the text that Go's own encoder has of them,
// as JSON and as HTML, and themselves from any offset.
func TestAnyLog(t *testing.T) {
	t.Parallel()
	r := rng.New(316)
	alphabet := []string{"é", "🚀", "\xff", "\xe2\x82", "\xf0\x9f", "\n", "\r\n", "\"", "\\", "<", "&", "'", ">", "\x00", "\x1b", "\x7f", "\u2028", "a", strings.Repeat("b", 30_000), "--- "}
	for range 150 {
		parts := make([]string, r.IntN(6))
		for i := range parts {
			for range r.IntN(12) {
				parts[i] += alphabet[r.IntN(len(alphabet))]
			}
			if n := len(parts[i]); n > 0 && r.IntN(2) == 0 {
				parts[i] = parts[i][:r.IntN(n)]
			}
		}
		whole := strings.Join(parts, "")
		store, list := written(t, parts...)
		if got := decoded(t, store, list); got.Content != string([]rune(whole)) || got.Size != int64(len(whole)) || !utf8.ValidString(got.Content) {
			t.Fatalf("%q as JSON is %q, of %d", whole, got.Content, got.Size)
		}
		offset := int64(r.IntN(len(whole) + 1))
		if err := iotest.TestReader(joblog.NewReader(store, list, offset), []byte(whole[offset:])); err != nil && len(whole) < 5000 {
			t.Fatalf("from %d: %v", offset, err)
		}
		var page bytes.Buffer
		if err := joblog.WriteHTML(&page, joblog.NewReader(store, list, 0)); err != nil {
			t.Fatal(err)
		}
		if want := html.EscapeString(strings.ReplaceAll(string([]rune(whole)), "\r", "")); page.String() != want {
			t.Fatalf("as HTML %q, want %q", page.String(), want)
		}
	}
}

func TestControl(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 64<<10-1)
	for log, want := range map[string]string{
		"":                "",
		"a\tb\r\nc\r\r\n": "",
		long + "\r\n":     "", // cut between the two
		"50%\r100%\n":     "carriage return",
		"50%\r":           "carriage return",
		long + "\rx":      "carriage return",
		"\x1b[31mred":     "escape code",
		"a\bb":            "0x08",
		"\x7f":            "0x7f",
	} {
		got, err := joblog.Control(iotest.HalfReader(strings.NewReader(log)))
		if err != nil || !strings.Contains(got, want) || (got == "") != (want == "") {
			t.Errorf("%.20q: %q, %v", log, got, err)
		}
	}
}

// TestCutOff: a log whose bytes aren't there, or that can't be written, is an error and
// not a shorter log.
func TestCutOff(t *testing.T) {
	t.Parallel()
	store, parts := written(t, "a", "b")
	parts = append(parts, joblog.Part{Digest: digest.FromString("c"), Size: 1})
	if err := joblog.WriteJSON(io.Discard, "", parts, joblog.NewReader(store, parts, 0)); !errors.Is(err, joblog.ErrLog) || !errors.Is(err, blob.ErrMissing) {
		t.Errorf("a part that isn't there: %v", err)
	}
	if _, err := joblog.Control(joblog.NewReader(store, parts, 0)); !errors.Is(err, blob.ErrMissing) {
		t.Errorf("looked through: %v", err)
	}
	full := iotest.ErrTimeout
	if err := joblog.WriteHTML(writer{full}, joblog.NewReader(store, parts[:2], 0)); !errors.Is(err, full) {
		t.Errorf("a client that has gone: %v", err)
	}
}

// TestAReaderThatLeaves: a log that nobody takes isn't read to its end.
func TestAReaderThatLeaves(t *testing.T) {
	t.Parallel()
	gone := writer{iotest.ErrTimeout}
	for name, write := range map[string]func(log io.Reader) error{
		"JSON": func(log io.Reader) error { return joblog.WriteJSON(gone, "", nil, log) },
		"HTML": func(log io.Reader) error { return joblog.WriteHTML(gone, log) },
	} {
		log := strings.NewReader(strings.Repeat("a line of a log\n", 1<<20))
		if err := write(log); !errors.Is(err, gone.err) || log.Len() < 15<<20 {
			t.Errorf("%s: %v, with %d bytes not read", name, err, log.Len())
		}
	}
}

type writer struct{ err error }

func (w writer) Write([]byte) (int, error) { return 0, w.err }

// BenchmarkWriteJSON is of a log of 100 MB, a third of its lines headers.
func BenchmarkWriteJSON(b *testing.B) {
	line := "\x1b_bk;t=1796774400000\x07--- a \x1b[31mline\x1b[0m of a \"log\" that says little\r\n"
	log := strings.Repeat(line+strings.Repeat("and more of it, é\r\n", 2), 100_000_000/(len(line)+40))
	store, parts := written(b, log)
	b.SetBytes(int64(len(log)))
	b.ReportAllocs()
	for b.Loop() {
		if err := joblog.WriteJSON(io.Discard, "", parts, joblog.NewReader(store, parts, 0)); err != nil {
			b.Fatal(err)
		}
	}
}
