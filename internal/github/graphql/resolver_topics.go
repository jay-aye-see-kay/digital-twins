package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Topics (card 074): Repository.repositoryTopics, Topic, Query.topic,
// viewerCanUpdateTopics and updateTopics. docs/graphql-organisation.md#topics
// says what each answers and what of it was observed.

// topicModel is a topic: its ID and name, and its stars, which are none
// (card 085): the twin stars repositories only, and addStar on a topic is
// not implemented (card 079), so nobody has starred one. Should a topic's
// star be modelled, TestTopicStarsAreNone fails until these read it.
func topicModel(t orgproj.Topic) *model.Topic {
	return &model.Topic{ID: ids.Node(ids.Topic, t.ID), Name: t.Name, StargazerCount: 0, ViewerHasStarred: false}
}

// Topic implements exec.ResolverRoot.
func (r *Resolver) Topic() exec.TopicResolver { return topicResolver{r: r} }

type topicResolver struct {
	UnimplementedTopic
	r *Resolver
}

// unusedTopic is a valid topic name no repository has been given, which
// GitHub answers as a Topic all the same (captured: org-writes-graphql 020).
// The twin gives a topic its ID with the event that first uses it, so this
// one has none; nothing has it, and nobody can have starred it.
func unusedTopic(name string) *model.Topic {
	return &model.Topic{Name: name, StargazerCount: 0, ViewerHasStarred: false}
}

// ID is the topic's node ID. A topic no repository has been given has none
// in the twin (unusedTopic): GitHub's comes from its own table of topics.
func (topicResolver) ID(_ context.Context, obj *model.Topic) (string, error) {
	if obj.ID == "" {
		return "", notImplementedArg("Topic.id of a topic no repository has been given (GitHub's topic IDs come from its own table)")
	}
	return obj.ID, nil
}

// RelatedTopics are GitHub's curated topics related to this one, which the
// twin doesn't model: none, for any first (card 085; believed: GitHub
// relates its featured topics, from github/explore, and the twin's topics
// are its world's, as the lab's are names GitHub doesn't curate).
func (topicResolver) RelatedTopics(context.Context, *model.Topic, *int) ([]*model.Topic, error) {
	return []*model.Topic{}, nil
}

// Repositories lists the repositories that have the topic and that the
// viewer can see, by ID unless orderBy says otherwise (card 085; believed:
// the schema's "A list of repositories", and card 074's note that they are
// the repositories given it). The affiliations name no owner here, so only
// the defaults are served, and isLocked and sponsorableOnly: true name what
// isn't modelled: those are not implemented.
func (tr topicResolver) Repositories(ctx context.Context, obj *model.Topic, affiliations []*model.RepositoryAffiliation, after, before *string, first *int, hasIssuesEnabled, isLocked *bool, last *int, orderBy *model.RepositoryOrder, ownerAffiliations []*model.RepositoryAffiliation, privacy *model.RepositoryPrivacy, sponsorableOnly *bool, visibility *model.RepositoryVisibility) (*model.RepositoryConnection, error) {
	const coord = "Topic.repositories"
	if sponsorableOnly != nil && *sponsorableOnly {
		return nil, notImplementedArg(coord + "(sponsorableOnly: true)")
	}
	var n int64 // an unused topic's: no repository has it
	if obj.ID != "" {
		_, id, err := ids.ParseNode(obj.ID)
		if err != nil {
			return nil, fmt.Errorf("twin: topic %q: %w", obj.ID, err)
		}
		n = id
	}
	args := connArgs{first: first, last: last, after: after, before: before, field: repositoriesField, named: true}
	return defaultAffiliationsRepos(ctx, coord, args, affiliations, ownerAffiliations, repoArgs{
		hasIssues: hasIssuesEnabled, isLocked: isLocked, orderBy: orderBy, privacy: privacy, visibility: visibility,
	}, "Could not resolve to a Topic with the name '"+obj.Name+"'.", func(v orgproj.Viewer, q orgproj.RepoQuery) (projection.Paged[orgproj.Repo], error) {
		if n == 0 {
			return projection.Paged[orgproj.Repo]{Items: []orgproj.Repo{}, Cursors: []string{}}, nil
		}
		return tr.r.reader.TopicRepos(ctx, v, n, q)
	})
}

// Stargazers are the users who starred the topic: none, as topicModel's
// count says. The arguments are checked as any connection's.
func (topicResolver) Stargazers(ctx context.Context, _ *model.Topic, after, before *string, first, last *int, _ *model.StarOrder) (*model.StargazerConnection, error) {
	if _, err := (connArgs{first: first, last: last, after: after, before: before, field: "stargazers", named: true}).page(ctx); err != nil {
		return nil, err
	}
	return &model.StargazerConnection{Edges: []*model.StargazerEdge{}, Nodes: []*model.User{}, PageInfo: &model.PageInfo{}}, nil
}

// repoTopicModel is a topic on a repository: its URL is the topic's page on
// github.com (believed: GitHub's RepositoryTopic url is /topics/<name>).
func repoTopicModel(repoID int64, t orgproj.RepoTopic) *model.RepositoryTopic {
	path := "/topics/" + t.Topic.Name
	return &model.RepositoryTopic{
		ID: ids.NodeInRepo(ids.RepositoryTopic, repoID, t.ID), ResourcePath: path, URL: webURL + path[1:],
		Topic: topicModel(t.Topic),
	}
}

// viewerCanUpdateTopics is whether the viewer may replace the repository's
// topics: a user with maintain on a repository that isn't archived, as
// orgdomain.RepoTopicsReplaced allows. An App's bot is answered from its
// permission on the repository, which its installation gives (believed: the
// write gate's administration=write isn't checked here, card 081).
func viewerCanUpdateTopics(r orgproj.Repo, viewer orgproj.Viewer) bool {
	return viewer != "" && !r.Archived && r.Permission.AtLeast(orgdomain.Maintain)
}

// RepositoryTopics are the repository's topics in name order, as REST
// gives them (believed here: captured over REST). Believed: the cursors are
// positions, as for a pull request's labels (the list is replaced whole, and
// at most 20 long).
func (rr repositoryResolver) RepositoryTopics(ctx context.Context, obj *model.Repository, after, before *string, first, last *int) (*model.RepositoryTopicConnection, error) {
	v := viewerOf(ctx)
	repo, err := rr.r.reader.Repo(ctx, v, obj.NameWithOwner)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
	}
	return serveConn(ctx, prArgs(first, last, after, before, "repositoryTopics"), true,
		func(p projection.PageArgs) (projection.Paged[orgproj.RepoTopic], error) {
			page, err := projection.PaginatePositions(repo.Topics, p)
			if err != nil {
				return projection.Paged[orgproj.RepoTopic]{}, fmt.Errorf("repository topics: %w", err)
			}
			return page, nil
		},
		plainConn[model.RepositoryTopicEdge, model.RepositoryTopicConnection](infallible(func(t orgproj.RepoTopic) *model.RepositoryTopic {
			return repoTopicModel(repo.ID, t)
		})))
}

// msgInvalidTopic is GitHub's VALIDATION message for a topic name it
// refuses (captured: org-writes-graphql 018).
const msgInvalidTopic = "must start with a lowercase letter or number, consist of 50 characters or less, and can include hyphens."

// Topic is Query.topic: the topic with the name (captured: org-users,
// topic(name: "github") for every persona), or null for a name that isn't a
// valid topic name ("GhTwin", captured: org-writes-graphql 020). A valid
// name no repository was ever given is a Topic on GitHub too (020's
// "ghtwin-never-a-topic-7d1"): unusedTopic, whose id alone is not
// implemented.
func (q queryResolver) Topic(ctx context.Context, name string) (*model.Topic, error) {
	if !orgdomain.ValidTopic(name) {
		return nil, nil //nolint:nilnil // an invalid name is null, with no error
	}
	t, err := q.r.reader.Topic(ctx, name)
	if errors.Is(err, orgproj.ErrNotFound) {
		return unusedTopic(name), nil
	}
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return topicModel(t), nil
}

// topicNode is node(id:) of a Topic, which anyone may read.
func (r *Resolver) topicNode(ctx context.Context, n int64) (model.Node, error) {
	t, err := r.reader.TopicByID(ctx, n)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	return topicModel(t), nil
}

// repoTopicNode is node(id:) of a RepositoryTopic: the repository in its ID
// must be one the viewer can see and must have it.
func (r *Resolver) repoTopicNode(ctx context.Context, id string) (model.Node, error) {
	_, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		return nil, orgproj.ErrNotFound
	}
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), repoID)
	if err != nil {
		return nil, fmt.Errorf("twin: %w", err)
	}
	for _, t := range repo.Topics {
		if t.ID == n {
			return repoTopicModel(repo.ID, t), nil
		}
	}
	return nil, orgproj.ErrNotFound
}

// UpdateTopics replaces the repository's topics, as REST's PUT does (the same
// RepoTopicsReplaced, refused by the same rule). Believed throughout until
// org-writes.sh's GraphQL block runs: names that aren't topics leave the
// topics as they were and come back in invalidTopicNames, with the
// repository and no error; more than 20 is UNPROCESSABLE; a viewer below
// maintain, or an archived repository, FORBIDDEN; a repositoryId the viewer
// can't see NOT_FOUND as node(id:) words it.
func (m mutationResolver) UpdateTopics(ctx context.Context, input model.UpdateTopicsInput) (*model.UpdateTopicsPayload, error) {
	const mutation = "UpdateTopics"
	// GitHub answers a viewer below maintain before it looks at the names
	// (believed); the rule itself is the domain's.
	repo, err := m.r.writableRepo(ctx, input.RepositoryID, mutation, orgdomain.Maintain)
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	out := &model.UpdateTopicsPayload{ClientMutationID: input.ClientMutationID}
	if bad := orgdomain.InvalidTopicNames(input.TopicNames); len(bad) > 0 {
		// The payload names them and the repository unchanged, beside a
		// VALIDATION error (captured: org-writes-graphql 018).
		out.InvalidTopicNames = bad
		out.Repository, err = repoModel(repo, v)
		besidePayload(ctx, validation("%s", msgInvalidTopic))
		return out, err
	}
	if repo.Archived {
		return nil, forbidden(msgArchived)
	}
	p := orgdomain.RepoTopicsReplaced{Repo: repo.FullName(), Names: orgdomain.TopicNames(input.TopicNames)}
	if err := m.r.command(ctx, "Mutation.updateTopics", p, refusals{
		notAllowed: func() error { return noPermission(v, mutation) },
		invalid: func() error {
			return unprocessable("A repository cannot have more than %d topics.", orgdomain.MaxTopics)
		},
	}); err != nil {
		return nil, err
	}
	after, err := m.r.reader.RepoByID(ctx, v, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the repository just given topics: %w", err)
	}
	out.Repository, err = repoModel(after, v)
	return out, err
}
