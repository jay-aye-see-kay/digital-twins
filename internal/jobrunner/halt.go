package jobrunner

import (
	"context"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// A job that is told to stop while it runs (docs/actions-runner.md#a-job-that-is-stopped):
// by a cancel of its run, or by a failure in its matrix. "For steps that need to be
// canceled, the runner machine sends SIGINT/Ctrl-C to the step's entry process … If the
// process doesn't exit within 7500 ms, the runner will send SIGTERM/Ctrl-Break to the
// process, then wait for 2500 ms for the process to exit. If the process is still running,
// the runner kills the process tree" (documented).
const (
	interruptFor = 7500 * time.Millisecond
	terminateFor = 2500 * time.Millisecond
)

// interrupt asks a step's process to stop, and to terminate if it hasn't in time. Who waits
// for it kills it after that (exec.Cmd.WaitDelay).
func interrupt(p *os.Process) error {
	go func() {
		wait, stop := context.WithTimeout(context.Background(), interruptFor)
		defer stop()
		<-wait.Done()
		_ = p.Signal(syscall.SIGTERM) // it may be over
	}()
	return p.Signal(os.Interrupt) //nolint:wrapcheck // exec says whose it is
}

// halt is what the twin has said of a job that runs, and the step that runs now.
type halt struct {
	mu sync.Mutex
	// asked is that its runner was asked to stop it, and gone that it is over, whoever
	// ended it.
	asked, gone bool
	// stop stops the step that runs, and spared says that it goes on though the job was
	// asked to stop, as its `if` holds even so.
	stop   context.CancelFunc
	spared bool
}

func (h *halt) state() (asked, gone bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asked, h.gone
}

// begin is the context of a step that starts: over at once if the job is, or was asked to
// stop and the step isn't spared.
func (h *halt) begin(ctx context.Context, spared bool) (context.Context, context.CancelFunc) {
	ctx, stop := context.WithCancel(ctx)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stop, h.spared = stop, spared
	if h.gone || h.asked && !spared {
		stop()
	}
	return ctx, stop
}

// say notes what the twin says of the job, and stops the step that runs if it has to.
func (h *halt) say(asked, gone bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked, h.gone = h.asked || asked, h.gone || gone
	if h.stop != nil && (h.gone || h.asked && !h.spared) {
		h.stop()
	}
}

// watch hears, while the job runs, that it was asked to stop or is over. What it gives ends
// the watching.
func (j *running) watch(ctx context.Context) (unwatch func()) {
	ctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	t := j.r.twin()
	go func() {
		defer close(done)
		after, err := t.seq(ctx)
		for err == nil && ctx.Err() == nil {
			const patience = 60 // seconds
			if !t.until(ctx, after, patience, "workflow_run_cancel_requested", "check_run_updated") {
				continue
			}
			var next int64
			if next, err = t.seq(ctx); err != nil {
				break
			}
			h, ok, _, err := t.job(ctx, j.h.Job)
			if err != nil {
				break
			}
			j.halt.say(ok && h.Stopping, !ok || h.Status == completed)
			after = next
		}
	}()
	return func() { stop(); <-done }
}

// scopeStopped is a step's scope as it would be had the job been asked to stop.
func (j *running) scopeStopped(env pairs) workflowplan.Scope {
	s := j.scope(env)
	s.Status = map[string]bool{"success": false, "failure": j.at.failed, "cancelled": true}
	return s
}

// progress tells the twin of the steps so far, as one starts: those before it with their
// logs, and it in progress.
func (j *running) progress(ctx context.Context) {
	r := report{Repo: j.h.Repository, Run: j.h.Job}
	for i, s := range j.ran {
		step := reportedStep{Name: s.name, Number: i + 1, Status: completed, Conclusion: s.conclusion}
		switch {
		case i == len(j.ran)-1:
			step.Status, step.Conclusion = "in_progress", ""
		case s.conclusion != skipped:
			step.Log = j.r.twin().logOf(ctx, j.mask(s.log.String()))
		}
		r.Steps = append(r.Steps, step)
	}
	if ok, said, err := j.r.twin().tell(ctx, r); err != nil || !ok {
		j.r.Log.Info("the steps so far weren't taken", "job", j.h.Job, "why", said, "err", err)
	}
}
