package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestContentsWritesReadBackAcrossAPIs (card 111): a file written and
// deleted over REST, and one added by createCommitOnBranch, read back the
// same through both APIs, as the file contents and branch entities compare
// them, and as the write meant.
func TestContentsWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	files := contentsEntities()[0]
	agrees := func(subject string) {
		t.Helper()
		entityAgrees(w.t, w.en, files, refRepo+"@"+subject, w.viewers...)
	}
	send := func(step, method, path, body string, status int) map[string]any {
		t.Helper()
		r := w.cl.send(method, "/repos/"+refRepo+"/"+path, w.owen.Token, "", body)
		if r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		return obj(r.body)
	}
	send("POST refs", http.MethodPost, "git/refs", `{"ref":"refs/heads/w-files","sha":"`+w.main+`"}`, http.StatusCreated)
	put := send("PUT contents", http.MethodPut, "contents/w-notes.md", `{"message":"Notes","content":"aGkK","branch":"w-files"}`, http.StatusCreated)
	if got := w.sha("heads/w-files"); got != str(obj(put["commit"])["sha"]) {
		t.Errorf("after PUT contents, w-files is at %q: %v", got, put["commit"])
	}
	agrees("w-files:w-notes.md")
	sha := str(obj(put["content"])["sha"])
	send("DELETE contents", http.MethodDelete, "contents/w-notes.md", `{"message":"Drop notes","sha":"`+sha+`","branch":"w-files"}`, http.StatusOK)
	agrees("w-files:w-notes.md")

	// createCommitOnBranch: a file added on w-files.
	tip := w.sha("heads/w-files")
	cc := w.cl.graphql(w.owen, fmt.Sprintf(`mutation { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: %q, branchName: "w-files"}, expectedHeadOid: %q, message: {headline: "Committed"}, fileChanges: {additions: [{path: "w-committed.md", contents: "Y29tbWl0dGVkCg=="}]}}) { commit { oid } } }`, refRepo, tip))
	if len(cc.errors) > 0 {
		t.Fatalf("createCommitOnBranch: %s", cc.raw)
	}
	if got := w.sha("heads/w-files"); got != str(obj(obj(cc.data["createCommitOnBranch"])["commit"])["oid"]) || got == tip {
		t.Errorf("after createCommitOnBranch, w-files is at %q: %s", got, cc.raw)
	}
	agrees("w-files:w-committed.md")
	w.agrees("heads/w-files")
}
