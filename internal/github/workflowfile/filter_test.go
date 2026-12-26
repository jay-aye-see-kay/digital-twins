package workflowfile

import (
	"errors"
	"strings"
	"testing"
)

// TestFilterPatterns has every row of the page's two tables of patterns, and what its words
// on the characters say.
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#filter-pattern-cheat-sheet
func TestFilterPatterns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ patterns, in, out string }{
		// Branches and tags.
		{"feature/*", "feature/my-branch feature/your-branch", "feature/a/b feature Feature/x"},
		{"feature/**", "feature/beta-a/my-branch feature/your-branch feature/mona/the/octocat", "feature features/x"},
		{"main releases/mona-the-octocat", "main releases/mona-the-octocat", "main2 Main releases"},
		{"*", "main releases", "all/the"},
		{"**", "all/the/branches every/tag main", ""},
		{"*feature", "mona-feature feature ver-10-feature", "feature-1 a/feature"},
		{"v2*", "v2 v2.0 v2.9", "v1 v2/x"},
		{"v[12].[0-9]+.[0-9]+", "v1.10.1 v2.0.0", "v3.0.0 v1.0 v1.0.0-rc1 v1x0x0"},
		// Files.
		{"*", "README.md server.rb", "a/b"},
		{"*.jsx?", "page.js page.jsx", "page.jsxx a/page.js"},
		{"**.js", "index.js js/index.js src/js/app.js", "index.jsx"},
		{"*.js", "app.js index.js", "a/app.js"},
		{"docs/*", "docs/README.md docs/file.txt", "docs/a/b"},
		{"docs/**", "docs/README.md docs/mona/octocat.txt", "a/docs/x"},
		{"docs/**/*.md", "docs/README.md docs/mona/hello-world.md docs/a/markdown/file.md", "docs/a.txt README.md"},
		{"**/docs/**", "docs/hello.md dir/docs/my-file.txt space/docs/plan/space.doc", "mydocs/x"},
		{"**/README.md", "README.md js/README.md", "XREADME.md"},
		{"**/*src/**", "a/src/app.js my-src/code/js/app.js", "srcs/x"},
		{"**/*-post.md", "my-post.md path/their-post.md", "post.md"},
		{"**/migrate-*.sql", "migrate-10909.sql db/migrate-v1.0.sql db/sept/migrate-v1.sql", "migrate.sql"},
		{"*.md !README.md", "hello.md", "README.md docs/hello.md"},
		{"*.md !README.md README*", "hello.md README.md README.doc", "docs/README.md"},
		// The words above the tables, and the examples of `on`.
		{"[CB]at", "Cat Bat", "cat Hat"},
		{"[1-2]00", "100 200", "300"},
		{"[0-9a-z]", "7 q", "Q"},
		{"releases/** !releases/**-alpha", "releases/10 releases/beta/mona", "releases/10-alpha releases/beta/3-alpha"},
		{"sub-project/** !sub-project/docs/**", "sub-project/index.js sub-project/src/index.js", "sub-project/docs/readme.md index.js"},
		{`a\*b a\+`, "a*b a+", "axb aa"},
		{"!main **", "main x", ""},
		{"a!b", "a!b", "ab"},
	} {
		tr := Trigger{Event: EventPush, Branches: strings.Fields(c.patterns)}
		for want, names := range map[bool]string{true: c.in, false: c.out} {
			for name := range strings.FieldsSeq(names) {
				if got, err := tr.Branch(name); err != nil || got != want {
					t.Errorf("%q lets %q in: %t (%v), want %t", c.patterns, name, got, err, want)
				}
			}
		}
	}
	for _, text := range []string{"+a", "a**?", "a[", "a[]", "a[_]", "a[^a]", "a]", `a\`, "**+"} {
		if _, err := (Trigger{Branches: []string{text}}).Branch("a"); !errors.Is(err, ErrPattern) {
			t.Errorf("%q: %v, want a refusal", text, err)
		}
	}
	if _, err := (Trigger{BranchesIgnore: []string{"!a"}}).Branch("a"); !errors.Is(err, ErrPattern) {
		t.Errorf("a negated pattern among those to ignore: %v", err)
	}
}

// TestFiltersTogether: which refs and changes a push's filters let in, by the page's words
// on `on.push`.
func TestFiltersTogether(t *testing.T) {
	t.Parallel()
	some := []string{"docs/a.md", "main.go"}
	for name, c := range map[string]struct {
		on                    Trigger
		branch, tag, files    bool
		branchOther, tagOther bool
	}{
		"nothing":     {on: Trigger{}, branch: true, tag: true, files: true, branchOther: true, tagOther: true},
		"branches":    {on: Trigger{Branches: []string{"main"}}, branch: true, files: true},
		"ignored":     {on: Trigger{BranchesIgnore: []string{"other"}}, branch: true, files: true},
		"tags":        {on: Trigger{Tags: []string{"v1"}}, tag: true, files: true},
		"tagsIgnored": {on: Trigger{TagsIgnore: []string{"other"}}, tag: true, files: true},
		"both":        {on: Trigger{Branches: []string{"main"}, Tags: []string{"v1"}}, branch: true, tag: true, files: true},
		"paths":       {on: Trigger{Paths: []string{"**.go"}}, branch: true, tag: true, files: true, branchOther: true, tagOther: true},
		"noPath":      {on: Trigger{Paths: []string{"**.js"}}, branch: true, tag: true, branchOther: true, tagOther: true},
		"oneIgnored":  {on: Trigger{PathsIgnore: []string{"docs/**"}}, branch: true, tag: true, files: true, branchOther: true, tagOther: true},
		"allIgnored":  {on: Trigger{PathsIgnore: []string{"docs/**", "*.go"}}, branch: true, tag: true, branchOther: true, tagOther: true},
	} {
		for _, ask := range []struct {
			what string
			ask  func() (bool, error)
			want bool
		}{
			{"main", func() (bool, error) { return c.on.Branch("main") }, c.branch},
			{"other", func() (bool, error) { return c.on.Branch("other") }, c.branchOther},
			{"tag v1", func() (bool, error) { return c.on.Tag("v1") }, c.tag},
			{"tag other", func() (bool, error) { return c.on.Tag("other") }, c.tagOther},
			{"the files", func() (bool, error) { return c.on.Changed(some) }, c.files},
			{"no files", func() (bool, error) { return c.on.Changed(nil) }, !c.on.FiltersPaths()},
		} {
			if got, err := ask.ask(); err != nil || got != ask.want {
				t.Errorf("%s: %s: %t (%v), want %t", name, ask.what, got, err, ask.want)
			}
		}
	}
}

func TestTypesOfActivity(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		on       Trigger
		activity string
		want     bool
	}{
		{Trigger{Event: EventPull}, "opened", true},
		{Trigger{Event: EventPull}, "synchronize", true},
		{Trigger{Event: EventPull}, "reopened", true},
		{Trigger{Event: EventPull}, "labeled", false},
		{Trigger{Event: EventPull}, "ready_for_review", false},
		{Trigger{Event: EventPull, Types: []string{"labeled"}}, "labeled", true},
		{Trigger{Event: EventPull, Types: []string{"labeled"}}, "opened", false},
		{Trigger{Event: EventMergeGroup}, "checks_requested", true},
		{Trigger{Event: "issues"}, "pinned", true},
	} {
		if got := c.on.HasType(c.activity); got != c.want {
			t.Errorf("%+v for %s: %t", c.on, c.activity, got)
		}
	}
}

// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/skip-workflow-runs
func TestSkips(t *testing.T) {
	t.Parallel()
	for message, want := range map[string]bool{
		"Fix [skip ci]": true, "[ci skip] x": true, "x\n\nbody [no ci] y": true, "[skip actions]": true, "[actions skip]": true,
		"skip ci": false, "[skip-ci]": false, "[Skip CI]": false, "": false,
		"Fix\n\n\nskip-checks: true":                        true,
		"Fix\n\n\nskip-checks:true\n":                       true,
		"Fix\n\nBody\n\n\nReviewed-by: a\nskip-checks:true": true,
		"Fix\n\nskip-checks: true":                          false, // one empty line
		"Fix\n\n\nskip-checks: true\nReviewed-by: a":        false, // not the last
		"Fix\n\n\nskip-checks: false":                       false,
		"skip-checks: true":                                 false,
	} {
		if got := Skips(message); got != want {
			t.Errorf("%q: %t", message, got)
		}
	}
}

func TestTriggersOfARefusedFile(t *testing.T) {
	t.Parallel()
	got, ok := TriggersOf([]byte("on:\n  push:\n    branches: [main]\njobs:\n  a:\n    nonsense: 1\n"))
	if !ok || len(got) != 1 || got[0].Event != EventPush || got[0].Branches[0] != "main" {
		t.Errorf("%+v, %t", got, ok)
	}
	for _, text := range []string{"on: nonsense\njobs: {}\n", "jobs: {}\n", "a: [", "- on\n"} {
		if got, ok := TriggersOf([]byte(text)); ok {
			t.Errorf("%q: %+v", text, got)
		}
	}
}
