package pullwrite

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// PullUpdate is the update of a pull request asked for. What is nil, or "", stays as it
// is.
type PullUpdate struct {
	Title, Body, Base   *string
	MaintainerCanModify *bool
	// State is Open or Closed.
	State prdomain.State
	// Facets are the events of its issue facet (labels, assignees, a milestone),
	// which go between the edit and the state. It is called once Update's own
	// checks pass, so an API that refuses something here does so after them; its
	// error is the write's answer.
	Facets func() ([]eventlog.Payload, error)
}

// UpdateResult is what came of an update: Updated, or why not. Every way of updating
// switches on all of them.
type UpdateResult int

// The results, in the order they are decided. Everything after Updated appended nothing.
// Those that end in Refused are the domain's refusal of one of the events,
// UpdateOutcome.Refusal.
const (
	// Updated is the pull request as asked: UpdateOutcome.Events are what it took,
	// none if it was so already.
	Updated UpdateResult = iota + 1
	// UpdateBaseUnsupported is a change of base branch that BaseChange names,
	// UpdateOutcome.Unsupported.
	UpdateBaseUnsupported
	// UpdateMaintainersUnsupported is a change of whether maintainers can modify it,
	// which the twin doesn't model.
	UpdateMaintainersUnsupported
	// UpdateEditRefused is a new title or body, with the base left alone.
	UpdateEditRefused
	// UpdateBaseRefused is an edit that changes the base, whatever else it does.
	UpdateBaseRefused
	// UpdateFacetRefused is one of PullUpdate.Facets, by index UpdateOutcome.Facet.
	UpdateFacetRefused
	// UpdateCloseRefused and UpdateReopenRefused are the change of state.
	UpdateCloseRefused
	UpdateReopenRefused
)

// UpdateOutcome is an update's result, with what an API needs to answer it.
type UpdateOutcome struct {
	Result      UpdateResult
	Events      []eventlog.Event
	Unsupported *reviewwrite.Unsupported
	Refusal     error
	Facet       int
}

// ReopenInvalid is why a reopening is invalid: an open pull request isn't asked to reopen.
const ReopenInvalid = "reopening a pull request with no commits between its branches"

// Update updates p, a pull request the viewer has read, as ask says: every way of
// changing its title, body, base or state is this command (REST's pulls/update and
// issues/update, GraphQL's updatePullRequest, closePullRequest and reopenPullRequest).
//
// A value it has already causes nothing, so restating a pull request appends nothing and
// bumps nothing (believed, as issues/update is captured to: issues-rest 036 and 049). A
// changed title, body and base are one pr_edited, so one base_ref_changed and one bump, as
// one request is (believed); then the facets, then the state. Closing a merged pull
// request changes nothing, as it is closed; reopening one is the domain's to refuse. A
// title no pull request can have is the domain's to refuse too.
func Update(p prproj.Pull, ask PullUpdate, appendAll AppendAll) (UpdateOutcome, error) {
	edit := ask.edit(p)
	if edit.Base != nil {
		if u := BaseChange(p, *edit.Base); u != nil {
			return UpdateOutcome{Result: UpdateBaseUnsupported, Unsupported: u}, nil
		}
	}
	if ask.MaintainerCanModify != nil && *ask.MaintainerCanModify != p.MaintainerCanModify {
		return UpdateOutcome{Result: UpdateMaintainersUnsupported}, nil
	}

	// refused is what the domain's refusal of each event is.
	var events []eventlog.Payload
	var refused []UpdateOutcome
	cause := func(e eventlog.Payload, o UpdateOutcome) { events, refused = append(events, e), append(refused, o) }
	switch {
	case edit.Base != nil:
		cause(edit, UpdateOutcome{Result: UpdateBaseRefused})
	case edit.Title != nil || edit.Body != nil:
		cause(edit, UpdateOutcome{Result: UpdateEditRefused})
	}
	if ask.Facets != nil {
		facets, err := ask.Facets()
		if err != nil {
			return UpdateOutcome{}, err
		}
		for i, f := range facets {
			cause(f, UpdateOutcome{Result: UpdateFacetRefused, Facet: i})
		}
	}
	switch {
	case ask.State == prdomain.Closed && p.State == prdomain.Open:
		cause(prdomain.PRClosed{Repo: p.Repo, Number: p.Number}, UpdateOutcome{Result: UpdateCloseRefused})
	case ask.State == prdomain.Open && p.State != prdomain.Open:
		cause(prdomain.PRReopened{Repo: p.Repo, Number: p.Number}, UpdateOutcome{Result: UpdateReopenRefused})
	}
	if len(events) == 0 {
		return UpdateOutcome{Result: Updated}, nil
	}
	evs, failed, err := appendAll(events...)
	switch {
	case err == nil:
		return UpdateOutcome{Result: Updated, Events: evs}, nil
	case failed < 0:
		return UpdateOutcome{}, err
	}
	out := refused[failed]
	out.Refusal = err
	return out, nil
}

// edit is the change asked for of p's title, body and base, with what is so already left
// out.
func (ask PullUpdate) edit(p prproj.Pull) prdomain.PREdited {
	body := ""
	if p.Body != nil {
		body = *p.Body
	}
	return prdomain.PREdited{
		Repo: p.Repo, Number: p.Number,
		Title: changed(ask.Title, p.Title), Body: changed(ask.Body, body), Base: changed(ask.Base, p.BaseBranch),
	}
}

// changed is a value asked for, or nil if it is what is there.
func changed(asked *string, now string) *string {
	if asked == nil || *asked == now {
		return nil
	}
	return asked
}
