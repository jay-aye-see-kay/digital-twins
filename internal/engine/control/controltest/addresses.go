package controltest

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// Addresses is the rule that no address a program follows leads out of a twin: each one in
// what a twin answers and sends is the twin's own, but for those that Out has.
type Addresses struct {
	// Twin has the twin's origins, and Start the addresses that the walk begins at, each of
	// which has to answer. From there it goes on to the addresses in the answers.
	Twin, Start []string
	// Ask gets an address of the twin's. What it answers is for the twin's own test to
	// judge: some of a service's addresses answer a 404 there too.
	Ask func(t *testing.T, address string) (status int, body []byte)
	// Out are the members whose addresses lead out, a url or an href by what it is in too, each with what they begin with: those
	// that a person opens, and those that the twin's docs say how to point back. One that no
	// answer has fails the test, so that the list doesn't outlive its reasons.
	Out map[string][]string
}

// followed is how many addresses of a member are gone on to.
const followed = 12

// Test walks.
func (a Addresses) Test(t *testing.T) {
	t.Helper()
	w := walk{Addresses: a, t: t, next: slices.Clone(a.Start), found: map[string][]string{}, out: map[string]bool{}}
	asked := map[string]bool{}
	for len(w.next) > 0 {
		at := w.next[0]
		w.next = w.next[1:]
		if asked[at] {
			continue
		}
		asked[at] = true
		status, raw := a.Ask(t, at)
		if slices.Contains(a.Start, at) && status != http.StatusOK {
			t.Errorf("%s: %d %.200s", at, status, raw)
		}
		var body any
		if json.Unmarshal(raw, &body) == nil { // and not a log, say
			w.read(at, body)
		}
	}
	for member := range a.Out {
		if !w.out[member] {
			t.Errorf("no %s leads out of the twin", member)
		}
	}
	t.Logf("%d answers, with the twin's addresses in %d members", len(asked), len(w.found))
}

// walk is how far a test has come: where it goes next, the twin's addresses it found, by
// their members, and the members whose addresses led out.
type walk struct {
	Addresses

	t     *testing.T
	next  []string
	found map[string][]string
	out   map[string]bool
}

// read judges the addresses in an answer, and goes on to the twin's.
func (w *walk) read(at string, body any) {
	w.t.Helper()
	here := map[string][]string{}
	addressesIn(body, "", here)
	for _, member := range slices.Sorted(maps.Keys(here)) {
		for _, address := range here[member] {
			switch {
			case !w.own(address):
				if !slices.ContainsFunc(w.Out[member], func(prefix string) bool { return strings.HasPrefix(address, prefix) }) {
					w.t.Errorf("%s has %s in %s, which leads out of the twin", at, address, member)
				}
				w.out[member] = true
			case !slices.Contains(w.found[member], address):
				w.found[member] = append(w.found[member], address)
				if len(w.found[member]) <= followed && !strings.Contains(address, "{") {
					w.next = append(w.next, address)
				}
			}
		}
	}
}

func (a Addresses) own(address string) bool {
	return slices.ContainsFunc(a.Twin, func(origin string) bool { return address == origin || strings.HasPrefix(address, origin+"/") })
}

// addressesIn are all that a JSON value has, by the members they are in: a link, and git's
// address of a repository over SSH.
func addressesIn(v any, member string, found map[string][]string) {
	switch v := v.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			at := key
			if key == "url" || key == "href" { // which says nothing by itself
				at = member + "." + key
			}
			addressesIn(v[key], at, found)
		}
	case []any:
		for _, x := range v {
			addressesIn(x, member, found)
		}
	case string:
		var body map[string]any
		if strings.HasPrefix(v, "{") && json.Unmarshal([]byte(v), &body) == nil { // a webhook's, as /__control/webhooks has it
			addressesIn(body, "", found)
		} else if scheme, _, ok := strings.Cut(v, "://"); (ok && !strings.ContainsAny(scheme, " \n")) || strings.HasPrefix(v, "git@") {
			found[member] = append(found[member], v)
		}
	}
}

// Get asks with a token, or none, and follows no redirect.
func Get(authorization string) func(*testing.T, string) (int, []byte) {
	return func(t *testing.T, address string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close() //nolint:errcheck // a test's
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, body
	}
}
