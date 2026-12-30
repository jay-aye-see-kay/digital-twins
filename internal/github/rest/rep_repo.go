package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// A repository is the same fields in three schemas (minimal-repository in an
// organisation's or a user's list, repository in the viewer's list and an
// installation's, full-repository on its own), which fields.txt lists
// separately and which the generated types keep apart. One function builds
// the shared fields; each operation decodes them into its type.

// repoObj builds a repository as the viewer sees it. permissions is the
// viewer's effective permission and is left out for an anonymous caller
// (observed 2026-11-29: no permissions key at all, where a non-member gets
// pull only), but in an organisation's list (ReposListForOrg). The fork count is
// every fork, visible or not. stargazers_count, watchers_count and watchers
// are all the star count: REST's "watchers" are stargazers, a GitHub naming
// quirk (docs/domain.md); its watchers proper are subscribers_count, on the
// full representation only. An App's token and JWT are their own case (in
// the body).
func (s *service) repoObj(ctx context.Context, x *exchange, v auth.Viewer, r orgdb.Repo) (*obj, error) {
	forks, err := s.reader.ForkCount(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("fork count: %w", err)
	}
	stars, _, err := s.reader.StarCounts(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("star count: %w", err)
	}
	o := x.simpleRepoObj(r)
	o.set("git_url", gitURL+r.FullName()+".git").set("ssh_url", sshURL+r.FullName()+".git").
		set("clone_url", webURL+r.FullName()+".git").set("svn_url", webURL+r.FullName()).
		set("mirror_url", nil).set("homepage", optString(r.Homepage)).set("language", nil).
		set("forks_count", forks).set("stargazers_count", stars).set("watchers_count", stars).
		set("default_branch", r.DefaultBranch).set("open_issues_count", r.OpenIssues).
		set("is_template", r.IsTemplate).set("topics", r.TopicNames()).
		set("has_issues", r.HasIssues).set("has_projects", r.HasProjects).set("has_wiki", r.HasWiki).
		set("has_pages", hasPages(r)).
		setIf(x.version == Version20221128, "has_downloads", hasDownloads(r)).
		set("has_discussions", r.HasDiscussions).set("has_pull_requests", r.HasPullRequests).
		set("archived", r.Archived).set("disabled", r.Disabled).set("visibility", string(r.Visibility)).
		set("pushed_at", nil).set("created_at", timestamp(r.CreatedAt)).set("updated_at", timestamp(r.UpdatedAt)).
		set("forks", forks).set("open_issues", r.OpenIssues).set("watchers", stars).
		set("allow_forking", r.Settings.AllowForking).set("license", license(r)).
		set("pull_request_creation_policy", string(r.Settings.PullRequestCreationPolicy)).
		set("size", r.Size).set("web_commit_signoff_required", r.Settings.WebCommitSignoffRequired)
	if r.PushedAt != nil {
		o.set("pushed_at", timestamp(*r.PushedAt))
	}
	switch {
	case x.cred.App != "":
		// An access token's 201, to the App's JWT: no permissions
		// (captured: org-apps 008 and 046).
		return o, nil
	case x.cred.Installation != nil:
		// An installation token has permissions, not a role: every flag is
		// false, whatever it may do (captured: org-apps 009, 010 and 016).
		return o.set("permissions", permissions(orgdomain.None)), nil
	}
	return o.setIf(v != "", "permissions", permissions(r.Permission)), nil
}

// simpleRepoObj is the identity of a repository and its URL templates, the
// fields every repository representation starts with: all a repository
// invitation shows of it (captured: org-reads), and the fields
// minimal-repository requires.
func (x *exchange) simpleRepoObj(r orgdb.Repo) *obj {
	api := x.repoAPI(r.FullName())
	o := newObj().
		set("id", r.ID).set("node_id", r.NodeID()).set("name", r.Name).set("full_name", r.FullName()).
		set("owner", x.simpleUser(r.Owner)).set("private", r.Private()).
		set("html_url", webURL+r.FullName()).set("description", optString(r.Description)).
		set("fork", r.Fork).set("url", api)
	for _, t := range repoTemplates() {
		o.set(t.field, api+t.suffix)
	}
	return o
}

// fullRepoObj is a repository's own representation: the shared fields, the
// owning organisation, and for a fork its parent and the root of its fork
// network, without the viewer's permissions (captured 2026-12-02, forks: not
// even for an admin of the source). A parent or source the viewer can't read
// is left out (believed: not observed).
//
// A viewer with push also gets the merge settings: the merge methods (card
// 041), auto-merge, branch deletion and update, the default commit titles and
// messages, and in 2022-11-28 use_squash_pr_title_as_default (captured: alpha
// and admin got them, charlie with read and anonymous none; 2026-03-10 has no
// use_squash_pr_title_as_default). Every viewer gets network_count,
// temp_clone_token (tempCloneToken), and an organisation's repository
// custom_properties; an admin security_and_analysis, on a public repository
// only (orgdb.SecurityAndAnalysis).
func (s *service) fullRepoObj(ctx context.Context, x *exchange, v auth.Viewer, r orgdb.Repo) (*obj, error) {
	o, err := s.repoObj(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	if v != "" && r.Permission.AtLeast(orgdomain.Write) {
		m, st := r.MergeMethods(), r.Settings
		o.set("allow_merge_commit", m.MergeCommit).set("allow_squash_merge", m.Squash).set("allow_rebase_merge", m.Rebase).
			set("allow_auto_merge", st.AllowAutoMerge).set("delete_branch_on_merge", st.DeleteBranchOnMerge).
			set("allow_update_branch", st.AllowUpdateBranch).
			setIf(x.version == Version20221128, "use_squash_pr_title_as_default", st.UseSquashPRTitleAsDefault()).
			set(fieldSquashTitle, st.SquashMergeCommitTitle).set(fieldSquashMessage, st.SquashMergeCommitMessage).
			set(fieldMergeTitle, st.MergeCommitTitle).set(fieldMergeMessage, st.MergeCommitMessage)
	}
	o.set("network_count", r.NetworkCount).set("temp_clone_token", tempCloneToken(v, r))
	if r.Owner.Kind == orgdb.KindOrganization {
		o.set("custom_properties", customProperties(r))
	}
	if r.Security != nil && !r.Private() {
		o.set("security_and_analysis", securityAndAnalysis(*r.Security))
	}
	if r.Owner.Kind == orgdb.KindOrganization {
		o.set("organization", x.simpleUser(r.Owner))
	}
	_, subscribers, err := s.reader.StarCounts(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("subscriber count: %w", err)
	}
	o.set("subscribers_count", subscribers)
	if !r.Fork || r.ParentID == nil {
		return o, nil
	}
	parent, err := s.reader.RepoByID(ctx, v, *r.ParentID)
	if errors.Is(err, orgdb.ErrNotFound) {
		return o, nil
	}
	if err != nil {
		return nil, fmt.Errorf("parent: %w", err)
	}
	po, err := s.repoObj(ctx, x, "", parent)
	if err != nil {
		return nil, err
	}
	o.set("parent", po)
	source := parent
	for source.Fork && source.ParentID != nil {
		next, err := s.reader.RepoByID(ctx, v, *source.ParentID)
		if errors.Is(err, orgdb.ErrNotFound) {
			return o, nil
		}
		if err != nil {
			return nil, fmt.Errorf("source: %w", err)
		}
		source = next
	}
	so, err := s.repoObj(ctx, x, "", source)
	if err != nil {
		return nil, err
	}
	return o.set("source", so), nil
}

// tempCloneToken is GitHub's temporary credential for cloning a private
// repository: "" for a public one, and null for an anonymous caller
// (captured 2026-12-02 and 2026-12-03, every repos/get of the lab).
func tempCloneToken(v auth.Viewer, r orgdb.Repo) any {
	if v == "" {
		return nil
	}
	return r.TempCloneToken(v)
}

// securityAndAnalysis is REST's security_and_analysis of a repository.
func securityAndAnalysis(sa orgdb.SecurityAndAnalysis) *obj {
	status := func(on bool) *obj {
		if on {
			return newObj().set("status", "enabled")
		}
		return newObj().set("status", "disabled")
	}
	return newObj().
		set("dependabot_security_updates", status(sa.DependabotSecurityUpdates)).
		set("secret_scanning", status(sa.SecretScanning)).
		set("secret_scanning_non_provider_patterns", status(sa.SecretScanningNonProviderPatterns)).
		set("secret_scanning_push_protection", status(sa.SecretScanningPushProtection)).
		set("secret_scanning_validity_checks", status(sa.SecretScanningValidityChecks))
}
