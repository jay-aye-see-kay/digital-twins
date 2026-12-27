package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// soup sends random writes, most of which can be refused for the state that things are in.
type soup struct {
	pipedFixture

	r *rng.Source
	// answered is how often each kind of request had each status.
	answered map[string]map[int]int
	jobs     []string // their IDs, the latest last
}

const acmeURL = "/v2/organizations/acme"

func pick[T any](s *soup, from ...T) T {
	if len(from) == 0 {
		var none T
		return none
	}
	return from[s.r.IntN(len(from))]
}

// write sends a request, and fails on an answer that is the twin's own fault.
func (s *soup) write(method, path, what, body string) answer {
	s.t.Helper()
	got := s.send(method, path+what, "Bearer "+all, body)
	if got.status >= http.StatusInternalServerError && got.status != http.StatusNotImplemented {
		s.t.Fatalf("%s %s%s %s: %d %s", method, path, what, body, got.status, got.raw)
	}
	name := method + " " + what
	if s.answered[name] == nil {
		s.answered[name] = map[int]int{}
	}
	s.answered[name][got.status]++
	return got
}

// ids are those of the first things that a list has.
func (s *soup) ids(path, field string) []string {
	s.t.Helper()
	got := s.send(http.MethodGet, acmeURL+path, "Bearer "+all, "")
	var list []map[string]any
	if err := json.Unmarshal([]byte(got.raw), &list); err != nil { // one with a cursor
		var page struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal([]byte(got.raw), &page); err != nil {
			s.t.Fatalf("%s: %s", path, got.raw)
		}
		list = page.Items
	}
	out := []string{"nothing"}
	for _, one := range list {
		out = append(out, fmt.Sprint(one[field]))
	}
	return out
}

func (s *soup) event(kind, actor, format string, args ...any) bool {
	return s.send(http.MethodPost, "/_twin/events", "", fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"organization":"acme",%s}}`, actor, kind, fmt.Sprintf(format, args...))).status == http.StatusOK
}

func (s *soup) step() {
	s.t.Helper()
	pipeline := func() string { return "/pipelines/" + pick(s, s.ids("/pipelines", "slug")...) }
	build := func() string { p := pipeline(); return fmt.Sprintf("%s/builds/%d", p, 1+s.r.IntN(6)) }
	job := func() string { return "/jobs/" + pick(s, append(s.jobs, "nothing")...) }
	configuration, _ := json.Marshal(pick(s, ciSteps, "steps: [{command: a, retry: {manual: {allowed: false}}}, {command: b}]", "steps: [{block: Go, fields: [{text: V, key: v}]}, {command: b}]", "steps: [", "", "steps: [{command: a, if: b}]"))
	switch s.r.IntN(22) {
	case 0:
		s.write(http.MethodPost, acmeURL, "/pipelines", fmt.Sprintf(`{"name":%q,"cluster_id":%q,"repository":%q,"configuration":%s%s}`, pick(s, "A", "B", "C", "D", ""),
			pick(s, s.ids("/clusters", "id")...), pick(s, repo, repo, "nowhere"), configuration, pick(s, "", "", `,"visibility":"public"`, `,"clone_mirror_url":"x"`)))
	case 1:
		s.write(http.MethodPatch, acmeURL+pipeline(), "", pick(s, `{}`, `{"name":"A"}`, `{"slug":"b"}`, `{"cluster_id":"x"}`, `{"cluster_id":null}`, `{"skip_queued_branch_builds":true}`, `{"skip_queued_branch_builds":false}`,
			`{"allow_rebuilds":false}`, `{"allow_rebuilds":true}`, `{"branch_configuration":"rel"}`, `{"branch_configuration":null}`, fmt.Sprintf(`{"configuration":%s}`, configuration)))
	case 2:
		s.write(http.MethodPost, acmeURL+pipeline(), pick(s, "/archive", "/unarchive", "/unarchive"), "")
	case 3:
		if s.r.IntN(5) == 0 {
			s.write(http.MethodDelete, acmeURL+pipeline(), "", "")
		}
	case 4, 5, 6, 7:
		made := s.write(http.MethodPost, acmeURL+pipeline(), "/builds", fmt.Sprintf(`{"commit":"HEAD","branch":%q%s}`, pick(s, "main", "main", "rel", ""), pick(s, "", "", "", `,"message":"[skip ci]"`, `,"env":{"A":null}`, `,"author":{"email":"x"}`)))
		if made.status == http.StatusCreated {
			b := made.object(s.t)
			for i, j := range jobsOf(s.t, b) {
				s.jobs = append(s.jobs, fmt.Sprint(j["id"]))
				slug := b["pipeline"].(map[string]any)["slug"] //nolint:forcetypeassert // a build has one
				ref := fmt.Sprintf(`"pipeline":%q,"build":%v,"job":%d`, slug, b["number"], i)
				if s.r.IntN(2) == 0 && s.event("job_accepted", "twin", "%s", ref) && s.r.IntN(4) > 0 && s.event("job_started", "twin", "%s", ref) && s.r.IntN(2) == 0 {
					s.event("artifact_uploaded", "twin", `%s,"path":"a","mime_type":"text/plain","content":"a"`, ref)
					s.event("job_finished", "twin", `%s,"exit_status":%d`, ref, s.r.IntN(2))
				}
			}
			s.jobs = s.jobs[max(0, len(s.jobs)-20):]
		}
	case 8:
		s.write(http.MethodPut, acmeURL+build(), pick(s, "/cancel", "/rebuild"), "")
	case 9:
		s.write(http.MethodPut, acmeURL+build(), "/retry_failed_jobs", pick(s, `{}`, `{"states":"failed"}`, `{"states":"x"}`))
	case 10, 11, 12:
		s.write(http.MethodPut, acmeURL+job(), pick(s, "/retry", "/cancel"), "")
	case 13, 14:
		s.write(http.MethodPut, acmeURL+job(), "/unblock", pick(s, `{}`, `{"fields":{"v":"1"}}`, `{"fields":{"v":""}}`, `{"fields":{"w":"1"}}`, `{"unblocker":"x"}`, `[]`))
	case 15:
		at := job() + "/artifacts"
		if got := s.send(http.MethodGet, acmeURL+at, "Bearer "+all, ""); got.status == http.StatusOK {
			s.write(http.MethodDelete, acmeURL+at+"/"+pick(s, s.ids(at, "id")...), "", "")
		}
	case 16:
		s.write(http.MethodPost, s.linux, "/queues", fmt.Sprintf(`{"key":%q}`, pick(s, "a", "b", "c", "", "a b")))
	case 17:
		s.write(http.MethodPost, s.small, pick(s, "/pause_dispatch", "/resume_dispatch"), "")
	case 18:
		s.event("agent_connected", "twin", `"name":%q,"cluster":"Linux"`, pick(s, "a", "b"))
		s.event("agent_disconnected", "twin", `"agent":%q`, pick(s, "a", "b", "a"))
		s.write(http.MethodPut, acmeURL+"/agents/"+pick(s, s.ids("/agents", "id")...), pick(s, "/pause", "/pause", "/resume", "/stop"), pick(s, `{}`, `{}`, `{"timeout_in_minutes":0}`))
	case 19:
		s.write(http.MethodPost, acmeURL, "/services", fmt.Sprintf(`{"provider":"webhook","settings":{"url":"http://x.test","token":"t","events":["ping"]%s},"scope":%q,"scope_uuids":[%q]}`,
			pick(s, "", "", `,"cluster_queue_ids":["x"]`, `,"version":1`), pick(s, "some_projects", "some_clusters", "all"), pick(s, append(s.ids("/pipelines", "id"), s.linuxID)...)))
	case 20:
		at := acmeURL + "/services/" + pick(s, s.ids("/services", "id")...)
		switch s.r.IntN(4) {
		case 0:
			s.write(http.MethodDelete, at, "", "")
		case 1:
			s.write(http.MethodPatch, at, "", pick(s, `{}`, `{"scope":"all"}`, `{"scope_uuids":["x"]}`, `{"scope_uuids":[]}`, `{"settings":{"events":[]}}`))
		default:
			s.write(http.MethodPut, at, pick(s, "/enable", "/disable"), "")
		}
	case 21:
		s.send(http.MethodPost, "/_twin/clock", "", fmt.Sprintf(`{"advance":%q}`, pick(s, "1s", "1m", "6m", "1h", "24h", "744h")))
	}
}

// TestRandomWritesAreAnswered: whatever state a thing is in, a write of it is taken or
// refused in words that somebody chose, and never a 500: every reason that the domains
// refuse a write for has its answer. Each kind of write is tried both ways.
func TestRandomWritesAreAnswered(t *testing.T) {
	t.Parallel()
	s := &soup{pipedFixture: piped(t), r: rng.New(335), answered: map[string]map[int]int{}}
	for range 2500 {
		s.step()
	}
	for _, name := range []string{
		"POST /pipelines", "PATCH ", "DELETE ", "POST /archive", "POST /unarchive", "POST /builds", "PUT /cancel", "PUT /rebuild", "PUT /retry_failed_jobs", "PUT /retry", "PUT /unblock",
		"POST /queues", "POST /pause_dispatch", "POST /resume_dispatch", "PUT /pause", "PUT /resume", "PUT /stop", "POST /services",
	} {
		taken, refused := 0, []string{}
		for status, n := range s.answered[name] {
			switch {
			case status < http.StatusBadRequest:
				taken += n
			case status != http.StatusNotFound:
				refused = append(refused, fmt.Sprint(status))
			}
		}
		if taken == 0 || len(refused) == 0 && !strings.HasPrefix(name, "DELETE") {
			slices.Sort(refused)
			t.Errorf("%s was taken %d times and refused with %v: try more", name, taken, refused)
		}
	}
	if t.Failed() {
		t.Log(s.answered)
	}
}
