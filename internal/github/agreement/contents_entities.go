package agreement

import (
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Contents (card 111): REST's repos/get-content of a file against GraphQL's
// Repository.object(expression: "branch:path") as a Blob. A subject is
// "owner/name@branch:path", as the git blob entity's.
var contentCols = []column{
	{name: "sha", rest: "sha", gql: "oid"},
	{name: "size", rest: "size", gql: "byteSize"},
	{name: "text", rest: "content", gql: "text", restMap: blobText},
}

var contentOnlyREST = []reasoned{
	{"name", "the path's last part, which the blob doesn't carry (GraphQL's TreeEntry.name)"},
	{"path", "the path asked for, which the blob doesn't carry (GraphQL's TreeEntry.path)"},
	{"type", "REST's file, GraphQL's __typename Blob"},
	{"encoding", "REST's base64 encoding of content"},
	{"url", "an API URL"},
	{"git_url", "an API URL"},
	{"html_url", "a web URL"},
	{"download_url", "a raw.githubusercontent.com URL"},
	{"_links", "API and web URLs"},
}

func contentsEntities() []entity {
	return []entity{
		{
			name: "file contents", shard: shardComments, ops: []string{"repos/get-content"}, nodeType: "Blob", gqlCovers: []string{"Repository.object"},
			columns: contentCols, restOnly: contentOnlyREST, subjects: gitSubjects("main:README.md", "main:no-such-file"),
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, rev, _ := strings.Cut(s, "@")
				branch, path, _ := strings.Cut(rev, ":")
				return restOne(c, v, "/repos/"+repo+"/contents/"+path+"?ref="+branch, contentCols)
			},
			graphql: gqlObject("Blob", "", contentCols),
		},
	}
}
