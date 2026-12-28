package joblog_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func start() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

const (
	first  = "2026-01-02T03:04:05.0000000Z "
	second = "2026-01-02T03:05:05.0000000Z "
)

// shelf is a store for logs, by their text.
type shelf struct {
	t     *testing.T
	store *blob.Store
}

func newShelf(t *testing.T) shelf {
	t.Helper()
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	return shelf{t, store}
}

func (s shelf) log(text string) *prproj.LogBlob {
	s.t.Helper()
	r := blob.NewRef([]byte(text))
	if err := s.store.Put(r.Digest, r.Size, strings.NewReader(text)); err != nil {
		s.t.Fatal(err)
	}
	return &prproj.LogBlob{Digest: r.Digest, Size: r.Size}
}

// ran is a job that passed, with a step a minute for each text.
func (s shelf) ran(id int64, name string, texts ...string) prproj.JobLog {
	at := start()
	j := prproj.JobLog{JobID: id, Name: name, Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess, Ran: true, StartedAt: &at, RanFor: start(), Kept: joblog.Retention}
	for i, text := range texts {
		began := start().Add(time.Duration(i) * time.Minute)
		j.Steps = append(j.Steps, prproj.StepLog{
			Name: "step " + text[:min(1, len(text))], Number: i + 1, Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess, StartedAt: &began,
			Log: s.log(text),
		})
	}
	return j
}

// TestLines: every line has the runner's time in front, its own if the runner's bytes
// were told; and one step's lines never run into the next's.
func TestLines(t *testing.T) {
	t.Parallel()
	const own, mark = "2025-12-31T23:59:59.1234567Z ", "\ufeff"
	long := strings.Repeat("x", 200_000)
	for name, c := range map[string]struct {
		steps []string
		want  string
	}{
		"plain":                 {[]string{"a\n\nb\n"}, first + "a\n" + first + "\n" + first + "b\n"},
		"no last end":           {[]string{"a"}, first + "a\n"},
		"two steps":             {[]string{"a", "b\r\n"}, first + "a\n" + second + "b\r\n"},
		"nothing":               {[]string{""}, ""},
		"nothing beside":        {[]string{"", "b"}, second + "b\n"},
		"told":                  {[]string{own + "a\n" + own + "##[group]b\n"}, own + "a\n" + own + "##[group]b\n"},
		"told as it ends":       {[]string{own + "a"}, own + "a"},
		"told and joined":       {[]string{own + "a", own + "b"}, own + "a\n" + own + "b"},
		"told, with one mark":   {[]string{mark + own + "a\n", mark + own + "b\n"}, mark + own + "a\n" + own + "b\n"},
		"told beside plain":     {[]string{own + "a\n", "b\n"}, own + "a\n" + second + "b\n"},
		"a program's own times": {[]string{"2026-01-01T00:00:00Z a\n"}, first + "2026-01-01T00:00:00Z a\n"},
		"a line over the held":  {[]string{long + "\nb\n"}, first + long + "\n" + first + "b\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newShelf(t)
			parts, err := joblog.Job(s.ran(1, "build", c.steps...), start())
			if err != nil {
				t.Fatal(err)
			}
			var got strings.Builder
			if err := errors.Join(joblog.Check(s.store, parts), joblog.Write(&got, s.store, parts)); err != nil {
				t.Fatal(err)
			}
			if got.String() != c.want {
				t.Errorf("got  %.300q\nwant %.300q", got.String(), c.want)
			}
		})
	}
}

// TestArchiveNames are a job's files where gh looks for them (its getJobNameForLogFilename and
// logs_test.go, at 0c8853fe): the job's name without / and :, cut to 90
// UTF-16 units, in the middle of a character too.
func TestArchiveNames(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"build":                "build",
		"test (ubuntu, 1.26)":  "test (ubuntu, 1.26)",
		"job foo / with slash": "job foo  with slash",
		"job foo : with colon": "job foo  with colon",
		`x*y? <a|b> "c"\d`:     `x*y? <a|b> "c"\d`,
		" x ":                  "x",
		"thisisnineteenchars_thisisnineteenchars_thisisnineteenchars_thisisnineteenchars_thisisnineteenchars_": "thisisnineteenchars_thisisnineteenchars_thisisnineteenchars_thisisnineteenchars_thisisnine",
		"emoji test " + strings.Repeat("😅", 60):                                                                "emoji test " + strings.Repeat("😅", 39) + "\ufffd",
	} {
		s := newShelf(t)
		j := s.ran(1, name, "a")
		j.Steps[0].Name = "Run actions/checkout@v4"
		files, err := joblog.Archive([]prproj.JobLog{j}, true, start())
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(files) != 2 || files[0].Name != "0_"+want+".txt" || files[1].Name != want+"/1_Run actionscheckout@v4.txt" {
			t.Errorf("%s: %+v", name, files)
		}
	}
}

// TestArchive: a run's archive has each job that ran, whole and by its steps, and the same
// bytes each time; a job told whole has no folder.
func TestArchive(t *testing.T) {
	t.Parallel()
	s := newShelf(t)
	whole := s.ran(3, "lint")
	whole.Whole = s.log("clean\n")
	skipped, never := s.ran(2, "deploy"), s.ran(4, "stopped")
	skipped.Ran, skipped.Conclusion, never.Ran, never.Conclusion = false, prdomain.ConclusionSkipped, false, prdomain.ConclusionCancelled
	build := s.ran(1, "build", "a\n", "", "b\n")
	build.Steps[1].Log, build.Steps[1].Conclusion = nil, prdomain.ConclusionSkipped
	files, err := joblog.Archive([]prproj.JobLog{build, skipped, whole, never}, true, start())
	if err != nil {
		t.Fatal(err)
	}
	var one, two bytes.Buffer
	if err := errors.Join(joblog.WriteArchive(&one, s.store, files), joblog.WriteArchive(&two, s.store, files)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(one.Bytes(), two.Bytes()) {
		t.Error("the same logs have other bytes the second time")
	}
	z, err := zip.NewReader(bytes.NewReader(one.Bytes()), int64(one.Len()))
	if err != nil {
		t.Fatal(err)
	}
	const third = "2026-01-02T03:06:05.0000000Z "
	got := make([]string, 0, len(z.File))
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, f.Name+"="+string(data))
	}
	if want := []string{
		"0_build.txt=" + first + "a\n" + third + "b\n", "build/1_step a.txt=" + first + "a\n", "build/3_step b.txt=" + third + "b\n", "1_lint.txt=" + first + "clean\n",
	}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// TestNoLog: what there is no log of, and why.
func TestNoLog(t *testing.T) {
	t.Parallel()
	s := newShelf(t)
	job := func(change func(*prproj.JobLog)) prproj.JobLog {
		j := s.ran(1, "build", "a", "b")
		change(&j)
		return j
	}
	same := func(*prproj.JobLog) {}
	untold := func(j *prproj.JobLog) { j.Steps[0].Log, j.Steps[1].Log = nil, nil }
	deleted := func(j *prproj.JobLog) { untold(j); j.Deleted = true }
	never := func(j *prproj.JobLog) { untold(j); j.Ran = false }
	later := start().Add(joblog.Retention)
	for name, c := range map[string]struct {
		job       prproj.JobLog
		now       time.Time
		one, step error // of the job's log, and of its second step's
		archive   error
	}{
		"there":           {job(same), later.Add(-time.Second), nil, nil, nil},
		"expired":         {job(same), later, joblog.ErrExpired, joblog.ErrExpired, joblog.ErrExpired},
		"none told":       {job(untold), start(), joblog.ErrUntold, joblog.ErrUntold, joblog.ErrUntold},
		"one step untold": {job(func(j *prproj.JobLog) { j.Steps[1].Log = nil }), start(), joblog.ErrUntold, joblog.ErrUntold, joblog.ErrUntold},
		"told whole":      {job(func(j *prproj.JobLog) { untold(j); j.Whole = s.log("a") }), start(), nil, joblog.ErrUntold, nil},
		"a skipped step": {job(func(j *prproj.JobLog) { j.Steps[1].Log, j.Steps[1].Conclusion = nil, prdomain.ConclusionSkipped }), start(),
			nil, joblog.ErrNone, nil},
		"deleted":   {job(deleted), start(), joblog.ErrNone, joblog.ErrNone, joblog.ErrNone},
		"never ran": {job(never), start(), joblog.ErrNone, joblog.ErrNone, joblog.ErrUntold},
		// There never was a log of the job's, and what there was of the run has gone.
		"never ran, long ago": {job(never), later, joblog.ErrNone, joblog.ErrNone, joblog.ErrExpired},
		"deleted, long ago":   {job(deleted), later, joblog.ErrNone, joblog.ErrNone, joblog.ErrNone},
		"goes on":             {job(func(j *prproj.JobLog) { j.Status = prdomain.CheckInProgress }), start(), joblog.ErrNone, joblog.ErrNone, joblog.ErrNone},
		"a parent":            {job(func(j *prproj.JobLog) { j.Name = "../" }), start(), nil, nil, joblog.ErrUntold},
		"no letters":          {job(func(j *prproj.JobLog) { j.Name = "/" }), start(), nil, nil, joblog.ErrUntold},
	} {
		_, one := joblog.Job(c.job, c.now)
		_, step := joblog.Step(c.job, 2, c.now)
		_, archive := joblog.Archive([]prproj.JobLog{c.job}, c.job.Status == prdomain.CheckCompleted, c.now)
		for what, pair := range map[string][2]error{"job": {one, c.one}, "step": {step, c.step}, "archive": {archive, c.archive}} {
			if !errors.Is(pair[0], pair[1]) || pair[1] == nil && pair[0] != nil {
				t.Errorf("%s: the %s's is %v, want %v", name, what, pair[0], pair[1])
			}
		}
	}
	if _, err := joblog.Step(job(same), 3, start()); !errors.Is(err, joblog.ErrNone) {
		t.Errorf("a step there isn't: %v", err)
	}
	a, b := job(same), job(func(j *prproj.JobLog) { j.Name = "bu/ild" })
	if _, err := joblog.Archive([]prproj.JobLog{a, b}, true, start()); !errors.Is(err, joblog.ErrUntold) {
		t.Errorf("two jobs of one folder: %v", err)
	}
}

// TestLinks: a link is good for its minute and for what it was made for.
func TestLinks(t *testing.T) {
	t.Parallel()
	links := joblog.NewLinks(rng.New(1))
	for _, target := range []joblog.Target{{Job: 7}, {Job: 7, Step: 2}, {Run: 9_000_001, Attempt: 3}} {
		u, err := url.Parse(links.Link(target, start()))
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := links.Good(u.Path, u.Query(), start().Add(59*time.Second)); !ok || got != target {
			t.Errorf("%s leads to %+v, %v", u, got, ok)
		}
		if _, ok := links.Good(u.Path, u.Query(), start().Add(time.Minute)); ok {
			t.Errorf("%s is good after a minute", u)
		}
		if _, ok := joblog.NewLinks(rng.New(2)).Good(u.Path, u.Query(), start()); ok {
			t.Errorf("%s is good in another twin", u)
		}
		// A signature's last character has bits to spare, which would decode the same.
		q := u.Query()
		was := q.Get("urlSignature")
		q.Set("urlSignature", was[:len(was)-2]+string(was[len(was)-2]+1)+"=")
		if _, ok := links.Good(u.Path, q, start()); ok {
			t.Errorf("%s is good with its signature's last character changed", u)
		}
		for param, value := range map[string]string{"urlExpires": "2027-01-01T00:00:00.0000000Z", "urlSignature": "AAAA", "urlSigningMethod": "none"} {
			q := u.Query()
			q.Set(param, value)
			if _, ok := links.Good(u.Path, q, start()); ok {
				t.Errorf("%s is good with another %s", u, param)
			}
		}
		if _, ok := links.Good(strings.Replace(u.Path, "/", "/1", 3), u.Query(), start()); ok {
			t.Errorf("%s is good for another path", u)
		}
	}
	if _, ok := links.Good("/_logs/", url.Values{}, start()); ok {
		t.Error("no signature is good")
	}
}
