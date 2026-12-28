package agreement

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Releases and their assets (card 360): REST's release against GraphQL's
// Release, one by its ID, by its tag and as the latest, a repository's list,
// and a release's assets, each also by its ID.

// lastPart reads what ends a URL, after its last slash.
func lastPart(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	return s[strings.LastIndexByte(s, '/')+1:], present
}

// pathOfURL reads a github.com URL as the path GraphQL's resourcePath is.
func pathOfURL(v any, present bool) (any, bool) {
	s, ok := v.(string)
	if !ok {
		return v, present
	}
	return strings.TrimPrefix(s, "https://github.com"), present
}

var releaseCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "tag_name", rest: "tag_name", gql: "tagName"},
	// A draft has no tag yet: REST's archive URLs are null then, as GraphQL's tag is.
	{name: "tag", rest: "tarball_url", gql: "tag.name", restMap: lastPart},
	{name: "name", rest: "name", gql: "name"},
	{name: "body", rest: "body", gql: "description"},
	{name: "draft", rest: "draft", gql: "isDraft"},
	{name: "prerelease", rest: "prerelease", gql: "isPrerelease"},
	{name: "immutable", rest: "immutable", gql: "immutable"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "published_at", rest: "published_at", gql: "publishedAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "html_url", rest: "html_url", gql: "url"},
	{name: "resource_path", rest: "html_url", gql: "resourcePath", restMap: pathOfURL},
	{name: "author", rest: "author.login", gql: "author.login"},
	{name: "repository", rest: "url", gql: "repository.nameWithOwner", restMap: repoOfURL},
}

var releaseOnlyREST = []reasoned{
	{"url", "an API URL"},
	{"assets_url", "an API URL"},
	{"upload_url", "an API URL"},
	{"zipball_url", "an API URL, as tarball_url, which the tag column reads"},
	{"target_commitish", "GraphQL's Release doesn't say what it was made from: tagCommit is the commit"},
	{"assets", "the release assets entity compares them, with GraphQL's releaseAssets"},
}

var assetCols = []column{
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "name", gql: "name"},
	{name: "content_type", rest: "content_type", gql: "contentType"},
	{name: "size", rest: "size", gql: "size"},
	{name: "digest", rest: "digest", gql: "digest"},
	{name: "download_count", rest: "download_count", gql: "downloadCount"},
	{name: "browser_download_url", rest: "browser_download_url", gql: "downloadUrl"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
	{name: "uploader", rest: "uploader.login", gql: "uploadedBy.login"},
}

var assetOnlyREST = []reasoned{
	{"id", "an asset's database ID: GraphQL's ReleaseAsset has none"},
	{"url", "an API URL: what GraphQL's ReleaseAsset.url is isn't known, and it isn't served"},
	{"label", "GraphQL's ReleaseAsset has no label"},
	{"state", "GraphQL's ReleaseAsset has no state"},
}

func releases(c cast) []string      { return c.releases }
func releaseAssets(c cast) []string { return c.releaseAssets }

// releasePath is a release's REST path, or with an asset ("owner/name#release/asset") the asset's.
func releasePath(subject string) string {
	repo, id, _ := strings.Cut(subject, "#")
	rel, asset, isAsset := strings.Cut(id, "/")
	if isAsset {
		return "/repos/" + repo + "/releases/assets/" + asset
	}
	return "/repos/" + repo + "/releases/" + rel
}

// releaseWant is a release read's outcome by what the viewer sees of its
// repository: one that is seen may lack the release, as its owner finds, and
// lacks a draft for whoever can't push, which REST itself says.
func releaseWant(c *client, v world.Viewer, subject string) outcome {
	c.t.Helper()
	repo, id, _ := strings.Cut(subject, "#")
	if isBot(v) && restOutcome(c.t, c.get(viewerNamed(""), "/repos/"+repo)) != answered && restOutcome(c.t, c.get(v, releasePath(subject))) == forbidden {
		return forbidden
	}
	got := restOutcome(c.t, c.get(v, "/repos/"+repo))
	if got != answered {
		return got
	}
	if strings.HasPrefix(id, missingCheckID) {
		return notFound
	}
	return restOutcome(c.t, c.get(v, releasePath(subject)))
}

func gqlReleases(c *client, v world.Viewer, s string) result {
	c.t.Helper()
	q := checkQuery{query: "{ " + gqlRepoRoot(s) + " { %s } }", path: []string{"repository"}}
	return gqlCheckList(c, v, q, "releases", newestFirst, releaseCols)
}

// gqlReleaseField reads a release that a field of Repository names: null is not found.
func gqlReleaseField(c *client, v world.Viewer, repo, field string) result {
	c.t.Helper()
	q := checkQuery{query: "{ " + gqlRepoRoot(repo) + " { " + field + " { %s } } }", path: []string{"repository", strings.SplitN(field, "(", 2)[0]}}
	o, out := q.read(c, v, selection(releaseCols, false), true)
	if out.outcome == answered {
		if o == nil {
			return result{outcome: notFound, detail: out.detail}
		}
		out.rows = append(out.rows, gqlFact(releaseCols, o, nil))
	}
	return out
}

func releaseEntities() []entity { return slices.Concat(releaseReadEntities(), releaseAssetEntities()) }

// releaseReadEntities compare a release by its ID, in the list, as the latest and by its tag.
func releaseReadEntities() []entity {
	return []entity{
		{
			name: "release", shard: shardChecks, ops: []string{"repos/get-release"},
			nodeType: "Release", columns: releaseCols, restOnly: releaseOnlyREST, subjects: releases, restWant: releaseWant,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, releasePath(s), releaseCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlCheckDetail(c, v, s, ids.Release, "Release", releaseCols)
			},
		},
		{
			name: "releases", shard: shardChecks, ops: []string{"repos/list-releases"},
			nodeType: "Release", columns: releaseCols, restOnly: releaseOnlyREST,
			gqlCovers: append([]string{"Repository.releases"}, checkConnectionCovers("Release")...),
			subjects:  func(c cast) []string { return c.repos },
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, "/repos/"+s+"/releases", releaseCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result { return gqlReleases(c, v, s) },
		},
		{
			name: "latest release", shard: shardChecks, ops: []string{"repos/get-latest-release"},
			nodeType: "Release", columns: releaseCols, restOnly: releaseOnlyREST, gqlCovers: []string{"Repository.latestRelease"},
			subjects: func(c cast) []string { return c.repos },
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, "/repos/"+s+"/releases/latest", releaseCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlReleaseField(c, v, s, "latestRelease")
			},
		},
		{
			name: "release by tag", shard: shardChecks, ops: []string{"repos/get-release-by-tag"},
			nodeType: "Release", columns: releaseCols, restOnly: releaseOnlyREST, gqlCovers: []string{"Repository.release"},
			subjects: gitSubjects("agree-1.0.0", "agree-2.0.0-rc.1", "no-such-tag"),
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, tag, _ := strings.Cut(s, "@")
				return restOne(c, v, "/repos/"+repo+"/releases/tags/"+tag, releaseCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, tag, _ := strings.Cut(s, "@")
				return gqlReleaseField(c, v, repo, fmt.Sprintf("release(tagName: %q)", tag))
			},
		},
	}
}

// releaseAssetEntities compare a release's assets, and each by its ID.
func releaseAssetEntities() []entity {
	return []entity{
		{
			name: "release assets", shard: shardChecks, ops: []string{"repos/list-release-assets"},
			nodeType: "ReleaseAsset", columns: assetCols, restOnly: assetOnlyREST,
			gqlCovers: append([]string{"Release.releaseAssets"}, checkConnectionCovers("ReleaseAsset")...),
			subjects:  releases, restWant: releaseWant,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restMany(c, v, releasePath(s)+"/assets", assetCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				return gqlCheckList(c, v, checkNodeQuery(c, s, ids.Release, "Release"), "releaseAssets", "", assetCols)
			},
		},
		{
			name: "release asset", shard: shardChecks, ops: []string{"repos/get-release-asset"},
			nodeType: "ReleaseAsset", columns: assetCols, restOnly: assetOnlyREST, subjects: releaseAssets, restWant: releaseWant,
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				return restOne(c, v, releasePath(s), assetCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, id, _ := strings.Cut(s, "#")
				_, asset, _ := strings.Cut(id, "/")
				return gqlCheckDetail(c, v, repo+"#"+asset, ids.ReleaseAsset, "ReleaseAsset", assetCols)
			},
		},
	}
}

// tellReleases releases in the checks shard, over REST as acme's owner:
// acme/api's main as agree-1.0.0, with two assets, one of them labelled; a
// prerelease of rework-routes; a draft, with an asset, that only who can
// push sees; and one of the private acme/ops.
func tellReleases(en *env) {
	en.t.Helper()
	c := en.client(en.t, "", 100)
	owner := viewerNamed(world.Owner)
	release := func(repo, body string) string {
		en.t.Helper()
		r := c.send(http.MethodPost, "/repos/"+repo+"/releases", owner.Token, "", body)
		if r.status != http.StatusCreated {
			en.t.Fatalf("releases fixture: %s: %d %s", body, r.status, trim(r.raw))
		}
		return fmt.Sprintf("/repos/%s/releases/%.0f", repo, num(obj(r.body)["id"]))
	}
	upload := func(path, query, contentType, text string) {
		en.t.Helper()
		// An upload has a type of its own, which the suite's client doesn't send.
		req := httptest.NewRequestWithContext(en.t.Context(), http.MethodPost, origin+path+"/assets?"+query, strings.NewReader(text))
		req.Header.Set("Authorization", "Bearer "+owner.Token)
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		en.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			en.t.Fatalf("releases fixture: upload to %s: %d %s", path, rec.Code, trim(rec.Body.String()))
		}
	}
	routes, failed := restRev(c, owner, world.RepoAPI, "rework-routes")
	if failed != nil {
		en.t.Fatalf("releases fixture: %s", trim(failed.detail))
	}
	first := release(world.RepoAPI, `{"tag_name":"agree-1.0.0","name":"One","body":"The first."}`)
	upload(first, "name=notes.txt&label=Notes", "text/plain", "What is new.\n")
	upload(first, "name=agree_linux_amd64.tar.gz", "application/gzip", "not really an archive")
	release(world.RepoAPI, `{"tag_name":"agree-2.0.0-rc.1","target_commitish":"`+routes+`","prerelease":true}`)
	upload(release(world.RepoAPI, `{"tag_name":"agree-2.0.0","name":"Two","draft":true}`), "name=draft.txt", "text/plain", "Not yet.\n")
	release(world.RepoOps, `{"tag_name":"agree-1.0.0","body":"Private."}`)
}
