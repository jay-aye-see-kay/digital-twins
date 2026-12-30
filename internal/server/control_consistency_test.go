package server

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
)

func TestConsistency(t *testing.T) {
	t.Parallel()

	f := newStep(t)
	if r := f.do(http.MethodGet, "/__control/consistency", "", ""); r.status != http.StatusOK || r.body != `{"updated_at_delay":0,"mergeable_delay":0,"mergeable_push_delay":0,"push_visibility_delay":0,"search_delay":0,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}` {
		t.Errorf("default: %d %s, want consistent", r.status, r.body)
	}
	// A field left out keeps its value.
	r := f.do(http.MethodPut, "/__control/consistency", "", `{"updated_at_delay":10}`)
	want := `{"updated_at_delay":10,"mergeable_delay":0,"mergeable_push_delay":0,"push_visibility_delay":0,"search_delay":0,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}`
	if r.status != http.StatusOK || r.body != want {
		t.Errorf("set: %d %s\nwant %s", r.status, r.body, want)
	}
	f.do(http.MethodPut, "/__control/consistency", "", `{"mergeable_delay":2}`)
	if r := f.do(http.MethodGet, "/__control/consistency", "", ""); r.body != `{"updated_at_delay":10,"mergeable_delay":2,"mergeable_push_delay":0,"push_visibility_delay":0,"search_delay":0,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}` {
		t.Errorf("after two changes: %s", r.body)
	}
	// The search delay (card 098) is a setting like the others.
	f.do(http.MethodPut, "/__control/consistency", "", `{"search_delay":5}`)
	if r := f.do(http.MethodGet, "/__control/consistency", "", ""); r.body != `{"updated_at_delay":10,"mergeable_delay":2,"mergeable_push_delay":0,"push_visibility_delay":0,"search_delay":5,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}` {
		t.Errorf("after a search delay: %s", r.body)
	}
	f.do(http.MethodPut, "/__control/consistency", "", `{"search_delay":0}`)
	for body, status := range map[string]int{
		`{}`:                        http.StatusUnprocessableEntity,
		`{"updated_at_delay":-1}`:   http.StatusUnprocessableEntity,
		`{"mergeable_delay":86400}`: http.StatusUnprocessableEntity,
		`{"search_delay":-1}`:       http.StatusUnprocessableEntity,
		`{"webhook_delay":3601}`:    http.StatusUnprocessableEntity,
		`{"events_delay":21601}`:    http.StatusUnprocessableEntity,
		`{"search_lag":3}`:          http.StatusBadRequest,
	} {
		if r := f.do(http.MethodPut, "/__control/consistency", "", body); r.status != status {
			t.Errorf("%s: %d %s, want %d", body, r.status, r.body, status)
		}
	}
	// Only the harness sets consistency.
	r = f.tell(eventlog.By("bob", consistdomain.ConsistencySet{UpdatedAtDelay: new(1)}))
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("bob setting consistency: %d %s", r.status, r.body)
	}
}
