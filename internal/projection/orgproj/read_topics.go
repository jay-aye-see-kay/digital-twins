package orgproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Topic is one of GitHub's topics (card 074): a name, which the first
// repository to be given it created.
type Topic struct {
	ID   int64
	Name string
}

// RepoTopic is a topic on a repository: GraphQL's RepositoryTopic, with an
// ID of its own.
type RepoTopic struct {
	ID    int64
	Topic Topic
}

// TopicNames are the repository's topic names, in name order: REST's topics.
func (r Repo) TopicNames() []string {
	out := make([]string, len(r.Topics))
	for i, t := range r.Topics {
		out[i] = t.Topic.Name
	}
	return out
}

// repoTopicsColumn is the last of repoColumns: a repository's topics as a JSON
// array of [repo topic ID, topic ID, name], in name order, which
// scanTopics reads: GitHub sorts them, whatever order they were sent in
// (captured: org-writes repo-1 019 and repo-2 017, ["ghtwin","capture"]
// answered and read back as ["capture","ghtwin"]; believed for GraphQL's
// repositoryTopics too). Every repository read carries them, since every
// REST body has topics.
const repoTopicsColumn = `(SELECT json_group_array(json_array(x.id, x.topic_id, x.name)) FROM
		(SELECT rt.id, rt.topic_id, t.name FROM repo_topics rt JOIN topics t ON t.id = rt.topic_id
			WHERE rt.repo_id = r.id ORDER BY t.name) x)`

// scanTopics sets r's Topics from repoTopicsColumn's value.
func scanTopics(column string, r *Repo) error {
	var rows [][3]json.RawMessage
	if err := json.Unmarshal([]byte(column), &rows); err != nil {
		return fmt.Errorf("%w: repository %d topics: %w", projection.ErrDatabase, r.ID, err)
	}
	r.Topics = make([]RepoTopic, len(rows))
	for i, row := range rows {
		t := &r.Topics[i]
		for j, dest := range []any{&t.ID, &t.Topic.ID, &t.Topic.Name} {
			if err := json.Unmarshal(row[j], dest); err != nil {
				return fmt.Errorf("%w: repository %d topic %d: %w", projection.ErrDatabase, r.ID, i, err)
			}
		}
	}
	return nil
}

// Topic is the topic with the name, which any viewer may read, or
// ErrNotFound if no repository was ever given it. The name is matched
// lowercased, as GitHub saves topics (believed: Query.topic finds "GitHub"
// as "github").
func (r *Reader) Topic(ctx context.Context, name string) (Topic, error) {
	return r.topic(ctx, `name = ?`, strings.ToLower(name))
}

// TopicByID is the topic with the database ID, or ErrNotFound.
func (r *Reader) TopicByID(ctx context.Context, id int64) (Topic, error) {
	return r.topic(ctx, `id = ?`, id)
}

func (r *Reader) topic(ctx context.Context, where string, arg any) (Topic, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Topic{}, fmt.Errorf("read topic: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (Topic, error) {
		var t Topic
		return t, scanErr(rows.Scan(&t.ID, &t.Name))
	}, `SELECT id, name FROM topics WHERE `+where, arg)
	if err != nil {
		return Topic{}, err
	}
	if len(rows) == 0 {
		return Topic{}, fmt.Errorf("%w: topic %v", ErrNotFound, arg)
	}
	return rows[0], nil
}

// TopicRepos lists the repositories that have the topic now and that the
// viewer can see, in q's order (card 085's Topic.repositories). It is keyed
// off the topic's ID and listRepos, which binds AccessKey, so a token
// narrowed to some repositories lists only those of the private ones.
func (r *Reader) TopicRepos(ctx context.Context, v Viewer, topicID int64, q RepoQuery) (projection.Paged[Repo], error) {
	return r.listRepos(ctx, v, q, []string{`EXISTS (SELECT 1 FROM repo_topics rt WHERE rt.repo_id = r.id AND rt.topic_id = ?)`}, []any{topicID})
}
