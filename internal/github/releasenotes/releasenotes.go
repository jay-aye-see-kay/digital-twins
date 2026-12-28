// Package releasenotes writes a release's generated notes
// (docs/domain-releases.md#generated-notes): "a list of merged pull requests, a
// list of contributors to the release, and a link to a full changelog", as
// GitHub's "Automatically generated release notes" says, in the words and the
// layout that the notes of public repositories were seen to have. A
// repository's .github/release.yml sorts the pull requests into categories
// and leaves some out.
package releasenotes

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/go-faster/yaml"
)

// ErrConfig means a configuration file isn't one the twin can read as
// GitHub's page describes it. What GitHub makes of such a file isn't
// documented.
var ErrConfig = errors.New("not a release notes configuration")

// Pull is a merged pull request of the release.
type Pull struct {
	Number int
	Title  string
	// Author is its author's login, a bot's with its "[bot]".
	Author string
	// URL is its page on github.com.
	URL    string
	Labels []string
	// First says it is its author's first merged pull request in the
	// repository.
	First bool
}

// Exclusion is what leaves a pull request out: any of the labels, or an
// author.
type Exclusion struct {
	Labels  []string `yaml:"labels"`
	Authors []string `yaml:"authors"`
}

// Category is a titled list of the pull requests that have one of its labels,
// "*" for those that no category before it took.
type Category struct {
	Title   string    `yaml:"title"`
	Labels  []string  `yaml:"labels"`
	Exclude Exclusion `yaml:"exclude"`
}

// Config is a .github/release.yml: its `changelog`.
type Config struct {
	Exclude    Exclusion  `yaml:"exclude"`
	Categories []Category `yaml:"categories"`
}

// ParseConfig reads a configuration file. An option the page doesn't list,
// or a category without its title or its labels ("Required"), is ErrConfig.
func ParseConfig(text string) (Config, error) {
	var file struct {
		Changelog Config `yaml:"changelog"`
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	dec.KnownFields(true)
	if err := dec.Decode(&file); err != nil && !errors.Is(err, io.EOF) {
		return Config{}, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	for i, c := range file.Changelog.Categories {
		if c.Title == "" || len(c.Labels) == 0 {
			return Config{}, fmt.Errorf("%w: category %d has no title or no labels, which are required", ErrConfig, i+1)
		}
	}
	return file.Changelog, nil
}

// excludes reports whether a pull request is left out.
func (e Exclusion) excludes(p Pull) bool {
	if slices.ContainsFunc(e.Authors, func(a string) bool { return sameLogin(a, p.Author) }) {
		return true
	}
	return slices.ContainsFunc(e.Labels, func(l string) bool { return hasLabel(p, l) })
}

// botSuffix ends a bot's login, which the notes and a configuration leave off.
const botSuffix = "[bot]"

func sameLogin(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, botSuffix), strings.TrimSuffix(b, botSuffix))
}

func hasLabel(p Pull, label string) bool {
	return slices.ContainsFunc(p.Labels, func(l string) bool { return strings.EqualFold(l, label) })
}

// takes reports whether a category takes a pull request that none before it
// took.
func (c Category) takes(p Pull) bool {
	if c.Exclude.excludes(p) {
		return false
	}
	return slices.ContainsFunc(c.Labels, func(l string) bool { return l == "*" || hasLabel(p, l) })
}

// Name is the generated name of a release: its tag's.
func Name(tag string) string { return tag }

// Body is the generated notes of a release of tag in the repository whose
// page is repoURL, with the merged pull requests since previous in the order
// given, "" for a release with no tag before it.
//
//	## What's Changed
//	* Title by @author in https://github.com/o/r/pull/1
//
//	## New Contributors
//	* @author made their first contribution in https://github.com/o/r/pull/1
//
//	**Full Changelog**: https://github.com/o/r/compare/v1.0.0...v1.1.0
func Body(repoURL, tag, previous string, pulls []Pull, cfg Config) string {
	shown := slices.DeleteFunc(slices.Clone(pulls), cfg.Exclude.excludes)
	var sections []string
	if changed := changes(shown, cfg.Categories); changed != "" {
		sections = append(sections, "## What's Changed\n"+changed)
	}
	var first []string
	seen := map[string]bool{}
	for _, p := range shown {
		if p.First && !seen[strings.ToLower(p.Author)] {
			seen[strings.ToLower(p.Author)] = true
			first = append(first, "* "+mention(p.Author)+" made their first contribution in "+p.URL)
		}
	}
	if len(first) > 0 {
		sections = append(sections, "## New Contributors\n"+strings.Join(first, "\n"))
	}
	log := repoURL + "/commits/" + tag
	if previous != "" {
		log = repoURL + "/compare/" + previous + "..." + tag
	}
	return strings.Join(append(sections, "**Full Changelog**: "+log), "\n\n")
}

// changes are the lines of the pull requests, under their categories if there
// are any: each under the first that takes it, and under none if none does.
func changes(pulls []Pull, categories []Category) string {
	if len(categories) == 0 {
		return lines(pulls)
	}
	var out []string
	left := pulls
	for _, c := range categories {
		var mine, rest []Pull
		for _, p := range left {
			if c.takes(p) {
				mine = append(mine, p)
			} else {
				rest = append(rest, p)
			}
		}
		left = rest
		if len(mine) > 0 {
			out = append(out, "### "+c.Title+"\n"+lines(mine))
		}
	}
	return strings.Join(out, "\n")
}

func lines(pulls []Pull) string {
	out := make([]string, len(pulls))
	for i, p := range pulls {
		out[i] = "* " + p.Title + " by " + mention(p.Author) + " in " + p.URL
	}
	return strings.Join(out, "\n")
}

// mention is an author as the notes name one: a bot without its "[bot]".
func mention(login string) string { return "@" + strings.TrimSuffix(login, botSuffix) }
