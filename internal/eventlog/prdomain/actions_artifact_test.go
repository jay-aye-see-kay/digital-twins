package prdomain_test

import (
	"archive/zip"
	"bytes"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

func left(name, path string) prdomain.JobArtifact {
	return prdomain.JobArtifact{Name: name, Files: map[string]string{path: "text"}}
}

// What a runner may say its job left (card 331, docs/actions.md#artifacts).
func TestArtifactsTold(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	runner := &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"}
	ends := func(all ...prdomain.JobArtifact) []prdomain.CheckRunUpdated {
		return []prdomain.CheckRunUpdated{{Runner: runner, Conclusion: prdomain.ConclusionSuccess, Artifacts: all}}
	}
	kept := func(days int) prdomain.JobArtifact {
		a := left("a", "a.txt")
		a.RetentionDays = days
		return a
	}
	zipped := func(data string) prdomain.JobArtifact {
		r := blob.NewRef([]byte(data))
		return prdomain.JobArtifact{Name: "a", Zip: &r}
	}
	archive := string(prdomain.Archive(map[string]string{"a.txt": "a"}))
	forged := zipped(archive)
	forged.Zip.Data = []byte(archive + " ")
	both := left("a", "a.txt")
	both.Zip = zipped(archive).Zip
	starts := prdomain.CheckRunUpdated{Runner: runner, Status: prdomain.CheckInProgress}
	many := make([]prdomain.JobArtifact, ids.ChildrenPerSequence)
	for name, c := range map[string]struct {
		reports []prdomain.CheckRunUpdated // all but the last are taken
		err     error
		words   string
	}{
		"as it ends":            {ends(left("a", "a.txt"), left("A", "a.txt"), left("a b.c-é", "dir/a.txt")), nil, ""},
		"as it goes":            {[]prdomain.CheckRunUpdated{starts, {Artifacts: ends(left("a", "a"))[0].Artifacts}, {Conclusion: prdomain.ConclusionFailure, Artifacts: ends(left("b", "a"))[0].Artifacts}}, nil, ""},
		"a zip":                 {ends(zipped(archive)), nil, ""},
		"an empty zip":          {ends(zipped(string(prdomain.Archive(nil)))), nil, ""},
		"for a day":             {ends(kept(1)), nil, ""},
		"for 90 days":           {ends(kept(90)), nil, ""},
		// More than the repository keeps is cut to that, as the action does with a warning.
		"for 91 days":           {ends(kept(91)), nil, ""},
		"for 401 days":          {ends(kept(401)), eventlog.ErrInvalid, "from 1 to 400"},
		"for less than none":    {ends(kept(-1)), eventlog.ErrInvalid, "from 1 to 400"},
		"before it starts":      {[]prdomain.CheckRunUpdated{{Artifacts: ends(left("a", "a"))[0].Artifacts}}, eventlog.ErrInvalid, "no runner has started it"},
		"after it ends":         {append(ends(), prdomain.CheckRunUpdated{Artifacts: ends(left("a", "a"))[0].Artifacts}), eventlog.ErrInvalid, "has finished"},
		"two of a name":         {ends(left("a", "a"), left("a", "b")), eventlog.ErrInvalid, `has one called "a"`},
		"one of a name before":  {[]prdomain.CheckRunUpdated{{Runner: runner, Status: prdomain.CheckInProgress, Artifacts: ends(left("a", "a"))[0].Artifacts}, {Artifacts: ends(left("a", "a"))[0].Artifacts}}, eventlog.ErrInvalid, `has one called "a"`},
		"no name":               {ends(left("", "a")), eventlog.ErrInvalid, "is no name"},
		"a slash in the name":   {ends(left("a/b", "a")), eventlog.ErrInvalid, "a character that no name has"},
		"a colon in the name":   {ends(left("a:b", "a")), eventlog.ErrInvalid, "a character that no name has"},
		"a line in the name":    {ends(left("a\n", "a")), eventlog.ErrInvalid, "a character that no name has"},
		"nothing in it":         {ends(prdomain.JobArtifact{Name: "a"}), eventlog.ErrInvalid, "and one of them"},
		"files and a zip":       {ends(both), eventlog.ErrInvalid, "and one of them"},
		"a file outside":        {ends(left("a", "../a")), eventlog.ErrInvalid, "isn't a path"},
		"a file from the root":  {ends(left("a", "/a")), eventlog.ErrInvalid, "isn't a path"},
		"a file of Windows":     {ends(left("a", `a\b`)), eventlog.ErrInvalid, "isn't a path"},
		"a file that's nowhere": {ends(left("a", ".")), eventlog.ErrInvalid, "isn't a path"},
		"a file in a file":      {ends(prdomain.JobArtifact{Name: "a", Files: map[string]string{"a": "", "a/b/c": ""}}), eventlog.ErrInvalid, "another in it"},
		"files too large":       {ends(prdomain.JobArtifact{Name: "a", Files: map[string]string{"a": strings.Repeat("a", blob.InlineMax)}}), eventlog.ErrInvalid, "/_twin/actions/artifacts"},
		"not a zip":             {ends(zipped("<testsuites/>")), eventlog.ErrInvalid, "isn't one"},
		"not its digest's":      {ends(forged), eventlog.ErrInvalid, "doesn't match"},
		"a zip that isn't there": {
			ends(zipped(strings.Repeat("a", blob.InlineMax+1))), eventlog.ErrReference, "/_twin/blobs/{digest}",
		},
		"too many": {ends(many...), eventlog.ErrInvalid, "999 at most"},
	} {
		a := playRun(t, plan("build"))
		job, _ := a.domain.WorkflowJob("acme/api", a.suite, "build")
		for i, p := range c.reports {
			p.Repo, p.Run = "acme/api", job
			_, err := a.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: p})
			if i < len(c.reports)-1 {
				wantErr(t, name+", before", err, nil)
				continue
			}
			wantErr(t, name, err, c.err)
			if err != nil && !strings.Contains(err.Error(), c.words) {
				t.Errorf("%s: %v doesn't say %q", name, err, c.words)
			}
		}
	}
}

// A name is an attempt's: the next may leave another of it, and once one is deleted its name
// is free. Who can't write deletes none, and nobody one that isn't there.
func TestArtifactNames(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("build", "lint"))
	report := func(job string, all ...prdomain.JobArtifact) error {
		id, _ := a.domain.WorkflowJob("acme/api", a.suite, job)
		_, err := a.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.CheckRunUpdated{
			Repo: "acme/api", Run: id, Conclusion: prdomain.ConclusionFailure, Artifacts: all, Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"},
		}})
		return err //nolint:wrapcheck // a test's
	}
	deleted := func(actor string, id int64) error {
		_, err := a.Append(eventlog.Draft{Actor: actor, Payload: prdomain.WorkflowArtifactDeleted{Repo: "acme/api", Artifact: id}})
		return err //nolint:wrapcheck // a test's
	}
	newest := func(name string) int64 {
		id, _ := a.domain.WorkflowArtifact("acme/api", a.suite, name)
		return id
	}
	wantErr(t, "the first", report("build", left("report", "a")), nil)
	first := newest("report")
	wantErr(t, "another job's of its name", report("lint", left("report", "a")), eventlog.ErrInvalid)
	wantErr(t, "deleted by a stranger", deleted("carol", first), eventlog.ErrNotAllowed)
	wantErr(t, "one there isn't", deleted("alice", first+1), eventlog.ErrReference)
	wantErr(t, "deleted", deleted("alice", first), nil)
	wantErr(t, "deleted twice", deleted("alice", first), eventlog.ErrReference)
	wantErr(t, "its name again", report("lint", left("report", "a")), nil)
	second := newest("report")

	a.do("alice", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: a.suite + 1})
	wantErr(t, "the next attempt's", report("build", left("report", "a")), nil)
	if third := newest("report"); first == 0 || second <= first || third <= second {
		t.Errorf("the IDs are %d, %d and %d", first, second, third)
	}
	wantErr(t, "the first attempt's is there yet", deleted("alice", second), nil)
	wantErr(t, "and lint's", report("lint"), nil)
	third := newest("report")
	a.do("alice", prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: a.suite + 1})
	wantErr(t, "one of a deleted run", deleted("alice", third), eventlog.ErrReference)
}

// TestArchive: the same files are the same bytes, by their digest, and any reader has them
// back.
func TestArchive(t *testing.T) {
	t.Parallel()
	files := map[string]string{"junit.xml": "<testsuites/>\n", "logs/é.txt": "", "logs/a.txt": "a\n"}
	data := prdomain.Archive(files)
	if got, want := digest.FromBytes(data), "sha256:444b69adecef8eb22c2fb059b4d15557ee8abfc58fd91cff844cb1b3885e68f0"; got.String() != want {
		t.Errorf("its digest is %s, want %s", got, want)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	names := make([]string, 0, len(z.File))
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		got[f.Name], names = string(text), append(names, f.Name)
		if f.Modified.Year() != 1980 || f.Mode().Perm() == 0 {
			t.Errorf("%s is of %s, with mode %s", f.Name, f.Modified, f.Mode())
		}
	}
	if !maps.Equal(got, files) || !slices.IsSorted(names) {
		t.Errorf("it has %q", got)
	}
}
