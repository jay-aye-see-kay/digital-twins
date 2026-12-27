package typetable

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

type made struct{}

func (made) EventType() eventlog.Type { return "thing_made" }

type things struct{ eventlog.Domain }

func (things) Payloads() []eventlog.Payload { return []eventlog.Payload{made{}} }

func table(t *testing.T, files map[string]string) (Table, error) {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, text := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return parse(fsys)
}

func TestRows(t *testing.T) {
	t.Parallel()
	got, err := table(t, map[string]string{"typetable.txt": "# what they are\n\nthing_made   | safe | gate | no size | rules | family\nthing_hidden | safe | gate | no size | rules | silent: nobody is told: ever\n"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["thing_made"].Silent != "" || got["thing_hidden"].Silent != "nobody is told: ever" {
		t.Errorf("rows = %+v", got)
	}
	if runs := got.Runs(func(r Row) bool { return r.Gate }); len(runs) != 2 || !runs["thing_made"] || !runs["thing_hidden"] || got["thing_made"].Size {
		t.Errorf("the gate's = %v", runs)
	}
	if s := got.Silent(); len(s) != 1 || s["thing_hidden"] != "nobody is told: ever" {
		t.Errorf("Silent = %v", s)
	}
	if s := got.ConstantsSafe(); len(s) != 2 || s[0] != "thing_hidden" || s[1] != "thing_made" {
		t.Errorf("ConstantsSafe = %v", s)
	}
	if err := got.Check([]eventlog.Domain{things{}}); !errors.Is(err, ErrTable) || !strings.Contains(err.Error(), "typetable.txt:4: thing_hidden: no domain has the event type") {
		t.Errorf("a row for no type: %v", err)
	}
	delete(got, "thing_hidden")
	if err := got.Check([]eventlog.Domain{things{}}); err != nil {
		t.Errorf("the domain's own table: %v", err)
	}
}

func TestBadRows(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		files map[string]string
		want  string
	}{
		"a cell missing":      {map[string]string{"typetable.txt": "thing_made | safe\n"}, "typetable.txt:1: thing_made: a row is type | constants | gate | size | rules | webhook"},
		"a cell empty":        {map[string]string{"typetable.txt": "thing_made | | gate | size | rules | family\n"}, "with no cell empty"},
		"not safe":            {map[string]string{"typetable.txt": "thing_made | changes language | gate | size | rules | family\n"}, `constants is "changes language", and can only be safe`},
		"a decision missing":  {map[string]string{"typetable.txt": "thing_made | safe | family\n"}, "typetable.txt:1: thing_made: a row is type | constants | gate"},
		"neither":             {map[string]string{"typetable.txt": "thing_made | safe | gate | yes | rules | family\n"}, `size is "yes": say size, or no size`},
		"an unknown webhook":  {map[string]string{"typetable.txt": "thing_made | safe | gate | no size | rules | push\n"}, `webhook is "push": say family, or silent: and the reason`},
		"silent, not why":     {map[string]string{"typetable.txt": "thing_made | safe | gate | no size | rules | silent:\n"}, "thing_made: silent without a reason"},
		"twice in a file":     {map[string]string{"typetable.txt": "thing_made | safe | gate | no size | rules | family\n\nthing_made | safe | gate | no size | rules | family\n"}, "typetable.txt:3: thing_made: listed twice (first at typetable.txt:1): remove one"},
		"twice, in two files": {map[string]string{"a.txt": "thing_made | safe | gate | no size | rules | family\n", "b.txt": "thing_made | safe | gate | no size | rules | silent: x\n"}, "b.txt:1: thing_made: listed twice (first at a.txt:1)"},
	} {
		if _, err := table(t, tc.files); !errors.Is(err, ErrTable) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

func TestCheckNamesWhatIsMissing(t *testing.T) {
	t.Parallel()
	if err := (Table{}).Check([]eventlog.Domain{things{}}); !errors.Is(err, ErrTable) || !strings.Contains(err.Error(), "event type thing_made has no row: add one to typetable.txt") {
		t.Errorf("a type without a row: %v", err)
	}
	elsewhere, err := table(t, map[string]string{"org.txt": "thing_made | safe | gate | no size | rules | family\n"})
	if err != nil {
		t.Fatal(err)
	}
	if err := elsewhere.Check([]eventlog.Domain{things{}}); !errors.Is(err, ErrTable) || !strings.Contains(err.Error(), "org.txt:1: thing_made: its domain's file is typetable.txt") {
		t.Errorf("a row in another domain's file: %v", err)
	}
}
