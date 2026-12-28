package jobrunner

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-faster/yaml"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// Actions that a step uses (docs/actions-runner.md#uses): fetched as GitHub's runner fetches
// them, from the workspace or as an archive of a repository of the twin's, and run by what
// their action.yml says: a composite action's steps, or a JavaScript action with node.

// errNoAction is an action whose repository the twin doesn't have, or doesn't show the job.
var errNoAction = errors.New("the twin has no such action")

// usedAction is an action that was fetched: where it is, and its metadata.
type usedAction struct {
	uses            string
	dir             string
	repository, ref string // empty for one of the workspace
	meta            actionFile
}

// actionFile is what the runner reads of an action.yml.
type actionFile struct {
	Name   string `yaml:"name"`
	Inputs map[string]struct {
		Default *scalar `yaml:"default"`
	} `yaml:"inputs"`
	Outputs map[string]struct {
		Value scalar `yaml:"value"`
	} `yaml:"outputs"`
	Runs struct {
		Using  scalar     `yaml:"using"`
		Main   scalar     `yaml:"main"`
		Pre    scalar     `yaml:"pre"`
		Post   scalar     `yaml:"post"`
		PostIf scalar     `yaml:"post-if"`
		Steps  []fileStep `yaml:"steps"`
	} `yaml:"runs"`
}

var usesRemote = regexp.MustCompile(`^([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)((?:/[^@]+)?)@(.+)$`)

// fetch finds the action that a step uses. errNoAction is for one that the twin hasn't got.
func (j *running) fetch(ctx context.Context, uses string) (*usedAction, error) {
	a := &usedAction{uses: uses}
	switch m := usesRemote.FindStringSubmatch(uses); {
	case strings.HasPrefix(uses, "docker://"):
		return nil, fmt.Errorf("%w: `uses: %s`: an image isn't run", ErrStep, uses)
	case strings.HasPrefix(uses, "./"):
		a.dir = filepath.Join(j.workspace, uses)
		if rel, err := filepath.Rel(j.workspace, a.dir); err != nil || strings.HasPrefix(rel, "..") {
			return nil, fmt.Errorf("%w: `uses: %s`, which isn't in the workspace", ErrStep, uses)
		}
	case m == nil:
		return nil, fmt.Errorf("%w: `uses: %s`: want ./path, or owner/repo@ref with a path or none", ErrStep, uses)
	default:
		a.repository, a.ref = m[1]+"/"+m[2], m[4]
		root, err := j.archive(ctx, a.repository, a.ref)
		if err != nil {
			return nil, err
		}
		a.dir = filepath.Join(root, m[3])
	}
	for _, name := range []string{"action.yml", "action.yaml"} {
		text, err := os.ReadFile(filepath.Join(a.dir, name)) //nolint:gosec // G304: under the job's own folder
		if err != nil {
			continue
		}
		if err := yaml.Unmarshal(text, &a.meta); err != nil {
			return nil, fmt.Errorf("%w: the %s of `%s`: %w", ErrFile, name, uses, err)
		}
		return a, nil
	}
	if a.repository == "" {
		return nil, fmt.Errorf("%w: `%s` has no action.yml: did a step before check the repository out?", ErrFile, uses)
	}
	return nil, fmt.Errorf("%w: `%s` has no action.yml", ErrFile, uses)
}

// archive fetches a repository of the twin's at a ref, as GitHub's runner does an action's:
// the tarball of the API, with the job's token. It is fetched once a job.
func (j *running) archive(ctx context.Context, repository, ref string) (string, error) {
	key := repository + "@" + ref
	if dir, ok := j.actions[key]; ok {
		return dir, nil
	}
	// GitHub's runner fetches an action with a credential of its own, whatever the job's
	// token may do. Here: what is public with none, and else with the job's token.
	var res *http.Response
	for _, token := range []string{"", j.token.Token} {
		var err error
		if res, err = j.tarball(ctx, repository, ref, token); err != nil {
			return "", err
		}
		defer res.Body.Close() //nolint:errcheck // read to its end, or given up
		if res.StatusCode == http.StatusOK {
			break
		}
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusForbidden, http.StatusUnauthorized:
		return "", fmt.Errorf("%w: %w `%s`. A runner of GitHub's fetches an action from GitHub, and this one from the twin: push a copy of %s to the twin, public, with the ref %s",
			ErrStep, errNoAction, key, repository, ref)
	default:
		said, _ := io.ReadAll(io.LimitReader(res.Body, 1<<10))
		return "", fmt.Errorf("%w: the archive of `%s`: %d %s", ErrTwin, key, res.StatusCode, said)
	}
	dir := filepath.Join(j.dir, "_actions", strconv.Itoa(len(j.actions)+1))
	if err := untar(res.Body, dir); err != nil {
		return "", fmt.Errorf("the archive of `%s`: %w", key, err)
	}
	j.actions[key] = dir
	return dir, nil
}

// tarball asks the twin's API for a repository's archive at a ref.
func (j *running) tarball(ctx context.Context, repository, ref, token string) (*http.Response, error) {
	t := j.r.twin()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.base+"/repos/"+repository+"/tarball/"+ref, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTwin, err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := t.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTwin, err)
	}
	return res, nil
}

// untar unpacks a gzipped archive without its first folder, which names the commit.
func untar(from io.Reader, dir string) error {
	unzipped, err := gzip.NewReader(from)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrTwin, err)
	}
	for files := tar.NewReader(unzipped); ; {
		h, err := files.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrTwin, err)
		}
		_, name, _ := strings.Cut(h.Name, "/")
		to := filepath.Join(dir, name)
		if rel, err := filepath.Rel(dir, to); err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("%w: a file %q that isn't in it", ErrTwin, h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(to, 0o750)
		case tar.TypeReg:
			if err = os.MkdirAll(filepath.Dir(to), 0o750); err == nil {
				err = writeFile(to, files, h.FileInfo().Mode().Perm()&0o100 != 0)
			}
		case tar.TypeXGlobalHeader, tar.TypeXHeader:
		default:
			return fmt.Errorf("%w: %q, which is neither a file nor a folder", ErrStep, h.Name)
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrSetting, err)
		}
	}
}

func writeFile(path string, from io.Reader, executable bool) error {
	mode := os.FileMode(0o600)
	if executable {
		mode = 0o700
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode) //nolint:gosec // G304: a path under the job's own folder (untar)
	if err != nil {
		return err //nolint:wrapcheck // untar says what it is
	}
	const most = 1 << 30
	_, err = io.Copy(f, io.LimitReader(from, most))
	return errors.Join(err, f.Close())
}

// inputsOf are an action's inputs for a step: what `with` gives, else the default, which
// may be an expression. One that the action doesn't declare is given all the same, as
// GitHub's runner does with a warning, and one that is required and missing isn't refused:
// "Actions using required: true will not automatically return an error if the input is not
// specified" (documented).
func (j *running) inputsOf(s *ranStep, a *usedAction, with map[string]string, scope workflowplan.Scope) (pairs, error) {
	var out pairs
	for _, name := range slices.Sorted(maps.Keys(a.meta.Inputs)) {
		value, given := with[name]
		if def := a.meta.Inputs[name].Default; !given && def != nil {
			v, why := scope.Text(string(*def))
			if why != nil {
				return nil, fmt.Errorf("%w: the default of the input `%s` of `%s`: %s", ErrStep, name, a.uses, why[0])
			}
			value = v
		}
		out = append(out, pair{name, value})
	}
	for _, name := range slices.Sorted(maps.Keys(with)) {
		if !slices.ContainsFunc(out, func(p pair) bool { return strings.EqualFold(p.name, name) }) {
			fmt.Fprintf(&s.log, "##[warning]Unexpected input(s) '%s'\n", name)
			out = append(out, pair{name, with[name]})
		}
	}
	return out, nil
}

// act runs an action that was fetched.
func (j *running) act(ctx context.Context, s *ranStep, step fileStep, a *usedAction, with map[string]string, u used) error {
	inputs, err := j.inputsOf(s, a, with, u.scope)
	if err != nil {
		return err
	}
	switch using := string(a.meta.Runs.Using); using {
	case "composite":
		return j.composite(ctx, s, a, inputs, u)
	case "node20", "node24":
		return j.node(ctx, s, step, a, inputs, u)
	default:
		return fmt.Errorf("%w: `%s`, an action that runs by `%s`: composite, node20 and node24 are run", ErrStep, a.uses, using)
	}
}

// maxDepth is how deep composite actions may use each other.
const maxDepth = 10

// composite runs a composite action's steps in the step that uses it: they have their own
// `steps` and `inputs`, and the action's outputs are worked out from them.
func (j *running) composite(ctx context.Context, s *ranStep, a *usedAction, inputs pairs, u used) error {
	outer := j.at
	if outer.depth == maxDepth {
		return fmt.Errorf("%w: composite actions %d deep", ErrStep, maxDepth)
	}
	fields := make([]workflowplan.Field, 0, len(inputs))
	for _, p := range inputs {
		fields = append(fields, workflowplan.Field{Name: p.name, Value: workflowplan.Text(p.value)})
	}
	given := workflowplan.Map(fields...)
	j.at = &frame{inputs: &given, env: u.env, action: a, depth: outer.depth + 1}
	defer func() { j.at = outer }()
	for _, step := range a.meta.Runs.Steps {
		if step.Run != "" && step.Shell == "" {
			return fmt.Errorf("%w: a step of `%s` runs a script without a `shell`, which a composite action's has to say", ErrFile, a.uses)
		}
		inner := &ranStep{}
		outcome, _ := j.perform(ctx, inner, step, false)
		if outcome != skipped {
			s.log.WriteString(inner.log.String())
		}
		if j.stopped {
			return nil
		}
	}
	var outputs []workflowplan.Field
	for _, name := range slices.Sorted(maps.Keys(a.meta.Outputs)) {
		value, why := j.scope(u.env).Text(string(a.meta.Outputs[name].Value))
		if why != nil {
			return fmt.Errorf("%w: the output `%s` of `%s`: %s", ErrStep, name, a.uses, why[0])
		}
		outputs = append(outputs, workflowplan.Field{Name: name, Value: workflowplan.Text(value)})
	}
	*u.outputs = workflowplan.Map(outputs...)
	if j.at.failed {
		return fmt.Errorf("%w `%s`", errActionFailed, a.uses)
	}
	return nil
}

var errActionFailed = errors.New("a step failed in the action")

// post is what an action does as its job ends.
type post struct {
	name, file, condition string
	environ               []string
	state                 string // its GITHUB_STATE
}

// inputEnv is an input as a JavaScript action reads it: INPUT_ and its name, "to uppercase
// letters" and with "spaces [replaced] with _ characters" (documented).
func inputEnv(inputs pairs) []string {
	out := make([]string, 0, len(inputs))
	for _, p := range inputs {
		out = append(out, "INPUT_"+strings.ToUpper(strings.ReplaceAll(p.name, " ", "_"))+"="+p.value)
	}
	return out
}

// node runs a JavaScript action's main with the machine's node, and notes its post.
func (j *running) node(ctx context.Context, s *ranStep, step fileStep, a *usedAction, inputs pairs, u used) error {
	runs := a.meta.Runs
	if runs.Pre != "" {
		return fmt.Errorf("%w: `%s`, an action with `pre`", ErrStep, a.uses)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return fmt.Errorf("%w: `%s` runs by %s, and this machine has no node", ErrStep, a.uses, runs.Using)
	}
	environ := append(slices.Clone(u.environ), inputEnv(inputs)...)
	if a.repository != "" {
		environ = append(environ, "GITHUB_ACTION_REPOSITORY="+a.repository, "GITHUB_ACTION_REF="+a.ref)
	}
	if runs.Post != "" {
		name := string(step.Name)
		if name == "" {
			name = nameOf(step)
		}
		j.posts = append(j.posts, post{
			name: "Post " + name, file: filepath.Join(a.dir, string(runs.Post)), condition: string(runs.PostIf), environ: environ, state: u.files["GITHUB_STATE"],
		})
	}
	fmt.Fprintf(&s.log, "%s, by the machine's own node, where GitHub's runner has %s\n", a.uses, runs.Using)
	return j.execute(ctx, s, j.workspace, environ, 0, node, filepath.Join(a.dir, string(runs.Main)))
}

// runPosts runs what the actions left to do, the last first, each a step of its own:
// `post-if` is always() unless it says, and is asked of the job's status.
func (j *running) runPosts(ctx context.Context) {
	for _, p := range slices.Backward(j.posts) {
		s := j.begin(p.name)
		condition := p.condition
		if condition == "" {
			condition = "always()"
		}
		runs, why := j.scope(nil).If(condition)
		switch {
		case why != nil:
			j.refusef(s, "The `post-if` can't be worked out: %s", why[0])
			j.at.failed = true
			continue
		case !runs:
			s.conclusion = skipped
			continue
		}
		environ := slices.Clone(p.environ)
		state, err := readPairs(p.state)
		for _, kv := range state {
			environ = append(environ, "STATE_"+kv.name+"="+kv.value)
		}
		if err == nil {
			err = j.execute(ctx, s, j.workspace, environ, 0, "node", p.file)
		}
		if err != nil {
			j.refusef(s, "%s", err)
			j.at.failed = true
		}
	}
}
