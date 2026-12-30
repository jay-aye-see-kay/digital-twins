package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

const wantPush = `a push, such as {"as": "ada", "branch": "fix", "from": "main", "commits": [{"message": "Fix it", "files": {"src/a.ts": "...", "old.ts": null}}]}`

// pushJSON is a push by a user (docs/server.md#a-push): each commit with the files that it
// changes, by their paths, null for one that it deletes.
type pushJSON struct {
	As      string       `json:"as"`
	Branch  string       `json:"branch"`
	From    string       `json:"from"`
	Force   bool         `json:"force"`
	Commits []commitJSON `json:"commits"`
}

type commitJSON struct {
	Message   string               `json:"message"`
	Author    *prdomain.Person     `json:"author"`
	Committer *prdomain.Person     `json:"committer"`
	Files     map[string]*fileJSON `json:"files"`
}

// fileJSON is a file, in the words of a blob and a tree of GitHub's API. As JSON it may be its
// content alone.
type fileJSON struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"` // utf-8, as when left out, or base64
	Mode     string `json:"mode"`
}

// UnmarshalJSON implements json.Unmarshaler.
func (f *fileJSON) UnmarshalJSON(data []byte) error {
	if json.Unmarshal(data, &f.Content) == nil {
		return nil
	}
	type file fileJSON
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode((*file)(f)) //nolint:wrapcheck // the decoder it is called by says of what
}

func (c *ownControl) push(r *http.Request, db projection.DB, do control.Doer, body pushJSON) (any, error) {
	repo, _, err := c.repoNamed(r)
	if err != nil {
		return nil, err
	}
	if err := requireAs(body.As); err != nil {
		return nil, err
	}
	p := prdomain.CommitsPushed{Repo: repo, Branch: body.Branch, From: body.From, Force: body.Force}
	for _, commit := range body.Commits {
		pushed := prdomain.PushedCommit{Message: commit.Message, Author: commit.Author, Committer: commit.Committer}
		for _, path := range slices.Sorted(maps.Keys(commit.Files)) {
			file, err := commit.Files[path].at(path)
			if err != nil {
				return nil, err
			}
			pushed.Files = append(pushed.Files, file)
		}
		p.Commits = append(p.Commits, pushed)
	}
	done, err := do(control.By(body.As, "", p))
	if err != nil {
		return nil, control.OfReference("as", err)
	}
	return map[string][]string{"commits": prproj.PushedCommits(db, done[0].Seq, len(p.Commits))}, nil
}

// repoNamed is the repository that a path names, and its ID.
func (c *ownControl) repoNamed(r *http.Request) (name string, id int64, err error) {
	name = r.PathValue("owner") + "/" + r.PathValue("repo")
	id, err = c.twin.Reader().RepoID(r.Context(), name)
	if errors.Is(err, orgproj.ErrNotFound) {
		err = fmt.Errorf("%w: repository %q", control.ErrNotThere, name)
	}
	return name, id, err
}

// requireAs refuses to do what somebody does if nobody is said to.
func requireAs(as string) error {
	if as == "" {
		return fmt.Errorf("%w: as says which user does it", eventlog.ErrInvalid)
	}
	return nil
}

func (f *fileJSON) at(path string) (prdomain.File, error) {
	switch {
	case f == nil:
		return prdomain.File{Path: path, Delete: true}, nil
	case f.Encoding == "base64":
		return prdomain.File{Path: path, ContentBase64: f.Content, Mode: f.Mode}, nil
	case f.Encoding == "" || f.Encoding == "utf-8":
		return prdomain.File{Path: path, Content: f.Content, Mode: f.Mode}, nil
	}
	return prdomain.File{}, fmt.Errorf("%w: the encoding of %s is utf-8 or base64, not %q", control.ErrBadRequest, path, f.Encoding)
}

const wantButton = `whose press of which button, such as {"as": "ada", "identifier": "fix"}`

// buttonJSON is somebody pressing a button that a check run shows on github.com, which asks its
// App for the action.
type buttonJSON struct {
	As         string `json:"as"`
	Identifier string `json:"identifier"`
}

func (c *ownControl) requestAction(r *http.Request, _ projection.DB, do control.Doer, body buttonJSON) (any, error) {
	repo, id, err := c.repoNamed(r)
	if err != nil {
		return nil, err
	}
	run, _ := strconv.ParseInt(r.PathValue("check_run_id"), 10, 64) // 0 is none's
	if is, err := c.twin.Pulls().CheckRunState(r.Context(), run); errors.Is(err, prproj.ErrNotFound) || err == nil && is.RepoID != id {
		return nil, fmt.Errorf("%w: check run %s in %s", control.ErrNotThere, r.PathValue("check_run_id"), repo)
	} else if err != nil {
		return nil, err //nolint:wrapcheck // the twin's error says what it was doing
	}
	if err := requireAs(body.As); err != nil {
		return nil, err
	}
	_, err = do(control.By(body.As, "", prdomain.CheckRunActionRequested{Repo: repo, Run: run, Identifier: body.Identifier}))
	return nil, err
}

const wantReport = `what a runner says of a job, such as {"repo": "acme/api", "run": 292, "status": "in_progress"}`

// jobReport is what a runner says of a job of GitHub Actions': the JSON of a check run's change.
func (*ownControl) jobReport(_ *http.Request, _ projection.DB, do control.Doer, body prdomain.CheckRunUpdated) (any, error) {
	_, err := do(control.By(orgdomain.ActionsBot, "", body))
	return nil, err
}

const wantPackage = `a package's settings, such as {"visibility": "public", "repository": "initech/web", "users": {"ben": "write"}, "downloads": {"1.0.0": 6000}}`

// packageJSON is what a PUT of a package changes, which only its settings page has, and how
// often its versions were downloaded, which nobody can set on GitHub.
type packageJSON struct {
	Visibility    *pkgdomain.Visibility `json:"visibility"`
	Repository    json.RawMessage       `json:"repository"` // "owner/name", or null for none
	InheritAccess *bool                 `json:"inherit_access"`
	// Users and Teams have the role that each is given, or null to take it away.
	Users map[string]*pkgdomain.Role `json:"users"`
	Teams map[string]*pkgdomain.Role `json:"teams"`
	// Downloads are by version, in all: npm's own, or a container's digest.
	Downloads map[string]int64 `json:"downloads"`
}

func (*ownControl) putPackage(r *http.Request, db projection.DB, do control.Doer, body packageJSON) (any, error) {
	name := pkgdomain.Name{Kind: pkgdomain.Kind(r.PathValue("package_type")), Owner: r.PathValue("owner"), Name: r.PathValue("package_name")}
	is, ok := pkgproj.SettingsOf(db, name)
	if !ok {
		return nil, fmt.Errorf("%w: %s package %s", control.ErrNotThere, name.Kind, name)
	}
	owner, err := orgproj.OwnerOf(db, name.Owner)
	if err != nil {
		return nil, err
	}
	changes, err := body.changes(name, is)
	if err != nil {
		return nil, err
	}
	writes := make([]control.Write, len(changes))
	for i, p := range changes {
		writes[i] = control.By(owner, "", p)
		if _, count := p.(pkgdomain.PackageDownloadsRecorded); count {
			writes[i].Actor = eventlog.HarnessActor
		}
	}
	_, err = do(writes...)
	return nil, err
}

// changes are what has a package's settings be these, given how they are: the link first, as
// one linked anew inherits nothing, and then the access, as a change of who gives it takes away
// what was given.
func (p packageJSON) changes(n pkgdomain.Name, is pkgproj.Settings) (out []eventlog.Payload, err error) {
	kind, name := n.Kind, n.String()
	repo := is.Repo
	if p.Repository != nil {
		repo = "" // which null leaves
		if err := control.Onto(p.Repository, &repo); err != nil {
			return nil, control.Of("repository", err)
		}
	}
	relinked := orgdomain.Fold(repo) != orgdomain.Fold(is.Repo)
	if relinked && is.Repo != "" {
		out = append(out, pkgdomain.PackageUnlinked{Kind: kind, Package: name})
	}
	if relinked && repo != "" {
		out = append(out, pkgdomain.PackageLinked{Kind: kind, Package: name, Repo: repo})
	}
	is.Inherits = is.Inherits && !relinked
	if p.InheritAccess != nil && *p.InheritAccess != is.Inherits {
		out = append(out, pkgdomain.PackageInheritanceChanged{Kind: kind, Package: name, Inherits: *p.InheritAccess})
		is.Users, is.Teams = nil, nil
	}
	if p.Visibility != nil && *p.Visibility != is.Visibility {
		out = append(out, pkgdomain.PackageVisibilityChanged{Kind: kind, Package: name, Visibility: *p.Visibility})
	}
	grants(p.Users, is.Users, func(user string, role pkgdomain.Role) {
		out = append(out, pkgdomain.PackageAccessGranted{Kind: kind, Package: name, User: user, Role: role})
	}, func(user string) {
		out = append(out, pkgdomain.PackageAccessRemoved{Kind: kind, Package: name, User: user})
	})
	grants(p.Teams, is.Teams, func(team string, role pkgdomain.Role) {
		out = append(out, pkgdomain.PackageAccessGranted{Kind: kind, Package: name, Team: team, Role: role})
	}, func(team string) {
		out = append(out, pkgdomain.PackageAccessRemoved{Kind: kind, Package: name, Team: team})
	})
	for _, version := range slices.Sorted(maps.Keys(p.Downloads)) {
		if had, ok := is.Downloads[orgdomain.Fold(version)]; !ok || had != p.Downloads[version] {
			out = append(out, pkgdomain.PackageDownloadsRecorded{Kind: kind, Package: name, Version: version, Downloads: p.Downloads[version]})
		}
	}
	return out, nil
}

// grants gives and removes what the roles told, null for none, differ by from those that are.
func grants(told map[string]*pkgdomain.Role, are map[string]pkgdomain.Role, give func(who string, role pkgdomain.Role), remove func(who string)) {
	for _, who := range slices.Sorted(maps.Keys(told)) {
		has, ok := are[orgdomain.Fold(who)]
		switch role := told[who]; {
		case role == nil && ok:
			remove(who)
		case role != nil && *role != has:
			give(who, *role)
		}
	}
}
