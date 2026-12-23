package server

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/appkey"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const deliveriesAPI = "/app/hook/deliveries"

// deliveryItem is a delivery as an App's own code reads it from the list, or
// whole, with the last three.
type deliveryItem struct {
	ID             int64     `json:"id"`
	GUID           string    `json:"guid"`
	DeliveredAt    time.Time `json:"delivered_at"`
	Redelivery     bool      `json:"redelivery"`
	Duration       float64   `json:"duration"`
	Status         string    `json:"status"`
	StatusCode     int       `json:"status_code"`
	Event          string    `json:"event"`
	Action         *string   `json:"action"`
	InstallationID *int64    `json:"installation_id"`
	RepositoryID   *int64    `json:"repository_id"`
	ThrottledAt    *string   `json:"throttled_at"`
	URL            string    `json:"url"`
	Request        struct {
		Headers map[string]string `json:"headers"`
		Payload json.RawMessage   `json:"payload"`
	} `json:"request"`
	Response struct {
		Headers map[string]string `json:"headers"`
		Payload *string           `json:"payload"`
	} `json:"response"`
}

func getDelivery(t *testing.T, f *fixture, jwt string, id int64) deliveryItem {
	t.Helper()
	var out deliveryItem
	readerDecode(t, f.do(http.MethodGet, fmt.Sprintf("%s/%d", deliveriesAPI, id), jwt, ""), http.StatusOK, &out)
	return out
}

func redeliver(f *fixture, jwt string, id int64) reply {
	return f.do(http.MethodPost, fmt.Sprintf("%s/%d/attempts", deliveriesAPI, id), jwt, "")
}

// newDownApp is an App that isn't running, so that connections to its URL are
// refused, until up starts it there. Its port is one of ::1's, if there is one,
// where the other tests' servers don't look for theirs meanwhile.
func newDownApp(t *testing.T) (app *hookApp, url string, up func()) {
	t.Helper()
	listen := func(at string) (net.Listener, error) { return new(net.ListenConfig).Listen(t.Context(), "tcp", at) }
	l, err := listen("[::1]:0")
	if err != nil {
		l, err = listen("127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	at := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	app = &hookApp{t: t}
	return app, "http://" + at, func() {
		t.Helper()
		l, err := listen(at)
		if err != nil {
			t.Fatal(err)
		}
		app.srv = httptest.NewUnstartedServer(app)
		if err := app.srv.Listener.Close(); err != nil {
			t.Fatal(err)
		}
		app.srv.Listener = l
		app.srv.Start()
		t.Cleanup(app.srv.Close)
	}
}

// redeliverFailed is GitHub's example script, in Go: list the deliveries since a
// time, a page at a time, newest first; group them by GUID; and ask again for
// the newest of each event that has none with the status OK.
func redeliverFailed(t *testing.T, f *fixture, jwt string, since time.Time) (asked, pages int) {
	t.Helper()
	byGUID := map[string][]deliveryItem{}
	for url := deliveriesAPI + "?per_page=2"; url != ""; pages++ {
		r := f.do(http.MethodGet, url, jwt, "")
		var page []deliveryItem
		readerDecode(t, r, http.StatusOK, &page)
		if len(page) == 0 {
			t.Fatalf("an empty page: %s", url) // the script reads each page's last
		}
		for _, d := range page {
			if !d.DeliveredAt.Before(since) {
				byGUID[d.GUID] = append(byGUID[d.GUID], d)
			}
		}
		url = ""
		if !page[len(page)-1].DeliveredAt.Before(since) {
			next := linkRel(r.header.Get("Link"), "next")
			url = strings.TrimPrefix(next, f.srv.URL)
			if next != "" && url == next {
				t.Fatalf("a link out of the twin: %s", next)
			}
		}
	}
	for _, ds := range byGUID {
		if slices.ContainsFunc(ds, func(d deliveryItem) bool { return d.Status == "OK" }) {
			continue
		}
		if r := redeliver(f, jwt, ds[0].ID); r.status != http.StatusAccepted || strings.TrimSpace(r.body) != "{}" {
			t.Fatalf("redeliver %d: %d %s", ds[0].ID, r.status, r.body)
		}
		asked++
	}
	return asked, pages
}

// linkRel is the URL a Link header gives the rel, "" for none.
func linkRel(link, rel string) string {
	for part := range strings.SplitSeq(link, ", ") {
		if url, ok := strings.CutSuffix(part, `>; rel="`+rel+`"`); ok {
			return strings.TrimPrefix(url, "<")
		}
	}
	return ""
}

// TestAppRedeliversWhatItMissed is an App that was down for three deliveries. It
// comes back, runs GitHub's example script and gets them, but answers one of
// them 500; the script's next run asks for that one again, a redelivery of a
// redelivery, and the one after for nothing. The saved log then shows the same
// and calls nobody. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/using-webhooks/automatically-redelivering-failed-deliveries-for-a-github-app-webhook
// https://docs.github.com/en/rest/apps/webhooks#list-deliveries-for-an-app-webhook
func TestAppRedeliversWhatItMissed(t *testing.T) {
	t.Parallel()
	app, url, up := newDownApp(t)
	f, apps := newAppReviewer(t, url+"/webhook")
	jwt := apps.JWT(world.Reviewer)
	start := f.twin.Status()
	readerDecode(t, f.do(http.MethodPost, ledgerAPI+"/issues/1/comments", world.Token(world.Alice), `{"body":"<b>Ready</b> & waiting"}`), http.StatusCreated, &struct{}{})
	reinstall(t, f)
	if out := deliver(t, f, ""); len(out.Delivered) != 3 || !out.Settled || *out.Delivered[0].Attempt.Status != "failed to connect to network" {
		t.Fatalf("while it is down: %+v", out)
	}
	missed := owedAfter(t, f, start.Seq)

	up()
	failed := false
	app.on(func(w http.ResponseWriter, _ *http.Request, name string, _ hookPayload) {
		if name == "issue_comment created" && !failed {
			failed = true
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Add("X-Worker", "1")
		w.Header().Add("X-Worker", "2")
	})
	since := start.Clock.Now
	for run, want := range []struct {
		asked, pages int
		got          []string
	}{
		{3, 2, []string{"installation created", "installation deleted", "issue_comment created"}},
		{1, 3, []string{"issue_comment created"}},
		{0, 4, nil},
	} {
		if asked, pages := redeliverFailed(t, f, jwt, since); asked != want.asked || pages != want.pages {
			t.Errorf("run %d asked for %d in %d pages, want %d in %d", run+1, asked, pages, want.asked, want.pages)
		}
		if out := deliver(t, f, ""); len(out.Delivered) != want.asked || !out.Settled {
			t.Errorf("run %d: %+v", run+1, out)
		}
		got := app.received()
		slices.Sort(got) // the script goes through a map
		if !slices.Equal(got, want.got) {
			t.Errorf("run %d: the App got %q, want %q", run+1, got, want.got)
		}
	}

	list := checkSentAgain(t, f, jwt, missed)
	checkSilentReplay(t, f, app)
	checkSameList(t, f, jwt, list)
}

// checkSentAgain is the App's whole list: the three missed, and above them the
// four sent again. It compares each missed with the one of its GUID that
// succeeded.
func checkSentAgain(t *testing.T, f *fixture, jwt string, missed []deliveryJSON) (list []deliveryItem) {
	t.Helper()
	readerDecode(t, f.do(http.MethodGet, deliveriesAPI, jwt, ""), http.StatusOK, &list)
	succeeded := map[string]int64{}
	for i, d := range list {
		if i > 0 && d.DeliveredAt.After(list[i-1].DeliveredAt) {
			t.Errorf("not newest first: %+v", list)
		}
		if d.Status == "OK" {
			succeeded[d.GUID] = d.ID
		}
		if d.Redelivery != (i < 4) || d.InstallationID == nil {
			t.Errorf("number %d: %+v", i, d)
		}
	}
	if len(list) != 7 {
		t.Fatalf("%d deliveries, want 7: %+v", len(list), list)
	}
	for _, m := range missed {
		was, is := getDelivery(t, f, jwt, m.ID), getDelivery(t, f, jwt, succeeded[m.GUID])
		if !reflect.DeepEqual(was.Request, is.Request) || string(was.Request.Payload) == "" || was.GUID != m.GUID || was.URL != m.Hook.URL || was.URL != is.URL {
			t.Errorf("missed %+v\nsent again %+v", was, is)
		}
		if got := was.Request.Headers["X-Hub-Signature-256"]; got == "" || got != m.Headers["X-Hub-Signature-256"] {
			t.Errorf("signed %q", got)
		}
		if was.StatusCode != http.StatusBadGateway || was.Redelivery || was.Response.Headers != nil || was.Response.Payload != nil {
			t.Errorf("missed: %+v", was)
		}
		if is.StatusCode != http.StatusOK || !is.Redelivery || is.Response.Headers["X-Worker"] != "1, 2" || is.Response.Payload == nil || *is.Response.Payload != "" {
			t.Errorf("sent again: %+v", is)
		}
	}
	comment := getDelivery(t, f, jwt, missed[0].ID)
	if comment.Event != "issue_comment" || *comment.Action != "created" || comment.RepositoryID == nil || comment.ThrottledAt != nil || !sameJSON(t, comment.Request.Payload, missed[0].Body) {
		t.Errorf("the comment's: %+v", comment)
	}
	return list
}

// checkSameList replays the log and compares the list, and each delivery in it.
func checkSameList(t *testing.T, f *fixture, jwt string, list []deliveryItem) {
	t.Helper()
	again := serveEventsAs(t, f.srv.URL, []byte(f.do(http.MethodGet, "/_twin/events", "", "").body), f.twin.ReadClock().Now)
	paths := append(make([]string, 0, 3+len(list)), deliveriesAPI, deliveriesAPI+"?status=success", deliveriesAPI+"?status=failure&per_page=1")
	for _, d := range list {
		paths = append(paths, fmt.Sprintf("%s/%d", deliveriesAPI, d.ID))
	}
	for _, path := range paths {
		for _, version := range []string{restDefault, restNext} {
			was, is := restComments(version).send(t, f, jwt, http.MethodGet, path, ""), restComments(version).send(t, again, jwt, http.MethodGet, path, "")
			if was.status != http.StatusOK || is.status != was.status || is.body != was.body {
				t.Errorf("%s, GET %s after a replay: %d %s\nwas %d %s", version, path, is.status, is.body, was.status, was.body)
			}
		}
	}
}

func sameJSON(t *testing.T, a json.RawMessage, b string) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
}

// TestPastDeliveryRedelivered: a run stopped before it sent a delivery goes on
// from its saved log on a wall clock, where nothing owes the delivery again and
// a redelivery is the way to send it.
func TestPastDeliveryRedelivered(t *testing.T) {
	t.Parallel()
	app := newHookApp(t)
	stopped, _ := newAppReviewer(t, app.srv.URL)
	start := stopped.twin.Status().Seq
	reinstall(t, stopped)
	saved := stopped.do(http.MethodGet, "/_twin/events", "", "").body
	f := newWallTwinFrom(t, []byte(saved), stopped.twin.ReadClock().Now)
	jwt := issuerOn(t, f.fixture).JWT(world.Reviewer)
	past := owedAfter(t, f.fixture, start)
	if got := names(past); len(past) != 2 || past[1].State != "past" {
		t.Fatalf("loaded: %q", got)
	}
	if r := redeliver(f.fixture, jwt, past[1].ID); r.status != http.StatusAccepted {
		t.Fatalf("%d %s", r.status, r.body)
	}
	waitFor(t, f.fixture, settled, http.StatusOK)
	if got := app.received(); !slices.Equal(got, []string{"installation created"}) {
		t.Errorf("the App got %q", got)
	}
	var list []deliveryItem
	readerDecode(t, f.do(http.MethodGet, deliveriesAPI, jwt, ""), http.StatusOK, &list)
	if len(list) != 1 || list[0].GUID != past[1].GUID || !list[0].Redelivery || list[0].Status != "OK" {
		t.Errorf("listed: %+v", list)
	}
	if all := owedAfter(t, f.fixture, start); all[2].RedeliveryOf != past[1].ID || all[1].State != "past" {
		t.Errorf("the control plane: %q, the redelivery of %d", names(all), all[2].RedeliveryOf)
	}
	checkSilentReplay(t, f.fixture, app)
}

// attemptedLog is a log of five deliveries, each attempted with another outcome,
// and one that wasn't.
func attemptedLog(t *testing.T) (f *fixture, jwt string, ids []int64) {
	t.Helper()
	was, _ := newAppReviewer(t, "http://127.0.0.1:1/hook")
	start := was.twin.Status().Seq
	for range 3 {
		reinstall(t, was)
	}
	var log strings.Builder
	log.WriteString(was.do(http.MethodGet, "/_twin/events", "", "").body)
	now := was.twin.ReadClock().Now
	for i, outcome := range []string{
		`"status":"OK","status_code":200,"duration":0,"response":{"headers":[{"name":"A","value":"1"}],"body":"done"}`,
		`"status_code":302,"duration":0,"response":{}`,
		`"status":"timed out","duration":10`,
		`"duration":0`,
		`"status":"invalid HTTP response","status_code":500,"duration":1,"response":{"body_base64":"/w=="}`,
	} {
		fmt.Fprintf(&log, `{"at":%q,"actor":"twin","type":"webhook_delivery_attempted","payload":{"delivery":%d,%s}}`+"\n",
			now.Format(time.RFC3339), owedAfter(t, was, start)[i].ID, outcome)
	}
	f = serveEventsAs(t, was.srv.URL, []byte(log.String()), now)
	for _, d := range owedAfter(t, f, start) {
		ids = append(ids, d.ID)
	}
	return f, issuerOn(t, f).JWT(world.Reviewer), ids
}

// TestDeliveriesRefusedByName: a page or a delivery that would need what no
// document gives is refused, naming the question, and what doesn't need it is
// served.
func TestDeliveriesRefusedByName(t *testing.T) {
	t.Parallel()
	f, jwt, ids := attemptedLog(t)
	at := func(query string, i int) string {
		return fmt.Sprintf("%s?%scursor=%d", deliveriesAPI, query, ids[i])
	}
	one := func(i int) string { return fmt.Sprintf("%s/%d", deliveriesAPI, ids[i]) }
	for _, c := range []struct {
		path   string
		status int
		want   string // a part of the body
	}{
		{deliveriesAPI, 501, "(W20)"},
		{at("", 2), 501, "(W3)"},
		{at("per_page=1&", 1), 501, "(W4)"},
		{at("per_page=1&", 0), 200, `"status_code":200`},
		{deliveriesAPI + "?per_page=1", 200, `"status_code":500`},
		{deliveriesAPI + "?status=failure", 501, "(W20)"},
		{deliveriesAPI + "?status=failure&per_page=1", 200, `"status_code":500`},
		{deliveriesAPI + "?status=success", 501, "(W4)"},
		{at("status=success&", 0), 200, `"status_code":200`},
		{at("status=failure&", 1), 200, `[]`},
		{deliveriesAPI + "?status=pending", 501, "W38"},
		{deliveriesAPI + "?cursor=first", 501, "W38"},
		{at("", 5), 501, "W38"},
		{one(0), 200, `"payload":"done"`},
		{one(1), 501, "(W4)"},
		{one(2), 501, "(W3)"},
		{one(3), 501, "(W20)"},
		{one(4), 501, "W40"},
		{one(5), 501, "is past: open question W39"},
		{deliveriesAPI + "/7", 404, "Not Found"},
		{deliveriesAPI + "/none", 404, "Not Found"},
	} {
		if r := f.do(http.MethodGet, c.path, jwt, ""); r.status != c.status || !strings.Contains(r.body, c.want) {
			t.Errorf("GET %s: %d %s, want %d with %q", c.path, r.status, r.body, c.status, c.want)
		}
	}
	link := f.do(http.MethodGet, fmt.Sprintf("%s?cursor=%d&per_page=1&status=failure", deliveriesAPI, ids[4]), jwt, "").header.Get("Link")
	if want := fmt.Sprintf(`<%s%s?cursor=%d&per_page=1&status=failure>; rel="next"`, f.srv.URL, deliveriesAPI, ids[3]); link != want {
		t.Errorf("Link %s, want %s", link, want)
	}
	link = f.do(http.MethodGet, at("per_page=1&", 0), jwt, "").header.Get("Link")
	if want := fmt.Sprintf(`<%s%s>; rel="prev"`, f.srv.URL, at("per_page=1&", 1)); link != want {
		t.Errorf("Link %s, want %s", link, want)
	}
	// None of that keeps one from being sent again.
	for i := range ids {
		if r := redeliver(f, jwt, ids[i]); r.status != http.StatusAccepted {
			t.Errorf("redeliver number %d: %d %s", i, r.status, r.body)
		}
	}
}

// TestDeliveriesAreTheAppsOwn: who can't see an App's deliveries or ask for one.
func TestDeliveriesAreTheAppsOwn(t *testing.T) {
	t.Parallel()
	f, _, ids := attemptedLog(t)
	apps := issuerOn(t, f)
	path := fmt.Sprintf("%s/%d", deliveriesAPI, ids[0])
	const undecoded = "A JSON web token could not be decoded"
	wantAll := func(who, bearer string, list, get, post int, words string) {
		t.Helper()
		log := f.do(http.MethodGet, "/_twin/events", "", "").body
		for _, c := range []struct {
			method, path string
			status       int
		}{{http.MethodGet, deliveriesAPI, list}, {http.MethodGet, path, get}, {http.MethodPost, path + "/attempts", post}} {
			if r := f.do(c.method, c.path, bearer, ""); r.status != c.status || r.status != http.StatusOK && !strings.Contains(r.body, words) || r.status == http.StatusOK && strings.TrimSpace(r.body) != "[]" {
				t.Errorf("%s: %s %s: %d %s, want %d", who, c.method, c.path, r.status, r.body, c.status)
			}
		}
		if now := f.do(http.MethodGet, "/_twin/events", "", "").body; now != log {
			t.Errorf("%s: a refusal changed the log", who)
		}
	}
	token := apps.Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	wantAll("an installation token", token, 401, 401, 401, undecoded)
	wantAll("the App's owner", world.Token(world.Owner), 401, 401, 401, undecoded)
	wantAll("nobody", "", 401, 401, 401, "Requires authentication")
	tell(t, f, fmt.Sprintf(`{"actor":"owen","type":"app_registered","payload":{"slug":"courier","name":"Courier","owner":"acme","client_id":%q,"public_key":%q,"webhook":{"url":%q,"content_type":"json"}}}`,
		world.WriterClientID(courier), appkey.PublicPEM(appkey.For(courier)), courierURL))
	wantAll("another App", apps.JWT(courier), 200, 404, 404, "Not Found")
	wantAll("an App with no webhook", apps.JWT(world.Critic), 501, 501, 501, "the webhook deliveries of an App with no webhook")
}

// refusedRedelivery expects a redelivery to be refused with the words, leaving
// the log as it was: over the API, and through the control plane as the App.
func refusedRedelivery(t *testing.T, f *fixture, jwt, when string, id int64, words string) {
	t.Helper()
	log := f.do(http.MethodGet, "/_twin/events", "", "").body
	if r := redeliver(f, jwt, id); r.status != http.StatusNotImplemented || !strings.Contains(r.body, words) {
		t.Errorf("%s: %d %s, want a 501 with %q", when, r.status, r.body, words)
	}
	refusedLines(t, f, when, fmt.Sprintf(redeliveryLine, "reviewer[bot]", id), words)
	if now := f.do(http.MethodGet, "/_twin/events", "", "").body; now != log {
		t.Errorf("%s: a refusal changed the log", when)
	}
}

// TestRedeliveryRefusals: what the twin refuses to send again.
func TestRedeliveryRefusals(t *testing.T) {
	t.Parallel()
	f, jwt, ids := attemptedLog(t)
	first := ids[0]
	configure := func(member string) {
		t.Helper()
		tell(t, f, `{"actor":"reviewer[bot]","type":"app_webhook_configured","payload":{"app":"reviewer",`+member+`}}`)
	}
	configure(`"secret":"another"`)
	refusedRedelivery(t, f, jwt, "with another secret", first, "W10")
	configure(`"secret":"` + world.ReviewerHookSecret + `","url":"http://127.0.0.1:2/hook"`)
	refusedRedelivery(t, f, jwt, "with another URL", first, "W10")
	configure(`"url":"http://127.0.0.1:1/hook"`)
	tell(t, f, `{"actor":"owen","type":"app_webhook_changed","payload":{"app":"reviewer","active":false}}`)
	refusedRedelivery(t, f, jwt, "inactive", first, "W10")
	tell(t, f, `{"actor":"owen","type":"app_webhook_changed","payload":{"app":"reviewer","active":true}}`)
	all := owedAfter(t, f, 0)
	refusedRedelivery(t, f, jwt, "a ping withheld", all[len(all)-1].ID, "W9")

	// As it was, it can be sent, and the new one not until it has been.
	tell(t, f, fmt.Sprintf(redeliveryLine, "reviewer[bot]", first))
	all = owedAfter(t, f, 0)
	refusedRedelivery(t, f, jwt, "not sent yet", all[len(all)-1].ID, "W39")
	for name, line := range map[string]string{
		"by a user":              fmt.Sprintf(redeliveryLine, world.Alice, first),
		"by another App":         fmt.Sprintf(redeliveryLine, "critic[bot]", first),
		"of none there is":       fmt.Sprintf(redeliveryLine, "reviewer[bot]", first+1),
		"later":                  strings.Replace(fmt.Sprintf(redeliveryLine, "reviewer[bot]", first), "{", `{"at":"2026-12-02T00:00:00Z",`, 1),
		"after a change, in one": `{"actor":"reviewer[bot]","type":"app_webhook_configured","payload":{"app":"reviewer","secret":"x"}}` + "\n" + fmt.Sprintf(redeliveryLine, "reviewer[bot]", first),
	} {
		refusedLines(t, f, name, line, "")
	}
}

// TestThreeDaysOfDeliveries: a delivery is listed, shown and sent again until 3
// days after it was attempted, by the simulated clock, and not a second more.
func TestThreeDaysOfDeliveries(t *testing.T) {
	t.Parallel()
	f, jwt, ids := attemptedLog(t)
	apps, first := issuerOn(t, f), ids[0]
	path := fmt.Sprintf("%s/%d", deliveriesAPI, first)
	all := owedAfter(t, f, 0)
	attempted := all[slices.IndexFunc(all, func(d deliveryJSON) bool { return d.ID == first })].Attempt.At
	moment, err := time.Parse(time.RFC3339, attempted)
	if err != nil {
		t.Fatal(err)
	}
	move := func(to time.Time) string {
		t.Helper()
		readerDecode(t, f.do(http.MethodPost, "/_twin/clock", "", fmt.Sprintf(`{"set":%q}`, to.Format(time.RFC3339))), http.StatusOK, &struct{}{})
		jwt = apps.JWT(world.Reviewer)
		return f.do(http.MethodGet, fmt.Sprintf("%s?cursor=%d", deliveriesAPI, first), jwt, "").body
	}
	if got := move(moment.Add(72 * time.Hour)); !strings.Contains(got, strconv.FormatInt(first, 10)) || getDelivery(t, f, jwt, first).ID != first {
		t.Errorf("3 days old: %s", got)
	}
	if got := strings.TrimSpace(move(moment.Add(72*time.Hour + time.Second))); got != "[]" {
		t.Errorf("over 3 days old: %s", got)
	}
	if r := f.do(http.MethodGet, path, jwt, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "W39") {
		t.Errorf("over 3 days old: %d %s", r.status, r.body)
	}
	refusedRedelivery(t, f, jwt, "over 3 days old", first, "W10")
}

// redeliveryLine is a redelivery asked for through the control plane.
const redeliveryLine = `{"actor":%q,"type":"webhook_redelivery_requested","payload":{"delivery":%d}}`

// refusedLines expects the control plane to refuse the lines, saying the words.
func refusedLines(t *testing.T, f *fixture, when, lines, words string) {
	t.Helper()
	log := f.do(http.MethodGet, "/_twin/events", "", "").body
	if r := f.do(http.MethodPost, "/_twin/events", "", lines); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, words) || strings.Contains(r.body, "%!") {
		t.Errorf("told %s: %d %s, want a 422 with %q", when, r.status, r.body, words)
	}
	if now := f.do(http.MethodGet, "/_twin/events", "", "").body; now != log {
		t.Errorf("told %s: a refusal changed the log", when)
	}
}

// TestFormDelivery: a delivery sent as a form is shown with the JSON in it.
func TestFormDelivery(t *testing.T) {
	t.Parallel()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	defer app.Close()
	f, apps := newAppReviewer(t, app.URL)
	tell(t, f, `{"actor":"reviewer[bot]","type":"app_webhook_configured","payload":{"app":"reviewer","content_type":"form"}}`)
	start := f.twin.Status().Seq
	reinstall(t, f)
	deliver(t, f, "")
	d := getDelivery(t, f, apps.JWT(world.Reviewer), owedAfter(t, f, start)[0].ID)
	var payload hookPayload
	if err := json.Unmarshal(d.Request.Payload, &payload); err != nil || payload.Action != "deleted" || d.Request.Headers["Content-Type"] != "application/x-www-form-urlencoded" {
		t.Errorf("%+v, %v", d, err)
	}
}
