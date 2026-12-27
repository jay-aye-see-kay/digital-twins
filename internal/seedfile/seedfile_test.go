package seedfile_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/seedfile"
)

const (
	base  = `{"seq":1,"at":"2026-01-01T00:00:00Z","type":"a"}` + "\n" + `{"seq":2,"at":"2026-01-01T00:00:01Z","type":"b"}` + "\n"
	whole = base + `{"seq":3,"at":"2026-01-02T00:00:00Z","type":"c"}` + "\n" + `{"seq":4,"at":"2026-01-02T00:00:01Z","type":"d"}` + "\n"
	delta = `{"extends":"../base.jsonl"}` + "\n" + `{"at":"2026-01-02T00:00:00Z","type":"c"}` + "\n" + `{"at":"2026-01-02T00:00:01Z","type":"d"}` + "\n"
)

func opens(seed string) func(string) ([]byte, error) {
	return func(string) ([]byte, error) { return []byte(seed), nil }
}

// A delta is the whole seed without its base's lines and without a "seq",
// and Join gives the whole seed back, byte for byte.
func TestDeltaAndJoinAreInverses(t *testing.T) {
	t.Parallel()

	got, err := seedfile.Delta("../base.jsonl", 0, []byte(base), []byte(whole))
	if err != nil || string(got) != delta {
		t.Fatalf("delta = %q, %v; want %q", got, err, delta)
	}
	joined, err := seedfile.Join("story.jsonl", got, opens(base))
	if err != nil || string(joined) != whole {
		t.Errorf("joined = %q, %v; want the whole seed", joined, err)
	}
	// A flat seed is itself, and nothing is opened.
	flat, err := seedfile.Join("base.jsonl", []byte(base), func(string) ([]byte, error) {
		t.Error("a flat seed opened a base")
		return nil, nil
	})
	if err != nil || string(flat) != base {
		t.Errorf("a flat seed joined to %q, %v", flat, err)
	}
	if empty, err := seedfile.Join("empty.jsonl", nil, opens(base)); err != nil || len(empty) != 0 {
		t.Errorf("an empty seed joined to %q, %v", empty, err)
	}
}

// The point of a delta: its base can grow without the delta changing, and its
// events are numbered on from wherever the base now ends. Blank lines hold no
// event, and a base with no final newline gets one.
func TestJoinNumbersOnFromTheBaseAsItIsNow(t *testing.T) {
	t.Parallel()

	// Where a saved log's clock stood is no event, and what is put behind it goes on from the log.
	stood := base + `{"seq":0,"at":"2026-01-03T00:00:00Z","actor":"twin","type":"clock_stood","payload":{}}` + "\n"
	if got, err := seedfile.Join("story.jsonl", []byte(delta), opens(stood)); err != nil || string(got) != whole {
		t.Errorf("joined to a saved log = %q, %v; want %q", got, err, whole)
	}

	longer := base + "\n" + `{"seq":3,"at":"2026-01-01T00:00:02Z","type":"x"}`
	got, err := seedfile.Join("story.jsonl", []byte(delta), opens(longer))
	want := longer + "\n" + `{"seq":4,"at":"2026-01-02T00:00:00Z","type":"c"}` + "\n" + `{"seq":5,"at":"2026-01-02T00:00:01Z","type":"d"}` + "\n"
	if err != nil || string(got) != want {
		t.Errorf("joined = %q, %v; want %q", got, err, want)
	}
	// A line with a "seq" of its own, and one that is no object, are left
	// for the log to refuse by line.
	odd := `{"extends":"b"}` + "\n" + `{"seq":9,"type":"c"}` + "\n" + "nope\n"
	if got, err := seedfile.Join("odd.jsonl", []byte(odd), opens(base)); err != nil || string(got) != base+`{"seq":9,"type":"c"}`+"\nnope\n" {
		t.Errorf("joined = %q, %v", got, err)
	}
}

// "after" pins the number of events before a delta whose events hold IDs made
// from it: a base of another length is refused, by name.
func TestJoinRefusesAStaleDelta(t *testing.T) {
	t.Parallel()

	bound, err := seedfile.Delta("../base.jsonl", 2, []byte(base), []byte(whole))
	if err != nil || !strings.HasPrefix(string(bound), `{"extends":"../base.jsonl","after":2}`+"\n") {
		t.Fatalf("bound delta = %q, %v", bound, err)
	}
	if got, err := seedfile.Join("story.jsonl", bound, opens(base)); err != nil || string(got) != whole {
		t.Errorf("on the base it was written after: %q, %v", got, err)
	}
	longer := base + `{"seq":3,"at":"2026-01-01T00:00:02Z","type":"x"}` + "\n"
	_, err = seedfile.Join("stories/nested.jsonl", bound, opens(longer))
	if !errors.Is(err, seedfile.ErrStale) {
		t.Fatalf("on a longer base: %v, want ErrStale", err)
	}
	for _, want := range []string{"stories/nested.jsonl", "../base.jsonl", "after the 2 events", "has 3 now"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q doesn't say %q", err, want)
		}
	}
}

func TestJoinFailsByName(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{`{"extends":""}`, `{"extends":"b","after":-1}`, `{"extends":"b","hash":"x"}`, `{"extends":7}`} {
		if _, err := seedfile.Join("story.jsonl", []byte(bad+"\n"), opens(base)); !errors.Is(err, seedfile.ErrHeader) || !strings.Contains(err.Error(), "story.jsonl") {
			t.Errorf("%s: %v, want ErrHeader naming the file", bad, err)
		}
	}
	_, err := seedfile.Join("story.jsonl", []byte(delta), func(string) ([]byte, error) { return nil, fs.ErrNotExist })
	if !errors.Is(err, seedfile.ErrBase) || !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "story.jsonl extends ../base.jsonl") {
		t.Errorf("a missing base: %v", err)
	}
	// One level: a base is a flat seed.
	if _, err := seedfile.Join("story.jsonl", []byte(delta), opens(delta)); !errors.Is(err, seedfile.ErrBase) {
		t.Errorf("a base that is a delta: %v, want ErrBase", err)
	}
}

func TestDeltaRefusesWhatIsNoDelta(t *testing.T) {
	t.Parallel()

	reordered := `{"seq":1,"at":"2026-01-01T00:00:01Z","type":"b"}` + "\n" + whole
	if _, err := seedfile.Delta("b", 0, []byte(base), []byte(reordered)); !errors.Is(err, seedfile.ErrNotDelta) {
		t.Errorf("a seed that doesn't begin with its base: %v, want ErrNotDelta", err)
	}
	unnumbered := base + `{"at":"2026-01-02T00:00:00Z","type":"c"}` + "\n"
	if _, err := seedfile.Delta("b", 0, []byte(base), []byte(unnumbered)); !errors.Is(err, seedfile.ErrNotDelta) {
		t.Errorf("a line with no seq: %v, want ErrNotDelta", err)
	}
}

// Read finds the base beside the delta, by the header's relative path.
func TestReadFindsTheBaseBesideTheDelta(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "stories"), 0o750); err != nil {
		t.Fatal(err)
	}
	story := filepath.Join(dir, "stories", "story.jsonl")
	if err := os.WriteFile(story, []byte(delta), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := seedfile.Read(story); !errors.Is(err, seedfile.ErrBase) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("with no base: %v, want ErrBase and not exist", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "base.jsonl"), []byte(base), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := seedfile.Read(story); err != nil || string(got) != whole {
		t.Errorf("read = %q, %v; want the whole seed", got, err)
	}
	if got, err := seedfile.Read(filepath.Join(dir, "base.jsonl")); err != nil || string(got) != base {
		t.Errorf("a flat file read as %q, %v", got, err)
	}
	if _, err := seedfile.Read(filepath.Join(dir, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
}
