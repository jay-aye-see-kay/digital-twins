package rest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
)

// repoBooleans are the boolean fields of PATCH /repos/{owner}/{repo}'s body.
//
//nolint:goconst // GitHub's field names, spelled as the body has them
func repoBooleans() []string {
	return []string{
		"private", "has_issues", "has_projects", "has_wiki", "is_template",
		"allow_squash_merge", "allow_merge_commit", "allow_rebase_merge", "allow_auto_merge",
		"delete_branch_on_merge", "allow_update_branch", "use_squash_pr_title_as_default",
		"archived", "allow_forking", "web_commit_signoff_required",
	}
}

// railsFalse are the strings Rails casts to false; every other string is
// true.
func railsFalse() []string { return []string{"0", "f", "F", "false", "FALSE", "off", "OFF"} }

// profileStrings are the string fields of PATCH /user's body.
//
//nolint:goconst // GitHub's field names, spelled as the body has them
func profileStrings() []string {
	return []string{"name", "email", "blog", "twitter_username", "company", "location", "bio"}
}

// castBodyRule casts a body's values as GitHub does where the schema would
// refuse them, for the operations seen to: a string given for one of
// repos/update's boolean fields (GitHub took {"has_issues":"yes"} as true,
// captured: org-writes-repo-1 005; the cast is Rails's boolean cast,
// believed for the other strings and fields), and a number for one of
// PATCH /user's strings (GitHub took {"bio":5} as "5", captured:
// org-writes-profile-1 006; believed for the other fields).
func castBodyRule(x *exchange, r *http.Request) {
	if r.Body == nil || (x.op.id != opReposUpdate && x.op.id != opUsersUpdateSelf) {
		return
	}
	raw, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		return // the decoder's own answer (badBody)
	}
	cast := false
	for _, k := range profileStrings() {
		var n json.Number
		if v, ok := fields[k]; ok && x.op.id == opUsersUpdateSelf && json.Unmarshal(v, &n) == nil {
			if b, err := json.Marshal(n.String()); err == nil {
				fields[k], cast = b, true
			}
		}
	}
	for _, k := range repoBooleans() {
		var s string
		if v, ok := fields[k]; ok && x.op.id == opReposUpdate && json.Unmarshal(v, &s) == nil {
			fields[k] = json.RawMessage(`true`)
			if slices.Contains(railsFalse(), s) {
				fields[k] = json.RawMessage(`false`)
			}
			cast = true
		}
	}
	if !cast {
		return
	}
	b, err := json.Marshal(fields)
	if err != nil {
		return
	}
	r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
}
