package pipedomain

import (
	"strings"
	"testing"
)

// TestSlugs has every example of the page, "Deriving a pipeline slug from the
// pipeline's name" (https://buildkite.com/docs/apis/rest-api/pipelines), and what its
// steps say of a few more.
func TestSlugs(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		// The page's.
		"Hello there friend":    "hello-there-friend",
		"Hello    There Friend": "hello-there-friend",
		"team/frontend/web":     "team-frontend-web",
		"Q&A bot":               "q-and-a-bot",
		"100% coverage":         "100-percent-coverage",
		"my_service (staging)":  "my-service-staging",
		"Résumé builder":        "resume-builder",
		"Hello there friend!":   "hello-there-friend",
		"Deploy $ app":          "deploy-dollars-app",
		"Deploy $5 app":         "deploy-5-dollars-app",
		"Deploy $5.25 app":      "deploy-5-dollars-25-cents-app",
		"Deploy $5-app":         "deploy-$5-app",
		"frontend.web":          "frontend-dot-web",
		"%%":                    "percent-percent",
		"it's":                  "its",
		"a🦄b":                   "a-b",
		"a♥b":                   "ab",
		"Build 1,000":           "build-1000",
		"New Pipeline":          "new-pipeline",
		"My Pipeline X":         "my-pipeline-x",
		"wait...what":           "wait-dot-dot-dot-what",
		"The U.S. build":        "the-us-build",
		// By its steps.
		"C++ & C#":                 "c-plus-plus-and-c-number",
		`a@b*c=d\e`:                "a-at-b-star-c-equals-d-slash-e",
		":rocket: Deploy [prod]|~": "rocket-deploy-prod",
		"--A--b--":                 "a-b",
		"v1.2.3":                   "v1-dot-2-dot-3",
		"v1. 2":                    "v1-2",
		"....":                     "dot-dot-dot",
		"$ $5":                     "dollars-5-dollars",
		"Deploy $5, now":           "deploy-$5-now",
		"1,000,000, or so":         "1000000-or-so",
		"5' tall, 'quoted'":        "5-tall-quoted",
		"a\tb\u00a0c":              "a-b-c",
		"!!!":                      "",
		"J. Smith's":               "j-smiths",
		"node.js":                  "node-dot-js",
	} {
		if got, unclear := deriveSlug(name); got != want || unclear != "" {
			t.Errorf("%q is %q, want %q; unclear: %q", name, got, want, unclear)
		}
	}
	for name, what := range map[string]string{
		"straße": "'ß'", "東京": "'東'", "it’s": "'’'", "U.S.A today": "abbreviation", "Deploy $1,000 app": "amount", "☃": "'☃'",
	} {
		if got, unclear := deriveSlug(name); got != "" || !strings.Contains(unclear, what) {
			t.Errorf("%q is %q, and %q isn't settled; want %s not to be", name, got, unclear, what)
		}
	}
}

// TestSlugThatIsTaken: "appends -1 to the slug. If that slug is also in use, tries -2,
// -3, and so on". A slug that was given is no such case.
func TestSlugThatIsTaken(t *testing.T) {
	t.Parallel()
	taken := Taken{Names: map[string]bool{"Hello there friend": true}, Slugs: map[string]bool{"hello-there-friend": true, "a": true, "a-1": true, "a-2": true, "b-1": true}}
	long := strings.Repeat("x", maxSlug)
	taken.Slugs[long] = true
	for _, c := range []struct {
		given      *string
		name, want string
		refused    string
	}{
		{nil, "Hello there friend!", "hello-there-friend-1", ""},
		{nil, "A", "a-3", ""},
		{nil, "B", "b", ""},
		{nil, "Deploy $5-app", "deploy-$5-app", "gives a slug that can only contain"},
		{nil, "!!!", "", "gives a slug that can't be blank"},
		{nil, "Deploy$app", "deploy$app", "gives a slug that can only contain"},
		{nil, "$$", "$$", "gives a slug that can only contain"},
		{nil, "Tests", "tests", "gives a slug that is reserved"},
		{nil, "Test Engine!", "test-engine", "gives a slug that is reserved"},
		{new("suites"), "Other", "suites", "is reserved"},
		{nil, long[1:], long[1:], ""},
		{nil, long, long + "-1", "gives a slug that is too long"}, // "Slugs are not truncated"
		{nil, long + "x", long + "x", "gives a slug that is too long"},
		{new("mine"), "A", "mine", ""},
		{new("Mine-2"), "A", "Mine-2", ""},
		{new("a"), "Other", "a", WordsTaken},
		{new("-a"), "Other", "-a", "can only contain"},
		{new("a_b"), "Other", "a_b", "can only contain"},
		{new(""), "Other", "", WordsBlank},
	} {
		got, refusals := resolveSlug(c.given, c.name, taken)
		words := ""
		if len(refusals) > 0 {
			words = refusals[0].Words
		}
		if got != c.want || !strings.HasPrefix(words, c.refused) || (words == "") != (c.refused == "") {
			t.Errorf("%q: %q and %q, want %q and %q", c.name, got, words, c.want, c.refused)
		}
	}
}

func TestGitHubRepository(t *testing.T) {
	t.Parallel()
	for url, want := range map[string]string{
		"git@github.com:acme-inc/my-pipeline.git": "acme-inc/my-pipeline",
		"git@github.com/org/repo.git":             "org/repo", // an example of the page
		"https://github.com/acme/api":             "acme/api",
		"https://x:y@github.com/acme/api.js.git/": "acme/api.js",
		"ssh://git@github.com/acme/api.git":       "acme/api",
		"git://github.com/acme/api.git":           "acme/api",
		"git@gitlab.com:acme/api.git":             "",
		"https://github.com.evil.test/acme/api":   "",
		"https://github.com/acme":                 "",
		"https://evil.test/git@github.com:a/b":    "",
		"github.com/acme/api":                     "",
	} {
		if got, ok := GitHubRepository(url); got != want || ok != (want != "") {
			t.Errorf("%s: %q, %t", url, got, ok)
		}
	}
}
