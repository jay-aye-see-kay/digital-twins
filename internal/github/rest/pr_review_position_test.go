package rest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Review comments by diff position, and ranges across the diff's sides
// (card 134; believed from pulls/create-review-comment's description, no
// capture sends either). acme/api#11 is alice's and open; its routes.go
// diff is one hunk, @@ -5,6 +5,7 @@, with one line added as new line 8:
// positions 1 to 3 are lines 5 to 7, 4 the added line, 5 to 7 new lines 9
// to 11 (old 8 to 10).

const comments11 = "/repos/acme/api/pulls/11/comments"

func head11(t *testing.T, f *fixture) string {
	t.Helper()
	head, ok := f.get(world.Alice, "/repos/acme/api/pulls/11").object(t)["head"].(map[string]any)
	if !ok {
		t.Fatal("no head")
	}
	return str(t, head, "sha")
}

// TestPullRequestReviewCommentByPosition: a position is placed at the line
// it names, on its side, and the event is the comment at that line, as if
// line and side were sent; the answer's position and original_position
// are the position sent, and its diff_hunk ends at the line.
func TestPullRequestReviewCommentByPosition(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := head11(t, f)
	for _, c := range []struct {
		position, line int
		last           string
	}{
		{4, 8, "+\tmux.Handle(\"/metrics\", Metrics())"},
		{2, 6, " func Routes() *http.ServeMux {"},
		{5, 9, " \tmux.HandleFunc(\"/healthz\", Health)"},
	} {
		var r reply
		twintest.WantAppended(t, f.tw, func() {
			r = f.send(http.MethodPost, world.Bob, comments11, `{"commit_id":"`+head+`","path":"routes.go","position":`+jsonNumber(float64(c.position))+`,"body":"Here"}`)
		}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{
			Repo: "acme/api", Number: 11, State: prdomain.Commented,
			Comments: []prdomain.InlineComment{{Path: "routes.go", Line: c.line, Side: prdomain.Right, Body: "Here"}},
		}})
		wantStatus(t, r, http.StatusCreated, "")
		got := r.object(t)
		if jsonNumber(got["position"]) != jsonNumber(float64(c.position)) || jsonNumber(got["original_position"]) != jsonNumber(float64(c.position)) ||
			jsonNumber(got["line"]) != jsonNumber(float64(c.line)) || got["side"] != "RIGHT" || got["start_line"] != nil || got["start_side"] != nil {
			t.Errorf("position %d: %s", c.position, r.Raw)
		}
		hunk := str(t, got, "diff_hunk")
		if !strings.HasPrefix(hunk, "@@ -5,6 +5,7 @@") || !strings.HasSuffix(hunk, "\n"+c.last) {
			t.Errorf("position %d: diff_hunk %q", c.position, hunk)
		}
	}
	// In a review's comments too.
	twintest.WantAppended(t, f.tw, func() {
		wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/pulls/11/reviews", `{"event":"COMMENT","comments":[{"path":"routes.go","position":7,"body":"There"}]}`), http.StatusOK, "")
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{
		Repo: "acme/api", Number: 11, State: prdomain.Commented,
		Comments: []prdomain.InlineComment{{Path: "routes.go", Line: 11, Side: prdomain.Right, Body: "There"}},
	}})
}

// TestPullRequestReviewCommentAcrossSides: a range may start on the old
// side and end on the new, if it starts at an earlier position; the event
// names the start's side, and the comment reads it back as start_side.
func TestPullRequestReviewCommentAcrossSides(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := head11(t, f)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Bob, comments11, `{"commit_id":"`+head+`","path":"routes.go","start_line":6,"start_side":"LEFT","line":8,"side":"RIGHT","body":"Both sides"}`)
	}, twintest.Want{Actor: world.Bob, Payload: prdomain.ReviewSubmitted{
		Repo: "acme/api", Number: 11, State: prdomain.Commented,
		Comments: []prdomain.InlineComment{{Path: "routes.go", StartLine: 6, StartSide: prdomain.Left, Line: 8, Side: prdomain.Right, Body: "Both sides"}},
	}})
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	if jsonNumber(got["start_line"]) != "6" || got["start_side"] != "LEFT" || jsonNumber(got["line"]) != "8" || got["side"] != "RIGHT" ||
		jsonNumber(got["original_start_line"]) != "6" || jsonNumber(got["position"]) != "4" {
		t.Errorf("the range: %s", r.Raw)
	}
	if back := f.get(world.Dana, "/repos/acme/api/pulls/comments/"+jsonNumber(got["id"])).object(t); back["start_side"] != "LEFT" {
		t.Errorf("read back: %v", back)
	}
	// A start at a later position than the end is refused, as is a start on
	// the new side after the end on the old.
	for _, body := range []string{
		`{"commit_id":"` + head + `","path":"routes.go","start_line":9,"start_side":"LEFT","line":8,"side":"RIGHT","body":"x"}`,
		`{"commit_id":"` + head + `","path":"routes.go","start_line":8,"start_side":"RIGHT","line":6,"side":"LEFT","body":"x"}`,
	} {
		f.refused(t, http.MethodPost, world.Bob, comments11, body, http.StatusNotImplemented)
	}
}
