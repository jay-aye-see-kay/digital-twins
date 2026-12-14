package agreement

import (
	"net/http"
	"testing"
)

// TestGitObjectWritesReadBackAcrossAPIs (card 108): a blob (text and
// binary), a tree, a commit and an annotated tag made over REST read back
// the same through both APIs, as the git object entities compare them,
// before any ref reaches them.
func TestGitObjectWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	entities := gitObjectEntities()
	blob, tree, commit, tag := entities[0], entities[1], entities[2], entities[3]
	post := func(step, path, body string) string {
		t.Helper()
		r := w.cl.send(http.MethodPost, "/repos/"+refRepo+"/git/"+path, w.owen.Token, "", body)
		if r.status != http.StatusCreated {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		sha := str(obj(r.body)["sha"])
		if sha == "" {
			t.Fatalf("%s: no sha in %s", step, r.raw)
		}
		return sha
	}
	agrees := func(e entity, sha string) {
		t.Helper()
		entityAgrees(t, w.en, e, refRepo+"@"+sha, w.viewers...)
	}

	text := post("POST blobs", "blobs", `{"content":"made over REST\n","encoding":"utf-8"}`)
	agrees(blob, text)
	binary := post("POST blobs (binary)", "blobs", `{"content":"AAECAw==","encoding":"base64"}`)
	agrees(blob, binary)
	baseTree := str(obj(obj(w.cl.get(w.owen, "/repos/"+refRepo+"/git/commits/"+w.main).body)["tree"])["sha"])
	made := post("POST trees", "trees", `{"base_tree":"`+baseTree+`","tree":[
		{"path":"w/made.txt","mode":"100644","type":"blob","sha":"`+text+`"},
		{"path":"w/run.sh","mode":"100755","type":"blob","sha":"`+binary+`"}]}`)
	agrees(tree, made)
	c := post("POST commits", "commits", `{"message":"Made over REST\n","tree":"`+made+`","parents":["`+w.main+`"],
		"author":{"name":"Owen","email":"owen@example.com","date":"2020-02-02T02:02:02Z"}}`)
	agrees(commit, c)
	agrees(tree, c)
	tg := post("POST tags", "tags", `{"tag":"w-annotated","message":"Annotated\n","object":"`+c+`","type":"commit",
		"tagger":{"name":"Owen","email":"owen@example.com","date":"2021-03-03T03:03:03Z"}}`)
	agrees(tag, tg)
}
