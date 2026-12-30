package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pullwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The ref mutations (card 107, docs/domain-git.md#refs): createRef,
// updateRef, updateRefs and deleteRef over prdomain's ref events, the same
// events REST's git/refs writes append. None is recorded (card 051), so
// what they answer is believed: someone without write is FORBIDDEN as for
// the other mutations, a ref ID that names nothing is NOT_FOUND, and a name
// that is taken is UNPROCESSABLE "A ref named "<name>" already exists in the
// repository.". A move or a deletion the branch's rule refuses is
// UNPROCESSABLE with REST's words (inferred). What GitHub answers anything
// else the domain refuses (a move that isn't a fast-forward, an object the
// repository doesn't have, a name git refuses, a write on an archived
// repository) isn't known, so the twin says not implemented rather than guess
// a message.

// zeroOid is updateRefs' "no ref": as beforeOid, the ref must not exist; as
// afterOid, delete it.
const zeroOid = "0000000000000000000000000000000000000000"

// refWriteRepo is the repository a ref mutation writes to, once the viewer
// may: write permission, else FORBIDDEN.
func refWriteRepo(ctx context.Context, repo orgproj.Repo, mutation string) error {
	if !repo.Permission.AtLeast(orgdomain.Write) {
		return noPermission(viewerOf(ctx), mutation)
	}
	if repo.Archived {
		return notImplementedArg("Mutation." + lowerFirst(mutation) + " on an archived repository")
	}
	return nil
}

// checkOid refuses an object ID the twin doesn't model: a SHA-1's 40 hex
// digits only.
func checkOid(mutation, oid string) error {
	if len(oid) != len(zeroOid) || strings.Trim(oid, "0123456789abcdef") != "" {
		return notImplementedArg("Mutation." + lowerFirst(mutation) + " with an oid that isn't 40 lower-case hex digits")
	}
	return nil
}

// protectedChange are a mutation's answers to a change of a branch that its
// rule refuses, UNPROCESSABLE with REST's words (inferred: no mutation is
// captured), and to one GitHub's answer to isn't known: a branch it may not
// make is one (B15). A ruleset's have REST's words for it, a creation's too
// (docs/rulesets.md#the-words).
func protectedChange(field string) []refusalCase {
	return []refusalCase{
		{err: prdomain.ErrBranchProtected, detail: func(err error) error {
			switch {
			case prdomain.RulesetRefused(err):
				return unprocessable("%s", prdomain.RulesetWords(err))
			case prdomain.CreationRefused(err):
				return notImplementedArg(field + ": GitHub's answer to making a branch its rule refuses (" + prdomain.ProtectionWords(err) + ")")
			}
			return unprocessable("%s", prdomain.ProtectionWords(err))
		}},
		{err: prdomain.ErrProtectionUnmodelled, detail: func(err error) error { return notImplementedArg(field + ": " + prdomain.ProtectionCase(err)) }},
	}
}

// refRefusals are what a ref mutation answers the domain's refusals.
func refRefusals(ctx context.Context, mutation, full string) refusals {
	unknown := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation." + lowerFirst(mutation) + " " + what) }
	}
	return refusals{
		cases: append(protectedChange("Mutation."+lowerFirst(mutation)), []refusalCase{
			{err: prdomain.ErrRefUnmodelled, answer: unknown("on a pull request's branch, the default branch or refs/pull/")},
			{err: prdomain.ErrNotFastForward, answer: unknown("that isn't a fast-forward, without force")},
			{err: prdomain.ErrNotCommit, answer: unknown("to an object that isn't a commit")},
		}...),
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		exists: func() error {
			return unprocessable("A ref named \"%s\" already exists in the repository.", full)
		},
		invalid:   unknown("with a ref the domain refuses"),
		reference: unknown("to an object the repository doesn't have, or of a ref that is gone"),
	}
}

// readRef reads a ref again after a write, for a payload.
func (r *Resolver) readRef(ctx context.Context, repo orgproj.Repo, full string) (*model.Ref, error) {
	refs, err := r.pulls.GitRefs(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fmt.Errorf("twin: the refs of %s: %w", repo.FullName(), err)
	}
	for _, g := range refs.Refs {
		if g.Name == full {
			return refModel(refs.RepoID, g, ""), nil
		}
	}
	return nil, fmt.Errorf("%w: %s", errRefGone, full)
}

// CreateRef makes a ref at a commit. The name is the full one
// (refs/heads/...).
func (m mutationResolver) CreateRef(ctx context.Context, input model.CreateRefInput) (*model.CreateRefPayload, error) {
	const mutation = "CreateRef"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	if err := refWriteRepo(ctx, repo, mutation); err != nil {
		return nil, err
	}
	if err := checkOid(mutation, input.Oid); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(input.Name, "refs/") || gitmodel.CheckRefName(input.Name) != nil {
		return nil, notImplementedArg("Mutation.createRef with a name that isn't a valid full ref name")
	}
	p := prdomain.RefCreated{Repo: repo.FullName(), Ref: input.Name, SHA: input.Oid}
	if err := m.r.command(ctx, "Mutation.createRef", p, refRefusals(ctx, mutation, input.Name)); err != nil {
		return nil, err
	}
	ref, err := m.r.readRef(ctx, repo, input.Name)
	if err != nil {
		return nil, err
	}
	return &model.CreateRefPayload{ClientMutationID: input.ClientMutationID, Ref: ref}, nil
}

// writableRef is the ref a mutation names by ID, once the viewer may write
// it: NOT_FOUND for one that is gone.
func (r *Resolver) writableRef(ctx context.Context, id, mutation string) (orgproj.Repo, prproj.GitRef, error) {
	repo, g, ok, err := r.refOfNode(ctx, id)
	if err != nil {
		return orgproj.Repo{}, prproj.GitRef{}, err
	}
	if !ok {
		return orgproj.Repo{}, prproj.GitRef{}, nodeMissing(id)
	}
	if err := refWriteRepo(ctx, repo, mutation); err != nil {
		return orgproj.Repo{}, prproj.GitRef{}, err
	}
	return repo, g, nil
}

// UpdateRef moves a ref; without force only a fast-forward. Moving it where
// it is appends nothing.
func (m mutationResolver) UpdateRef(ctx context.Context, input model.UpdateRefInput) (*model.UpdateRefPayload, error) {
	const mutation = "UpdateRef"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, g, err := m.r.writableRef(ctx, input.RefID, mutation)
	if err != nil {
		return nil, err
	}
	if err := checkOid(mutation, input.Oid); err != nil {
		return nil, err
	}
	if g.SHA != input.Oid {
		p := prdomain.RefUpdated{Repo: repo.FullName(), Ref: g.Name, SHA: input.Oid, Force: input.Force != nil && *input.Force}
		if err := m.r.command(ctx, "Mutation.updateRef", p, refRefusals(ctx, mutation, g.Name)); err != nil {
			return nil, err
		}
	}
	ref, err := m.r.readRef(ctx, repo, g.Name)
	if err != nil {
		return nil, err
	}
	return &model.UpdateRefPayload{ClientMutationID: input.ClientMutationID, Ref: ref}, nil
}

// DeleteRef deletes a ref; what it pointed at stays.
func (m mutationResolver) DeleteRef(ctx context.Context, input model.DeleteRefInput) (*model.DeleteRefPayload, error) {
	const mutation = "DeleteRef"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, g, err := m.r.writableRef(ctx, input.RefID, mutation)
	if err != nil {
		return nil, err
	}
	p, err := m.r.pulls.RefDeletion(ctx, viewerOf(ctx), repo.FullName(), g.Name)
	if err != nil {
		return nil, fmt.Errorf("twin: deleting %s: %w", g.Name, err)
	}
	if err := m.r.command(ctx, "Mutation.deleteRef", p, refRefusals(ctx, mutation, g.Name)); err != nil {
		return nil, err
	}
	return &model.DeleteRefPayload{ClientMutationID: input.ClientMutationID}, nil
}

// UpdateRefs creates, moves and deletes refs all or none (the schema: "all
// updates are performed atomically"): a ref that isn't there is created, an
// afterOid of zeros deletes one, and a beforeOid must be where the ref is
// (zeros: that it isn't there). A beforeOid that doesn't match, and a name
// listed twice, are not implemented (what GitHub answers isn't known).
func (m mutationResolver) UpdateRefs(ctx context.Context, input model.UpdateRefsInput) (*model.UpdateRefsPayload, error) {
	const mutation = "UpdateRefs"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	if err := refWriteRepo(ctx, repo, mutation); err != nil {
		return nil, err
	}
	refs, err := m.r.pulls.GitRefs(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fmt.Errorf("twin: the refs of %s: %w", repo.FullName(), err)
	}
	at := make(map[string]string, len(refs.Refs))
	for _, g := range refs.Refs {
		at[g.Name] = g.SHA
	}
	var ps []eventlog.Payload
	var rfs []refusals
	seen := map[string]bool{}
	for _, u := range input.RefUpdates {
		p, err := refUpdateCause(repo.FullName(), u, at, seen)
		if err != nil {
			return nil, err
		}
		if p != nil {
			ps = append(ps, p)
			rfs = append(rfs, refRefusals(ctx, mutation, u.Name))
		}
	}
	prdomain.WriteTogether(ps, true)
	if err := m.r.commandAll(ctx, "Mutation.updateRefs", ps, rfs); err != nil {
		return nil, err
	}
	return &model.UpdateRefsPayload{ClientMutationID: input.ClientMutationID}, nil
}

// refUpdateCause is the event one RefUpdate makes, nil for none (a ref moved
// where it is).
func refUpdateCause(repo string, u *model.RefUpdate, at map[string]string, seen map[string]bool) (eventlog.Payload, error) {
	const mutation = "UpdateRefs"
	if seen[u.Name] {
		return nil, notImplementedArg("Mutation.updateRefs naming a ref twice")
	}
	seen[u.Name] = true
	if err := checkOid(mutation, u.AfterOid); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(u.Name, "refs/") || gitmodel.CheckRefName(u.Name) != nil {
		return nil, notImplementedArg("Mutation.updateRefs with a name that isn't a valid full ref name")
	}
	cur, exists := at[u.Name]
	if u.BeforeOid != nil {
		if err := checkOid(mutation, *u.BeforeOid); err != nil {
			return nil, err
		}
		if (*u.BeforeOid == zeroOid && exists) || (*u.BeforeOid != zeroOid && *u.BeforeOid != cur) {
			return nil, notImplementedArg("Mutation.updateRefs with a beforeOid the ref isn't at")
		}
	}
	switch {
	case u.AfterOid == zeroOid && !exists:
		return nil, notImplementedArg("Mutation.updateRefs deleting a ref that isn't there")
	case u.AfterOid == zeroOid:
		return prdomain.RefDeleted{Repo: repo, Ref: u.Name}, nil
	case !exists:
		return prdomain.RefCreated{Repo: repo, Ref: u.Name, SHA: u.AfterOid}, nil
	case cur == u.AfterOid:
		return nil, nil //nolint:nilnil // nothing to do
	}
	return prdomain.RefUpdated{Repo: repo, Ref: u.Name, SHA: u.AfterOid, Force: u.Force != nil && *u.Force}, nil
}

// commandAll is command for several causes, appended all or none
// (Writer.AppendAll), a refusal answered by the refused cause's refusals.
func (r *Resolver) commandAll(ctx context.Context, field string, ps []eventlog.Payload, rfs []refusals) error {
	_, err := r.commandAllEvents(ctx, field, ps, rfs)
	return err
}

// commandAllEvents is commandAll that returns the events appended, in
// order.
func (r *Resolver) commandAllEvents(ctx context.Context, field string, ps []eventlog.Payload, rfs []refusals) ([]eventlog.Event, error) {
	if len(ps) == 0 {
		return nil, nil
	}
	evs, failed, err := r.appender(ctx, field)(ps...)
	if err == nil || failed < 0 {
		return evs, err
	}
	return nil, rfs[failed].refused(field, err)
}

// refused is the mutation field's answer to err, the domain's refusal of an event of a
// batch (commandAllEvents', or a shared command's).
func (rf refusals) refused(field string, err error) error {
	if answer := rf.answerTo(err, orgdomain.RefusalOf(err)); answer != nil {
		return answer()
	}
	return fmt.Errorf("%w: %s: %w", errUnmapped, field, err)
}

// appender is the one append function for the mutation field, all or none
// (Writer.AppendAll): commandAllEvents', and a shared command's
// (pullwrite.AppendAll says what failed and err are).
func (r *Resolver) appender(ctx context.Context, field string) pullwrite.AppendAll {
	return func(ps ...eventlog.Payload) ([]eventlog.Event, int, error) {
		if r.writer == nil {
			return nil, -1, fmt.Errorf("%w: %s", errNoWriter, field)
		}
		if err := requireReach(ctx, ps...); err != nil {
			return nil, -1, err
		}
		evs, failed, err := r.writer.AppendAll(auth.CredentialFrom(ctx), ps...)
		switch {
		case err == nil:
			return evs, -1, nil
		case len(evs) > 0:
			return nil, -1, fmt.Errorf("twin: %s: %d of %d causes appended: %w", field, len(evs), len(ps), err)
		case errors.Is(err, orgdomain.ErrAppPermission):
			return nil, -1, integrationForbidden() // as commandEvent
		case errors.Is(err, prdomain.ErrOwnersUnmodelled):
			return nil, -1, notImplementedArg(field + ": " + prdomain.OwnersCase(err)) // as commandEvent
		case errors.Is(err, prdomain.ErrQueueUnmodelled):
			return nil, -1, notImplementedArg(field + ": " + prdomain.QueueCase(err))
		case orgdomain.RefusalOf(err) == orgdomain.NotRefused || failed < 0 || failed >= len(ps):
			return nil, -1, fmt.Errorf("twin: %w", err)
		}
		return nil, failed, err //nolint:wrapcheck // the domain's refusal, for the caller to map
	}
}
