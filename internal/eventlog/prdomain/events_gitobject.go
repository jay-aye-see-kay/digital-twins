package prdomain

import (
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Git objects made directly (card 108, docs/domain-git.md#objects): the Git
// Data API's create-blob, create-tree, create-commit and create-tag. Each
// event records what the client asked for (a blob's bytes, a tree's entries
// over its base, a commit's or tag's fields with their dates resolved), and
// Build computes the objects from it and the repository's store, so the
// domain and the projection make the same bytes. A commit made so joins the
// repository's history (a ref can then point at it); objects stay when no
// ref names them, as on GitHub (believed: no gc is modelled).

// The git object event types.
const (
	TypeBlobCreated   eventlog.Type = "blob_created"
	TypeTreeCreated   eventlog.Type = "tree_created"
	TypeCommitCreated eventlog.Type = "commit_created"
	TypeTagCreated    eventlog.Type = "tag_created"
)

func gitObjectPayloads() []eventlog.Payload {
	return []eventlog.Payload{BlobCreated{}, TreeCreated{}, CommitCreated{}, TagCreated{}}
}

// Git object refusals, each beside the eventlog sentinel that classifies it.
var (
	// ErrTreeEntry is a tree entry GitHub refuses for its shape: no path, a
	// path git can't store, a mode it doesn't know, a type its mode doesn't
	// hold, or both a SHA and content.
	ErrTreeEntry = errors.New("invalid tree entry")
	// ErrObjectKind is an object named where another kind is needed: a
	// tree's entry, a base tree, a commit's tree or parent.
	ErrObjectKind = errors.New("object of the wrong kind")
	// ErrTagName is a tag name that can't make refs/tags/<name>.
	ErrTagName = errors.New("invalid tag name")
)

// GitSignature is an identity and a moment as an event records it: Date is
// RFC 3339 with the offset the object keeps.
type GitSignature struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Date  string `json:"date"`
}

// Signature is the identity at its moment, in its zone.
func (g GitSignature) Signature() (gitmodel.Signature, error) {
	when, err := time.Parse(time.RFC3339, g.Date)
	if err != nil {
		return gitmodel.Signature{}, fmt.Errorf("%w: date %q: %w", eventlog.ErrInvalid, g.Date, err)
	}
	s := gitmodel.Signature{Name: g.Name, Email: g.Email, When: when}
	if err := s.Valid(); err != nil {
		return gitmodel.Signature{}, fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	return s, nil
}

// BlobCreated is someone storing a file's bytes: Content is them in
// standard base64.
type BlobCreated struct {
	Repo    string `json:"repo"`
	Content string `json:"content"`
}

// TreeEntrySpec is one entry of a tree as asked for: a path with a mode and
// type, and either an object (SHA), a file's text (Content, made a blob), or
// Delete (GitHub's "sha": null) to remove the path from the base.
type TreeEntrySpec struct {
	Path    string  `json:"path"`
	Mode    string  `json:"mode"`
	Type    string  `json:"type"`
	SHA     string  `json:"sha,omitempty"`
	Content *string `json:"content,omitempty"`
	Delete  bool    `json:"delete,omitempty"`
}

// TreeCreated is someone making a tree: Entries applied in order over
// BaseTree (a tree, or a commit for its tree; "" for none).
type TreeCreated struct {
	Repo     string          `json:"repo"`
	BaseTree string          `json:"base_tree,omitempty"`
	Entries  []TreeEntrySpec `json:"tree"`
}

// CommitCreated is someone making a commit object: its message byte for
// byte, its tree and parents, author and committer, and an optional
// signature (a gpgsig header).
type CommitCreated struct {
	Repo      string       `json:"repo"`
	Message   string       `json:"message"`
	Tree      string       `json:"tree"`
	Parents   []string     `json:"parents,omitempty"`
	Author    GitSignature `json:"author"`
	Committer GitSignature `json:"committer"`
	Signature string       `json:"signature,omitempty"`
}

// TagCreated is someone making an annotated tag object (no ref: a ref to it
// is a RefCreated). Its type is the object's own, whatever the client said
// (captured).
type TagCreated struct {
	Repo    string       `json:"repo"`
	Tag     string       `json:"tag"`
	Message string       `json:"message"`
	Object  string       `json:"object"`
	Tagger  GitSignature `json:"tagger"`
}

// EventType implements eventlog.Payload.
func (BlobCreated) EventType() eventlog.Type { return TypeBlobCreated }

// EventType implements eventlog.Payload.
func (TreeCreated) EventType() eventlog.Type { return TypeTreeCreated }

// EventType implements eventlog.Payload.
func (CommitCreated) EventType() eventlog.Type { return TypeCommitCreated }

// EventType implements eventlog.Payload.
func (TagCreated) EventType() eventlog.Type { return TypeTagCreated }

// GitObjectEvent is an event that makes git objects in a repository.
type GitObjectEvent interface {
	eventlog.Payload
	// Build is the objects the event makes in store, the one it answers
	// with last (the blob, the root tree, the commit, the tag). It doesn't
	// change the store.
	Build(store *gitmodel.Store) ([]gitmodel.Object, error)
	// GitRepo is the repository the objects are made in.
	GitRepo() string
}

// GitRepo implements GitObjectEvent.
func (p BlobCreated) GitRepo() string { return p.Repo }

// GitRepo implements GitObjectEvent.
func (p TreeCreated) GitRepo() string { return p.Repo }

// GitRepo implements GitObjectEvent.
func (p CommitCreated) GitRepo() string { return p.Repo }

// GitRepo implements GitObjectEvent.
func (p TagCreated) GitRepo() string { return p.Repo }

// Build implements GitObjectEvent.
func (p BlobCreated) Build(*gitmodel.Store) ([]gitmodel.Object, error) {
	b, err := base64.StdEncoding.DecodeString(p.Content)
	if err != nil {
		return nil, fmt.Errorf("%w: content isn't base64: %w", eventlog.ErrInvalid, err)
	}
	return []gitmodel.Object{gitmodel.NewObject(gitmodel.KindBlob, b)}, nil
}

// Build implements GitObjectEvent.
func (p TreeCreated) Build(store *gitmodel.Store) ([]gitmodel.Object, error) {
	if len(p.Entries) == 0 {
		return nil, fmt.Errorf("%w: %w: a tree with no entries", eventlog.ErrInvalid, ErrTreeEntry)
	}
	base, err := TreeOf(store, p.BaseTree)
	if err != nil {
		return nil, err
	}
	changes := make([]gitmodel.TreeChange, 0, len(p.Entries))
	for _, e := range p.Entries {
		ch, err := e.change(store)
		if err != nil {
			return nil, err
		}
		changes = append(changes, ch)
	}
	sha, objs, err := store.BuildTree(base, changes)
	if err != nil {
		return nil, fmt.Errorf("%w: %w: %w", eventlog.ErrInvalid, ErrTreeEntry, err)
	}
	if objs[len(objs)-1].SHA != sha {
		return nil, fmt.Errorf("%w: %w: tree %s isn't the last object built", eventlog.ErrInvalid, gitmodel.ErrObject, sha)
	}
	return objs, nil
}

// TreeOf is the tree a base_tree names: a tree, or a commit's tree
// (captured); "" for none.
func TreeOf(store *gitmodel.Store, sha string) (string, error) {
	if sha == "" {
		return "", nil
	}
	o, ok := store.Object(sha)
	switch {
	case !ok:
		return "", fmt.Errorf("%w: base tree %s", eventlog.ErrReference, sha)
	case o.Kind == gitmodel.KindTree:
		return sha, nil
	case o.Kind == gitmodel.KindCommit:
		c, err := gitmodel.ParseCommit(o.Body)
		if err != nil {
			return "", fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
		}
		return c.Tree, nil
	}
	return "", fmt.Errorf("%w: %w: base tree %s is a %s", eventlog.ErrInvalid, ErrObjectKind, sha, o.Kind)
}

// CheckShape is GitHub's check of an entry by itself, in its order: a path,
// one git can store, a mode it knows, the type that mode holds, and not
// both a SHA and content.
func (e TreeEntrySpec) CheckShape() error {
	mode, ok := gitmodel.ParseMode(e.Mode)
	switch {
	case e.Path == "":
		return fmt.Errorf("%w: %w: no path", eventlog.ErrInvalid, ErrTreeEntry)
	case !gitmodel.ValidPath(e.Path):
		return fmt.Errorf("%w: %w: path %q", eventlog.ErrInvalid, ErrTreeEntry, e.Path)
	case !ok:
		return fmt.Errorf("%w: %w: mode %q", eventlog.ErrInvalid, ErrTreeEntry, e.Mode)
	case e.SHA != "" && e.Content != nil, e.Delete && (e.SHA != "" || e.Content != nil):
		return fmt.Errorf("%w: %w: both a sha and content", eventlog.ErrInvalid, ErrTreeEntry)
	case e.Type != mode.Kind():
		return fmt.Errorf("%w: %w: type %q with mode %s", eventlog.ErrInvalid, ErrTreeEntry, e.Type, mode)
	case e.Content != nil && mode.Kind() != gitmodel.KindBlob:
		return fmt.Errorf("%w: %w: content for a %s", eventlog.ErrInvalid, ErrTreeEntry, mode.Kind())
	case !e.Delete && e.Content == nil && !gitmodel.ValidSHA(e.SHA):
		return fmt.Errorf("%w: %w: sha %q", eventlog.ErrInvalid, ErrTreeEntry, e.SHA)
	}
	return nil
}

// change is the entry as a change to the tree, its object checked: a blob
// or tree the repository has. A submodule's commit isn't looked for, as
// GitHub doesn't (captured: a tree's SHA taken as one).
func (e TreeEntrySpec) change(store *gitmodel.Store) (gitmodel.TreeChange, error) {
	if err := e.CheckShape(); err != nil {
		return gitmodel.TreeChange{}, err
	}
	mode, _ := gitmodel.ParseMode(e.Mode)
	ch := gitmodel.TreeChange{Path: e.Path, Mode: mode, SHA: e.SHA, Content: e.Content, Delete: e.Delete}
	if e.SHA == "" || mode == gitmodel.ModeGitlink {
		return ch, nil
	}
	if o, ok := store.Object(e.SHA); !ok || o.Kind != mode.Kind() {
		return gitmodel.TreeChange{}, fmt.Errorf("%w: %w: %s isn't a %s", eventlog.ErrInvalid, ErrObjectKind, e.SHA, mode.Kind())
	}
	return ch, nil
}

// Build implements GitObjectEvent.
func (p CommitCreated) Build(store *gitmodel.Store) ([]gitmodel.Object, error) {
	if o, ok := store.Object(p.Tree); !ok || o.Kind != gitmodel.KindTree {
		return nil, fmt.Errorf("%w: %w: tree %s", eventlog.ErrInvalid, ErrObjectKind, p.Tree)
	}
	for _, sha := range p.Parents {
		if _, ok := store.Commit(sha); !ok {
			return nil, fmt.Errorf("%w: %w: parent %s", eventlog.ErrInvalid, ErrObjectKind, sha)
		}
	}
	author, err := p.Author.Signature()
	if err != nil {
		return nil, err
	}
	committer, err := p.Committer.Signature()
	if err != nil {
		return nil, err
	}
	co := gitmodel.CommitObject{Tree: p.Tree, Parents: p.Parents, Author: author, Committer: committer, Message: p.Message}
	if p.Signature != "" {
		co.Extra = []gitmodel.Header{{Key: "gpgsig", Value: p.Signature}}
	}
	body := co.Encode()
	if _, err := store.CommitFromObject(body); err != nil {
		return nil, fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
	return []gitmodel.Object{gitmodel.NewObject(gitmodel.KindCommit, body)}, nil
}

// Build implements GitObjectEvent.
func (p TagCreated) Build(store *gitmodel.Store) ([]gitmodel.Object, error) {
	if gitmodel.CheckRefName("refs/tags/"+p.Tag) != nil {
		return nil, fmt.Errorf("%w: %w: %q", eventlog.ErrInvalid, ErrTagName, p.Tag)
	}
	o, ok := store.Object(p.Object)
	if !ok {
		return nil, fmt.Errorf("%w: object %s", eventlog.ErrReference, p.Object)
	}
	tagger, err := p.Tagger.Signature()
	if err != nil {
		return nil, err
	}
	t := gitmodel.TagObject{Object: p.Object, Type: o.Kind, Tag: p.Tag, Tagger: &tagger, Message: p.Message}
	return []gitmodel.Object{gitmodel.NewObject(gitmodel.KindTag, t.Encode())}, nil
}

func checkGitObject(d *Domain, ev eventlog.Event, p GitObjectEvent) error {
	a, err := d.repoAccess(ev, p.GitRepo(), orgdomain.Write)
	if err != nil {
		return err
	}
	if _, err := p.Build(d.git(a.rs)); err != nil {
		return fmt.Errorf("%s: %w", p.EventType(), err)
	}
	return nil
}

// PutGitObjects records in store the objects a GitObjectEvent built: a
// commit joins its commits, anything else is stored as it is.
func PutGitObjects(store *gitmodel.Store, objs []gitmodel.Object) error {
	for _, o := range objs {
		if o.Kind != gitmodel.KindCommit {
			if err := store.PutObject(o); err != nil {
				return fmt.Errorf("put %s: %w", o.SHA, err)
			}
			continue
		}
		if _, ok := store.Commit(o.SHA); ok {
			continue
		}
		c, err := store.CommitFromObject(o.Body)
		if err != nil {
			return fmt.Errorf("commit %s: %w", o.SHA, err)
		}
		store.Add(c)
	}
	return nil
}

func applyGitObject(d *Domain, p GitObjectEvent) {
	store := d.git(d.state(p.GitRepo()))
	objs, err := p.Build(store)
	if err != nil {
		return // Check passed, so this does not happen
	}
	_ = PutGitObjects(store, objs) // Build made them from this store, so they fit
}

func (p BlobCreated) check(d *Domain, ev eventlog.Event) error   { return checkGitObject(d, ev, p) }
func (p TreeCreated) check(d *Domain, ev eventlog.Event) error   { return checkGitObject(d, ev, p) }
func (p CommitCreated) check(d *Domain, ev eventlog.Event) error { return checkGitObject(d, ev, p) }
func (p TagCreated) check(d *Domain, ev eventlog.Event) error    { return checkGitObject(d, ev, p) }

func (p BlobCreated) apply(d *Domain, _ eventlog.Event)   { applyGitObject(d, p) }
func (p TreeCreated) apply(d *Domain, _ eventlog.Event)   { applyGitObject(d, p) }
func (p CommitCreated) apply(d *Domain, _ eventlog.Event) { applyGitObject(d, p) }
func (p TagCreated) apply(d *Domain, _ eventlog.Event)    { applyGitObject(d, p) }

// GitObjectSHA is the object p would answer with if applied now: for a
// story that names what it made.
func (d *Domain) GitObjectSHA(p GitObjectEvent) (string, error) {
	if _, ok := d.org.Repo(p.GitRepo()); !ok {
		return "", fmt.Errorf("%w: repository %q", eventlog.ErrReference, p.GitRepo())
	}
	objs, err := p.Build(d.git(d.state(p.GitRepo())))
	if err != nil {
		return "", fmt.Errorf("%s: %w", p.EventType(), err)
	}
	return objs[len(objs)-1].SHA, nil
}

// Identity is how GitHub names a user in an object it makes for them: their
// login and no-reply address.
func (d *Domain) Identity(login string) (gitmodel.Identity, bool) {
	id, ok := d.org.AccountID(login)
	if !ok {
		return gitmodel.Identity{}, false
	}
	return ActorIdentity(login, id), true
}
