package eventlog_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const (
	pastNote  = `{"seq":1,"at":"2026-01-02T03:04:05Z","actor":"alice","type":"note","payload":{"text":"a"}}` + "\n"
	stoodLine = `{"seq":0,"at":"2026-01-02T05:00:00Z","actor":"twin","type":"clock_stood","payload":{}}` + "\n"
	laterNote = `{"seq":2,"at":"2026-01-02T06:00:00Z","actor":"alice","type":"note","payload":{"text":"b"}}` + "\n"
)

func loadedAt(t *testing.T, seed, at string) (*eventlog.Log, error) {
	t.Helper()
	now, err := time.Parse(time.RFC3339, at)
	if err != nil {
		t.Fatal(err)
	}
	clk, err := clock.NewManual(now)
	if err != nil {
		t.Fatal(err)
	}
	return eventlog.Load(strings.NewReader(seed), clk, noteFactory) //nolint:wrapcheck // the error is what is tested
}

// TestWhereTheClockStood: the line is between what happened and what is still to come, and
// left out where the last line has its time. A load passes over the one of the file, wherever
// its own clock is, and a save says anew where that is.
func TestWhereTheClockStood(t *testing.T) {
	t.Parallel()
	const all = pastNote + stoodLine + laterNote
	for _, c := range []struct{ seed, at, saved string }{
		{pastNote, "2026-01-02T03:04:05Z", pastNote},
		{pastNote, "2026-01-02T05:00:00Z", pastNote + stoodLine},
		{pastNote + laterNote, "2026-01-02T05:00:00Z", all},
		{all, "2026-01-02T05:00:00Z", all},
		{all, "2026-01-02T06:00:00Z", pastNote + laterNote},
		{all, "2026-01-02T03:04:05Z", pastNote + strings.Replace(stoodLine, "05:00:00", "03:04:05", 1) + laterNote},
		{pastNote + stoodLine, "2026-01-02T03:04:05Z", pastNote},
		{strings.TrimSuffix(pastNote+stoodLine, "\n"), "2026-01-02T05:00:00Z", pastNote + stoodLine},
		{"", "2026-01-02T05:00:00Z", stoodLine},
	} {
		l, err := loadedAt(t, c.seed, c.at)
		if err != nil {
			t.Errorf("at %s: %v of\n%s", c.at, err, c.seed)
			continue
		}
		var saved, bare bytes.Buffer
		if err := errors.Join(l.SaveWithClock(&saved), l.Save(&bare)); err != nil || saved.String() != c.saved {
			t.Errorf("at %s of\n%ssaved (%v)\n%swant\n%s", c.at, c.seed, err, saved.String(), c.saved)
		}
		if strings.Contains(bare.String(), "clock_stood") {
			t.Errorf("Save has it:\n%s", bare.String())
		}
	}
}

// TestTheClocksLineIsNoEvent: one in another place or form is refused by its line, and nobody
// appends it.
func TestTheClocksLineIsNoEvent(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		seed, line string
		want       error
	}{
		"twice":                {pastNote + stoodLine + stoodLine, "line 3", eventlog.ErrInvalid},
		"before what happened": {stoodLine + pastNote, "line 2", eventlog.ErrTimestamp},
		"after what is later":  {pastNote + laterNote + stoodLine, "line 3", eventlog.ErrTimestamp},
		"with a number":        {pastNote + strings.Replace(stoodLine, `"seq":0`, `"seq":2`, 1), "line 2", eventlog.ErrInvalid},
		"by somebody":          {pastNote + strings.Replace(stoodLine, "twin", "alice", 1), "line 2", eventlog.ErrInvalid},
		"that says more":       {pastNote + strings.Replace(stoodLine, "{}", `{"text":"a"}`, 1), "line 2", eventlog.ErrDecode},
		"that may be dropped":  {pastNote + strings.Replace(stoodLine, `"actor"`, `"may_drop":true,"actor"`, 1), "line 2", eventlog.ErrInvalid},
	} {
		if _, err := loadedAt(t, c.seed, "2026-01-02T05:00:00Z"); !errors.Is(err, c.want) || !strings.HasPrefix(err.Error(), c.line+":") {
			t.Errorf("%s: %v, want %v on %s", name, err, c.want, c.line)
		}
	}
	l, err := loadedAt(t, pastNote, "2026-01-02T05:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.DecodeDraft([]byte(stoodLine)); !errors.Is(err, eventlog.ErrDecode) || !strings.Contains(err.Error(), "leave the line out") {
		t.Errorf("appended: %v", err)
	}
}
