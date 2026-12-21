package graphql

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Commit statuses (card 139, docs/checks.md): a commit's Status, whoever
// posted it. Believed from the schema's docs: no capture has a status yet
// (card 147).

func (r *Resolver) Status() exec.StatusResolver { return statusResolver{r: r} }

func (r *Resolver) StatusContext() exec.StatusContextResolver { return statusContextResolver{r: r} }

// Status is the commit's statuses combined: null when it has none (believed,
// docs/domain-checks.md C3), else the combined state and the latest status
// of each context (prproj.Combine, as REST's combined status).
func (cr commitResolver) Status(ctx context.Context, obj *model.Commit) (*model.Status, error) {
	repoID, sha, err := ids.ParseCommitNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, obj.ID)
	}
	all, err := cr.r.pulls.Statuses(ctx, viewerOf(ctx), repoID, sha)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Commit.")
	}
	if len(all) == 0 {
		return nil, nil //nolint:nilnil // a commit without statuses has a null status
	}
	combined := prproj.Combine(all)
	state, err := statusState(combined.State)
	if err != nil {
		return nil, err
	}
	out := &model.Status{ID: ids.NodeStatus(repoID, sha), State: state, Commit: obj, Contexts: make([]*model.StatusContext, 0, len(combined.Latest))}
	for _, st := range combined.Latest {
		m, err := statusContextModel(st, obj)
		if err != nil {
			return nil, err
		}
		out.Contexts = append(out.Contexts, m)
	}
	return out, nil
}

// statusState is a status's state as GraphQL's enum.
func statusState(s prdomain.StatusState) (model.StatusState, error) {
	m := model.StatusState(strings.ToUpper(string(s)))
	if !m.IsValid() {
		return "", fmt.Errorf("%w: status state %q", ErrUnexpected, s)
	}
	return m, nil
}

// statusContextModel is a status as GraphQL shows it, on its commit:
// updatedAt is its createdAt, as a status never changes.
func statusContextModel(st prproj.Status, commit *model.Commit) (*model.StatusContext, error) {
	state, err := statusState(st.State)
	if err != nil {
		return nil, err
	}
	return &model.StatusContext{
		ID: st.NodeID(), State: state, Context: st.Context, Description: st.Description, TargetURL: st.TargetURL,
		Creator: actorModel(st.Creator), CreatedAt: timestamp(st.CreatedAt), UpdatedAt: timestamp(st.CreatedAt), Commit: commit,
	}, nil
}

type statusResolver struct {
	UnimplementedStatus
	r *Resolver
}

// Context is the latest status of the context named, its name matched
// ignoring case as contexts are (believed), or null.
func (statusResolver) Context(_ context.Context, obj *model.Status, name string) (*model.StatusContext, error) {
	for _, c := range obj.Contexts {
		if strings.EqualFold(c.Context, name) {
			return c, nil
		}
	}
	return nil, nil //nolint:nilnil // no status has that context
}

type statusContextResolver struct {
	UnimplementedStatusContext
	r *Resolver
}

// AvatarURL is its creator's avatar: a user's, or for an App's bot the
// App's (believed, as REST's avatar_url).
func (statusContextResolver) AvatarURL(_ context.Context, obj *model.StatusContext, size *int) (*string, error) {
	var u string
	switch a := obj.Creator.(type) {
	case *model.Bot:
		u = urls.AppAvatar(int64(*a.DatabaseID), size)
	case *model.User:
		u = urls.Avatar(int64(*a.DatabaseID), size)
	default:
		return nil, fmt.Errorf("%w: a status's creator %T", ErrUnexpected, obj.Creator)
	}
	return &u, nil
}
