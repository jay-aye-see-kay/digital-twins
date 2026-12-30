package graphql

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TestGitObjectReads: Repository.object by expression and by oid, each kind
// of object, a commit's tree and signature, and what isn't implemented.
func TestGitObjectReads(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const repo = `repository(owner: "acme", name: "api")`

	// HEAD is the default branch's commit: its tree lists README.md, a
	// regular file (git's 100644 as a number), and it is unsigned.
	head := obj(obj(f.ask("dana", `{ `+repo+` {
		defaultBranchRef { target { oid } }
		object(expression: "HEAD") { __typename oid ... on Commit { signature { email } tree { id oid abbreviatedOid repository { nameWithOwner }
			entries { name nameRaw path type mode oid object { ... on Blob { oid } } } } } } } }`).Data)["repository"])
	commit, tip := obj(head["object"]), str(obj(obj(head["defaultBranchRef"])["target"])["oid"])
	tree := obj(commit["tree"])
	if commit["__typename"] != "Commit" || commit["oid"] != tip || commit["signature"] != nil {
		t.Fatalf("HEAD: %+v (tip %s)", commit, tip)
	}
	if !strings.HasPrefix(str(tree["id"]), "TR_") || str(tree["abbreviatedOid"]) != str(tree["oid"])[:7] ||
		obj(tree["repository"])["nameWithOwner"] != "acme/api" {
		t.Errorf("tree: %+v", tree)
	}
	var readme map[string]any
	for _, e := range arr(tree["entries"]) {
		if obj(e)["name"] == "README.md" {
			readme = obj(e)
		}
	}
	if readme == nil || readme["type"] != "blob" || num(readme["mode"]) != 0o100644 || readme["path"] != "README.md" ||
		readme["nameRaw"] != base64.StdEncoding.EncodeToString([]byte("README.md")) || obj(readme["object"])["oid"] != readme["oid"] {
		t.Fatalf("README.md entry: %+v", readme)
	}

	// The blob at a path, and the same blob by oid.
	blob := `... on Blob { id oid abbreviatedOid byteSize isBinary isTruncated text repository { nameWithOwner } }`
	byPath := obj(obj(obj(f.ask("dana", `{ `+repo+` { object(expression: "main:README.md") { `+blob+` } } }`).Data)["repository"])["object"])
	if byPath["oid"] != readme["oid"] || !strings.HasPrefix(str(byPath["id"]), "B_") || byPath["isBinary"] != false ||
		byPath["isTruncated"] != false || int(num(byPath["byteSize"])) != len(str(byPath["text"])) || !strings.Contains(str(byPath["text"]), "# api\n") {
		t.Errorf("main:README.md: %+v", byPath)
	}
	byOid := f.ask("dana", fmt.Sprintf(`{ %s { object(oid: %q) { %s } } }`, repo, readme["oid"], blob))
	if got := obj(obj(byOid.Data)["repository"])["object"]; jsonString(t, got) != jsonString(t, byPath) {
		t.Errorf("by oid %+v, by path %+v", got, byPath)
	}

	// Names that resolve to nothing are null.
	for _, q := range []string{`expression: "main:nope.md"`, `expression: "no-such-branch"`, `oid: "` + strings.Repeat("0", 40) + `"`, `expression: "main:README.md/x"`} {
		f.ask("dana", `{ `+repo+` { object(`+q+`) { oid } } }`).want(t, `{"repository":{"object":null}}`)
	}
	for q, msg := range map[string]string{
		`expression: "main~1"`:                   "Repository.object(expression:) beyond a name, a SHA, HEAD and name:path",
		`oid: "` + tip + `", expression: "main"`: "Repository.object with both oid and expression, or neither",
	} {
		f.ask("dana", `{ `+repo+` { object(`+q+`) { oid } } }`).
			wantError(t, "NOT_IMPLEMENTED", `["repository","object"]`, "not implemented: "+msg)
	}

}

// TestGitObjectMadeReads reads a binary blob and an annotated tag on the
// tip, made as a Git Data API client makes them.
func TestGitObjectMadeReads(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const repo = `repository(owner: "acme", name: "api")`
	tip := str(obj(obj(obj(obj(f.ask("dana", `{ `+repo+` { defaultBranchRef { target { oid } } } }`).Data)["repository"])["defaultBranchRef"])["target"])["oid"])
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Format(time.RFC3339)
	bin := "\x00\x01binary"
	f.append(eventlog.By("bob", prdomain.BlobCreated{Repo: "acme/api", Content: base64.StdEncoding.EncodeToString([]byte(bin))}))
	f.append(eventlog.By("bob", prdomain.TagCreated{Repo: "acme/api", Tag: "v9", Message: "Nine\n", Object: tip, Tagger: prdomain.GitSignature{Name: "Bob", Email: "bob@example.com", Date: when}}))
	tagSHA := gitmodel.HashObject(gitmodel.KindTag, gitmodel.TagObject{
		Object: tip, Type: gitmodel.KindCommit, Tag: "v9", Message: "Nine\n",
		Tagger: &gitmodel.Signature{Name: "Bob", Email: "bob@example.com", When: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
	}.Encode())
	f.ask("dana", fmt.Sprintf(`{ %s { object(oid: %q) { ... on Blob { byteSize isBinary text } } } }`, repo, gitmodel.BlobSHA(bin))).
		want(t, `{"repository":{"object":{"byteSize":8,"isBinary":true,"text":null}}}`)
	tag := obj(obj(obj(f.ask("dana", fmt.Sprintf(`{ %s { object(oid: %q) { __typename ... on Tag { id oid name message
		tagger { name email date } target { ... on Commit { oid } } } } } }`, repo, tagSHA)).Data)["repository"])["object"])
	if tag["__typename"] != "Tag" || !strings.HasPrefix(str(tag["id"]), "TA_") || tag["name"] != "v9" || tag["message"] != "Nine\n" ||
		obj(tag["tagger"])["email"] != "bob@example.com" || obj(tag["tagger"])["date"] != when || obj(tag["target"])["oid"] != tip {
		t.Errorf("tag: %+v", tag)
	}
}
