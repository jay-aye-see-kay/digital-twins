package jobrunner

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// The outcomes of a step, as `steps.<id>.outcome` has them.
const (
	success   = "success"
	failure   = "failure"
	skipped   = "skipped"
	cancelled = "cancelled"

	yes = "true" // a flag, as a file and a variable have it

	completed = "completed" // a job, or a step, that is over
)

// ranStep is a step as it is reported.
type ranStep struct {
	name       string
	conclusion string
	log        strings.Builder
	// told is its log as a report has it, once it was told whole: a blob is put once.
	told any
}

// logOf is a finished step's log as a report has it.
func (j *running) logOf(ctx context.Context, s *ranStep) any {
	if s.told == nil {
		s.told = j.r.twin().logOf(ctx, j.mask(s.log.String()))
	}
	return s.told
}

// running is a job that the runner has.
type running struct {
	r     *Runner
	h     handed
	token jobToken
	file  workflowFile
	job   fileJob

	// dir is the job's folder, with the workspace, the temporary files and the tools' cache
	// in it.
	dir, workspace, temp string
	// contexts are those the twin handed, and unknown the places in them of what it
	// doesn't know.
	contexts map[string]json.RawMessage
	github   map[string]json.RawMessage
	unknown  []string
	// env is what the steps before set through GITHUB_ENV, and paths through GITHUB_PATH.
	env   pairs
	paths []string
	masks []string
	// at is whose steps run now: the job's, or those of a composite action in one of them.
	at      *frame
	halt    *halt
	stopped bool
	scripts int
	files   int
	ran     []*ranStep
	// posts are what the actions that ran have to do as the job ends, and actions those
	// that were fetched, by what a step uses.
	posts   []post
	actions map[string]string
	// secrets are the names of the secrets that the twin handed.
	secrets []string
}

// frame is a list of steps that run one after the other, with what they know of each other:
// a job's, or a composite action's.
type frame struct {
	// steps are their outcomes and outputs, by ID, and failed that one of them failed.
	steps  []workflowplan.Field
	failed bool
	// Of a composite action: its inputs, the env of the step that uses it, and itself.
	inputs *workflowplan.Value
	env    pairs
	action *usedAction
	depth  int
}

// runJob takes a job if it is the runner's, runs it and reports it. took is false for one
// that it leaves: another's, or one that the twin doesn't hand.
func (r *Runner) runJob(ctx context.Context, id int64) (took bool, err error) {
	t := r.twin()
	h, ok, why, err := t.job(ctx, id)
	switch {
	case err != nil:
		return false, err
	case !ok:
		r.Log.Info("left a job that the twin doesn't hand", "job", id, "why", strings.TrimSpace(why))
		return false, nil
	case !r.takes(h.Labels):
		r.Log.Info("left a job for other labels", "job", id, "name", h.Name, "labels", h.Labels)
		return false, nil
	}
	r.jobs++
	start := report{Repo: h.Repository, Run: id, Status: "in_progress", Runner: &reportedRunner{ID: 1, Name: r.Name, GroupID: 1, GroupName: "Default"}}
	if ok, said, err := t.tell(ctx, start); err != nil || !ok {
		r.Log.Info("left a job that couldn't be started", "job", id, "why", strings.TrimSpace(said))
		return false, err
	}
	r.Log.Info("took a job", "job", id, "name", h.Name, "repository", h.Repository, "run", h.Run.ID)
	j := &running{r: r, h: h, dir: filepath.Join(r.Work, strconv.Itoa(r.jobs)), at: &frame{}, actions: map[string]string{}, halt: &halt{}}
	unwatch := j.watch(ctx)
	conclusion, outputs := j.run(ctx)
	unwatch()
	end := report{Repo: h.Repository, Run: id, Conclusion: conclusion, Outputs: outputs}
	// The url of its environment, where that is an expression and comes to something: the
	// twin gives it to the job's deployment (docs/domain-deployments.md#a-jobs-environment).
	if expr := j.job.environmentURL(); strings.Contains(expr, "${{") {
		if url, why := j.scope(nil).Text(expr); why == nil && url != "" {
			end.EnvironmentURL = &url
		}
	}
	for i, s := range j.ran {
		step := reportedStep{Name: s.name, Number: i + 1, Status: completed, Conclusion: s.conclusion}
		if s.conclusion != skipped {
			step.Log = j.logOf(ctx, s)
		}
		end.Steps = append(end.Steps, step)
	}
	ok, said, err := t.tell(ctx, end)
	if err != nil {
		return true, err
	}
	if !ok { // it was ended meanwhile, by a cancel or by the clock
		r.Log.Info("the job's end wasn't taken", "job", id, "why", strings.TrimSpace(said))
		return true, nil
	}
	r.Log.Info("ended a job", "job", id, "name", h.Name, "conclusion", conclusion)
	return true, nil
}

// begin opens a step of the report.
func (j *running) begin(name string) *ranStep {
	s := &ranStep{name: name, conclusion: success}
	j.ran = append(j.ran, s)
	return s
}

// refusef fails a step for what the runner doesn't do, by name.
func (j *running) refusef(s *ranStep, format string, args ...any) {
	fmt.Fprintf(&s.log, "##[error]"+format+"\n", args...)
	s.conclusion = failure
}

// mask hides what is secret in a log, as GitHub's runner does with `***`.
func (j *running) mask(text string) string {
	for _, secret := range j.masks {
		if secret != "" {
			text = strings.ReplaceAll(text, secret, "***")
		}
	}
	return text
}

// run runs the job's steps, between the two that GitHub's runner adds, and gives its
// conclusion and its outputs.
func (j *running) run(ctx context.Context) (conclusion string, outputs map[string]string) {
	setUp := j.begin("Set up job")
	if err := j.setUp(ctx, setUp); err != nil {
		j.refusef(setUp, "%s", err)
		return failure, nil
	}
	for i, step := range j.job.Steps {
		j.step(ctx, i, step)
		if j.stopped {
			return cancelled, nil
		}
	}
	j.runPosts(ctx)
	end := j.begin("Complete job")
	asked, _ := j.halt.state()
	if asked {
		fmt.Fprintln(&end.log, "Cleaning up orphan processes")
		return cancelled, nil
	}
	if !j.at.failed {
		outputs = map[string]string{}
		for _, o := range j.job.Outputs {
			value, why := j.scope(nil).Text(o.value)
			if why != nil {
				j.refusef(end, "The output `%s` of the job can't be worked out: %s", o.name, why[0])
				j.at.failed = true
				break
			}
			outputs[o.name] = value
		}
	}
	fmt.Fprintln(&end.log, "Cleaning up orphan processes")
	if j.at.failed {
		return failure, nil
	}
	return success, outputs
}

// setUp gets the job's token, reads its steps and makes its folders.
func (j *running) setUp(ctx context.Context, s *ranStep) (err error) {
	r := j.r
	fmt.Fprintf(&s.log, "Runner name: '%s'\nRunner group name: 'Default'\nMachine name: '%s'\n", r.Name, r.Name)
	fmt.Fprintf(&s.log, "The twin's runner, on %s/%s, for the twin at %s (docs/actions-runner.md)\n", runtime.GOOS, runtime.GOARCH, r.Twin)
	if j.token, err = r.twin().token(ctx, j.h.Job); err != nil {
		return err
	}
	j.masks = append(j.masks, j.token.Token, base64.StdEncoding.EncodeToString([]byte("x-access-token:"+j.token.Token)))
	fmt.Fprintln(&s.log, "##[group]GITHUB_TOKEN Permissions")
	for _, name := range slices.Sorted(maps.Keys(j.token.Permissions)) {
		fmt.Fprintf(&s.log, "%s: %s\n", name, j.token.Permissions[name])
	}
	fmt.Fprintln(&s.log, "##[endgroup]")
	if j.file, j.job, err = readJob(j.h.Workflow.Text, j.h.Key); err != nil {
		return err
	}
	if j.job.Container != nil || j.job.Services != nil {
		return fmt.Errorf("%w: not implemented: a job with `container` or `services`: this runner runs steps on its own machine alone", ErrFile)
	}
	repo := path.Base(j.h.Repository)
	j.workspace, j.temp = filepath.Join(j.dir, repo, repo), filepath.Join(j.dir, "_temp")
	for _, dir := range []string{j.workspace, j.temp, filepath.Join(j.dir, "_tool"), filepath.Join(j.temp, "_gh")} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("%w: %w", ErrSetting, err)
		}
	}
	j.contexts, j.unknown = j.h.Contexts, j.h.Unknown
	if err := json.Unmarshal(j.contexts["github"], &j.github); err != nil {
		return fmt.Errorf("%w: the `github` context: %w", ErrTwin, err)
	}
	if err := j.takeSecrets(); err != nil {
		return err
	}
	// What a runner knows, and the twin's addresses where GitHub has its own.
	event := filepath.Join(j.temp, "event.json")
	if err := os.WriteFile(event, j.github["event"], 0o600); err != nil {
		return fmt.Errorf("%w: %w", ErrSetting, err)
	}
	for name, value := range map[string]string{
		"token": j.token.Token, "server_url": serverURL, "api_url": apiURL, "graphql_url": apiURL + "/graphql",
		"workspace": j.workspace, "event_path": event,
	} {
		j.setGitHub(name, value)
	}
	fmt.Fprintf(&s.log, "Complete job name: %s\n", j.h.Name)
	return nil
}

// setGitHub gives `github` a property that the runner knows.
func (j *running) setGitHub(name, value string) {
	text, _ := json.Marshal(value) //nolint:errchkjson // a text always encodes
	j.github[name] = text
	j.unknown = slices.DeleteFunc(j.unknown, func(u string) bool { return u == "/github/"+name })
}

// scope is what a step's expressions are worked out with: the contexts of the page on
// them, as far as the twin and the runner know them. env is the step's own, nil outside
// of one.
func (j *running) scope(env pairs) workflowplan.Scope {
	text := workflowplan.Text
	field := func(name string, v workflowplan.Value) workflowplan.Field {
		return workflowplan.Field{Name: name, Value: v}
	}
	own, unknown := maps.Clone(j.github), slices.Clone(j.unknown)
	if a := j.at.action; a != nil { // where a composite action is, and whose it is
		for name, value := range map[string]string{"action_path": a.dir, "action_repository": a.repository, "action_ref": a.ref} {
			own[name], _ = json.Marshal(value) //nolint:errchkjson // a text always encodes
			unknown = slices.DeleteFunc(unknown, func(u string) bool { return u == "/github/"+name })
		}
	}
	github, _ := json.Marshal(own) //nolint:errchkjson // raw JSON, as it came
	all := map[string]json.RawMessage{}
	maps.Copy(all, j.contexts)
	all["github"] = github
	whole, _ := json.Marshal(all) //nolint:errchkjson // the same
	told, _ := workflowplan.Retold(string(whole), unknown)
	contexts := map[string]workflowplan.Value{}
	for _, name := range []string{"github", "inputs", "vars", "needs", "matrix", "strategy"} {
		contexts[name] = told.Property(name)
	}
	if j.at.inputs != nil {
		contexts["inputs"] = *j.at.inputs
	}
	vars := make([]workflowplan.Field, 0, len(env))
	for _, p := range env {
		vars = append(vars, field(p.name, text(p.value)))
	}
	asked, _ := j.halt.state()
	status := success
	switch {
	case asked:
		status = cancelled
	case j.at.failed:
		status = failure
	}
	contexts["env"] = workflowplan.Map(vars...)
	contexts["steps"] = workflowplan.Map(j.at.steps...)
	contexts["job"] = workflowplan.Part(field("status", text(status)))
	contexts["runner"] = workflowplan.Part(
		field("name", text(j.r.Name)), field("os", text(runnerOS())), field("arch", text(runnerArch())),
		field("temp", text(j.temp)), field("tool_cache", text(filepath.Join(j.dir, "_tool"))), field("environment", text("self-hosted")),
	)
	// The repository's secrets, as the twin hands them, and the job's own token. One that
	// isn't there is empty, as GitHub has it, and one that nobody can read is refused.
	secrets := []workflowplan.Field{field("GITHUB_TOKEN", text(j.token.Token))}
	for _, name := range j.secrets {
		if !strings.EqualFold(name, "GITHUB_TOKEN") {
			secrets = append(secrets, field(name, told.Property("secrets").Property(name)))
		}
	}
	contexts["secrets"] = workflowplan.Map(secrets...)
	return workflowplan.Scope{Contexts: contexts, Status: map[string]bool{"success": !j.at.failed && !asked, "failure": j.at.failed, "cancelled": asked}}
}

// runnerOS and runnerArch are `runner.os` and `runner.arch`, of the values the page has.
func runnerOS() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	}
	return "Linux"
}

func runnerArch() string {
	switch runtime.GOARCH {
	case "386":
		return "X86"
	case "arm":
		return "ARM"
	case "arm64":
		return "ARM64"
	}
	return "X64"
}

// fromGitHub are the variables that a step has of the `github` context, where it is known:
// GITHUB_REF for `github.ref`, and so on.
func fromGitHub() []string {
	return []string{
		"actor", "actor_id", "api_url", "base_ref", "event_name", "event_path", "graphql_url", "head_ref", "job", "ref", "ref_name",
		"ref_protected", "ref_type", "repository", "repository_id", "repository_owner", "repository_owner_id", "retention_days",
		"run_attempt", "run_id", "run_number", "server_url", "sha", "triggering_actor", "workflow", "workflow_ref", "workflow_sha",
		"workspace",
	}
}

// environ is the environment of a step's process: the runner's own, GitHub's default
// variables, what points the tools at the twin, what earlier steps set, and the step's env.
func (j *running) environ(s workflowplan.Scope, action string, files map[string]string, env pairs) []string {
	vars := map[string]string{}
	set := func(name, value string) { vars[name] = value }
	for _, kv := range j.r.Environ {
		name, value, _ := strings.Cut(kv, "=")
		switch name {
		case "GITHUB_TOKEN", "GH_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GH_HOST", "GH_REPO": // the runner's own aren't the job's
			continue
		case "PATH":
			value = strings.Join(append(slices.Clone(j.paths), value), string(os.PathListSeparator))
		}
		set(name, value)
	}
	set("CI", yes)
	set("GITHUB_ACTIONS", yes)
	set("GITHUB_ACTION", action)
	for _, property := range fromGitHub() {
		if v, why := s.Text("${{ github." + property + " }}"); why == nil {
			set("GITHUB_"+strings.ToUpper(property), v)
		}
	}
	for name, file := range files {
		set(name, file)
	}
	if a := j.at.action; a != nil {
		set("GITHUB_ACTION_PATH", a.dir)
	}
	set("RUNNER_NAME", j.r.Name)
	set("RUNNER_OS", runnerOS())
	set("RUNNER_ARCH", runnerArch())
	set("RUNNER_ENVIRONMENT", "self-hosted")
	set("RUNNER_TEMP", j.temp)
	set("RUNNER_TOOL_CACHE", filepath.Join(j.dir, "_tool"))
	j.pointAtTwin(set)
	for _, p := range env {
		set(p.name, p.value)
	}
	out := make([]string, 0, len(vars))
	for name, value := range vars {
		out = append(out, name+"="+value)
	}
	slices.Sort(out)
	return out
}

// The twin by the names that a step knows it by, where GitHub is github.com and
// api.github.com: gh takes github.localhost as plain HTTP to api.github.localhost, and a
// step's HTTP proxy, which is the twin, answers for both (docs/server.md#pointing-gh-at-the-twin).
const (
	twinHost  = "github.localhost"
	serverURL = "http://" + twinHost
	apiURL    = "http://api." + twinHost
)

// pointAtTwin sets the twin's own: the proxy that sends a step's plain HTTP to the twin,
// and git's and gh's own files, which are the job's.
func (j *running) pointAtTwin(set func(name, value string)) {
	base := j.r.twin().base
	set("GH_HOST", twinHost)
	set("NO_PROXY", "")
	set("no_proxy", "")
	set("HTTP_PROXY", base)
	set("http_proxy", base)
	if j.r.HTTPSProxy != "" {
		set("HTTPS_PROXY", j.r.HTTPSProxy)
		set("https_proxy", j.r.HTTPSProxy)
	}
	set("GH_CONFIG_DIR", filepath.Join(j.temp, "_gh"))
	set("GH_NO_UPDATE_NOTIFIER", "1")
	set("GH_PROMPT_DISABLED", "1")
	set("GIT_CONFIG_GLOBAL", filepath.Join(j.temp, "gitconfig"))
	set("GIT_CONFIG_NOSYSTEM", "1")
	set("GIT_TERMINAL_PROMPT", "0")
}

// takeSecrets notes the secrets that the twin handed: their names, those that nobody can
// read too, and their values, which a log hides.
func (j *running) takeSecrets() error {
	var values map[string]string
	if raw, ok := j.contexts["secrets"]; ok {
		if err := json.Unmarshal(raw, &values); err != nil {
			return fmt.Errorf("%w: the `secrets` context: %w", ErrTwin, err)
		}
	}
	for name, value := range values {
		j.secrets = append(j.secrets, name)
		if value != "" {
			j.masks = append(j.masks, value)
		}
	}
	for _, place := range j.unknown {
		if name, ok := strings.CutPrefix(place, "/secrets/"); ok {
			j.secrets = append(j.secrets, strings.NewReplacer("~1", "/", "~0", "~").Replace(name))
		}
	}
	slices.Sort(j.secrets)
	return nil
}
