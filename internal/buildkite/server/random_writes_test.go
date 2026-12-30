package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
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
	jobs     []string // the IDs of those made last
	builds   []string // the addresses of those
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
	out := make([]string, 1, 1+len(list))
	out[0] = "nothing"
	for _, one := range list {
		out = append(out, fmt.Sprint(one[field]))
	}
	return out
}

// event has the harness tell something, which may be refused.
func (s *soup) event(kind, format string, args ...any) bool {
	return s.send(http.MethodPost, "/__control/events", "", fmt.Sprintf(`{"actor":"twin","type":%q,"payload":{"organization":"acme",%s}}`, kind, fmt.Sprintf(format, args...))).status == http.StatusOK
}

// often is one of the first, and now and then the other.
func often(s *soup, from []string, other string) string {
	if len(from) == 0 || s.r.IntN(12) == 0 {
		return other
	}
	return pick(s, from...)
}

func (s *soup) pipeline() string {
	return acmeURL + "/pipelines/" + often(s, s.ids("/pipelines", "slug")[1:], "nothing")
}
func (s *soup) build() string { return often(s, s.builds, acmeURL+"/pipelines/ci/builds/99") }
func (s *soup) job() string   { return "/jobs/" + often(s, s.jobs, "nothing") }

func (s *soup) step() {
	s.t.Helper()
	switch n := s.r.IntN(22); {
	case n < 8:
		s.stepPipelines(n)
	case n < 16:
		s.stepBuilds(n)
	case n < 21:
		s.stepOthers(n)
	default:
		s.send(http.MethodPost, "/__control/clock", "", fmt.Sprintf(`{"advance":%q}`, pick(s, "1s", "1m", "6m", "1h", "24h", "744h")))
	}
}

func (s *soup) stepPipelines(n int) {
	s.t.Helper()
	configuration := strconv.Quote(pick(s, "steps: [{command: a}, wait, {command: b, soft_fail: true}]", "steps: [{command: a, retry: {manual: {allowed: false}}}, {command: b}]", "steps: [{block: Go, fields: [{text: V, key: v}]}, {command: b}]", "steps: [", "", "steps: [{command: a, if: b}]"))
	switch n {
	case 0:
		s.write(http.MethodPost, acmeURL, "/pipelines", fmt.Sprintf(`{"name":%q,"cluster_id":%q,"repository":%q,"configuration":%s%s}`, pick(s, "", "First", fmt.Sprint("P", s.r.IntN(40)), fmt.Sprint("P", s.r.IntN(40))),
			pick(s, s.linuxID, s.linuxID, "nothing"), pick(s, repo, repo, repo, "nowhere"), configuration, pick(s, "", "", `,"visibility":"public"`, `,"clone_mirror_url":"x"`)))
	case 1:
		s.write(http.MethodPatch, s.pipeline(), "", pick(s, `{}`, `{"name":"A"}`, `{"slug":"b"}`, `{"cluster_id":"x"}`, `{"cluster_id":null}`, `{"skip_queued_branch_builds":true}`, `{"skip_queued_branch_builds":false}`,
			`{"allow_rebuilds":false}`, `{"allow_rebuilds":true}`, `{"branch_configuration":"rel"}`, `{"branch_configuration":null}`, fmt.Sprintf(`{"configuration":%s}`, configuration)))
	case 2:
		s.write(http.MethodPost, s.pipeline(), pick(s, "/archive", "/unarchive", "/unarchive"), "")
	case 3:
		if s.r.IntN(12) == 0 {
			s.write(http.MethodDelete, s.pipeline(), "", "")
		}
	default:
		s.asks()
	}
}

// asks asks for a build, and has some of its jobs run.
func (s *soup) asks() {
	s.t.Helper()
	made := s.write(http.MethodPost, s.pipeline(), "/builds", fmt.Sprintf(`{"commit":"HEAD","branch":%q%s}`, pick(s, "main", "main", "main", "rel", ""), pick(s, "", "", "", "", "", `,"message":"[skip ci]"`, `,"env":{"A":null}`, `,"author":{"email":"x"}`)))
	if made.status == http.StatusCreated {
		b := made.object(s.t)
		s.builds = append(s.builds, strings.TrimPrefix(fmt.Sprint(b["url"]), s.url))
		for i, j := range jobsOf(s.t, b) {
			s.jobs = append(s.jobs, fmt.Sprint(j["id"]))
			slug := b["pipeline"].(map[string]any)["slug"] //nolint:forcetypeassert // a build has one
			ref := fmt.Sprintf(`"pipeline":%q,"build":%v,"job":%d`, slug, b["number"], i)
			if s.r.IntN(2) == 0 && s.event("job_accepted", "%s", ref) && s.r.IntN(4) > 0 && s.event("job_started", "%s", ref) && s.r.IntN(2) == 0 {
				s.event("artifact_uploaded", `%s,"path":"a","mime_type":"text/plain","content":"a"`, ref)
				s.event("job_finished", `%s,"exit_status":%d`, ref, s.r.IntN(2))
			}
		}
		s.jobs, s.builds = s.jobs[max(0, len(s.jobs)-12):], s.builds[max(0, len(s.builds)-6):]
	}
}

func (s *soup) stepBuilds(n int) {
	s.t.Helper()
	switch n {
	case 8:
		s.write(http.MethodPut, s.build(), pick(s, "/cancel", "/rebuild"), "")
	case 9:
		s.write(http.MethodPut, s.build(), "/retry_failed_jobs", pick(s, `{}`, `{"states":"failed"}`, `{"states":"x"}`))
	case 10, 11, 12:
		s.write(http.MethodPut, acmeURL+s.job(), pick(s, "/retry", "/cancel"), "")
	case 13, 14:
		s.write(http.MethodPut, acmeURL+s.job(), "/unblock", pick(s, `{}`, `{"fields":{"v":"1"}}`, `{"fields":{"v":""}}`, `{"fields":{"w":"1"}}`, `{"unblocker":"x"}`, `[]`))
	case 15:
		at := s.job() + "/artifacts"
		if got := s.send(http.MethodGet, acmeURL+at, "Bearer "+all, ""); got.status == http.StatusOK {
			s.write(http.MethodDelete, acmeURL+at+"/"+pick(s, s.ids(at, "id")...), "", "")
		}
	}
}

func (s *soup) stepOthers(n int) {
	s.t.Helper()
	switch n {
	case 16:
		s.write(http.MethodPost, s.linux, "/queues", fmt.Sprintf(`{"key":%q}`, pick(s, "a", "b", "c", "", "a b")))
	case 17:
		s.write(http.MethodPost, s.small, pick(s, "/pause_dispatch", "/resume_dispatch"), "")
	case 18:
		s.event("agent_connected", `"name":%q,"cluster":"Linux"`, pick(s, "a", "b"))
		if s.r.IntN(4) == 0 {
			s.event("agent_disconnected", `"agent":%q`, pick(s, "a", "b"))
		}
		at := acmeURL + "/agents/" + pick(s, s.ids("/agents", "id")...)
		for range 3 {
			s.write(http.MethodPut, at, pick(s, "/pause", "/pause", "/resume", "/resume", "/stop"), pick(s, `{}`, `{}`, `{"timeout_in_minutes":0}`))
		}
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
	}
}

// TestRandomWritesAreAnswered: whatever state a thing is in, a write of it is taken or
// refused in words that somebody chose, and never a 500: every reason that the domains
// refuse a write for has its answer. Each kind of write is tried both ways.
func TestRandomWritesAreAnswered(t *testing.T) {
	t.Parallel()
	s := &soup{pipedFixture: piped(t), r: rng.New(335), answered: map[string]map[int]int{}}
	for _, steps := range []string{"steps: [{command: a}, {command: b}]", "steps: [{block: Go, fields: [{text: V, key: v}]}, {command: b}]"} {
		s.write(http.MethodPost, acmeURL, "/pipelines", fmt.Sprintf(`{"name":"P%d","cluster_id":%q,"repository":%q,"configuration":%s}`, len(steps), s.linuxID, repo, strconv.Quote(steps)))
	}
	for range 2000 {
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
				refused = append(refused, strconv.Itoa(status))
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
