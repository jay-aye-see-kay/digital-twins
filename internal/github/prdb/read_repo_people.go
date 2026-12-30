package prdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// What a repository's GraphQL fields read of the pull request domain (card
// 082): who took part in its issues and pull requests, how the viewer last merged one,
// and which community health files its content has. Each first reads the
// repository as the viewer sees it (orgdb.Reader.Repo, bound to the
// viewer's access key), and every query after is keyed off that repository
// alone.

// Participants are the accounts that took part in a repository's issues
// and pull requests: their authors and the authors of their comments and
// reviews, in ID order (GraphQL's mentionableUsers adds them to the
// repository's readers; believed, from GitHub's "participants" in its
// mention suggestions). Plain issues' authors and commenters count (review
// fixes for 091; believed: GitHub suggests anyone who took part in the
// repository's conversations), except to an installation token without
// issues, which can't read plain issues (as REST's plainIssuesHidden).
// Which of them the viewer may see is the caller's (orgdb's
// repoUserVisible narrows the list, card 082's review fixes).
func (r *Reader) Participants(ctx context.Context, v Viewer, fullName string) ([]int64, error) {
	repo, err := r.org.Repo(ctx, v, fullName)
	if err != nil {
		return nil, fmt.Errorf("participants: %w", err)
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("participants: %w", err)
	}
	g := orgdb.CredentialFrom(ctx).Installation
	pullsOnly := g != nil && g.Permissions["issues"] == ""
	return queryAll(ctx, db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT author_id FROM issues WHERE repo_id = ?1 AND (NOT ?2 OR pull_id IS NOT NULL)
		UNION SELECT c.author_id FROM issue_comments c JOIN issues i ON i.id = c.issue_id WHERE i.repo_id = ?1 AND (NOT ?2 OR i.pull_id IS NOT NULL)
		UNION SELECT w.author_id FROM reviews w JOIN pulls p ON p.id = w.pull_id WHERE p.repo_id = ?1 AND w.state <> 'pending'
		UNION SELECT c.author_id FROM review_comments c JOIN pulls p ON p.id = c.pull_id
			JOIN reviews w ON w.id = c.review_id WHERE p.repo_id = ?1 AND w.state <> 'pending'
		ORDER BY 1`, repo.ID, pullsOnly)
}

// LastMergeMethod is how the viewer last merged one of a repository's pull
// requests, and false if they never merged one: the latest merge by when,
// then by the pull request's ID (GraphQL's viewerDefaultMergeMethod;
// believed: a merge through either API counts, as one through the web does).
func (r *Reader) LastMergeMethod(ctx context.Context, v Viewer, fullName string) (string, bool, error) {
	repo, err := r.org.Repo(ctx, v, fullName)
	if err != nil {
		return "", false, fmt.Errorf("last merge method: %w", err)
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return "", false, fmt.Errorf("last merge method: %w", err)
	}
	methods, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var m string
		return m, scanErr(rows.Scan(&m))
	}, `SELECT merge_method FROM pulls WHERE repo_id = ? AND merged_at IS NOT NULL AND merge_method IS NOT NULL
		AND merged_by_id = (SELECT id FROM actors WHERE login_key = ?)
		ORDER BY merged_at DESC, id DESC LIMIT 1`, repo.ID, orgdb.ViewerKey(v))
	if err != nil || len(methods) == 0 {
		return "", false, err
	}
	return methods[0], true, nil
}

// CommunityFiles says which of GitHub's community health files a
// repository has on its default branch, or, failing that, its owner's
// public .github repository has (GitHub's default community health files;
// believed, from GitHub's docs: the names compared case-insensitively).
type CommunityFiles struct {
	// SecurityPolicy is a SECURITY.md at the root, in docs/ or in .github/.
	SecurityPolicy bool
	// IssueTemplateConfig is .github/ISSUE_TEMPLATE/config.yml (or .yaml),
	// which sets the contact links and whether blank issues are allowed.
	IssueTemplateConfig bool
	// Funding is .github/FUNDING.yml, which sets the funding links.
	Funding bool
}

// communityPaths are the lowercase paths of each community health file.
var communityPaths = map[string]func(*CommunityFiles){ //nolint:gochecknoglobals // a constant table
	"security.md":                        func(c *CommunityFiles) { c.SecurityPolicy = true },
	"docs/security.md":                   func(c *CommunityFiles) { c.SecurityPolicy = true },
	".github/security.md":                func(c *CommunityFiles) { c.SecurityPolicy = true },
	".github/issue_template/config.yml":  func(c *CommunityFiles) { c.IssueTemplateConfig = true },
	".github/issue_template/config.yaml": func(c *CommunityFiles) { c.IssueTemplateConfig = true },
	".github/funding.yml":                func(c *CommunityFiles) { c.Funding = true },
}

// CommunityFiles reads a repository's community health files, as the
// viewer sees the repository.
func (r *Reader) CommunityFiles(ctx context.Context, v Viewer, fullName string) (CommunityFiles, error) {
	repo, err := r.org.Repo(ctx, v, fullName)
	if err != nil {
		return CommunityFiles{}, fmt.Errorf("community files: %w", err)
	}
	var out CommunityFiles
	if err := r.communityFiles(ctx, repo, &out); err != nil {
		return CommunityFiles{}, err
	}
	if repo.Name == ".github" {
		return out, nil
	}
	dot, err := r.org.Repo(ctx, v, repo.Owner.Login+"/.github")
	switch {
	case errors.Is(err, orgdb.ErrNotFound):
		return out, nil
	case err != nil:
		return CommunityFiles{}, fmt.Errorf("community files: %w", err)
	case dot.Visibility != orgdomain.Public:
		return out, nil // GitHub takes the defaults from a public .github only
	}
	return out, r.communityFiles(ctx, dot, &out)
}

// communityFiles sets in out the files repo's default branch has.
func (r *Reader) communityFiles(ctx context.Context, repo orgdb.Repo, out *CommunityFiles) error {
	db, err := r.p.Read(ctx)
	if err != nil {
		return fmt.Errorf("community files: %w", err)
	}
	paths, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var p string
		return p, scanErr(rows.Scan(&p))
	}, `SELECT f.path FROM git_branches b JOIN git_files f ON f.repo_id = b.repo_id AND f.sha = b.tip_sha
		WHERE b.repo_id = ? AND b.name = ? ORDER BY f.path`, repo.ID, repo.DefaultBranch)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if set, ok := communityPaths[strings.ToLower(p)]; ok {
			set(out)
		}
	}
	return nil
}
