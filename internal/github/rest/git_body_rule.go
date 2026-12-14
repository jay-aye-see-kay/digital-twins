package rest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// The Git Data API's writes (card 108).
const (
	opGitCreateBlob = "git/create-blob"
	opGitCreateTree = "git/create-tree"
	opGitCreateTag  = "git/create-tag"
	opGitGetBlob    = "git/get-blob"
)

// tagType says whether a create-tag type is in the OpenAPI description's
// enum, which leaves out "tag", though GitHub takes it (captured 214).
func tagType(typ string) bool {
	return typ == gitmodel.KindCommit || typ == gitmodel.KindTree || typ == gitmodel.KindBlob
}

// gitBodyRule is the Git Data writes' checks of a body that GitHub makes
// before, or instead of, what the generated decoder would do (as
// issueBodyRule). It reports whether it answered.
//
//   - create-blob: no content is a 422 naming the missing field (captured
//     068), and content that isn't a string GitHub's own 422 (070);
//   - create-tree: no entries is "Invalid tree info" (096, 109), then each
//     entry's shape in turn: a blank path (102), a malformed one (103, 104),
//     a mode git doesn't know (101), and both a sha and content (106);
//     the order between them is believed, as each was captured alone;
//   - create-tag: a type outside the description's enum ("tag", captured
//     214, or "foo", 218) is ignored, as every type is.
func gitBodyRule(x *exchange, r *http.Request) bool {
	if r.Body == nil || (x.op.id != opGitCreateBlob && x.op.id != opGitCreateTree && x.op.id != opGitCreateTag) {
		return false
	}
	raw, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		return false // the decoder's own answer (badBody)
	}
	switch x.op.id {
	case opGitCreateBlob:
		return blobBodyRule(x, fields)
	case opGitCreateTree:
		return treeBodyRule(x, fields)
	}
	var typ string
	if v, ok := fields["type"]; ok && json.Unmarshal(v, &typ) == nil && !tagType(typ) {
		fields["type"] = json.RawMessage(`"commit"`)
		b, err := json.Marshal(fields)
		if err != nil {
			return false
		}
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(b)), int64(len(b))
	}
	return false
}

func blobBodyRule(x *exchange, fields map[string]json.RawMessage) bool {
	v, ok := fields["content"]
	var s string
	switch {
	case !ok:
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgValidationFailed, docs: x.op.docs,
			fields: []fieldError{{Resource: "Blob", Field: "content", Code: "missing_field"}}}
	case json.Unmarshal(v, &s) != nil:
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: "content must be a string", docs: x.op.docs,
			fields: []fieldError{{Resource: "Blob", Field: "content", Code: codeInvalid}}}
	default:
		return false
	}
	return true
}

// treeBodyEntry is an entry of create-tree's body as the rule reads it.
type treeBodyEntry struct {
	Path    *string         `json:"path"`
	Mode    string          `json:"mode"`
	SHA     json.RawMessage `json:"sha"`
	Content *string         `json:"content"`
}

func treeBodyRule(x *exchange, fields map[string]json.RawMessage) bool {
	var entries []treeBodyEntry
	v, ok := fields["tree"]
	if ok && json.Unmarshal(v, &entries) != nil {
		return false // a tree of another shape: the decoder's answer
	}
	if len(entries) == 0 {
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgInvalidTree, docs: x.op.docs}
		return true
	}
	for _, e := range entries {
		var msg string
		_, modeOK := gitmodel.ParseMode(e.Mode)
		hasSHA := len(e.SHA) > 0 && string(e.SHA) != "null"
		switch {
		case e.Path == nil || *e.Path == "":
			msg = msgTreePathBlank
		case !gitmodel.ValidPath(*e.Path):
			msg = msgTreePathBad
		case !modeOK && e.Mode != string(gitmodel.ModeTree):
			msg = msgTreeMode
		case hasSHA && e.Content != nil:
			msg = msgTreeBoth
		default:
			continue
		}
		x.problem = &problem{status: http.StatusUnprocessableEntity, message: msg, docs: x.op.docs}
		return true
	}
	return false
}
