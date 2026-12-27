package agreement

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Git objects (card 108): REST's git/get-blob, get-tree, get-commit and
// get-tag against GraphQL's Repository.object. A subject is
// "owner/name@rev": a full SHA, a branch, or branch:path for a blob. REST
// reaches a branch's object through its ref or tree first; GraphQL asks
// Repository.object(expression:) for it, so both name the same object.

var fullSHARE = regexp.MustCompile(`^[0-9a-f]{40}$`)

var blobCols = []column{
	{name: "sha", rest: "sha", gql: "oid"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "size", rest: "size", gql: "byteSize"},
	// REST's content is base64; GraphQL's text is the UTF-8 text, null
	// for a binary blob.
	{name: "text", rest: "content", gql: "text", restMap: blobText},
}

var blobOnlyREST = []reasoned{
	{"url", "an API URL"},
	{"encoding", "REST's base64 encoding of content"},
}

var treeCols = []column{
	{name: "sha", rest: "sha", gql: "oid"},
	{name: "entry paths", rest: "tree.path", gql: "entries.path"},
	{name: "entry shas", rest: "tree.sha", gql: "entries.oid"},
	{name: "entry types", rest: "tree.type", gql: "entries.type"},
	// REST's mode is git's octal string, GraphQL's its value.
	{name: "entry modes", rest: "tree.mode", gql: "entries.mode", restMap: octalModes},
	{name: "entry sizes", rest: "tree", gql: "entries.size", restMap: entrySizes},
}

var treeOnlyREST = []reasoned{
	{"url", "an API URL"},
	{"tree.url", "an API URL"},
	{"tree.size", "compared as entry sizes"},
	{"truncated", "REST's cap on a recursive listing; GraphQL lists one tree"},
}

var commitCols = []column{
	{name: "sha", rest: "sha", gql: "oid"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "message", rest: "message", gql: "message"},
	{name: "author name", rest: "author.name", gql: "author.name"},
	{name: "author email", rest: "author.email", gql: "author.email"},
	{name: "author date", rest: "author.date", gql: "author.date"},
	{name: "committer name", rest: "committer.name", gql: "committer.name"},
	{name: "committer email", rest: "committer.email", gql: "committer.email"},
	{name: "committer date", rest: "committer.date", gql: "committer.date"},
	{name: "tree", rest: "tree.sha", gql: "tree.oid"},
	{name: "parents", rest: "parents.sha", gql: "parents(first: 100).nodes.oid"},
	// Unsigned on both: REST's verification.signature null, GraphQL's
	// signature null.
	{name: "signature", rest: "verification.signature", gql: "signature.signature"},
}

var gitCommitOnlyREST = []reasoned{
	{"url", "an API URL"},
	{"html_url", "the web URL, which Commit.url gives as /commit/; compared by the pull request commit entities"},
	{"tree.url", "an API URL"},
	{"parents.url", "an API URL"},
	{"parents.html_url", "a web URL"},
	{"verification.*", "the signature's verification, which GraphQL nests in the signature; null for both while unsigned"},
}

var tagCols = []column{
	{name: "sha", rest: "sha", gql: "oid"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "tag", gql: "name"},
	{name: "message", rest: "message", gql: "message"},
	{name: "tagger name", rest: "tagger.name", gql: "tagger.name"},
	{name: "tagger email", rest: "tagger.email", gql: "tagger.email"},
	{name: "tagger date", rest: "tagger.date", gql: "tagger.date"},
	{name: "target", rest: "object.sha", gql: "target.oid"},
	{name: "target type", rest: "object.type", gql: "target.__typename", gqlMap: lower},
}

var tagOnlyREST = []reasoned{
	{"url", "an API URL"},
	{"object.url", "an API URL"},
	{"verification.*", "the signature's verification: unsigned, which GraphQL's Tag doesn't carry"},
}

// blobText is REST's base64 content as text, nil for a binary blob (a NUL
// in it, as git and GraphQL's isBinary decide).
func blobText(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(s, "\n", ""))
	if err != nil {
		return "undecodable: " + s, present
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, present
	}
	return string(b), present
}

// entrySizes are the sizes of the files in a REST tree, 0 for what isn't one, as GraphQL has
// them.
func entrySizes(v any, present bool) (any, bool) {
	entries, ok := v.([]any)
	if !ok {
		return v, present
	}
	out := make([]any, len(entries))
	for i, e := range entries {
		out[i] = num(obj(e)["size"])
	}
	return out, present
}

// octalModes are REST's octal mode strings as numbers, as GraphQL gives them.
func octalModes(v any, present bool) (any, bool) {
	list, ok := v.([]any)
	if !ok {
		return v, present
	}
	out := make([]any, len(list))
	for i, m := range list {
		s, _ := m.(string)
		n, err := strconv.ParseInt(s, 8, 32)
		if err != nil {
			out[i] = "not octal: " + s
			continue
		}
		out[i] = float64(n)
	}
	return out, present
}

// gitSubjects are each repository's main branch, its README, and a branch
// that doesn't exist.
func gitSubjects(suffix ...string) func(c cast) []string {
	return func(c cast) []string {
		out := make([]string, 0, len(c.repos)*len(suffix))
		for _, r := range c.repos {
			for _, s := range suffix {
				out = append(out, r+"@"+s)
			}
		}
		return out
	}
}

// restRev is the SHA a subject's rev names over REST: itself if a SHA, the
// object at a path of a branch's tree, or a branch's commit. A failed read
// is the result to answer with.
func restRev(c *client, v world.Viewer, repo, rev string) (string, *result) {
	c.t.Helper()
	if fullSHARE.MatchString(rev) {
		return rev, nil
	}
	if branch, path, ok := strings.Cut(rev, ":"); ok {
		r := c.get(v, "/repos/"+repo+"/git/trees/"+branch+"?recursive=1")
		if out := restOutcome(c.t, r); out != answered {
			return "", &result{outcome: out, detail: r.raw}
		}
		for _, e := range list(obj(r.body)["tree"]) {
			if obj(e)["path"] == path {
				return str(obj(e)["sha"]), nil
			}
		}
		return "", &result{outcome: notFound, detail: r.raw}
	}
	r := c.get(v, "/repos/"+repo+"/git/ref/heads/"+rev)
	if out := restOutcome(c.t, r); out != answered {
		return "", &result{outcome: out, detail: r.raw}
	}
	return str(obj(obj(r.body)["object"])["sha"]), nil
}

// restObject reads a subject's object over REST from /git/{kind}/{sha}.
func restObject(kind string, cols []column) func(c *client, v world.Viewer, s string, _ variant) result {
	return func(c *client, v world.Viewer, s string, _ variant) result {
		repo, rev, _ := strings.Cut(s, "@")
		sha, failed := restRev(c, v, repo, rev)
		if failed != nil {
			return *failed
		}
		return restOne(c, v, "/repos/"+repo+"/git/"+kind+"/"+sha, cols)
	}
}

// gqlObject reads a subject's object over GraphQL: Repository.object with
// the rev as its expression (suffix ":" for a tree), as typ. Null is not
// found, as REST's 404.
func gqlObject(typ, suffix string, cols []column) func(c *client, v world.Viewer, s string, _ variant) result {
	return func(c *client, v world.Viewer, s string, _ variant) result {
		c.t.Helper()
		repo, rev, _ := strings.Cut(s, "@")
		r := c.graphql(v, fmt.Sprintf(`{ %s { object(expression: %q) { ... on %s { %s } } } }`, gqlRepoRoot(repo), rev+suffix, typ, selection(cols, false)))
		if out := gqlOutcome(c.t, r); out != answered {
			return result{outcome: out, detail: r.raw}
		}
		o := obj(obj(r.data["repository"])["object"])
		if o == nil {
			return result{outcome: notFound, detail: r.raw}
		}
		return result{outcome: answered, rows: []fact{gqlFact(cols, o, nil)}, detail: r.raw}
	}
}

// restTree reads a subject's tree over REST by the tree's own SHA: the
// commit's tree, or the SHA itself if it names no commit. A tree read by its commit or a branch answers with the
// commit's SHA as its own (captured git-rest 122 to 125), which GraphQL's
// "rev:" doesn't, so the comparison is of the tree itself; the fidelity
// replay checks the echo.
func restTree(c *client, v world.Viewer, s string, _ variant) result {
	c.t.Helper()
	repo, rev, _ := strings.Cut(s, "@")
	sha, failed := restRev(c, v, repo, rev)
	if failed != nil {
		return *failed
	}
	// A SHA that is no commit is the tree itself.
	if r := c.get(v, "/repos/"+repo+"/git/commits/"+sha); restOutcome(c.t, r) == answered {
		sha = str(obj(obj(r.body)["tree"])["sha"])
	}
	return restOne(c, v, "/repos/"+repo+"/git/trees/"+sha, treeCols)
}

func gitObjectEntities() []entity {
	return []entity{
		{
			name: "git blob", shard: shardComments, ops: []string{"git/get-blob"}, nodeType: "Blob", gqlCovers: []string{"Repository.object"},
			columns: blobCols, restOnly: blobOnlyREST, subjects: gitSubjects("main:README.md", "main:no-such-file"),
			rest: restObject("blobs", blobCols), graphql: gqlObject("Blob", "", blobCols),
		},
		{
			name: "git tree", shard: shardComments, ops: []string{"git/get-tree"}, nodeType: "Tree", gqlCovers: []string{"Repository.object"},
			columns: treeCols, restOnly: treeOnlyREST, subjects: gitSubjects("main", "no-such-branch"),
			rest: restTree, graphql: gqlObject("Tree", ":", treeCols),
		},
		{
			name: "git commit", shard: shardComments, ops: []string{"git/get-commit"}, nodeType: "Commit", gqlCovers: []string{"Repository.object"},
			columns: commitCols, restOnly: gitCommitOnlyREST, subjects: gitSubjects("main", "no-such-branch"),
			rest: restObject("commits", commitCols), graphql: gqlObject("Commit", "", commitCols),
		},
		{
			// The base world has no annotated tag: the writes test makes
			// them (TestGitObjectWritesReadBackAcrossAPIs), and the cast's
			// subjects are a missing one in each repository.
			name: "git tag", shard: shardComments, ops: []string{"git/get-tag"}, nodeType: "Tag", gqlCovers: []string{"Repository.object"},
			columns: tagCols, restOnly: tagOnlyREST, subjects: gitSubjects(strings.Repeat("0", 40)),
			rest: restObject("tags", tagCols), graphql: gqlObject("Tag", "", tagCols),
		},
	}
}
