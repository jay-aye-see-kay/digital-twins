package graphql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The label mutations (card 095, docs/domain-issues.md#labels-and-milestones):
// createLabel, updateLabel and deleteLabel on a repository's labels, and
// addLabelsToLabelable, removeLabelsFromLabelable and clearLabelsFromLabelable
// on an issue's or a pull request's, over prdomain's label events. Recorded
// in issues-graphql (073 to 083):
//
//   - a name that is taken is UNPROCESSABLE "Name has already been taken"
//     beside a payload of nulls (074);
//   - someone without triage is FORBIDDEN "<login> does not have the correct
//     permissions to execute `<Mutation>`" (075, 080);
//   - a label that is gone is NOT_FOUND "Could not resolve to a node with the
//     global id of 'LA_...'." (083);
//   - a labelable's labels come back in the order they were made (077, 078).
//
// A label ID of another repository's, and what GitHub answers a colour that
// isn't six hex digits, weren't recorded: the first is NOT_FOUND (believed),
// the second not implemented. The labels input of the add and remove (with a
// rationale or a suggestion) is not implemented.

// msgLabelTaken is GitHub's refusal of a label name the repository has.
const msgLabelTaken = "Name has already been taken"

// labelOfNode is the label an LA_ node ID names, and its repository, as the
// viewer sees them: NOT_FOUND for none.
func (r *Resolver) labelOfID(ctx context.Context, id string) (orgproj.Repo, prproj.Label, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.Label {
		return orgproj.Repo{}, prproj.Label{}, nodeMissing(id)
	}
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return orgproj.Repo{}, prproj.Label{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	l, err := r.pulls.RepoLabelByID(ctx, v, repo.FullName(), n)
	if err != nil {
		return orgproj.Repo{}, prproj.Label{}, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return repo, l, nil
}

// labelRefusals are what a label mutation answers the domain's
// refusals: FORBIDDEN for who may not, NOT_FOUND for what isn't there, and
// not implemented for an input the domain refuses beyond a taken name.
func labelRefusals(ctx context.Context, mutation, id string) refusals {
	rf := commentRefusals(ctx, mutation, id, "with a label name, colour or description it refuses")
	rf.exists = func() error { return unprocessable(msgLabelTaken) }
	return rf
}

// CreateLabel makes a label (someone with triage; charlie, a reader, is
// FORBIDDEN: 075). A taken name is UNPROCESSABLE beside the payload (074).
func (m mutationResolver) CreateLabel(ctx context.Context, input model.CreateLabelInput) (*model.CreateLabelPayload, error) {
	const mutation = "CreateLabel"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	if !repo.Permission.AtLeast(orgdomain.Triage) {
		return nil, noPermission(viewerOf(ctx), mutation)
	}
	v := viewerOf(ctx)
	if _, err := m.r.pulls.RepoLabel(ctx, v, repo.FullName(), input.Name); err == nil {
		besidePayload(ctx, unprocessable(msgLabelTaken))
		return &model.CreateLabelPayload{ClientMutationID: input.ClientMutationID}, nil
	}
	if !prdomain.ValidLabelColor(input.Color) {
		return nil, notImplementedArg("Mutation.createLabel with a colour that isn't six hex digits")
	}
	p := prdomain.LabelCreated{Repo: repo.FullName(), Name: input.Name, Color: input.Color}
	if input.Description != nil {
		p.Description = *input.Description
	}
	if err := m.r.command(ctx, "Mutation.createLabel", p, labelRefusals(ctx, mutation, input.RepositoryID)); err != nil {
		return nil, err
	}
	l, err := m.r.pulls.RepoLabel(ctx, v, repo.FullName(), input.Name)
	if err != nil {
		return nil, fmt.Errorf("twin: the label just made: %w", err)
	}
	return &model.CreateLabelPayload{ClientMutationID: input.ClientMutationID, Label: labelModel(l)}, nil
}

// labelChanged is the event an updateLabel input makes: only what differs,
// nil for none.
func labelChanged(repo string, cur prproj.Label, input model.UpdateLabelInput) *prdomain.LabelChanged {
	ch := prdomain.LabelChanged{Repo: repo, Label: cur.Name}
	if input.Name != nil && *input.Name != cur.Name {
		ch.Name = input.Name
	}
	if input.Color != nil && *input.Color != cur.Color {
		ch.Color = input.Color
	}
	if input.Description != nil && *input.Description != deref(cur.Description) {
		ch.Description = input.Description
	}
	if ch.Name == nil && ch.Color == nil && ch.Description == nil {
		return nil
	}
	return &ch
}

// UpdateLabel renames, recolours or redescribes a label (captured: all three
// at once, 076). A name that is taken is UNPROCESSABLE (believed, as the
// create's); what isn't changed makes no event.
func (m mutationResolver) UpdateLabel(ctx context.Context, input model.UpdateLabelInput) (*model.UpdateLabelPayload, error) {
	const mutation = "UpdateLabel"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, cur, err := m.r.labelOfID(ctx, input.ID)
	if err != nil {
		return nil, err
	}
	if !repo.Permission.AtLeast(orgdomain.Triage) {
		return nil, noPermission(viewerOf(ctx), mutation)
	}
	if input.Color != nil && !prdomain.ValidLabelColor(*input.Color) {
		return nil, notImplementedArg("Mutation.updateLabel with a colour that isn't six hex digits")
	}
	name := cur.Name
	if ch := labelChanged(repo.FullName(), cur, input); ch != nil {
		if err := m.r.command(ctx, "Mutation.updateLabel", *ch, labelRefusals(ctx, mutation, input.ID)); err != nil {
			return nil, err
		}
		if ch.Name != nil {
			name = *ch.Name
		}
	}
	l, err := m.r.pulls.RepoLabel(ctx, viewerOf(ctx), repo.FullName(), name)
	if err != nil {
		return nil, fmt.Errorf("twin: the label just changed: %w", err)
	}
	return &model.UpdateLabelPayload{ClientMutationID: input.ClientMutationID, Label: labelModel(l)}, nil
}

// DeleteLabel deletes a label (captured: 082; again, NOT_FOUND, 083).
func (m mutationResolver) DeleteLabel(ctx context.Context, input model.DeleteLabelInput) (*model.DeleteLabelPayload, error) {
	const mutation = "DeleteLabel"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, cur, err := m.r.labelOfID(ctx, input.ID)
	if err != nil {
		return nil, err
	}
	if !repo.Permission.AtLeast(orgdomain.Triage) {
		return nil, noPermission(viewerOf(ctx), mutation)
	}
	p := prdomain.LabelDeleted{Repo: repo.FullName(), Label: cur.Name}
	if err := m.r.command(ctx, "Mutation.deleteLabel", p, labelRefusals(ctx, mutation, input.ID)); err != nil {
		return nil, err
	}
	return &model.DeleteLabelPayload{ClientMutationID: input.ClientMutationID}, nil
}

// labelable is the issue or pull request a labelableId names, as the viewer
// sees it, with its labels now (by name) and a way to read it again.
type labelable struct {
	commentSubject
	have []prproj.Label
}

// labelableOfNode finds it: FORBIDDEN for a viewer who can see it but has no
// triage, whether or not the labels change (captured: charlie, 080).
func (r *Resolver) labelableOfNode(ctx context.Context, id, mutation string) (labelable, error) {
	s, err := r.commentSubjectOfNode(ctx, id)
	if err != nil {
		return labelable{}, err
	}
	if !s.in.Permission.AtLeast(orgdomain.Triage) {
		return labelable{}, noPermission(viewerOf(ctx), mutation)
	}
	ls, err := r.pulls.Labels(ctx, viewerOf(ctx), s.issueID, prproj.LabelsByCreated, false, projection.PageArgs{Size: 1000})
	if err != nil {
		return labelable{}, fmt.Errorf("twin: %w", err)
	}
	return labelable{commentSubject: s, have: ls.Items}, nil
}

// answer is the labelable as the payload gives it.
func (l labelable) answer() (model.Labelable, error) {
	n, err := l.read()
	if err != nil {
		return nil, err
	}
	out, ok := n.(model.Labelable)
	if !ok {
		return nil, fmt.Errorf("%w: %T is not labelable", ErrUnexpected, n)
	}
	return out, nil
}

// labelNamesOf are the names of the labels the IDs name, all of them in the
// labelable's repository (a label of another is NOT_FOUND: believed), each once.
func (r *Resolver) labelNamesOf(ctx context.Context, l labelable, labelIDs []string) ([]string, error) {
	var names []string
	for _, id := range labelIDs {
		repo, label, err := r.labelOfID(ctx, id)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(repo.FullName(), l.repo) {
			return nil, nodeMissing(id)
		}
		if !slices.Contains(names, label.Name) {
			names = append(names, label.Name)
		}
	}
	return names, nil
}

// has says whether the labelable carries a label of that name.
func (l labelable) has(name string) bool {
	for _, x := range l.have {
		if orgdomain.Fold(x.Name) == orgdomain.Fold(name) {
			return true
		}
	}
	return false
}

// relabel appends the events that take each of names off (remove) or put it
// on the labelable, leaving out the ones already so.
func (m mutationResolver) relabel(ctx context.Context, field, mutation, id string, l labelable, names []string, remove bool) error {
	var events []eventlog.Payload
	for _, n := range names {
		switch {
		case remove && l.has(n):
			events = append(events, prdomain.IssueUnlabeled{Repo: l.repo, Number: l.number, Label: n})
		case !remove && !l.has(n):
			events = append(events, prdomain.IssueLabeled{Repo: l.repo, Number: l.number, Label: n})
		}
	}
	return m.r.issueWrites(ctx, field, commentRefusals(ctx, mutation, id, "with labels it refuses"), events)
}

// AddLabelsToLabelable puts labels on an issue or a pull request (captured:
// 077; charlie FORBIDDEN, 080). A label it has already changes nothing
// (believed).
func (m mutationResolver) AddLabelsToLabelable(ctx context.Context, input model.AddLabelsToLabelableInput) (*model.AddLabelsToLabelablePayload, error) {
	const mutation = "AddLabelsToLabelable"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	if len(input.Labels) > 0 {
		return nil, notImplementedArg("Mutation.addLabelsToLabelable with labels (rationales and suggestions)")
	}
	l, err := m.r.labelableOfNode(ctx, input.LabelableID, mutation)
	if err != nil {
		return nil, err
	}
	names, err := m.r.labelNamesOf(ctx, l, input.LabelIds)
	if err != nil {
		return nil, err
	}
	if err := m.relabel(ctx, "Mutation.addLabelsToLabelable", mutation, input.LabelableID, l, names, false); err != nil {
		return nil, err
	}
	out, err := l.answer()
	if err != nil {
		return nil, err
	}
	return &model.AddLabelsToLabelablePayload{ClientMutationID: input.ClientMutationID, Labelable: out}, nil
}

// RemoveLabelsFromLabelable takes labels off (captured: 078). One it doesn't
// have changes nothing (believed).
func (m mutationResolver) RemoveLabelsFromLabelable(ctx context.Context, input model.RemoveLabelsFromLabelableInput) (*model.RemoveLabelsFromLabelablePayload, error) {
	const mutation = "RemoveLabelsFromLabelable"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	l, err := m.r.labelableOfNode(ctx, input.LabelableID, mutation)
	if err != nil {
		return nil, err
	}
	names, err := m.r.labelNamesOf(ctx, l, input.LabelIds)
	if err != nil {
		return nil, err
	}
	if err := m.relabel(ctx, "Mutation.removeLabelsFromLabelable", mutation, input.LabelableID, l, names, true); err != nil {
		return nil, err
	}
	out, err := l.answer()
	if err != nil {
		return nil, err
	}
	return &model.RemoveLabelsFromLabelablePayload{ClientMutationID: input.ClientMutationID, Labelable: out}, nil
}

// ClearLabelsFromLabelable takes every label off (captured: 079).
func (m mutationResolver) ClearLabelsFromLabelable(ctx context.Context, input model.ClearLabelsFromLabelableInput) (*model.ClearLabelsFromLabelablePayload, error) {
	const mutation = "ClearLabelsFromLabelable"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	l, err := m.r.labelableOfNode(ctx, input.LabelableID, mutation)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(l.have))
	for i, x := range l.have {
		names[i] = x.Name
	}
	if err := m.relabel(ctx, "Mutation.clearLabelsFromLabelable", mutation, input.LabelableID, l, names, true); err != nil {
		return nil, err
	}
	out, err := l.answer()
	if err != nil {
		return nil, err
	}
	return &model.ClearLabelsFromLabelablePayload{ClientMutationID: input.ClientMutationID, Labelable: out}, nil
}
