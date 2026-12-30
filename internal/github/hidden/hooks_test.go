package hidden

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// TestWebhooks: what each App is sent, as the world is made, has of what is private only
// what its permissions show.
func TestWebhooks(t *testing.T) {
	t.Parallel()
	l := newLab(t)
	var all struct {
		Deliveries []struct {
			App    string `json:"app"`
			Event  string `json:"event"`
			Action string `json:"action"`
			Body   string `json:"body"`
			Reason string `json:"reason"`
		} `json:"deliveries"`
	}
	r := l.send(http.MethodGet, "/__control/webhooks", "", "")
	if err := json.Unmarshal([]byte(r.body), &all); err != nil {
		t.Fatal(err)
	}
	found, events := leaks{}, map[string]int{}
	for _, d := range all.Deliveries {
		i := slices.IndexFunc(grants(), func(g string) bool { return appOf(g) == d.App })
		g := nothing // which shows none of the marks, as an App on front alone is to see none
		if i >= 0 {
			g = grants()[i]
		} else if d.App != "front-only" {
			continue
		}
		events[d.Event]++
		for _, w := range seen(g, d.Body+d.Reason) {
			if d.Event == "label" && w == "zqlabel" {
				continue // which takes no permission: https://docs.github.com/en/webhooks/webhook-events-and-payloads#label
			}
			found.note(strings.TrimSpace(d.Event+" "+d.Action)+" shows "+w+" with "+g, cut(d.Body[max(0, strings.Index(d.Body, w)-150):]))
		}
	}
	for _, name := range []string{"issues", "sub_issues", "issue_dependencies", "pull_request", "push", "status", "check_run", "workflow_run"} {
		if events[name] == 0 {
			t.Errorf("nobody was sent %s", name)
		}
	}
	found.report(t)
}
