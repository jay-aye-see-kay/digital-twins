package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Concurrency groups of GitHub Actions (card 332, docs/actions.md#concurrency-over-rest), after
// the descriptions alone: no answer of GitHub's was seen.

// The words of the 422s are believed.
const (
	msgAheadOfBoth  = "ahead_of_run and ahead_of_job are mutually exclusive"
	msgNotInGroup   = "The specified run or job is not in this concurrency group"
	paramAheadOfRun = "ahead_of_run"
	paramAheadOfJob = "ahead_of_job"
)

// ActionsListConcurrencyGroupsForRepository is GET
// /repos/{owner}/{repo}/actions/concurrency_groups.
func (s *service) ActionsListConcurrencyGroupsForRepository(ctx context.Context, p oas.ActionsListConcurrencyGroupsForRepositoryParams) (oas.ActionsListConcurrencyGroupsForRepositoryRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(p.PerPage.Value, "")
	if err != nil {
		return nil, err
	}
	page, err := s.pulls.ConcurrencyGroups(ctx, v, r.ID, projection.PageArgs{Size: int(pg.perPage), After: p.After.Value})
	if err != nil {
		return nil, concurrencyError(x, err)
	}
	groups := make([]*obj, len(page.Items))
	for i, g := range page.Items {
		groups[i] = newObj().set("group_name", g.Name).set("group_url", x.concurrencyURL(r, g.Name)).set("last_acquired_at", timestamp(g.AcquiredAt))
	}
	out, err := represented[oas.ConcurrencyGroupList](newObj().set("total_count", page.Total).set("concurrency_groups", groups), nil)
	if err != nil {
		return nil, err
	}
	var link string
	if page.HasNext {
		link = x.cursorLink(fmt.Sprintf("/repositories/%d/actions/concurrency_groups", r.ID), "next", paramAfter, paramBefore, page.EndCursor)
	}
	return &oas.ConcurrencyGroupListHeaders{Link: optLink(link), Response: *out}, nil
}

func (x *exchange) cursorLink(path, rel, set, drop, cursor string) string {
	return fmt.Sprintf("<%s>; rel=%q", x.api+path+"?"+x.queryWith([][2]string{{set, cursor}}, drop), rel)
}

func (x *exchange) concurrencyURL(r orgproj.Repo, group string) string {
	return x.repoAPI(r.FullName()) + "/actions/concurrency_groups/" + url.PathEscape(group)
}

func concurrencyError(x *exchange, err error) error {
	if errors.Is(err, projection.ErrCursor) {
		return x.notImplemented("a cursor the twin didn't give")
	}
	return actionsReadError(x, err)
}

// ActionsGetConcurrencyGroupForRepository is GET
// /repos/{owner}/{repo}/actions/concurrency_groups/{concurrency_group_name}.
func (s *service) ActionsGetConcurrencyGroupForRepository(ctx context.Context, p oas.ActionsGetConcurrencyGroupForRepositoryParams) (oas.ActionsGetConcurrencyGroupForRepositoryRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	ofRun, ofJob := p.AheadOfRun.Set, p.AheadOfJob.Set
	if ofRun && ofJob {
		return nil, x.fail(http.StatusUnprocessableEntity, msgAheadOfBoth)
	}
	name, value := paramAheadOfRun, p.AheadOfRun.Value
	if ofJob {
		name, value = paramAheadOfJob, p.AheadOfJob.Value
	}
	id, ok := wholeNumber(value)
	if (ofRun || ofJob) && (!ok || id < 1) {
		return nil, x.notImplemented("GitHub's answer to " + name + "=" + value)
	}
	g, err := s.pulls.ConcurrencyGroup(ctx, v, r.ID, p.ConcurrencyGroupName)
	if err != nil {
		return nil, concurrencyError(x, err)
	}
	if ofRun || ofJob {
		i := slices.IndexFunc(g.Members, func(m prproj.ConcurrencyMember) bool {
			return ofRun && m.JobID == 0 && m.RunID == id || ofJob && m.JobID == id
		})
		if i < 0 {
			return nil, x.fail(http.StatusUnprocessableEntity, msgNotInGroup)
		}
		g.Members = g.Members[:i+1]
	}
	members := make([]*obj, len(g.Members))
	for i, m := range g.Members {
		members[i] = x.memberObj(r, m)
	}
	return represented[oas.ConcurrencyGroup](newObj().set("group_name", g.Name).set("group_url", x.concurrencyURL(r, g.Name)).
		set("total_count", len(members)).set("group_members", members), nil)
}

// memberObj is what is in a group: a run, or with four fields more a job.
func (x *exchange) memberObj(r orgproj.Repo, m prproj.ConcurrencyMember) *obj {
	repo, status := r.FullName(), prdomain.CheckInProgress // it holds the group, though no runner has it
	if m.Position > 0 {
		status = prdomain.CheckPending
	}
	o := newObj().set("run_id", m.RunID).set("run_name", m.RunName).set("run_url", x.workflowRunURL(repo, m.RunID)).
		set("run_html_url", webURL+repo+"/actions/runs/"+strconv.FormatInt(m.RunID, 10)).set("status", string(status))
	if m.JobID != 0 {
		o.set("job_id", m.JobID).set("job_name", m.JobName).set("job_url", x.repoAPI(repo)+"/actions/jobs/"+strconv.FormatInt(m.JobID, 10)).
			set("job_html_url", jobPage(repo, m.RunID, m.JobID))
	}
	return o
}

// ActionsListConcurrencyGroupsForWorkflowRun is GET
// /repos/{owner}/{repo}/actions/runs/{run_id}/concurrency_groups.
func (s *service) ActionsListConcurrencyGroupsForWorkflowRun(ctx context.Context, p oas.ActionsListConcurrencyGroupsForWorkflowRunParams) (oas.ActionsListConcurrencyGroupsForWorkflowRunRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	all, err := s.pulls.ConcurrencyGroupsOfRun(ctx, v, r.ID, int64(p.RunID))
	if err != nil {
		return nil, concurrencyError(x, err)
	}
	pg, err := x.paginate(p.PerPage.Value, "")
	if err != nil {
		return nil, err
	}
	groups, link, err := x.groupPage(all, int(pg.perPage), p.After.Value, p.Before.Value, fmt.Sprintf("/repositories/%d/actions/runs/%d/concurrency_groups", r.ID, p.RunID))
	if err != nil {
		return nil, err
	}
	objs := make([]*obj, len(groups))
	for i, g := range groups {
		members := make([]*obj, len(g.Members))
		for k, m := range g.Members {
			ahead := paramAheadOfRun + "=" + strconv.FormatInt(m.RunID, 10)
			if m.JobID != 0 {
				ahead = paramAheadOfJob + "=" + strconv.FormatInt(m.JobID, 10)
			}
			members[k] = x.memberObj(r, m).set("position", m.Position).set("position_url", x.concurrencyURL(r, g.Name)+"?"+ahead)
		}
		objs[i] = newObj().set("group_name", g.Name).set("group_url", x.concurrencyURL(r, g.Name)).set("group_members", members)
	}
	out, err := represented[oas.ConcurrencyGroupRunList](newObj().set("total_count", len(all)).set("concurrency_groups", objs), nil)
	if err != nil {
		return nil, err
	}
	return &oas.ConcurrencyGroupRunListHeaders{Link: optLink(link), Response: *out}, nil
}

// groupPage is a page of a run's groups, which are in the order of their names, with its Link.
// "The after cursor paginates forward only and does not emit a rel="prev" Link; use before to
// page backward from a forward page's next cursor." So that names the last of its page.
func (x *exchange) groupPage(all []prproj.ConcurrencyGroup, size int, after, before, path string) ([]prproj.ConcurrencyGroup, string, error) {
	if after != "" && before != "" {
		return nil, "", x.notImplemented("GitHub's answer to after with before")
	}
	from, to := 0, len(all)
	if at := after + before; at != "" {
		c, err := projection.DecodeCursor(at)
		if err != nil || !c.HasKey {
			return nil, "", x.notImplemented("a cursor the twin didn't give")
		}
		i, found := slices.BinarySearchFunc(all, c.Key, func(g prproj.ConcurrencyGroup, name string) int { return strings.Compare(g.Name, name) })
		if to = i; before == "" {
			from, to = i, len(all)
			if found {
				from++
			}
		}
	}
	if before != "" {
		from = max(0, to-size)
	} else {
		to = min(to, from+size)
	}
	cursor := func(i int) string { return projection.Cursor{Key: all[i].Name, HasKey: true}.Encode() }
	var rels []string
	if to < len(all) && to > from {
		rels = append(rels, x.cursorLink(path, "next", paramAfter, paramBefore, cursor(to-1)))
	}
	if before != "" && from > 0 {
		rels = append(rels, x.cursorLink(path, "prev", paramBefore, paramAfter, cursor(from)))
	}
	return all[from:to], strings.Join(rels, ", "), nil
}
