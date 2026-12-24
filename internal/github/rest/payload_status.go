package rest

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

const (
	// maxStatusBranches is from the schema: "a maximum of 10 branches".
	maxStatusBranches = 10
	// statusTime is how every published sample writes a status's times.
	statusTime = "2006-01-02T15:04:05+00:00"
)

// commitStatusPayload is a commit status as REST has it, with its commit as a list
// has it and the branches that hold the commit.
func commitStatusPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutStatus)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload repository: %w", err)
	}
	b, err := s.branches(ctx, x, x.viewer, r)
	if err != nil {
		return nil, err
	}
	all, err := s.statusesOf(ctx, x.viewer, b.GitObjects, about.SHA)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(st prproj.Status) bool { return st.ID == about.ID })
	if i < 0 {
		return nil, fmt.Errorf("%w: status %d", errStatusLost, about.ID)
	}
	commit, _, err := s.restCommit(ctx, x, x.viewer, r.ID, about.SHA)
	if err != nil {
		return nil, err
	}
	branches := []*obj{}
	for _, name := range statusBranches(b, about.SHA, r.DefaultBranch) {
		o, err := s.shortBranch(ctx, x, x.viewer, b, x.repoAPI(r.FullName()), name, false)
		if err != nil {
			return nil, err
		}
		branches = append(branches, o)
	}
	st := x.statusObj(r.FullName(), all[i], false)
	at := all[i].CreatedAt.UTC().Format(statusTime)
	o := newObj().set("id", about.ID).set("sha", about.SHA).set("name", r.FullName())
	for _, k := range []string{"target_url", "avatar_url", "context", "description", "state"} {
		o.set(k, st.vals[k])
	}
	return o.set("commit", commit).set("branches", branches).set("created_at", at).set("updated_at", at), nil
}

// statusBranches are the first ten branches that have the commit in their
// history: the default one, then by name, the order of the published samples
// (open question W59).
func statusBranches(b prproj.Branches, sha, first string) []string {
	names := slices.DeleteFunc(b.Store.Branches(), func(name string) bool {
		tip, ok := b.Store.Tip(name)
		return !ok || !b.Store.IsAncestor(sha, tip.SHA)
	})
	slices.SortStableFunc(names, func(a, b string) int {
		switch {
		case a == first && b != first:
			return -1
		case b == first && a != first:
			return 1
		}
		return strings.Compare(a, b)
	})
	return names[:min(len(names), maxStatusBranches)]
}
