package jobrunner

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// A `uses:` step (docs/actions-runner.md#uses): the runner's own checkout for
// actions/checkout, and a refusal by name for every other action.

// used is what a step that uses an action has as it runs.
type used struct {
	scope   workflowplan.Scope
	env     pairs
	environ []string
	files   map[string]string
	outputs *workflowplan.Value
}

func (j *running) use(ctx context.Context, s *ranStep, step fileStep, u used) error {
	with := map[string]string{}
	for _, p := range step.With {
		value, why := u.scope.Text(p.value)
		if why != nil {
			return fmt.Errorf("%w: the input `%s`: %s", ErrStep, p.name, why[0])
		}
		with[p.name] = value
	}
	fmt.Fprintf(&s.log, "##[group]Run %s\n", step.Uses)
	if len(step.With) > 0 {
		fmt.Fprintln(&s.log, "with:")
		for _, p := range step.With {
			fmt.Fprintf(&s.log, "  %s: %s\n", p.name, with[p.name])
		}
	}
	fmt.Fprintln(&s.log, "##[endgroup]")
	a, err := j.fetch(ctx, string(step.Uses))
	if errors.Is(err, errNoAction) { // the runner's own, where the twin hasn't the action
		const own = "The runner's own %s, in place of %s (docs/actions-runner.md#uses)\n"
		switch name, _, _ := strings.Cut(strings.ToLower(string(step.Uses)), "@"); name {
		case "actions/checkout":
			fmt.Fprintf(&s.log, own, "checkout", step.Uses)
			return j.checkout(ctx, s, with, u.scope, u.environ)
		case "actions/upload-artifact":
			fmt.Fprintf(&s.log, own, "upload", step.Uses)
			return j.upload(ctx, s, with, u)
		case "actions/download-artifact":
			fmt.Fprintf(&s.log, own, "download", step.Uses)
			return j.download(ctx, s, with, u)
		}
	}
	if err != nil {
		return err
	}
	return j.act(ctx, s, step, a, with, u)
}

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// asked is what a checkout was asked for, by the action's inputs.
type asked struct {
	repository, ref, sha, dir, token string
	depth                            int
	tags, persist                    bool
}

// checkoutOf reads the inputs of actions/checkout, and refuses one that the runner's own
// checkout doesn't do, by name.
func (j *running) checkoutOf(with map[string]string, scope workflowplan.Scope) (a asked, err error) {
	input := func(name, otherwise string) string {
		if v, ok := with[name]; ok && v != "" {
			return v
		}
		return otherwise
	}
	known := []string{"repository", "ref", "token", "path", "fetch-depth", "fetch-tags", "persist-credentials", "clean", "show-progress", "set-safe-directory"}
	for _, name := range slices.Sorted(maps.Keys(with)) {
		if !slices.Contains(known, name) {
			return a, fmt.Errorf("%w: the input `%s` of actions/checkout: its own checkout takes %s", ErrStep, name, strings.Join(known, ", "))
		}
	}
	github := func(property string) string {
		v, why := scope.Text("${{ github." + property + " }}")
		if why != nil && err == nil {
			err = fmt.Errorf("%w: a checkout of a run whose `github.%s` the twin doesn't know: %s", ErrStep, property, why[0])
		}
		return v
	}
	own := github("repository")
	a.repository, a.ref, a.token = input("repository", own), with["ref"], input("token", j.token.Token)
	if a.ref == "" && strings.EqualFold(a.repository, own) {
		a.ref, a.sha = github("ref"), github("sha")
	}
	if err != nil {
		return a, err
	}
	if a.depth, err = strconv.Atoi(input("fetch-depth", "1")); err != nil || a.depth < 0 {
		return a, fmt.Errorf("%w: `fetch-depth: %s`", ErrStep, with["fetch-depth"])
	}
	a.dir = filepath.Join(j.workspace, with["path"])
	if rel, err := filepath.Rel(j.workspace, a.dir); err != nil || strings.HasPrefix(rel, "..") {
		return a, fmt.Errorf("%w: `path: %s`, which isn't under the workspace", ErrStep, with["path"])
	}
	a.tags, a.persist = input("fetch-tags", "false") == yes, input("persist-credentials", yes) == yes
	return a, nil
}

// checkout is the runner's stand-in for actions/checkout: the commit of the run, or the
// ref that is asked for, fetched with git and the job's token into the workspace.
func (j *running) checkout(ctx context.Context, s *ranStep, with map[string]string, scope workflowplan.Scope, environ []string) error {
	a, err := j.checkoutOf(with, scope)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.dir, 0o750); err != nil {
		return fmt.Errorf("%w: %w", ErrSetting, err)
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + a.token))
	j.masks = append(j.masks, a.token, basic)
	const config, local, credential = "config", "--local", "/.extraheader"
	steps := [][]string{
		{"init", "--quiet", "."},
		{config, "--global", "--add", "safe.directory", a.dir},
		{"remote", "add", "origin", serverURL + "/" + a.repository},
		{config, local, "gc.auto", "0"},
		{config, local, "http." + serverURL + credential, "AUTHORIZATION: basic " + basic},
	}
	fetch := []string{"-c", "protocol.version=2", "fetch", "--prune", "--no-recurse-submodules"}
	if !a.tags {
		fetch = append(fetch, "--no-tags")
	}
	if a.depth > 0 {
		fetch = append(fetch, "--depth="+strconv.Itoa(a.depth))
	}
	fetch, then := fetched(append(fetch, "origin"), a.ref, a.sha)
	steps = append(steps, fetch, then)
	if !a.persist {
		steps = append(steps, []string{config, local, "--unset-all", "http." + serverURL + credential})
	}
	for _, args := range append(steps, []string{"log", "-1", "--format=%H"}) {
		fmt.Fprintf(&s.log, "[command]git %s\n", strings.Join(args, " "))
		if err := j.execute(ctx, s, a.dir, environ, 0, append([]string{"git"}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

// fetched adds to a fetch what it is of, and gives the checkout after it: the run's commit
// for its branch or tag, or a ref that was asked for, as actions/checkout fetches them.
func fetched(fetch []string, ref, sha string) (all, then []string) {
	const checkout, force = "checkout", "--force"
	branch, isBranch := strings.CutPrefix(ref, "refs/heads/")
	switch {
	case ref == "": // another repository's default branch
		return append(fetch, "+HEAD:refs/remotes/origin/HEAD"), []string{checkout, force, "--detach", "refs/remotes/origin/HEAD"}
	case sha != "" && isBranch:
		return append(fetch, "+"+sha+":refs/remotes/origin/"+branch), []string{checkout, force, "-B", branch, "refs/remotes/origin/" + branch}
	case sha != "" && strings.HasPrefix(ref, "refs/"):
		return append(fetch, "+"+sha+":"+ref), []string{checkout, force, ref}
	case fullSHA.MatchString(ref):
		return append(fetch, ref), []string{checkout, force, ref}
	case strings.HasPrefix(ref, "refs/"):
		return append(fetch, "+"+ref+":"+ref), []string{checkout, force, ref}
	}
	// A branch or a tag by its short name: whichever there is, as the action looks.
	return append(fetch, "+refs/heads/"+ref+"*:refs/remotes/origin/"+ref+"*", "+refs/tags/"+ref+"*:refs/tags/"+ref+"*"), []string{checkout, force, ref}
}
