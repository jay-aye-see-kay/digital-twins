package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TypeJobTokenIssued is a job of a workflow run given its token.
const TypeJobTokenIssued eventlog.Type = "job_token_issued"

// JobTokenIssued is GitHub Actions giving a job its token, GITHUB_TOKEN, as it starts
// (card 325, docs/actions.md#job-tokens): whoever plays the job's runner asks for it, once,
// and has the string from then on. Its actor is Actions' bot, as of a runner's reports.
//
// What the token may do isn't said: it follows from the job's plan, the repository's
// settings and where the run comes from (JobTokenPermissions), as they are now. It ends with
// the job, or orgdomain.JobTokenLifetime after this.
type JobTokenIssued struct {
	Repo string `json:"repo"`
	// Job is the job's check run.
	Job int64 `json:"job"`
	// Token is the string, a plain fixture as any token's.
	Token string `json:"token"`
}

// EventType implements eventlog.Payload.
func (JobTokenIssued) EventType() eventlog.Type { return TypeJobTokenIssued }

// ErrJobNotRunning means a job isn't in progress, so it has no token to be given.
var ErrJobNotRunning = errors.New("the job isn't in progress: it is given its token once its runner has started it")

// ErrWorkflowFiles means a job pushed commits that change a workflow file: its token never
// has the permission for that, which only another App can (believed).
var ErrWorkflowFiles = errors.New("a job's token can't change workflow files")

// ByActions says GitHub Actions itself caused an event, a runner's report included, and
// not a job with its token.
func ByActions(ev eventlog.Event) bool { return orgdomain.IsActions(ev.Actor) && ev.Job == 0 }

func (p JobTokenIssued) check(d *Domain, ev eventlog.Event) error {
	if !ByActions(ev) {
		return fmt.Errorf("%w: only %s gives a job its token", eventlog.ErrNotAllowed, orgdomain.ActionsBot)
	}
	a, err := d.actionsAccess(p.Repo)
	if err != nil {
		return err
	}
	run := a.rs.checks().runs[p.Job]
	switch {
	case run == nil || run.job == 0:
		return fmt.Errorf("%w: job %d in %s", eventlog.ErrReference, p.Job, p.Repo)
	case run.status != CheckInProgress:
		return fmt.Errorf("%w: %w: job %d is %s", eventlog.ErrInvalid, ErrJobNotRunning, p.Job, run.status)
	case d.org.HasJobToken(p.Job):
		return fmt.Errorf("%w: job %d was given its token", eventlog.ErrExists, p.Job)
	case a.rs.check.suite[run.suite].from == fromUnknown:
		return Unmodelled("the token of job %d, whose run is of a branch that pull requests of several repositories have: whether it is a fork's, and so read-only, can't be told", p.Job)
	}
	return d.org.CheckTokenFree(p.Token) //nolint:wrapcheck // the organisation domain's refusal, already an event log error
}

func (p JobTokenIssued) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	run := rs.checks().runs[p.Job]
	s := rs.check.suite[run.suite]
	d.org.IssueJobToken(p.Token, p.Job, p.Repo,
		JobTokenPermissions(s.plan[run.job-1], d.org.WorkflowPermissions(p.Repo), s.from == fromFork), ev.At)
}

// JobTokenPermissions are what a job's token may do (orgdomain.JobPermissions): what its
// plan says, in a repository with the settings, and whether its run is of a fork's pull
// request. The domain and the projection both ask it.
func JobTokenPermissions(j PlannedJob, w orgdomain.WorkflowPermissions, fork bool) map[string]string {
	return orgdomain.JobPermissions(j.Permissions, w.Write, fork)
}

// runOrigin is whose branch a workflow run is of, for its jobs' token.
type runOrigin int

const (
	fromOwn     runOrigin = iota // the repository's own, or no pull request's
	fromFork                     // a fork's, by a pull request
	fromUnknown                  // a pull request's, of several repositories
)

// ForkReadOnly says a run for the event has a read-only token where its pull request is
// from a fork: "a pull request event other than pull_request_target".
func ForkReadOnly(event string) bool {
	return strings.HasPrefix(event, "pull_request") && event != "pull_request_target"
}

// originOf is whose branch a run that is requested is of: that of the pull request it is
// for, which the event doesn't name, so the one whose head is its commit, or else that has
// its branch, as the run's head repository is found (prproj's headRepoOfRun).
func (d *Domain) originOf(rs *repoState, p WorkflowRunRequested) runOrigin {
	if !ForkReadOnly(p.Event) {
		return fromOwn
	}
	var atCommit, onBranch []int64
	for _, pr := range rs.prs {
		if pr.head != p.Branch {
			continue
		}
		onBranch = append(onBranch, pr.headRepoID)
		if d.headSHA(rs, pr) == p.SHA {
			atCommit = append(atCommit, pr.headRepoID)
		}
	}
	if len(atCommit) == 0 {
		atCommit = onBranch
	}
	out := fromOwn
	for i, repo := range atCommit {
		switch {
		case repo != atCommit[0]:
			return fromUnknown
		case i == 0 && repo != 0:
			out = fromFork
		}
	}
	return out
}

// headSHA is a pull request's head commit, "" if it isn't known.
func (d *Domain) headSHA(rs *repoState, pr *pull) string {
	if pr.frozenHead != "" {
		return pr.frozenHead
	}
	if head, ok := d.liveHead(rs, pr); ok {
		return head.SHA
	}
	return pr.crossHead
}

// suiteOfJob is the suite a check run that a job makes with its token goes in: its own
// run's, if it is on that commit (believed, A53).
func (cs *checkState) suiteOfJob(job int64, sha string) (int64, bool) {
	run := cs.runs[job]
	if run == nil || cs.suite[run.suite].sha != sha {
		return 0, false
	}
	return run.suite, true
}

// checkJobRef refuses a ref that a job makes or moves with its token where that would give
// the repository, or a branch, another workflow file (docs/actions.md#workflow-files). store
// has what the event brings, or planned does, the commits the event would make. An event
// that no job caused is anybody's.
//
//   - A commit that no ref of the repository had, on any ref: it may not change a workflow
//     file itself, so none is brought in by a tag, or on the way to a tip that has none.
//   - A branch that is there: its workflow files are to stay as they are, whoever wrote the
//     others.
//
// One that is made at a commit the repository has, or a tag, brings nothing new.
func (d *Domain) checkJobRef(ev eventlog.Event, _ access, store *gitmodel.Store, ref, to string, planned ...*gitmodel.Commit) error {
	return CheckJobRef(ev.Job, store, ref, to, planned...)
}

// CheckJobRef is that for a job, 0 for none. The refs in store are where they are before it.
func CheckJobRef(job int64, store *gitmodel.Store, ref, to string, planned ...*gitmodel.Commit) error {
	if job == 0 {
		return nil
	}
	store = WithPlanned(store, planned)
	target, ok := store.Peel(to)
	if !ok {
		return nil
	}
	refuse := func(path, why string) error {
		if len(planned) > 0 { // an API's, whose answer isn't known
			return fmt.Errorf("%w: %w: a change of the workflow `%s`, by a job's token (A55)", eventlog.ErrInvalid, ErrProtectionUnmodelled, path)
		}
		return fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, ErrWorkflowFiles, why)
	}
	for _, sha := range store.Unreferenced(target.SHA) {
		if path := workflowWritten(store, sha); path != "" {
			return refuse(path, fmt.Sprintf("refusing to allow a GitHub App to create or update workflow `%s` without `workflows` permission", path))
		}
	}
	branch, isBranch := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
	was, there := store.Tip(branch)
	if now, ok := store.Commit(target.SHA); ok && isBranch && there {
		if path := workflowDiffers(was, now); path != "" {
			return refuse(path, fmt.Sprintf("the workflow `%s` would be another on %s. The commits are there already, so GitHub may allow it: that isn't known (A55)", path, branch))
		}
	}
	return nil
}

// workflowWritten is the first workflow file, by path, that a commit has as none of its
// parents does, a deletion too: "" for a commit that writes none.
func workflowWritten(store *gitmodel.Store, sha string) string {
	c, _ := store.Commit(sha)
	if c == nil {
		return ""
	}
	parents := make([]*gitmodel.Commit, 0, len(c.Parents))
	for _, p := range c.Parents {
		if parent, ok := store.Commit(p); ok {
			parents = append(parents, parent)
		}
	}
	if len(parents) == 0 {
		return workflowDiffers(&gitmodel.Commit{}, c)
	}
	var out []string
	for _, of := range append(slices.Clone(parents), c) {
		for path := range of.Files {
			if workflowPath.MatchString(path) && !slices.ContainsFunc(parents, func(p *gitmodel.Commit) bool { return sameFile(p, c, path) }) {
				out = append(out, path)
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	return slices.Min(out)
}

func sameFile(a, b *gitmodel.Commit, path string) bool {
	one, inA := a.Files[path]
	two, inB := b.Files[path]
	return inA == inB && one == two && a.ModeOf(path) == b.ModeOf(path)
}

// workflowDiffers is the first workflow file, by path, that isn't the same in two commits.
func workflowDiffers(a, b *gitmodel.Commit) string {
	var out []string
	for _, c := range []*gitmodel.Commit{a, b} {
		for path := range c.Files {
			if workflowPath.MatchString(path) && !sameFile(a, b, path) {
				out = append(out, path)
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	return slices.Min(out)
}
