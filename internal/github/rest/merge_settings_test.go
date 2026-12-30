package rest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A repository's merge settings (card 133): the merge methods it allows,
// changed over REST, read back, and obeyed by a merge; and the commit title
// and message defaults a merge commit or a squash follows. All believed:
// no capture changes them or merges under them.

// TestMergeMethodSettings: the owner turns squash and rebase off acme/api,
// one event; reads show it; turning the last one off is a 422; a squash or
// a rebase is refused 405 in GitHub's words and a merge commit still goes.
func TestMergeMethodSettings(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"allow_squash_merge":false,"allow_rebase_merge":false,"allow_merge_commit":true}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{
		AllowSquashMerge: new(false), AllowRebaseMerge: new(false),
	}}})
	wantStatus(t, r, http.StatusOK, "")
	for _, body := range []map[string]any{r.object(t), f.get(world.Owner, "/repos/acme/api").object(t)} {
		if body["allow_merge_commit"] != true || body["allow_squash_merge"] != false || body["allow_rebase_merge"] != false {
			t.Errorf("merge methods: %v %v %v", body["allow_merge_commit"], body["allow_squash_merge"], body["allow_rebase_merge"])
		}
	}
	r = f.refused(t, http.MethodPatch, world.Owner, "/repos/acme/api", `{"allow_merge_commit":false}`, http.StatusUnprocessableEntity)
	if !strings.Contains(r.Raw, `"errors":[{"resource":"Repository","code":"custom","field":"allow_merge_commit","message":"`+msgNoMergeMethod+`"}]`) {
		t.Errorf("the last merge method off: %s", r.Raw)
	}
	for method, msg := range map[string]string{
		"squash": "Squash merges are not allowed on this repository.",
		"rebase": "Rebase merges are not allowed on this repository.",
	} {
		r = f.refused(t, http.MethodPut, world.Owner, pull7Merge, `{"merge_method":"`+method+`"}`, http.StatusMethodNotAllowed)
		if got := r.object(t)["message"]; got != msg {
			t.Errorf("%s: %v, want %q", method, got, msg)
		}
	}
	wantStatus(t, f.send(http.MethodPut, world.Owner, pull7Merge, `{"merge_method":"merge"}`), http.StatusOK, "")
}

// TestCreateWithMergeMethods: a create may turn merge methods off, and the
// event records only those it turns off.
func TestCreateWithMergeMethods(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"web","allow_merge_commit":false,"allow_squash_merge":true}`)
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoCreated{
		Owner: "acme", Name: "web", Visibility: orgdomain.Public,
		RepoSettingsChange: orgdomain.RepoSettingsChange{AllowMergeCommit: new(false)},
	}})
	wantStatus(t, r, http.StatusCreated, "")
	if body := r.object(t); body["allow_merge_commit"] != false || body["allow_squash_merge"] != true || body["allow_rebase_merge"] != true {
		t.Errorf("body: %s", r.Raw)
	}
}

// TestMergeFollowsCommitSettings: a merge commit and a squash with no title
// or message given take the repository's commit title and message settings
// (believed: GitHub's "Configuring commit merging" and "Configuring commit
// squashing" docs).
func TestMergeFollowsCommitSettings(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, settings, method, want string }{
		{"merge commit, title and description", `{"merge_commit_title":"PR_TITLE","merge_commit_message":"PR_BODY"}`, "merge", "{title} (#7)\n\n{body}"},
		{"merge commit, default title, blank", `{"merge_commit_message":"BLANK","merge_commit_title":"PR_TITLE"}`, "merge", "{title} (#7)"},
		{"squash, title and description", `{"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"PR_BODY"}`, "squash", "{title} (#7)\n\n{body}"},
		{"squash, title only", `{"squash_merge_commit_title":"PR_TITLE","squash_merge_commit_message":"BLANK"}`, "squash", "{title} (#7)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newBase(t)
			wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", c.settings), http.StatusOK, "")
			p := f.get(world.Owner, "/repos/acme/api/pulls/7").object(t)
			body, _ := p["body"].(string)
			r := f.send(http.MethodPut, world.Owner, pull7Merge, `{"merge_method":"`+c.method+`"}`)
			wantStatus(t, r, http.StatusOK, "")
			sha := str(t, r.object(t), "sha")
			want := strings.NewReplacer("{title}", str(t, p, "title"), "{body}", body).Replace(c.want)
			cm, _ := f.get(world.Owner, "/repos/acme/api/commits/"+sha).object(t)["commit"].(map[string]any)
			if cm["message"] != want {
				t.Errorf("message %q, want %q", cm["message"], want)
			}
		})
	}
}

// TestMergeDeletesHeadBranch: a merge in a repository that deletes head
// branches on merge appends the merge and the head branch's
// head_ref_deleted by the merger, both at once (card 133b, believed). The
// branch is gone, the pull request keeps its head repository and SHA, and
// its events show the deletion.
func TestMergeDeletesHeadBranch(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"delete_branch_on_merge":true}`), http.StatusOK, "")
	head, _ := f.get(world.Owner, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any)
	branch := str(t, head, "ref")
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Owner, pull7Merge, `{}`)
	},
		twintest.Want{Actor: world.Owner, Payload: prdomain.PRMerged{Repo: "acme/api", Number: 7, Method: gitmodel.MergeCommit}},
		twintest.Want{Actor: world.Owner, Payload: prdomain.HeadRefDeleted{Repo: "acme/api", Number: 7}})
	wantStatus(t, r, http.StatusOK, "")
	wantStatus(t, f.get(world.Owner, "/repos/acme/api/branches/"+branch), http.StatusNotFound, "")
	after := f.get(world.Owner, "/repos/acme/api/pulls/7").object(t)
	got, _ := after["head"].(map[string]any)
	repo, _ := got["repo"].(map[string]any)
	if got["ref"] != branch || got["sha"] != head["sha"] || repo["full_name"] != "acme/api" || after["merged"] != true {
		t.Errorf("head after: %v, merged %v", got, after["merged"])
	}
	events := f.get(world.Owner, "/repos/acme/api/issues/7/events").Raw
	if !strings.Contains(events, `"event":"head_ref_deleted"`) {
		t.Errorf("no head_ref_deleted: %s", events)
	}
}

// TestMergeKeepsHeadBranch: under delete_branch_on_merge, a head branch
// protected from deletion refuses the merge by name, as no document says what
// GitHub does (B11), and one whose rule allows deletions goes.
func TestMergeKeepsHeadBranch(t *testing.T) {
	t.Parallel()
	t.Run("protected", func(t *testing.T) {
		t.Parallel()
		f := newBase(t)
		wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"delete_branch_on_merge":true}`), http.StatusOK, "")
		head, _ := f.get(world.Owner, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any)
		branch := str(t, head, "ref")
		f.append(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: branch, Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{}}}))
		twintest.WantNothingAppended(t, f.tw, func() {
			wantStatus(t, f.send(http.MethodPut, world.Owner, pull7Merge, `{}`), http.StatusNotImplemented, "")
		})
		wantStatus(t, f.get(world.Owner, "/repos/acme/api/branches/"+branch), http.StatusOK, "")
		f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: branch, Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{}, Deletions: true}}))
		twintest.WantAppended(t, f.tw, func() {
			wantStatus(t, f.send(http.MethodPut, world.Owner, pull7Merge, `{}`), http.StatusOK, "")
		},
			twintest.Want{Actor: world.Owner, Payload: prdomain.PRMerged{Repo: "acme/api", Number: 7, Method: gitmodel.MergeCommit}},
			twintest.Want{Actor: world.Owner, Payload: prdomain.HeadRefDeleted{Repo: "acme/api", Number: 7}})
		wantStatus(t, f.get(world.Owner, "/repos/acme/api/branches/"+branch), http.StatusNotFound, "")
	})
}

// TestMergeRetargetsStackedPull: under delete_branch_on_merge, merging a
// pull request whose head branch another open pull request is based on
// deletes the branch and moves that one onto the merged one's base, with an
// automatic_base_change_succeeded event by the merger (card 133c, believed).
// A retarget the twin can't make (another open pull request from the
// stacked one's head is into the new base already) is refused by name,
// appending nothing.
func TestMergeRetargetsStackedPull(t *testing.T) {
	t.Parallel()
	stack := func(t *testing.T) (*fixture, string, string) {
		t.Helper()
		f := newBase(t)
		wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api", `{"delete_branch_on_merge":true}`), http.StatusOK, "")
		pull := f.get(world.Owner, "/repos/acme/api/pulls/7").object(t)
		head, _ := pull["head"].(map[string]any)
		base, _ := pull["base"].(map[string]any)
		// The draft #4 moves onto #7's head, a stacked pull request.
		wantStatus(t, f.send(http.MethodPatch, world.Owner, "/repos/acme/api/pulls/4", `{"base":"`+str(t, head, "ref")+`"}`), http.StatusOK, "")
		return f, str(t, head, "ref"), str(t, base, "ref")
	}
	t.Run("retargeted", func(t *testing.T) {
		t.Parallel()
		f, branch, base := stack(t)
		var r reply
		twintest.WantAppended(t, f.tw, func() {
			r = f.send(http.MethodPut, world.Owner, pull7Merge, `{}`)
		},
			twintest.Want{Actor: world.Owner, Payload: prdomain.PRMerged{Repo: "acme/api", Number: 7, Method: gitmodel.MergeCommit}},
			twintest.Want{Actor: world.Owner, Payload: prdomain.HeadRefDeleted{Repo: "acme/api", Number: 7}})
		wantStatus(t, r, http.StatusOK, "")
		wantStatus(t, f.get(world.Owner, "/repos/acme/api/branches/"+branch), http.StatusNotFound, "")
		got, _ := f.get(world.Owner, "/repos/acme/api/pulls/4").object(t)["base"].(map[string]any)
		if got["ref"] != base {
			t.Errorf("#4's base after: %v, want %s", got["ref"], base)
		}
		events := f.get(world.Owner, "/repos/acme/api/issues/4/events").Raw
		want := `"event":"automatic_base_change_succeeded"`
		if !strings.Contains(events, want) || !strings.Contains(events, `"login":"`+world.Owner+`"`) {
			t.Errorf("no %s by %s: %s", want, world.Owner, events)
		}
		if timeline := f.get(world.Owner, "/repos/acme/api/issues/4/timeline").Raw; !strings.Contains(timeline, want) {
			t.Errorf("no %s on the timeline: %s", want, timeline)
		}
	})
	t.Run("can't be retargeted", func(t *testing.T) {
		t.Parallel()
		f, _, base := stack(t)
		head, _ := f.get(world.Owner, "/repos/acme/api/pulls/4").object(t)["head"].(map[string]any)
		wantStatus(t, f.send(http.MethodPost, world.Owner, "/repos/acme/api/pulls",
			`{"title":"Into the base","head":"`+str(t, head, "ref")+`","base":"`+base+`"}`), http.StatusCreated, "")
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() {
			r = f.send(http.MethodPut, world.Owner, pull7Merge, `{}`)
		})
		wantStatus(t, r, http.StatusNotImplemented, "")
		if !strings.Contains(r.Raw, "automatic_base_change_failed") {
			t.Errorf("the 501: %s", r.Raw)
		}
	})
}
