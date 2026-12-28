package jobrunner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// ErrStep is a step that the runner doesn't run, by name.
var ErrStep = errors.New("not implemented by this runner")

// stepEnv is the env of a step: the workflow's, the job's, what earlier steps set, that of
// the step that uses the composite action it is in, and its own, each worked out with those
// before it.
func (j *running) stepEnv(own pairs) (pairs, []workflowplan.Refusal) {
	var env pairs
	put := func(p pair) {
		for i := range env {
			if env[i].name == p.name {
				env[i].value = p.value
				return
			}
		}
		env = append(env, p)
	}
	for _, level := range []pairs{j.file.Env, j.job.Env} {
		for _, p := range level {
			value, why := j.scope(env).Text(p.value)
			if why != nil {
				return nil, why
			}
			put(pair{p.name, value})
		}
	}
	for _, p := range append(slices.Clone(j.env), j.at.env...) {
		put(p)
	}
	before := slices.Clone(env)
	for _, p := range own {
		value, why := j.scope(before).Text(p.value)
		if why != nil {
			return nil, why
		}
		put(pair{p.name, value})
	}
	return env, nil
}

var notInAName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// actionName is GITHUB_ACTION: a step's id, `__run` for a script without one, `__run_2`
// for the second, and an action by its repository.
func (j *running) actionName(step fileStep) string {
	switch {
	case step.ID != "":
		return string(step.ID)
	case step.Uses != "":
		repo, _, _ := strings.Cut(string(step.Uses), "@")
		return "__" + notInAName.ReplaceAllString(repo, "_")
	}
	j.scripts++
	if j.scripts == 1 {
		return "__run"
	}
	return "__run_" + strconv.Itoa(j.scripts)
}

// nameOf is what a step is called that doesn't say: `Run ` and its script's first line, or
// its action.
func nameOf(step fileStep) string {
	if step.Uses != "" {
		return "Run " + string(step.Uses)
	}
	name, _, _ := strings.Cut("Run "+strings.TrimSpace(string(step.Run)), "\n")
	return name
}

// step runs one step of the job, and reports it.
func (j *running) step(ctx context.Context, i int, step fileStep) {
	s := j.begin(nameOf(step))
	j.progress(ctx)
	outcome, conclusion := j.perform(ctx, s, step, true)
	s.conclusion = conclusion
	j.r.Log.Info("ran a step", "job", j.h.Job, "step", i+1, "name", s.name, "outcome", outcome)
}

// perform runs a step of the steps that run now, a job's or a composite action's, and notes
// its outcome for those after it. named says that the step's own name is the report's.
func (j *running) perform(ctx context.Context, s *ranStep, step fileStep, named bool) (outcome, conclusion string) {
	outputs := workflowplan.Map()
	outcome = j.attempt(ctx, s, step, &outputs, named)
	conclusion = outcome
	if outcome == failure {
		if ok, _ := j.flag(step.ContinueOnError, nil); ok {
			conclusion = success
		} else {
			j.at.failed = true
		}
	}
	if step.ID != "" {
		j.at.steps = append(j.at.steps, workflowplan.Field{Name: string(step.ID), Value: workflowplan.Map(
			workflowplan.Field{Name: "outcome", Value: workflowplan.Text(outcome)},
			workflowplan.Field{Name: "conclusion", Value: workflowplan.Text(conclusion)},
			workflowplan.Field{Name: "outputs", Value: outputs},
		)})
	}
	return outcome, conclusion
}

// flag is a flag of the file that may be an expression.
func (j *running) flag(text scalar, env pairs) (bool, []workflowplan.Refusal) {
	if text == "" {
		return false, nil
	}
	v, why := j.scope(env).Value(string(text))
	if why != nil {
		return false, why
	}
	said, _ := v.String()
	return said == yes, nil
}

// attempt runs a step and gives its outcome: success, failure or skipped.
func (j *running) attempt(ctx context.Context, s *ranStep, step fileStep, outputs *workflowplan.Value, named bool) string {
	// The job may have been asked to stop meanwhile, or ended, by a forced cancel or by the
	// clock: the twin is asked as each step starts, so that a step never starts on what was
	// heard too late.
	if h, ok, _, err := j.r.twin().job(ctx, j.h.Job); err == nil {
		j.halt.say(ok && h.Stopping, !ok || h.Status == completed)
	}
	if _, gone := j.halt.state(); gone {
		j.stopped = true
		return cancelled
	}
	env, why := j.stepEnv(step.Env)
	if why != nil {
		j.refusef(s, "The step's env can't be worked out: %s", why[0])
		return failure
	}
	scope := j.scope(env)
	if step.Name != "" && named {
		if name, why := scope.Text(string(step.Name)); why == nil {
			s.name = name
		}
	}
	condition := string(step.If)
	if condition == "" {
		condition = "success()"
	}
	runs, why := scope.If(condition)
	if why != nil {
		j.refusef(s, "The step's `if` can't be worked out: %s", why[0])
		return failure
	}
	if !runs {
		return skipped
	}
	// Asked to stop, a step goes on if its `if` holds even so (documented).
	spared, _ := j.scopeStopped(env).If(condition)
	ctx, stop := j.halt.begin(ctx, spared)
	defer stop()
	err := j.carry(ctx, s, step, used{scope: scope, env: env, outputs: outputs})
	switch asked, gone := j.halt.state(); {
	case gone:
		j.stopped = true
		return cancelled
	case asked && ctx.Err() != nil:
		fmt.Fprintln(&s.log, "##[error]The operation was canceled.")
		return cancelled
	case err != nil:
		j.refusef(s, "%s", err)
		return failure
	}
	return success
}

// carry does what a step that runs does: its script or its action, with environment files
// of its own, which it reads afterwards.
func (j *running) carry(ctx context.Context, s *ranStep, step fileStep, u used) error {
	if not := step.unbuilt(); len(not) > 0 {
		return fmt.Errorf("%w: a step with `%s`", ErrStep, strings.Join(not, "`, `"))
	}
	u.files = map[string]string{}
	j.files++
	for _, name := range []string{"GITHUB_OUTPUT", "GITHUB_ENV", "GITHUB_PATH", "GITHUB_STATE", "GITHUB_STEP_SUMMARY"} {
		u.files[name] = filepath.Join(j.temp, fmt.Sprintf("%s_%d", strings.ToLower(name), j.files))
		if err := os.WriteFile(u.files[name], nil, 0o600); err != nil {
			return fmt.Errorf("%w: %w", ErrSetting, err)
		}
	}
	u.environ = j.environ(u.scope, j.actionName(step), u.files, u.env)
	var err error
	if step.Uses != "" {
		err = j.use(ctx, s, step, u)
	} else {
		err = j.script(ctx, s, step, u.scope, u.env, u.environ)
	}
	if err != nil {
		return err
	}
	return j.readFiles(u.files, u.outputs)
}

// readFiles takes what a step wrote to its environment files.
func (j *running) readFiles(files map[string]string, outputs *workflowplan.Value) error {
	set, err := readPairs(files["GITHUB_OUTPUT"])
	if err != nil {
		return err
	}
	if len(set) > 0 { // else what a composite action gave stands
		fields := make([]workflowplan.Field, 0, len(set))
		for _, s := range slices.Backward(set) { // the last of a name holds, and a map keeps the first
			fields = append(fields, workflowplan.Field{Name: s.name, Value: workflowplan.Text(s.value)})
		}
		*outputs = workflowplan.Map(fields...)
	}
	env, err := readPairs(files["GITHUB_ENV"])
	if err != nil {
		return err
	}
	j.env = append(j.env, env...)
	paths, err := readLines(files["GITHUB_PATH"])
	if err != nil {
		return err
	}
	for _, p := range paths {
		j.paths = append([]string{p}, j.paths...)
	}
	return nil
}

// shellOf is the command a script runs with: `bash -e {0}` where nothing says, and what
// the page has for each shell that is named, or a command of the file's own with {0}.
func shellOf(shell string) (command []string, extension string, err error) {
	const bash, script, file = "bash", ".sh", "{0}"
	switch shell {
	case "":
		if _, missing := exec.LookPath(bash); missing != nil {
			return []string{"sh", "-e", file}, script, nil //nolint:nilerr // "If bash is not found in the path, this is treated as sh"
		}
		return []string{bash, "-e", file}, script, nil
	case bash:
		return []string{bash, "--noprofile", "--norc", "-eo", "pipefail", file}, script, nil
	case "sh":
		return []string{"sh", "-e", file}, script, nil
	case "python":
		return []string{"python", file}, ".py", nil
	case "pwsh", "powershell", "cmd":
		return nil, "", fmt.Errorf("%w: `shell: %s`", ErrStep, shell)
	}
	if !strings.Contains(shell, file) {
		return nil, "", fmt.Errorf("%w: `shell: %s`, which is none of the page's and has no {0}", ErrStep, shell)
	}
	return strings.Fields(shell), "", nil
}

// script runs a `run:` step.
func (j *running) script(ctx context.Context, s *ranStep, step fileStep, scope workflowplan.Scope, env pairs, environ []string) error {
	text, why := scope.Text(string(step.Run))
	if why != nil {
		return fmt.Errorf("%w: an expression of the script: %s", ErrStep, why[0])
	}
	shell, dir := step.Shell, step.WorkingDirectory
	for _, d := range []runDefaults{j.job.Defaults, j.file.Defaults} {
		if shell == "" {
			shell = d.Run.Shell
		}
		if dir == "" {
			dir = d.Run.WorkingDirectory
		}
	}
	command, extension, err := shellOf(string(shell))
	if err != nil {
		return err
	}
	in, why := scope.Text(string(dir))
	if why != nil {
		return fmt.Errorf("%w: an expression of the working directory: %s", ErrStep, why[0])
	}
	if !filepath.IsAbs(in) {
		in = filepath.Join(j.workspace, in)
	}
	file := filepath.Join(j.temp, fmt.Sprintf("step_%d%s", j.files, extension))
	if err := os.WriteFile(file, []byte(text), 0o700); err != nil { //nolint:gosec // G306: a script is run
		return fmt.Errorf("%w: %w", ErrSetting, err)
	}
	fmt.Fprintf(&s.log, "##[group]Run %s\n", strings.TrimRight(text, "\n"))
	fmt.Fprintf(&s.log, "shell: %s\n", strings.Join(command, " "))
	if len(env) > 0 {
		fmt.Fprintln(&s.log, "env:")
		for _, p := range env {
			fmt.Fprintf(&s.log, "  %s: %s\n", p.name, p.value)
		}
	}
	fmt.Fprintln(&s.log, "##[endgroup]")
	for i, part := range command {
		command[i] = strings.ReplaceAll(part, "{0}", file)
	}
	minutes, _ := strconv.Atoi(string(step.TimeoutMinutes))
	return j.execute(ctx, s, in, environ, minutes, command...)
}

// execute runs a command of a step, with what it writes in the step's log.
func (j *running) execute(ctx context.Context, s *ranStep, dir string, environ []string, minutes int, command ...string) error {
	if minutes > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, time.Duration(minutes)*time.Minute)
		defer stop()
	}
	cmd := exec.CommandContext(ctx, command[0], command[1:]...) //nolint:gosec // G204: running a workflow's commands is what a runner is for
	cmd.Dir, cmd.Env = dir, environ
	cmd.Cancel, cmd.WaitDelay = func() error { return interrupt(cmd.Process) }, interruptFor+terminateFor
	out, err := cmd.CombinedOutput()
	for _, m := range addMask.FindAllStringSubmatch(string(out), -1) {
		j.masks = append(j.masks, m[1])
	}
	s.log.WriteString(commands(string(out)))
	if len(out) > 0 && out[len(out)-1] != '\n' {
		s.log.WriteByte('\n')
	}
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return nil // the step was told to stop: its outcome is its caller's to say
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return fmt.Errorf("%w after %d minutes", context.DeadlineExceeded, minutes)
	case errors.As(err, &exit):
		return fmt.Errorf("%w %d.", errExit, exit.ExitCode()) //nolint:staticcheck // ST1005: the words of GitHub's runner end so
	case err != nil:
		return fmt.Errorf("%w: %w", ErrSetting, err)
	}
	return nil
}

var errExit = errors.New("Process completed with exit code") //nolint:staticcheck // ST1005: the words of GitHub's runner

var (
	command = regexp.MustCompile(`(?m)^::(group|endgroup|error|warning|notice)(?: [^:\n]*)?::(.*)$`)
	debug   = regexp.MustCompile(`(?m)^::debug(?: [^:\n]*)?::.*\n?`)
	addMask = regexp.MustCompile(`(?m)^::add-mask::(.+)$`)
)

// commands writes a step's workflow commands as a log has them: `::group::Build` as
// `##[group]Build`, and so for endgroup, error, warning and notice. A `::debug::` isn't
// there: "you must create a secret named ACTIONS_STEP_DEBUG" to see one (documented). What
// `::add-mask::` names is hidden in the job's logs from then on, its own line too.
func commands(out string) string {
	return command.ReplaceAllString(debug.ReplaceAllString(out, ""), "##[$1]$2")
}
