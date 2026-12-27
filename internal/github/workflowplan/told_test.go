package workflowplan

import (
	"slices"
	"testing"
)

func TestToldAndRetold(t *testing.T) {
	t.Parallel()
	v := Map(
		Field{"ref", Text("refs/tags/v1")},
		Field{"token", Value{}},
		Field{"event", Map(
			Field{"repository", Part(Field{"full_name", Text("acme/api")})},
			Field{"compare", Value{}},
			Field{"commits", List(Part(Field{"id", Text("abc")}), Value{})},
			Field{"a/b~c", Value{}},
			Field{"n", Number(3)}, Field{"none", Null()},
		)},
	)
	text, unknown := v.Told()
	if want := `{"ref":"refs/tags/v1","event":{"repository":{"full_name":"acme/api"},"commits":[{"id":"abc"},null],"n":3,"none":null}}`; text != want {
		t.Errorf("told %s, want %s", text, want)
	}
	want := []string{"/token", "/event/repository/*", "/event/compare", "/event/commits/0/*", "/event/commits/1", "/event/a~1b~0c"}
	if !slices.Equal(unknown, want) {
		t.Errorf("unknown %q, want %q", unknown, want)
	}
	back, ok := Retold(text, unknown)
	if !ok {
		t.Fatal("it isn't read back")
	}
	s := Scope{Contexts: map[string]Value{"github": back}}
	for expression, want := range map[string]string{
		"${{ github.ref }}":                            "refs/tags/v1",
		"${{ github.event.repository.full_name }}":     "acme/api",
		"${{ github.event.none || github.event.n }}":   "3",
		"${{ github.nothing }}":                        "",
		"a ${{ github.event.commits[0].id }} b":        "a abc b",
		"${{ startsWith(github.ref, 'refs/tags/') }}":  "true",
		"${{ github.event.nothing == null && 'yes' }}": "yes",
	} {
		if got, why := s.Text(expression); why != nil || got != want {
			t.Errorf("%s is %q (%v), want %q", expression, got, why, want)
		}
	}
	for _, expression := range []string{
		"${{ github.token }}", "${{ github.event.compare }}", "${{ github.event.repository.private }}", "${{ github.event.commits[1] }}",
		"${{ github.event.commits[0].message }}", "${{ github.event['a/b~c'] }}", "${{ toJSON(github.event) }}", "${{ env.HOME }}",
		"${{ hashFiles('go.sum') }}", "${{ github.event }}",
	} {
		if got, why := s.Text(expression); why == nil {
			t.Errorf("%s is %q, though it isn't known", expression, got)
		}
	}
}

func TestScopeIf(t *testing.T) {
	t.Parallel()
	s := Scope{
		Contexts: map[string]Value{"steps": Map(Field{"build", Map(Field{"outcome", Text("failure")})}), "env": Map()},
		Status:   map[string]bool{"success": false, "failure": true, "cancelled": false},
	}
	for text, want := range map[string]bool{
		"true": false, "always()": true, "failure()": true, "${{ failure() && steps.build.outcome == 'failure' }}": true,
		"steps.build.outcome == 'failure'": false, "!cancelled()": true, "success() || env.X == ''": true,
	} {
		if got, why := s.If(text); why != nil || got != want {
			t.Errorf("if: %s is %v (%v), want %v", text, got, why, want)
		}
	}
	if _, why := s.If("${{ true }} x"); why == nil {
		t.Error("an if with a text beside its expression is taken")
	}
	if _, why := s.If("always() && runner.os == 'Linux'"); why == nil {
		t.Error("an if of a context that isn't known is taken")
	}
}
