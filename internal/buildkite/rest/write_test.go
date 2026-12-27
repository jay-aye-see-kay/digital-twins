package rest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// kindsOfDomains are the values of every constant that is a refusal.Kind in Buildkite's
// domains.
func kindsOfDomains(t *testing.T) []refusal.Kind {
	t.Helper()
	files, err := filepath.Glob("../*domain/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no domains: %v", err)
	}
	var out []refusal.Kind
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			if of, ok := spec.Type.(*ast.SelectorExpr); !ok || of.Sel.Name != "Kind" {
				return true
			}
			for _, v := range spec.Values {
				if literal, ok := v.(*ast.BasicLit); ok {
					if text, err := strconv.Unquote(literal.Value); err == nil {
						out = append(out, refusal.Kind(text))
					}
				}
			}
			return true
		})
	}
	return out
}

// TestEveryKindOfRefusalHasItsAnswer: a rule added to a domain is a 500 until somebody says
// what the API answers for it, and here is where that is noticed.
func TestEveryKindOfRefusalHasItsAnswer(t *testing.T) {
	t.Parallel()
	unended := map[refusal.Kind]string{
		builddomain.NothingToRetry: "retrying what failed of a build is a success with none",
		hookdomain.AlreadyEnabled:  "enabling a service that is enabled is a success",
		hookdomain.AlreadyDisabled: "as enabling is",
	}
	answered := answers()
	for _, op := range operations {
		maps.Copy(answered, answersOf(op.id))
	}
	kinds := kindsOfDomains(t)
	if len(kinds) < 30 {
		t.Fatalf("only %d kinds were found: %v", len(kinds), kinds)
	}
	for _, k := range kinds {
		a, ok := answered[k]
		if _, no := unended[k]; ok == no {
			t.Errorf("%s: answered %v, and ends nothing %v; want one of the two", k, ok, no)
		}
		if ok && (a.status < http.StatusBadRequest || a.status >= http.StatusInternalServerError) {
			t.Errorf("%s: %d is no refusal", k, a.status)
		}
		delete(answered, k)
	}
	for k := range answered {
		t.Errorf("%s: no domain has the kind", k)
	}
	if again := slices.Compact(slices.Sorted(slices.Values(kinds))); len(again) != len(kinds) {
		t.Errorf("two rules have one kind: %d of %d differ", len(again), len(kinds))
	}
}

// TestRefusedInOnePlace: what the domain says is answered by its kind and the operation,
// whatever the handler has looked up before, and what nobody has an answer for is a 500.
func TestRefusedInOnePlace(t *testing.T) {
	t.Parallel()
	const unlisted = "agents/pause-agent" // whose 422 has its reasons in the message
	blank := refusal.Reason{Field: "name", Words: "can't be blank"}
	own := fault{"visibility", "isn't modelled", true}
	theirs := fault{Field: "a", Words: "is bad"}
	for _, c := range []struct {
		name, operation string
		reasons         []refusal.Reason
		own             wrong
		status          int
		message         string
	}{
		{"gone since it was looked up", "", []refusal.Reason{{Kind: "no-pipeline", Words: `acme has no pipeline "x"`, As: eventlog.ErrReference}}, wrong{}, 404, msgNoPipeline},
		{"the domain's words", "", []refusal.Reason{{Kind: builddomain.RetryPast, Words: "Too late"}}, wrong{}, 400, "Too late"},
		{"the operation's own answer", "builds/retry-failed-jobs-for-build", []refusal.Reason{{Kind: builddomain.RetryPast, Words: "Too late"}}, wrong{}, 422, "Too late"},
		{"and its own words", "agents/stop-agent", []refusal.Reason{{Kind: builddomain.NoAgent, Words: "x"}}, wrong{}, 400, "Can only stop connected agents"},
		{"of fields", unlisted, []refusal.Reason{blank, {Field: "b", Words: "is odd"}}, wrong{}, 422, "Validation failed: Name can't be blank, B is odd"},
		{"with the request's", unlisted, []refusal.Reason{blank}, wrong{before: []fault{theirs}, after: []fault{theirs, own}}, 422, "Validation failed: A is bad, Name can't be blank, A is bad"},
		{"the request's alone", unlisted, nil, wrong{after: []fault{own}}, 501, "not implemented: `visibility`: isn't modelled"},
		{"about the whole write, whatever the request has", unlisted, []refusal.Reason{{Kind: builddomain.AgentHeld, Words: "x"}}, wrong{after: []fault{theirs}}, 422, "Agent is already paused"},
		{"what a field names isn't there", unlisted, []refusal.Reason{{Kind: "no-cluster", Field: "cluster_id", Words: "x"}}, wrong{}, 422, "Validation failed: Cluster id is not a cluster of this organization"},
		{"the twin's own, about the whole", unlisted, []refusal.Reason{{Kind: "x", Words: "teams", Twin: true}}, wrong{}, 501, "not implemented: teams"},
		{"nobody's kind", unlisted, []refusal.Reason{{Kind: "new", Words: "x"}}, wrong{}, 500, ""},
		{"nobody's kind, of a field", unlisted, []refusal.Reason{{Kind: "new", Field: "f", Words: "x"}}, wrong{}, 500, ""},
	} {
		x := &exchange{op: operation{id: c.operation}}
		err := x.refused(refusal.Because(c.reasons...), c.own)
		if c.status == 500 {
			if err == nil || x.problem.status != 0 {
				t.Errorf("%s: %v, %v; want the twin's fault", c.name, err, x.problem)
			}
			continue
		}
		got, _ := x.problem.body.(problemBody)
		if x.problem.status != c.status || got.Message != c.message {
			t.Errorf("%s: %d %q, want %d %q (%v)", c.name, x.problem.status, got.Message, c.status, c.message, err)
		}
	}
	if err := (&exchange{}).refused(nil, wrong{}); err != nil {
		t.Errorf("nothing refused: %v", err)
	}
}
