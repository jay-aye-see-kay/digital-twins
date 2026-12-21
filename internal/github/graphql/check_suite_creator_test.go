package graphql

import (
	"fmt"
	"testing"
)

// The pinned CheckSuite.creator docs describe the User who triggered the
// suite. For an automatic suite this is believed to be the original pusher,
// even if someone else authored the commit or later rerequested the suite.
func TestCheckSuiteCreatorForUserPush(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(`{"actor":"bob","type":"commits_pushed","payload":{"repo":"acme/api","branch":"creator","from":"main","commits":[{"message":"Push Alice's commit","author":{"name":"Alice","email":"alice@example.test"},"files":[{"path":"creator.txt","content":"1\n"}]}]}}`)
	before := f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "creator") { target { oid ... on Commit {
		checkSuites(first: 1) { nodes { id databaseId creator { __typename login } app { slug } } }
	} } } } }`)
	if len(before.Errors) != 0 {
		t.Fatalf("read pushed suite: %s", before.Raw)
	}
	target := obj(obj(obj(obj(before.Data)["repository"])["ref"])["target"])
	nodes := arr(obj(target["checkSuites"])["nodes"])
	if len(nodes) != 1 {
		t.Fatalf("expected the push to create a suite: %s", before.Raw)
	}
	suite := obj(nodes[0])
	reply{Data: suite["creator"]}.wantData(t, `{"__typename":"User","login":"bob"}`)
	if obj(suite["app"])["slug"] != "acme-ci" {
		t.Fatalf("unexpected suite App: %s", before.Raw)
	}

	checkRun(f, "acme/api", str(target["oid"]), "build", `,"conclusion":"success"`)
	f.append(fmt.Sprintf(`{"actor":"alice","type":"check_suite_rerequested","payload":{"repo":"acme/api","suite":%d}}`, int64(num(suite["databaseId"]))))
	f.ask("dana", fmt.Sprintf(`{ node(id: %q) { ... on CheckSuite { status creator { login } } } }`, str(suite["id"]))).
		want(t, `{"node":{"status":"QUEUED","creator":{"login":"bob"}}}`)
}

// A bot is not a GraphQL User. A historical push may supply branch metadata
// for a manually created suite, but does not establish a creator for it.
func TestCheckSuiteCreatorRefusesAppTrigger(t *testing.T) {
	t.Parallel()
	for _, create := range []string{"implicit", "explicit"} {
		t.Run(create, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			sha := shaOf(f, "head") // Has a historical push but no suite yet.
			if create == "explicit" {
				f.append(fmt.Sprintf(`{"actor":"acme-ci[bot]","type":"check_suite_created","payload":{"repo":"acme/api","head_sha":%q}}`, sha))
			} else {
				checkRun(f, "acme/api", sha, "build", `,"status":"queued"`)
			}
			r := f.ask("dana", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { object(oid: %q) { ... on Commit {
				checkSuites(first: 1) { nodes { branch { name } creator { login } }
			} } } } }`, sha))
			r.wantError(t, "NOT_IMPLEMENTED", `["repository","object","checkSuites","nodes",0,"creator"]`, "not implemented: CheckSuite.creator for a non-user trigger")
			r.wantData(t, `{"repository":{"object":{"checkSuites":{"nodes":[{"branch":{"name":"rework-config"},"creator":null}]}}}}`)
		})
	}
}
