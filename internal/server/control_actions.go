package server

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The workflow runs that the twin starts by itself (card 324, docs/actions.md#the-switch):
// whether it does, a workflow_runs_set event, and those it couldn't start.

const wantActions = `whether to start workflow runs, such as {"start_runs": false} or {"repo": "acme/api", "start_runs": true}`

type setActionsRequest struct {
	At        *time.Time `json:"at,omitempty"`
	Repo      string     `json:"repo,omitempty"`
	StartRuns *bool      `json:"start_runs"`
}

func setActions(body *json.Decoder) (*time.Time, eventlog.Payload, error) {
	var req setActionsRequest
	if err := body.Decode(&req); err != nil {
		return nil, nil, err //nolint:wrapcheck // control.Causes says what it is
	}
	if req.StartRuns == nil {
		return nil, nil, fmt.Errorf("%w: start_runs is required", eventlog.ErrInvalid)
	}
	return req.At, orgdomain.WorkflowRunsSet{Repo: req.Repo, Start: *req.StartRuns}, nil
}

const wantDismissal = `the workflow runs to dismiss, such as {"repo": "acme/api"}, with "seq", "path" or "reason" for some of them, and with "standing": true for those to come too`

type dismissRequest struct {
	At *time.Time `json:"at,omitempty"`
	prdomain.WorkflowRunsDismissed
}

func dismissRuns(body *json.Decoder) (*time.Time, eventlog.Payload, error) {
	var req dismissRequest
	err := body.Decode(&req)
	return req.At, req.WorkflowRunsDismissed, err //nolint:wrapcheck // control.Causes says what it is
}

type actionsJSON struct {
	// StartRuns is the twin's switch, and Repositories those the harness named.
	StartRuns    bool                    `json:"start_runs"`
	Repositories map[string]bool         `json:"repositories"`
	NotStarted   []notStartedJSON        `json:"not_started"`
	Standing     []standingDismissalJSON `json:"standing_dismissals"`
}

// standingDismissalJSON is a standing dismissal, as it was asked for, the event that told it and how
// many runs it dismissed since.
type standingDismissalJSON struct {
	Repo      string `json:"repo"`
	Path      string `json:"path,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Seq       int64  `json:"seq"`
	Dismissed int    `json:"dismissed"`
}

type notStartedJSON struct {
	Seq      int64    `json:"seq"`
	At       string   `json:"at"`
	Actor    string   `json:"actor"`
	Repo     string   `json:"repo"`
	Path     string   `json:"path"`
	Event    string   `json:"event"`
	Activity string   `json:"activity,omitempty"`
	SHA      string   `json:"sha"`
	Branch   string   `json:"branch"`
	Whose    string   `json:"refused_by"`
	Why      []string `json:"reasons"`
	// Checks are the names its jobs' checks would have, those that the file tells.
	Checks []string `json:"checks,omitempty"`
	// Lists is false for one that GitHub makes none of either, and for what a schedule named
	// while the clock jumped.
	Lists bool `json:"refuses_lists"`
}

func (c *ownControl) actions(ctx context.Context) (any, error) {
	is, err := c.twin.Actions(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the twin's error says what it was doing
	}
	out := actionsJSON{StartRuns: is.Starts, Repositories: is.Repositories, NotStarted: []notStartedJSON{}, Standing: []standingDismissalJSON{}}
	for _, s := range is.Standing {
		out.Standing = append(out.Standing, standingDismissalJSON{Repo: s.Repo, Path: s.Path, Reason: s.Reason, Seq: s.Since, Dismissed: s.Dismissed})
	}
	for _, n := range is.NotStarted {
		out.NotStarted = append(out.NotStarted, notStartedJSON{
			Seq: n.Seq, At: projection.FormatTime(n.At), Actor: n.Actor, Repo: n.Repo, Path: n.Path, Event: n.Event, Activity: n.Activity,
			SHA: n.SHA, Branch: n.Branch, Whose: string(n.Whose), Why: n.Why, Lists: !n.None, Checks: n.Checks,
		})
	}
	return out, nil
}
