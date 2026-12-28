package releasenotes_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/releasenotes"
)

const repo = "https://github.com/acme/api"

func pulls() []releasenotes.Pull {
	return []releasenotes.Pull{
		{Number: 3, Title: "Add a feature", Author: "alice", URL: repo + "/pull/3", Labels: []string{"enhancement"}},
		{Number: 5, Title: "Bump a dependency", Author: "dependabot[bot]", URL: repo + "/pull/5", Labels: []string{"dependencies"}, First: true},
		{Number: 6, Title: "Fix a bug", Author: "bob", URL: repo + "/pull/6", First: true},
		{Number: 7, Title: "Fix another", Author: "bob", URL: repo + "/pull/7", Labels: []string{"Skip-Changelog"}},
	}
}

// The notes as public repositories have them: the pull requests, who is new, and
// the range (card 361).
func TestBody(t *testing.T) {
	t.Parallel()
	got := releasenotes.Body(repo, "v1.1.0", "v1.0.0", pulls(), releasenotes.Config{})
	want := `## What's Changed
* Add a feature by @alice in https://github.com/acme/api/pull/3
* Bump a dependency by @dependabot in https://github.com/acme/api/pull/5
* Fix a bug by @bob in https://github.com/acme/api/pull/6
* Fix another by @bob in https://github.com/acme/api/pull/7

## New Contributors
* @dependabot made their first contribution in https://github.com/acme/api/pull/5
* @bob made their first contribution in https://github.com/acme/api/pull/6

**Full Changelog**: https://github.com/acme/api/compare/v1.0.0...v1.1.0`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got, want := releasenotes.Body(repo, "v1.0.0", "", nil, releasenotes.Config{}), "**Full Changelog**: https://github.com/acme/api/commits/v1.0.0"; got != want {
		t.Errorf("a first release with no pull request: %q, want %q", got, want)
	}
	if releasenotes.Name("v1.1.0") != "v1.1.0" {
		t.Error("the name isn't the tag")
	}
}

// A configuration leaves pull requests out, and sorts the rest: each under the
// first category that takes it, and under none if none does.
func TestConfig(t *testing.T) { //nolint:funlen // one configuration with every option, then the refusals
	t.Parallel()
	cfg, err := releasenotes.ParseConfig(`# .github/release.yml
changelog:
  exclude:
    labels:
      - skip-changelog
    authors:
      - nobody
  categories:
    - title: Features 🎉
      labels:
        - enhancement
        - feature
    - title: Dependencies
      labels: [dependencies]
      exclude:
        authors: [renovate]
    - title: Nothing here
      labels: [nothing]
    - title: Other Changes
      labels:
        - "*"
      exclude:
        authors: [dependabot]
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `## What's Changed
### Features 🎉
* Add a feature by @alice in https://github.com/acme/api/pull/3
### Dependencies
* Bump a dependency by @dependabot in https://github.com/acme/api/pull/5
### Other Changes
* Fix a bug by @bob in https://github.com/acme/api/pull/6

## New Contributors
* @dependabot made their first contribution in https://github.com/acme/api/pull/5
* @bob made their first contribution in https://github.com/acme/api/pull/6

**Full Changelog**: https://github.com/acme/api/compare/v1.0.0...v1.1.0`
	if got := releasenotes.Body(repo, "v1.1.0", "v1.0.0", pulls(), cfg); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// Without a catch-all, what no category takes isn't listed.
	only, err := releasenotes.ParseConfig("changelog:\n  categories:\n    - title: Features\n      labels: [enhancement]\n")
	if err != nil {
		t.Fatal(err)
	}
	wantOnly := "## What's Changed\n### Features\n* Add a feature by @alice in https://github.com/acme/api/pull/3\n\n" +
		"## New Contributors\n* @dependabot made their first contribution in https://github.com/acme/api/pull/5\n* @bob made their first contribution in https://github.com/acme/api/pull/6\n\n" +
		"**Full Changelog**: https://github.com/acme/api/compare/v1.0.0...v1.1.0"
	if got := releasenotes.Body(repo, "v1.1.0", "v1.0.0", pulls(), only); got != wantOnly {
		t.Errorf("got:\n%s\nwant:\n%s", got, wantOnly)
	}
	for name, text := range map[string]string{
		"an option the page doesn't have": "changelog:\n  include: [a]\n",
		"a category without a title":      "changelog:\n  categories:\n    - labels: [a]\n",
		"a category without labels":       "changelog:\n  categories:\n    - title: A\n",
		"what isn't YAML":                 "changelog: [\n",
	} {
		if _, err := releasenotes.ParseConfig(text); !errors.Is(err, releasenotes.ErrConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if cfg, err := releasenotes.ParseConfig(""); err != nil || len(cfg.Categories) != 0 {
		t.Errorf("an empty file: %v %v", cfg, err)
	}
}
