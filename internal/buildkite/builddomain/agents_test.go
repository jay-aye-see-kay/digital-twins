package builddomain_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const (
	ci1, ci2 = "agent:acme/ci-1", "agent:acme/ci-2"
	never    = `[{command: a, retry: {automatic: [{exit_status: -1}]}}, {command: b, agents: {queue: big}}, {command: c, agents: {os: linux}}, {command: d, agents: {arch: "*"}}]`
)

// theAgent is ci-1.
func theAgent() builddomain.AgentRef {
	return builddomain.AgentRef{Organization: "acme", Agent: "ci-1"}
}

func TestAgentsThatCantBe(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	invalid, todo := eventlog.ErrInvalid, orgdomain.ErrNotImplemented
	connected := func(change func(c *builddomain.AgentConnected)) builddomain.AgentConnected {
		c := builddomain.AgentConnected{Organization: "acme", Name: "new", Cluster: "Linux"}
		change(&c)
		return c
	}
	accept := func(job int) builddomain.JobAccepted {
		return builddomain.JobAccepted{Organization: "acme", Pipeline: "p", Build: 1, Job: &job}
	}
	finish := builddomain.JobFinished{Organization: "acme", Pipeline: "p", Build: 1, Job: new(0), ExitStatus: new(0)}
	for _, c := range []struct {
		refusal
		before func(b *story.Build, w *story.World)
	}{
		{refusal{"by no member", eve, connected(func(*builddomain.AgentConnected) {}), eventlog.ErrNotAllowed, ""}, nil},
		{refusal{"by an agent", ci1, connected(func(*builddomain.AgentConnected) {}), eventlog.ErrNotAllowed, ""}, nil},
		{refusal{"with no name", ann, connected(func(c *builddomain.AgentConnected) { c.Name = " " }), invalid, "a name"}, nil},
		{refusal{"with a name that is taken", ann, connected(func(c *builddomain.AgentConnected) { c.Name = "ci-1" }), eventlog.ErrExists, "ci-1"}, nil},
		{refusal{"in no cluster", ann, connected(func(c *builddomain.AgentConnected) { c.Cluster = "" }), eventlog.ErrReference, "cluster"}, nil},
		{refusal{"in no such queue", ann, connected(func(c *builddomain.AgentConnected) { c.Tags = []string{"queue=x"} }), eventlog.ErrReference, `queue "x"`}, nil},
		{refusal{"where there is no default queue", ann, connected(func(c *builddomain.AgentConnected) { c.Cluster = "Bare" }), invalid, "no default queue"}, nil},
		{refusal{"with a tag of no value", ann, connected(func(c *builddomain.AgentConnected) { c.Tags = []string{"linux"} }), invalid, "key=value"}, nil},
		{refusal{"with two of one tag", ann, connected(func(c *builddomain.AgentConnected) { c.Tags = []string{"a=1", "a=2"} }), todo, "two tags"}, nil},
		{refusal{"a job of another queue", ci1, accept(1), invalid, `queue "big"`}, nil},
		{refusal{"a job for another system", ci1, accept(2), invalid, "it lacks os=linux"}, nil},
		{refusal{"a job for any that has the tag", ci1, accept(3), invalid, "it lacks arch=*"}, nil},
		{refusal{"a job of an agent that isn't", "agent:acme/x", accept(0), eventlog.ErrReference, "isn't connected"}, nil},
		{refusal{"a second job", ci1, accept(4), invalid, "it has a job"}, func(b *story.Build, _ *story.World) {
			b.By("ci-1").Accept(0).Start(0).Upload(0, "[{command: e, depends_on: []}]")
		}},
		{refusal{"a job while it stops", ci1, accept(0), invalid, "stopping"}, func(_ *story.Build, w *story.World) { w.Do(ann, builddomain.AgentStopping{AgentRef: theAgent()}) }},
		{refusal{"a job while it is paused", ci1, accept(0), invalid, "paused"}, func(_ *story.Build, w *story.World) {
			w.Do(ann, builddomain.AgentPaused{AgentRef: theAgent()}).Wait(5*time.Minute - 2*time.Second)
		}},
		{refusal{"another's job", ci2, finish, eventlog.ErrNotAllowed, "isn't"}, func(b *story.Build, _ *story.World) { b.By("ci-1").Accept(0).Start(0) }},
		{refusal{"one that the harness took", ci1, finish, eventlog.ErrNotAllowed, "isn't"}, func(b *story.Build, _ *story.World) { b.Accept(0).Start(0) }},
		{refusal{"leaving with a job", ci1, builddomain.AgentDisconnected{AgentRef: theAgent()}, invalid, "finishes first"}, func(b *story.Build, _ *story.World) { b.By("ci-1").Accept(0) }},
		{refusal{"sent away by another", ci2, builddomain.AgentDisconnected{AgentRef: theAgent()}, eventlog.ErrNotAllowed, ""}, nil},
		{refusal{"gone twice", twin, builddomain.AgentDisconnected{AgentRef: theAgent()}, eventlog.ErrReference, "no agent"}, func(_ *story.Build, w *story.World) {
			w.Do(ci1, builddomain.AgentDisconnected{AgentRef: theAgent()})
		}},
		{refusal{"lost, says a user", ann, builddomain.AgentLost{AgentRef: theAgent()}, eventlog.ErrNotAllowed, "heartbeat"}, nil},
		{refusal{"lost with a job that is retried", twin, builddomain.AgentLost{AgentRef: theAgent()}, todo, "retries"}, func(b *story.Build, _ *story.World) { b.By("ci-1").Accept(0).Start(0) }},
		{refusal{"stopped twice", ann, builddomain.AgentStopping{AgentRef: theAgent()}, invalid, "stopping"}, func(_ *story.Build, w *story.World) { w.Do(ann, builddomain.AgentStopping{AgentRef: theAgent()}) }},
		{refusal{"stopped at once with a job", ann, builddomain.AgentStopping{AgentRef: theAgent(), Force: true}, todo, "cancels the job"}, func(b *story.Build, _ *story.World) { b.By("ci-1").Accept(0) }},
		{refusal{"paused twice", ann, builddomain.AgentPaused{AgentRef: theAgent()}, invalid, "already"}, func(_ *story.Build, w *story.World) { w.Do(ann, builddomain.AgentPaused{AgentRef: theAgent()}) }},
		{refusal{"paused for too long", ann, builddomain.AgentPaused{AgentRef: theAgent(), TimeoutInMinutes: new(10081)}, invalid, "10080"}, nil},
		{refusal{"paused by the harness", twin, builddomain.AgentPaused{AgentRef: theAgent()}, eventlog.ErrNotAllowed, ""}, nil},
		{refusal{"resumed when its time is over", ann, builddomain.AgentResumed{AgentRef: theAgent()}, invalid, "isn't paused"}, func(_ *story.Build, w *story.World) {
			w.Do(ann, builddomain.AgentPaused{AgentRef: theAgent()}).Wait(5 * time.Minute)
		}},
		{refusal{"a user called agent:", "agent:acme/x@y", orgdomain.UserCreated{Email: "agent:acme/x@y", Name: "X"}, invalid, "is an agent"}, nil},
	} {
		w, acme := world("steps: "+never, pipedomain.Options{})
		acme.Agent("ci-1", "Linux").Agent("ci-2", "Linux", "queue=big", "os=linux", "arch=arm")
		b := acme.Build("p", "main", "HEAD", "Try")
		if c.before != nil {
			c.before(b, w)
		}
		c.try(t, w)
	}
}

// TestAnotherOrganizationsAgent: two organisations can have a cluster and an agent of one
// name, and neither's agent has a say in the other's jobs.
func TestAnotherOrganizationsAgent(t *testing.T) {
	t.Parallel()
	const theirs = "agent:evil/ci-1"
	ref := builddomain.JobRef{Organization: "acme", Pipeline: "p", Build: 1, Job: new(0)}
	file := builddomain.Text("x")
	for state, events := range map[string][]eventlog.Payload{
		"scheduled": {builddomain.JobAccepted{JobRef: ref}},
		"accepted":  {builddomain.JobStarted{JobRef: ref}},
		"running": {
			builddomain.JobFinished{JobRef: ref, ExitStatus: new(0)}, builddomain.JobLogWritten{JobRef: ref, Log: file},
			builddomain.StepsUploaded{JobRef: ref, Definition: "[]"}, builddomain.ArtifactUploaded{JobRef: ref, Path: "x", MimeType: "text/plain", Content: &file},
		},
		"any": {builddomain.AgentDisconnected{AgentRef: theAgent()}, builddomain.ArtifactDeleted{JobRef: ref, Artifact: new(0)}},
	} {
		for _, p := range events {
			w, acme := world("steps: [{command: a}]", pipedomain.Options{})
			acme.Agent("ci-1", "Linux")
			w.Organization("evil", "Evil", eve).Cluster("Linux", "small", "big").Agent("ci-1", "Linux")
			b := acme.Build("p", "main", "HEAD", "Try").By("ci-1")
			if state == "accepted" || state == "running" {
				b.Accept(0)
			}
			if state == "running" {
				b.Start(0)
			}
			refusal{"another's agent, of a job that is " + state, theirs, p, eventlog.ErrNotAllowed, ""}.try(t, w)
		}
	}
}

// TestAgentsAtWork: an agent has one job at a time, is let go by whatever ends it, and
// leaves its name to another. A pause has the timeout that the last one had.
func TestAgentsAtWork(t *testing.T) {
	t.Parallel()
	w, acme := world("steps: [{command: a}, {command: b}, {command: c}]", pipedomain.Options{})
	acme.Agent("ci-1", "Linux").Agent("ci-2", "Linux", "queue=big")
	acme.Pipeline("Gone", "Linux", repo, "steps: [{command: a}]")
	first := acme.Build("p", "main", "HEAD", "1").By("ci-1").Run(0, 0).Accept(1) // canceled at once, as it hasn't begun
	first.Cancel()
	acme.Build("gone", "main", "HEAD", "2").By("ci-1").Accept(0).Start(0)
	w.Do(ann, pipedomain.PipelineDeleted{Organization: "acme", Pipeline: "gone"})
	acme.Build("p", "main", "HEAD", "3").By("ci-1").Accept(0).Start(0)
	w.Do(twin, builddomain.AgentLost{AgentRef: theAgent()})
	acme.Agent("ci-1", "Linux", "queue=small")
	last := acme.TheBuild("p", 2).By("ci-1").Accept(1)
	w.Do(ann, builddomain.AgentPaused{AgentRef: theAgent(), TimeoutInMinutes: new(60)}) // "Jobs already started … will continue to run"
	last.Start(1).Finish(1, 0)
	w.Do(ann, builddomain.AgentResumed{AgentRef: theAgent()}).Do(ann, builddomain.AgentPaused{AgentRef: theAgent()}).Wait(59 * time.Minute)
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	refusal{"still paused", ci1, builddomain.JobAccepted{Organization: "acme", Pipeline: "p", Build: 2, Job: new(2)}, eventlog.ErrInvalid, "paused"}.try(t, w)
}

func TestUploadsThatCantBe(t *testing.T) {
	t.Parallel()
	invalid, todo := eventlog.ErrInvalid, orgdomain.ErrNotImplemented
	upload := func(job int, definition string) builddomain.StepsUploaded {
		return builddomain.StepsUploaded{Organization: "acme", Pipeline: "p", Build: 1, Job: &job, Definition: definition}
	}
	replace := upload(0, "[{command: x, key: a}]")
	replace.Replace = true
	some := func(n int) string { return "steps:\n" + strings.Repeat("  - wait\n", n) }
	for _, c := range []struct {
		refusal
		before func(b *story.Build, w *story.World)
	}{
		{refusal{"by a user", ann, upload(0, "[]"), eventlog.ErrNotAllowed, "agents do"}, nil},
		{refusal{"by a job that hasn't begun", twin, upload(1, "[]"), invalid, "is waiting"}, nil},
		{refusal{"by one that is over", twin, upload(0, "[]"), invalid, "is finished"}, func(b *story.Build, _ *story.World) { b.Finish(0, 0) }},
		{refusal{"to a cancelled build", twin, upload(0, "[]"), invalid, "You can only change the pipeline of a running build"}, func(b *story.Build, _ *story.World) { b.Cancel() }},
		{refusal{"of nothing", twin, upload(0, " "), invalid, "blank"}, nil},
		{refusal{"of what isn't built", twin, upload(0, `[{"trigger":"x"}]`), todo, "definition: [0]: step-waits"}, nil},
		{refusal{"to no such queue", twin, upload(0, "[{command: x, agents: {queue: x}}]"), todo, "no queue `x`"}, nil},
		{refusal{"with a key that is taken", twin, upload(0, "[{command: x, key: b}]"), invalid, `The key "b" has already been used by another step in this build`}, nil},
		{refusal{"with its uploader's key", twin, replace, invalid, `The key "a" has already`}, nil},
		{refusal{"of steps that wait for each other", twin, upload(0, "[{command: x, depends_on: last}]"), todo, "wait for each other"}, nil},
		{refusal{"of too many", twin, upload(0, some(501)), invalid, "501 jobs"}, nil},
		{refusal{"of too many for the build", twin, upload(0, some(500)), invalid, "a build has 4000"}, func(b *story.Build, _ *story.World) {
			for range 7 {
				b.Upload(0, some(500))
			}
		}},
		{refusal{"the 501st", twin, upload(0, "[]"), invalid, "500 uploads"}, func(b *story.Build, _ *story.World) {
			for range 500 {
				b.Upload(0, "[]")
			}
		}},
		{refusal{"a job that was replaced", twin, builddomain.JobAccepted{Organization: "acme", Pipeline: "p", Build: 1, Job: new(1)}, eventlog.ErrReference, "was replaced"}, func(_ *story.Build, w *story.World) {
			r := replace
			r.Definition = "[{command: b, key: b}]" // whose key is free now
			w.Do(twin, r)
		}},
	} {
		w, acme := world("steps: [{command: up, key: a}, wait, {command: b, key: b}, {command: c, key: last, depends_on: a}]", pipedomain.Options{})
		b := acme.Build("p", "main", "HEAD", "Try").Accept(0).Start(0)
		if c.before != nil {
			c.before(b, w)
		}
		c.try(t, w)
	}
	// A build stays in the cluster it was made in, and its uploads with it.
	w, acme := world("steps: [{command: up}]", pipedomain.Options{})
	b := acme.Build("p", "main", "HEAD", "Try").Accept(0).Start(0)
	w.Do(ann, pipedomain.PipelineUpdated{Organization: "acme", Pipeline: "p", Cluster: pipedomain.Nullable[string]{Given: true, Value: new("Bare")}})
	acme.Agent("ci-1", "Linux", "queue=big")
	b.Upload(0, "[{command: x, agents: {queue: big}, depends_on: []}]").By("ci-1").Accept(1)
	if err := w.Err(); err != nil {
		t.Error(err)
	}
}

func TestLogsAndArtifactsThatCantBe(t *testing.T) {
	t.Parallel()
	invalid := eventlog.ErrInvalid
	ref := builddomain.JobRef{Organization: "acme", Pipeline: "p", Build: 1, Job: new(0)}
	large := strings.Repeat("a", blob.InlineMax+1)
	text := builddomain.Text("hi")
	wrong := text
	wrong.Digest = digest.FromString("ho")
	file := func(change func(a *builddomain.ArtifactUploaded)) builddomain.ArtifactUploaded {
		a := builddomain.ArtifactUploaded{JobRef: ref, Path: "log/a.txt", MimeType: "text/plain", Content: &text}
		change(&a)
		return a
	}
	sum := strings.Repeat("a", 40)
	for _, c := range []refusal{
		{"a log of a user's", ann, builddomain.JobLogWritten{JobRef: ref, Log: text}, eventlog.ErrNotAllowed, "agents do"},
		{"a log too large for its event", twin, builddomain.JobLogWritten{JobRef: ref, Log: builddomain.Text(large)}, eventlog.ErrReference, digest.FromString(large).String()},
		{"at the end too", twin, builddomain.JobFinished{JobRef: ref, ExitStatus: new(0), Log: new(builddomain.Text(large))}, eventlog.ErrReference, "/_twin/blobs"},
		{"a log that isn't its digest's", twin, builddomain.JobLogWritten{JobRef: ref, Log: wrong}, invalid, "doesn't match"},
		{"no log", twin, builddomain.JobLogWritten{JobRef: ref}, invalid, "no log"},
		{"a file with no name", twin, file(func(a *builddomain.ArtifactUploaded) { a.Path = "/" }), invalid, "names a file"},
		{"from the root", twin, file(func(a *builddomain.ArtifactUploaded) { a.Path = "/etc/x" }), invalid, "names a file"},
		{"above the job's directory", twin, file(func(a *builddomain.ArtifactUploaded) { a.Path = "../x" }), invalid, "names a file"},
		{"by a way that folds", twin, file(func(a *builddomain.ArtifactUploaded) { a.Path = "log/./x" }), invalid, "names a file"},
		{"by an empty one", twin, file(func(a *builddomain.ArtifactUploaded) { a.Path = "log//x" }), invalid, "names a file"},
		{"with no type", twin, file(func(a *builddomain.ArtifactUploaded) { a.MimeType = "" }), invalid, "mime_type"},
		{"new, with content", twin, file(func(a *builddomain.ArtifactUploaded) { a.State = builddomain.ArtifactNew }), invalid, "says no state"},
		{"of a size of its own", twin, file(func(a *builddomain.ArtifactUploaded) { a.Size = new(int64(3)) }), invalid, "says its size"},
		{"with another's sum", twin, file(func(a *builddomain.ArtifactUploaded) { a.SHA1Sum = sum }), invalid, "its sha1sum is c22b5f9178342609428d6f51b2c5af4c0bde6a42"},
		{"with nothing", twin, file(func(a *builddomain.ArtifactUploaded) { a.Content = nil }), invalid, "new or error"},
		{"expired", twin, file(func(a *builddomain.ArtifactUploaded) { a.Content, a.State = nil, builddomain.ArtifactExpired }), invalid, "new or error"},
		{"new, of no size", twin, file(func(a *builddomain.ArtifactUploaded) {
			a.Content, a.State, a.SHA1Sum = nil, builddomain.ArtifactNew, sum
		}), invalid, "file_size"},
		{"new, of no sum", twin, file(func(a *builddomain.ArtifactUploaded) {
			a.Content, a.State, a.Size = nil, builddomain.ArtifactNew, new(int64(3))
		}), invalid, "sha1sum"},
		{"a missing file", twin, file(func(a *builddomain.ArtifactUploaded) { a.Content, a.SHA1Sum = new(builddomain.Text(large)), sum }), eventlog.ErrReference, "blob not found"},
		{"deleted, but which", ann, builddomain.ArtifactDeleted{JobRef: ref}, invalid, "isn't said"},
		{"deleted, and there is none", ann, builddomain.ArtifactDeleted{JobRef: ref, Artifact: new(1)}, eventlog.ErrReference, "no artifact 1"},
		{"deleted twice", ann, builddomain.ArtifactDeleted{JobRef: ref, Artifact: new(0)}, invalid, "is deleted"},
	} {
		w, acme := world("steps: [{command: a}]", pipedomain.Options{})
		acme.Build("p", "main", "HEAD", "Try").Accept(0).Start(0).Artifact(0, "x", "text/plain", "x")
		if c.name == "deleted twice" {
			w.Do(ann, c.event)
		}
		c.try(t, w)
	}
}

// TestContent: a text is kept as one, and what isn't one as base64, each read back as it
// was, and neither from a field that isn't there.
func TestContent(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		content builddomain.Content
		want    string
	}{
		{builddomain.Text("--- a\n\x1b[31m\"é\"\x1b[0m\r\n"), `"--- a\n\u001b[31m\"é\"\u001b[0m\r\n"`},
		{builddomain.Text(""), `""`},
		{builddomain.Content{Ref: blob.NewRef([]byte("\xff"))}, `{"digest":"sha256:a8100ae6aa1940d0b663bb31cd466142ebbdbd5187131b92d93818987832eb89","size":1,"data":"/w=="}`},
		{builddomain.Text(strings.Repeat("a", blob.InlineMax+1)), fmt.Sprintf(`{"digest":%q,"size":65537}`, digest.FromString(strings.Repeat("a", blob.InlineMax+1)))},
	} {
		got, err := json.Marshal(c.content)
		if err != nil || string(got) != c.want {
			t.Errorf("%s, %v; want %s", got, err, c.want)
		}
		var back builddomain.Content
		if err := json.Unmarshal(got, &back); err != nil || back.Digest != c.content.Digest || back.Size != c.content.Size || !slices.Equal(back.Data, c.content.Data) {
			t.Errorf("read back: %+v, %v", back, err)
		}
	}
	for _, bad := range []string{`{"digest":"x","sise":1}`, `7`, `["a"]`, `"a`} {
		if err := json.Unmarshal([]byte(bad), new(builddomain.Content)); err == nil {
			t.Errorf("%s is a content", bad)
		}
	}
}
