package codeowners_test

import (
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/codeowners"
)

// TestPatterns is the table of docs/domain-branch-protection.md#codeowners,
// and what gitignore's rules say of the patterns between its rows.
func TestPatterns(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		pattern    string
		owns, isnt []string
	}{
		{"*", []string{"a", "a/b/c.go", ".github/x"}, nil},
		{"*.js", []string{"a.js", "x/y/a.js", "x.js/in"}, []string{"a.jsx", "a.JS"}},
		{"/build/logs/", []string{"build/logs/a", "build/logs/x/a"}, []string{"build/logs", "x/build/logs/a"}},
		{"build/logs/", []string{"build/logs/a"}, []string{"x/build/logs/a"}},
		{"docs/*", []string{"docs/a.md"}, []string{"docs/x/a.md", "x/docs/a.md", "docs"}},
		{"/*", []string{"a.md"}, []string{"x/a.md"}},
		{"apps/", []string{"apps/a", "x/apps/y/a"}, []string{"apps", "myapps/a"}},
		{"apps", []string{"apps", "apps/a", "x/apps/a"}, []string{"apps2"}},
		{"/docs/", []string{"docs/a", "docs/x/a"}, []string{"x/docs/a"}},
		{"/apps/github", []string{"apps/github", "apps/github/x/a"}, []string{"apps/githubs", "x/apps/github"}},
		{"**/logs", []string{"logs", "logs/a", "build/logs/a", "deeply/nested/logs/x/a"}, []string{"logs2/a"}},
		{"a/**/z", []string{"a/z", "a/b/z", "a/b/c/z/in"}, []string{"b/a/z", "az"}},
		{"a/**", []string{"a/b", "a/b/c"}, []string{"a", "x/a/b"}},
		{"**", []string{"a", "a/b"}, nil},
		{"/a/*/c", []string{"a/b/c"}, []string{"a/c", "a/b/b/c"}},
		{"a?c", []string{"abc", "x/aéc"}, []string{"a/c", "ac"}},
		{`my\ file`, []string{"my file"}, []string{"my"}},
		{`a\*`, []string{"a*"}, []string{"ab"}},
		{"a.b+(c)", []string{"a.b+(c)"}, []string{"aXb+(c)"}},
	} {
		f := codeowners.Parse(tt.pattern + " @o")
		if len(f.Errors()) != 0 {
			t.Errorf("%s: errors %+v", tt.pattern, f.Errors())
		}
		for _, p := range tt.owns {
			if _, ok := f.Match(p); !ok {
				t.Errorf("%s doesn't own %s", tt.pattern, p)
			}
		}
		for _, p := range tt.isnt {
			if _, ok := f.Match(p); ok {
				t.Errorf("%s owns %s", tt.pattern, p)
			}
		}
	}
}

// example is the file of GitHub's page, "About code owners", without most of
// its comments; its last lines come from the two examples below it.
const example = `# This is a comment.
# Each line is a file pattern followed by one or more owners.
*       @global-owner1 @global-owner2
*.js    @js-owner #This is an inline comment.
*.go docs@example.com
*.txt @octo-org/octocats
/build/logs/ @doctocat
docs/* docs@example.com
apps/ @octocat
/docs/ @doctocat
/scripts/ @doctocat @octocat
**/logs @octocat
/apps/ @octocat
/apps/github
`

// TestExampleFile asks GitHub's own example who owns what.
func TestExampleFile(t *testing.T) {
	t.Parallel()
	f := codeowners.Parse(example)
	if len(f.Errors()) != 0 {
		t.Fatalf("errors %+v", f.Errors())
	}
	for path, want := range map[string][]string{
		"README.md":           {"@global-owner1", "@global-owner2"},
		"web/a.js":            {"@js-owner"},
		"main.go":             {"docs@example.com"},
		"notes.txt":           {"@octo-org/octocats"},
		"build/logs/a.txt":    {"@octocat"}, // **/logs comes later
		"docs/a.md":           {"@doctocat"},
		"docs/x/a.md":         {"@doctocat"},
		"x/apps/a.go":         {"@octocat"},
		"scripts/run.sh":      {"@doctocat", "@octocat"},
		"deeply/nested/logs":  {"@octocat"},
		"apps/web/a":          {"@octocat"},
		"apps/github/main.go": nil, // a line with no owners
	} {
		r, ok := f.Match(path)
		got := make([]string, 0, len(r.Owners))
		for _, o := range r.Owners {
			got = append(got, o.Text)
		}
		if !ok || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v, want %v", path, ok, got, want)
		}
	}
}

func TestOwners(t *testing.T) {
	t.Parallel()
	f := codeowners.Parse("a\t@alice  @acme/core-team me@example.com\r\n")
	want := []codeowners.Owner{
		{Kind: codeowners.User, Text: "@alice", Column: 3, Name: "alice"},
		{Kind: codeowners.Team, Text: "@acme/core-team", Column: 11, Org: "acme", Name: "core-team"},
		{Kind: codeowners.Email, Text: "me@example.com", Column: 27, Name: "me@example.com"},
	}
	if len(f.Rules()) != 1 || !slices.Equal(f.Rules()[0].Owners, want) {
		t.Fatalf("rules %+v, errors %+v", f.Rules(), f.Errors())
	}
	if f := codeowners.Parse("\n  # x\n#a @b\n"); len(f.Rules())+len(f.Errors()) != 0 {
		t.Errorf("comments: %+v", f)
	}
}

// TestBotOwner: an App's bot is no owner, and takes its whole line with it, so
// an earlier line has the file.
func TestBotOwner(t *testing.T) {
	t.Parallel()
	f := codeowners.Parse("* @alice\n*.go @carol @helper[bot]\n")
	if r, ok := f.Match("a.go"); !ok || len(r.Owners) != 1 || r.Owners[0].Name != "alice" {
		t.Errorf("a.go is %+v's", r)
	}
	if e := f.Errors(); len(e) != 1 || e[0].Kind != codeowners.KindOwner || e[0].Line != 2 || e[0].Column != 13 {
		t.Errorf("errors %+v", e)
	}
}

// TestErrors is the example of codeowners/errors in GitHub's REST description,
// the example in its schema, and the syntax its docs say doesn't work.
func TestErrors(t *testing.T) {
	t.Parallel()
	text := "* @monalisa\n\n***/*.rb @monalisa\n\n\n\n*.txt docs@\n* user\n/ @monalisa\n" +
		"!a @b\n\\#a @b\na[bc] @b\na\\\n* @b @a/b/c\né x @b\n*.ok\n"
	f := codeowners.Parse(text)
	type is struct {
		line, column int
		kind, msg    string
	}
	got := make([]is, 0, len(f.Errors()))
	for _, e := range f.Errors() {
		got = append(got, is{e.Line, e.Column, e.Kind, e.Message()})
	}
	want := []is{
		{3, 1, "Invalid pattern", "Invalid pattern on line 3: Did you mean `**/*.rb`?\n\n  ***/*.rb @monalisa\n  ^"},
		{7, 7, "Invalid owner", "Invalid owner on line 7:\n\n  *.txt docs@\n        ^"},
		{8, 3, "Invalid owner", "Invalid owner on line 8:\n\n  * user\n    ^"},
		{9, 1, "Invalid pattern", "Invalid pattern on line 9: The pattern `/` will never match anything, did you mean `*` instead?\n\n  / @monalisa\n  ^"},
		{10, 1, "Invalid pattern", "Invalid pattern on line 10:\n\n  !a @b\n  ^"},
		{11, 1, "Invalid pattern", "Invalid pattern on line 11:\n\n  \\#a @b\n  ^"},
		{12, 1, "Invalid pattern", "Invalid pattern on line 12:\n\n  a[bc] @b\n  ^"},
		{13, 1, "Invalid pattern", "Invalid pattern on line 13:\n\n  a\\\n  ^"},
		{14, 6, "Invalid owner", "Invalid owner on line 14:\n\n  * @b @a/b/c\n       ^"},
		{15, 3, "Invalid owner", "Invalid owner on line 15:\n\n  é x @b\n    ^"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
	// The lines with an error are skipped, and the others hold.
	if len(f.Rules()) != 2 {
		t.Errorf("rules %+v", f.Rules())
	}
	if r, _ := f.Match("x"); r.Line != 1 {
		t.Errorf("x is line %d's", r.Line)
	}
}

func TestUnknownOwner(t *testing.T) {
	t.Parallel()
	r := codeowners.Parse("* @nobody @acme/none").Rules()[0]
	want := "Unknown owner on line 1: make sure the team @acme/none exists, is publicly visible, and has write access to the repository\n\n" +
		"  * @nobody @acme/none\n            ^"
	if got := r.Unknown(r.Owners[1]).Message(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := r.Unknown(r.Owners[0]).Suggestion; got != "make sure @nobody exists and has write access to the repository" {
		t.Errorf("got %q", got)
	}
}
