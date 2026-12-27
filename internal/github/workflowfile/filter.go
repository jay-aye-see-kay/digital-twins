package workflowfile

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The filters of `on.push`, `on.pull_request` and `on.merge_group`, and the commit
// messages that skip a run (docs/actions.md#filters), by the page's "Filter pattern cheat
// sheet" and "Skipping workflow runs".

// ErrPattern is a filter's pattern whose meaning no page settles, by the name of a refusal's
// reason. The error has the pattern.
var ErrPattern = errors.New("pattern-unclear")

// Event names the ones that the twin starts runs for.
const (
	EventPush         = "push"
	EventDispatch     = eventDispatch
	EventRepoDispatch = eventRepoDispatch
	EventPull         = eventPull
	EventPullTarget   = eventPullTarget
	EventSchedule     = eventSchedule
	EventMergeGroup   = "merge_group"
)

// HasType says that the trigger is for an activity of its event. One that names none is for
// the event's default ones: `opened`, `synchronize` and `reopened` of a pull request's, and
// any of another's (documented).
func (t Trigger) HasType(activity string) bool {
	types := t.Types
	if types == nil {
		if t.Event != eventPull && t.Event != eventPullTarget {
			return true
		}
		types = []string{"opened", "synchronize", "reopened"}
	}
	return slices.Contains(types, activity)
}

// Branch says that the trigger's filters let in a branch: the one pushed, or the one that a
// pull request or a merge group is into. "If you define only tags/tags-ignore or only
// branches/branches-ignore, the workflow won't run for events affecting the undefined Git
// ref."
func (t Trigger) Branch(name string) (bool, error) {
	if t.Branches == nil && t.BranchesIgnore == nil {
		return t.Tags == nil && t.TagsIgnore == nil, nil
	}
	return passes(t.Branches, t.BranchesIgnore, name)
}

// Tag is Branch for a tag. "Path filters are not evaluated for pushes of tags."
func (t Trigger) Tag(name string) (bool, error) {
	if t.Tags == nil && t.TagsIgnore == nil {
		return t.Branches == nil && t.BranchesIgnore == nil, nil
	}
	return passes(t.Tags, t.TagsIgnore, name)
}

// FiltersPaths says that the trigger looks at which files changed.
func (t Trigger) FiltersPaths() bool { return t.Paths != nil || t.PathsIgnore != nil }

// Changed says that the path filters let in a change of these files: at least one that
// `paths` matches, or that `paths-ignore` doesn't. "If there are no files changed, the
// workflow will not run."
func (t Trigger) Changed(files []string) (bool, error) {
	if !t.FiltersPaths() {
		return true, nil
	}
	only, err := patternsOf(t.Paths, true)
	if err != nil {
		return false, err
	}
	ignore, err := patternsOf(t.PathsIgnore, false)
	if err != nil {
		return false, err
	}
	for _, file := range files {
		if t.Paths != nil && only.match(file) || t.PathsIgnore != nil && !ignore.match(file) {
			return true, nil
		}
	}
	return false, nil
}

func passes(only, ignore []string, name string) (bool, error) {
	if only != nil {
		list, err := patternsOf(only, true)
		return err == nil && list.match(name), err
	}
	list, err := patternsOf(ignore, false)
	return err == nil && !list.match(name), err
}

type pattern struct {
	not  bool
	text *regexp.Regexp
}

type patternList []pattern

// match asks the patterns one after the other: "A matching negative pattern (prefixed with
// !) after a positive match will exclude", and one without after that include again.
func (l patternList) match(name string) bool {
	in := false
	for _, p := range l {
		if in == p.not && p.text.MatchString(name) {
			in = !p.not
		}
	}
	return in
}

// patternsOf reads a filter. Only one that says what it lets in has patterns with a `!`:
// what one does among those to ignore isn't documented.
func patternsOf(texts []string, negates bool) (patternList, error) {
	out := make(patternList, 0, len(texts))
	for _, text := range texts {
		rest, not := strings.CutPrefix(text, "!")
		if not && !negates {
			return nil, fmt.Errorf("%w: %q among those to ignore", ErrPattern, text)
		}
		expr, err := expression(rest)
		if err != nil {
			return nil, err
		}
		compiled, err := regexp.Compile(expr)
		if err != nil {
			return nil, fmt.Errorf("%w: %q", ErrPattern, text)
		}
		out = append(out, pattern{not, compiled})
	}
	return out, nil
}

// expression is a pattern as a regular expression. It matches the whole name: "Path
// patterns must match the whole path, and start from the repository's root."
func expression(text string) (string, error) {
	unclear := func(why string) (string, error) { return "", fmt.Errorf("%w: %q: %s", ErrPattern, text, why) }
	var out strings.Builder
	out.WriteString(`^(?s:`)
	runes := []rune(text)
	one := false // the last thing written is one character, which `?` and `+` may repeat
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch c {
		case '*':
			stars, length := anyOf(runes, i)
			out.WriteString(stars)
			i += length - 1
			one = false
		case '?', '+':
			if !one {
				return unclear("`" + string(c) + "` has no character before it")
			}
			out.WriteRune(c)
			one = false
		case '[':
			class, ended := brackets(runes[i+1:])
			if !ended {
				return unclear("its `[]` has something other than letters, digits and their ranges")
			}
			out.WriteString(`[` + class + `]`)
			i += len(class) + 1
			one = true
		case ']':
			return unclear("`]` without a `[`")
		case '\\':
			if i++; i == len(runes) {
				return unclear("it ends with `\\`")
			}
			out.WriteString(regexp.QuoteMeta(string(runes[i])))
			one = true
		default:
			out.WriteString(regexp.QuoteMeta(string(c)))
			one = true
		}
	}
	out.WriteString(`)$`)
	return out.String(), nil
}

// anyOf is what the stars at a place match, and how many characters say so.
func anyOf(text []rune, at int) (expr string, length int) {
	end := at
	for end < len(text) && text[end] == '*' {
		end++
	}
	switch {
	case end-at == 1:
		return `[^/]*`, 1
	case end < len(text) && text[end] == '/' && (at == 0 || text[at-1] == '/'):
		// `**/README.md` matches README.md, and `docs/**/*.md` docs/README.md.
		return `(?:.*/)?`, end - at + 1
	}
	return `.*`, end - at
}

// brackets reads what follows a `[` up to its `]`: "Ranges can only include a-z, A-Z, and
// 0-9".
func brackets(text []rune) (class string, ok bool) {
	alnum := func(c rune) bool {
		return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	for i := 0; i < len(text); i++ {
		switch {
		case text[i] == ']':
			return string(text[:i]), i > 0
		case !alnum(text[i]):
			return "", false
		case i+2 < len(text) && text[i+1] == '-' && alnum(text[i+2]):
			i += 2
		}
	}
	return "", false
}

// Skips says that a commit's message keeps `push` and `pull_request` from starting runs:
// it has one of the five texts, or ends with the trailer `skip-checks: true` after two empty
// lines. The texts are taken as they are written, in lower case (believed).
func Skips(message string) bool {
	for _, text := range []string{"[skip ci]", "[ci skip]", "[no ci]", "[skip actions]", "[actions skip]"} {
		if strings.Contains(message, text) {
			return true
		}
	}
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(message, "\r\n", "\n"), "\n "), "\n")
	last := len(lines) - 1
	if lines[last] != "skip-checks:true" && lines[last] != "skip-checks: true" {
		return false
	}
	first := last // of the trailers
	for first > 0 && strings.TrimSpace(lines[first-1]) != "" {
		first--
	}
	return first >= 2 && strings.TrimSpace(lines[first-2]) == ""
}

// TriggersOf reads only what starts a workflow, for a file that isn't read whole. ok is
// false if that can't be read either.
func TriggersOf(text []byte) (triggers []Trigger, ok bool) {
	r := &reader{}
	root, ok := r.parse(text)
	if !ok || root.kind != KindMap {
		return nil, false
	}
	p := place{value: root}
	on, _ := p.get("on")
	triggers = r.triggers(p, place{value: on, at: "on"})
	return triggers, !slices.ContainsFunc(r.refusals, func(why Refusal) bool {
		return why.At == "on" || strings.HasPrefix(why.At, "on.") || strings.HasPrefix(why.At, "on[")
	})
}

// Workflow says that a `workflow_run` trigger is for the runs of a workflow, by its name.
// One that names none, which the pages don't have, is for any.
func (t Trigger) Workflow(name string) (bool, error) {
	if t.Workflows == nil {
		return true, nil
	}
	return passes(t.Workflows, nil, name)
}
