package server

import (
	"net/http"
	"testing"
)

func TestConsistency(t *testing.T) {
	t.Parallel()

	f := newStep(t)
	if r := f.do(http.MethodGet, "/_twin/consistency", "", ""); r.status != http.StatusOK || r.body != `{"updated_at_delay":0,"mergeable_delay":0,"mergeable_push_delay":0,"push_visibility_delay":0,"search_delay":0,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}` {
		t.Errorf("default: %d %s, want consistent", r.status, r.body)
	}
	// A setting is an event; a field left out keeps its value.
	r := f.do(http.MethodPost, "/_twin/consistency", "", `{"updated_at_delay":10}`)
	want := `{"appended":[{"seq":10,"at":"2026-01-01T00:01:00Z","actor":"twin","type":"consistency_set","payload":{"updated_at_delay":10}}]}`
	if r.status != http.StatusOK || r.body != want {
		t.Errorf("set: %d %s\nwant %s", r.status, r.body, want)
	}
	f.do(http.MethodPost, "/_twin/consistency", "", `{"mergeable_delay":2}`)
	if r := f.do(http.MethodGet, "/_twin/consistency", "", ""); r.body != `{"updated_at_delay":10,"mergeable_delay":2,"mergeable_push_delay":0,"push_visibility_delay":0,"search_delay":0,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}` {
		t.Errorf("after two changes: %s", r.body)
	}
	// The search delay (card 098) is a setting like the others.
	f.do(http.MethodPost, "/_twin/consistency", "", `{"search_delay":5}`)
	if r := f.do(http.MethodGet, "/_twin/consistency", "", ""); r.body != `{"updated_at_delay":10,"mergeable_delay":2,"mergeable_push_delay":0,"push_visibility_delay":0,"search_delay":5,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}` {
		t.Errorf("after a search delay: %s", r.body)
	}
	f.do(http.MethodPost, "/_twin/consistency", "", `{"search_delay":0}`)
	// A change scheduled for later isn't in force yet.
	f.do(http.MethodPost, "/_twin/consistency", "", `{"at":"2026-02-01T00:00:00Z","updated_at_delay":0}`)
	if r := f.do(http.MethodGet, "/_twin/consistency", "", ""); r.body != `{"updated_at_delay":10,"mergeable_delay":2,"mergeable_push_delay":0,"push_visibility_delay":0,"search_delay":0,"issue_lists_exclude_pulls":false,"anonymous_cache":0,"webhook_delay":0,"events_delay":0,"repo_setup_delay":2,"workflow_run_delay":0}` {
		t.Errorf("with a later change scheduled: %s", r.body)
	}

	for body, status := range map[string]int{
		`{}`:                        http.StatusUnprocessableEntity,
		`{"updated_at_delay":-1}`:   http.StatusUnprocessableEntity,
		`{"mergeable_delay":86400}`: http.StatusUnprocessableEntity,
		`{"search_delay":-1}`:       http.StatusUnprocessableEntity,
		`{"webhook_delay":3601}`:    http.StatusUnprocessableEntity,
		`{"events_delay":21601}`:    http.StatusUnprocessableEntity,
		`{"search_lag":3}`:          http.StatusBadRequest,
	} {
		if r := f.do(http.MethodPost, "/_twin/consistency", "", body); r.status != status {
			t.Errorf("%s: %d %s, want %d", body, r.status, r.body, status)
		}
	}
	// Only the harness sets consistency.
	r = f.do(http.MethodPost, "/_twin/events", "", `{"actor":"bob","type":"consistency_set","payload":{"updated_at_delay":1}}`)
	if r.status != http.StatusUnprocessableEntity {
		t.Errorf("bob setting consistency: %d %s", r.status, r.body)
	}
}
