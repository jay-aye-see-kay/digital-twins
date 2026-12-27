package server_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
)

const tagged = `{"ok":"dist-tags updated"}`

func tagsOf(name string) string { return "/-/package" + path(name) + "/dist-tags" }

// line is @acme/web with a release line behind the latest, and bob's token for all of it.
func line() *story.World {
	w := base()
	for _, v := range []string{"1.0.0", "1.1.0", "2.0.0-rc.1", "2.0.0"} {
		w.Publish("bob", pack("@acme/web", v), story.Public)
	}
	return w
}

// one is the only event that something made.
func (f *fixture) one(what string, do func()) eventlog.Event {
	f.t.Helper()
	before := f.twin.Status().Seq
	do()
	events := f.twin.EventsAfter(before)
	if len(events) != 1 {
		f.t.Fatalf("%s made %d events: %+v", what, len(events), events)
	}
	return events[0]
}

// none has something make no event.
func (f *fixture) none(what string, do func()) {
	f.t.Helper()
	before := f.twin.Status().Seq
	do()
	if events := f.twin.EventsAfter(before); len(events) > 0 {
		f.t.Errorf("%s made events: %+v", what, events)
	}
}

// TestConsumerMovesTagsAndDeprecates is what a CI job does after a release, by npm's own
// client: it moves dist-tags, and deprecates old versions and thinks better of it. Each is
// one event.
func TestConsumerMovesTagsAndDeprecates(t *testing.T) { //nolint:funlen // one job, step by step
	t.Parallel()
	f := serve(t, line(), manual(t))
	npm := npmtest.New(t, f.url, "bob-ci")
	does := func(want eventlog.Payload, says string, args ...string) {
		t.Helper()
		ev := f.one(fmt.Sprint(args), func() {
			if out := npm.Must("npm", append(args, "--loglevel=notice")...); !strings.Contains(out, says) {
				t.Errorf("npm %v: %s", args, out)
			}
		})
		if ev.Actor != "bob" || !reflect.DeepEqual(ev.Payload, want) {
			t.Errorf("npm %v: %+v, want %+v", args, ev, want)
		}
	}
	refused := func(words string, args ...string) {
		t.Helper()
		f.none(fmt.Sprint(args), func() {
			if out, err := npm.Run("npm", args...); err == nil || !strings.Contains(out, words) {
				t.Errorf("npm %v: %v, %s\nwant %s", args, err, out, words)
			}
		})
	}
	put, remove := "PUT "+f.url+tagsOf("@acme/web"), "DELETE "+f.url+tagsOf("@acme/web")

	does(pkgdomain.DistTagSet{Package: "@acme/web", Tag: "lts", Version: "1.0.0"}, "+lts: @acme/web@1.0.0", "dist-tag", "add", "@acme/web@1.0.0", "lts")
	does(pkgdomain.DistTagSet{Package: "@acme/web", Tag: "lts", Version: "1.1.0"}, "+lts: @acme/web@1.1.0", "dist-tag", "add", "@acme/web@1.1.0", "lts")
	does(pkgdomain.DistTagSet{Package: "@acme/web", Tag: "latest", Version: "1.1.0"}, "+latest", "dist-tag", "add", "@acme/web@1.1.0") // with no tag
	f.none("the same again", func() {
		if out := npm.Must("npm", "dist-tag", "add", "@acme/web@1.1.0", "lts", "--loglevel=warn"); !strings.Contains(out, "lts is already set to version 1.1.0") {
			t.Errorf("npm dist-tag add again: %s", out)
		}
	})
	if out := npm.Must("npm", "dist-tag", "ls", "@acme/web"); out != "latest: 1.1.0\nlts: 1.1.0\n" {
		t.Errorf("npm dist-tag ls: %s", out)
	}
	if out := npm.Must("npm", "view", "@acme/web", "version"); out != "1.1.0\n" {
		t.Errorf("npm view: %s", out)
	}
	refused(`400 Bad Request - `+remove+`/latest - must have a "latest" dist-tag`, "dist-tag", "rm", "@acme/web", "latest")
	refused("400 Bad Request - "+put+"/next - tag points to invalid version: next", "dist-tag", "add", "@acme/web@9.9.9", "next")
	refused("Tag name must not be a valid SemVer range: 1.x", "dist-tag", "add", "@acme/web@1.0.0", "1.x")
	refused("next is not a dist-tag on @acme/web", "dist-tag", "rm", "@acme/web", "next")
	does(pkgdomain.DistTagRemoved{Package: "@acme/web", Tag: "lts"}, "-lts: @acme/web@1.1.0", "dist-tag", "rm", "@acme/web", "lts")

	says := func(message string, versions ...string) pkgdomain.VersionsDeprecated {
		p := pkgdomain.VersionsDeprecated{Package: "@acme/web", Versions: map[string]string{}}
		for _, v := range versions {
			p.Versions[v] = message
		}
		return p
	}
	deprecated := func(want string) {
		t.Helper()
		out := map[string]json.RawMessage{}
		for v, m := range parse(t, string(parse(t, f.ask(http.MethodGet, "/@acme%2fweb", "Accept", shortForm).raw)["versions"])) {
			if d := parse(t, string(m))["deprecated"]; d != nil {
				out[v] = d
			}
		}
		if got, err := npmdoc.Encode(out); err != nil || string(got) != want {
			t.Errorf("deprecated: %s, want %s (%v)", got, want, err)
		}
	}
	does(says("1.x <&> é", "1.0.0", "1.1.0"), `deprecating @acme/web@1.1.0 with message "1.x <&> é"`, "deprecate", "@acme/web@1.x", "1.x <&> é")
	if out := npm.Must("npm", "view", "@acme/web@1.0.0", "deprecated"); out != "1.x <&> é\n" {
		t.Errorf("npm view: %s", out)
	}
	// One after another holds, as the packument it reads has the first.
	does(says("no", "2.0.0-rc.1"), "", "deprecate", "@acme/web@2.0.0-rc.1", "no")
	deprecated(`{"1.0.0":"1.x <&> é","1.1.0":"1.x <&> é","2.0.0-rc.1":"no"}`)
	refused("422 Unprocessable Entity - PUT "+f.url+"/@acme%2fweb - Unprocessable Entity", "deprecate", "@acme/web@2.0.0-rc.1", "no")
	refused("422 Unprocessable Entity", "deprecate", "@acme/web@2.0.0", "") // which isn't deprecated
	does(says("all of it", "1.0.0", "1.1.0", "2.0.0-rc.1", "2.0.0"), "", "deprecate", "@acme/web", "all of it")
	does(says("", "1.0.0", "1.1.0"), "undeprecating @acme/web@1.0.0", "deprecate", "@acme/web@<2.0.0-0", "")
	does(says("", "2.0.0-rc.1", "2.0.0"), "undeprecating", "undeprecate", "@acme/web@2")
	deprecated(`{}`)
	f.none("a range with nothing in it", func() { npm.Must("npm", "deprecate", "@acme/web@9", "x") })
}

// TestDistTagsOverHTTP is what npm's client keeps from the registry, or another would send.
func TestDistTagsOverHTTP(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	f := serve(t, line(), manual(t))
	const missing = `"Not Found"`
	noVersion := func(tag string) string { return says("tag points to invalid version: " + tag) }
	for _, c := range []struct {
		what, method, path, body string
		status                   int
		raw                      string
		events                   int64
		tags                     string // from then on, if it says
	}{
		{"a new one", "PUT", "/next", `"2.0.0-rc.1"`, 201, tagged, 1, `{"latest":"2.0.0","next":"2.0.0-rc.1"}`},
		{"moved", "PUT", "/next", ` "2.0.0" `, 201, tagged, 1, `{"latest":"2.0.0","next":"2.0.0"}`},
		{"where it is", "PUT", "/next", `"2.0.0"`, 201, tagged, 0, ""},
		{"latest, to a lower version", "PUT", "/latest", `"1.0.0"`, 201, tagged, 1, `{"latest":"1.0.0","next":"2.0.0"}`},
		{"escaped", "PUT", "/a%21b", `"1.0.0"`, 201, tagged, 1, `{"latest":"1.0.0","next":"2.0.0","a!b":"1.0.0"}`},
		{"a version that isn't there", "PUT", "/next", `"3.0.0"`, 400, noVersion("next"), 0, ""},
		{"latest on one", "PUT", "/latest", `"1.0"`, 400, noVersion("latest"), 0, ""},
		{"on another tag", "PUT", "/lts", `"latest"`, 400, noVersion("lts"), 0, ""},
		{"a range", "PUT", "/v1.4", `"1.0.0"`, 400, `\"v1.4\" can't be in an address, or could be a range of versions`, 0, ""},
		{"a version for a name", "PUT", "/1.0.0", `"1.0.0"`, 400, "a range of versions", 0, ""},
		{"a slash", "PUT", "/a%2fb", `"1.0.0"`, 400, "can't be in an address", 0, ""},
		{"no body", "PUT", "/next", "", 400, "sent as a JSON string", 0, ""},
		{"no JSON", "PUT", "/next", "1.0.0", 400, "sent as a JSON string", 0, ""},
		{"null", "PUT", "/next", "null", 400, "sent as a JSON string", 0, ""},
		{"an object", "PUT", "/next", `{"next":"1.0.0"}`, 400, "sent as a JSON string", 0, ""},
		{"a long body", "PUT", "/next", `"` + strings.Repeat("1", 1<<20) + `"`, 400, "sent as a JSON string", 0, ""},
		{"removed", "DELETE", "/next", "", 201, tagged, 1, `{"latest":"1.0.0","a!b":"1.0.0"}`},
		{"one that isn't there", "DELETE", "/next", "", 201, tagged, 0, ""},
		{"one that couldn't be", "DELETE", "/1.x", "", 201, tagged, 0, ""},
		{"latest", "DELETE", "/latest", "", 400, says(`must have a "latest" dist-tag`), 0, ""},
		{"put back, which is last", "PUT", "/next", `"1.0.0"`, 201, tagged, 1, `{"latest":"1.0.0","a!b":"1.0.0","next":"1.0.0"}`},
	} {
		before := f.twin.Status().Seq
		got := f.send(c.method, tagsOf("@acme/web")+c.path, "Bearer bob-ci", c.body)
		if got.status != c.status || !strings.Contains(got.raw, c.raw) || strings.HasPrefix(c.raw, "{") && got.raw != c.raw {
			t.Errorf("%s: %d %s, want %d %s", c.what, got.status, got.raw, c.status, c.raw)
		}
		if made := f.twin.Status().Seq - before; made != c.events {
			t.Errorf("%s: %d events, want %d", c.what, made, c.events)
		}
		if c.tags != "" {
			f.want(c.what+", then the list", f.send(http.MethodGet, tagsOf("@acme/web"), "", ""), 200, c.tags)
			if got := string(parse(t, f.ask(http.MethodGet, "/@acme%2fweb").raw)["dist-tags"]); got != c.tags {
				t.Errorf("%s: the packument has %s", c.what, got)
			}
		}
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		f.want(method+" of no package's", f.send(method, tagsOf("@acme/none")+"/next", "Bearer bob-ci", `"1.0.0"`), 404, missing)
		f.want(method+" by nobody", f.send(method, tagsOf("@acme/none")+"/next", "", `"1.0.0"`), 401, unauthorized)
		if got := f.send(method, tagsOf("@acme/web"), "Bearer bob-ci", `{"next":"1.0.0"}`); got.status != http.StatusNotImplemented {
			t.Errorf("%s of all of them: %d %s", method, got.status, got.raw)
		}
	}
	// One tag is only written, whoever asks and whether or not it is there (O016).
	for _, path := range []string{tagsOf("@acme/web") + "/latest", tagsOf("@acme/none") + "/beta"} {
		got := f.send(http.MethodGet, path, "", "")
		f.want("a GET of "+path, got, 405, `{"code":"MethodNotAllowedError","message":"GET is not allowed"}`)
		if allow := got.header.Get("Allow"); allow != "PUT, DELETE" {
			t.Errorf("it allows %q", allow)
		}
	}
	// The version is found by its tag, and what the package says of itself is latest's.
	if raw := f.ask(http.MethodGet, "/@acme%2fweb/latest").raw; !strings.HasSuffix(raw, `"version":"1.0.0"}`) {
		t.Errorf("latest is %s", raw)
	}
	if raw := string(parse(t, f.ask(http.MethodGet, "/@acme%2fweb").raw)["description"]); raw != `"It is 1.0.0"` {
		t.Errorf("the package's description is %s", raw)
	}
}

// TestWhatAChangeMoves: modified, the _rev, the ETag and Last-Modified follow a tag and a
// deprecation, and no version's time does. What is refused, or is so already, moves none.
func TestWhatAChangeMoves(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	f := serve(t, line().Publish("bob", pack("@acme/other", "1.0.0"), story.Public), manual(t))
	type state struct{ etag, short, last, rev, modified, times string }
	look := func(name string) state {
		t.Helper()
		full := f.ask(http.MethodGet, path(name))
		doc := parse(t, full.raw)
		times := parse(t, string(doc["time"]))
		modified := string(times["modified"])
		if short := parse(t, f.ask(http.MethodGet, path(name), "Accept", shortForm).raw); string(short["modified"]) != modified {
			t.Errorf("the abbreviated one was modified %s, and the full %s", short["modified"], modified)
		}
		delete(times, "modified")
		return state{
			full.header.Get("ETag"), f.ask(http.MethodHead, path(name), "Accept", shortForm).header.Get("ETag"), full.header.Get("Last-Modified"),
			string(doc["_rev"]), modified, fmt.Sprint(times),
		}
	}
	other := look("@acme/other")
	for i, c := range []struct {
		what  string
		do    func() answer
		moves bool
	}{
		{"a tag", func() answer {
			return f.send(http.MethodPut, tagsOf("@acme/web")+"/lts", "Bearer bob-ci", `"1.0.0"`)
		}, true},
		{"the same", func() answer {
			return f.send(http.MethodPut, tagsOf("@acme/web")+"/lts", "Bearer bob-ci", `"1.0.0"`)
		}, false},
		{"a deprecation", func() answer { return f.deprecate("bob-ci", "@acme/web", "old", "1.0.0") }, true},
		{"the same", func() answer { return f.deprecate("bob-ci", "@acme/web", "old", "1.0.0") }, false},
		{"no latest", func() answer { return f.send(http.MethodDelete, tagsOf("@acme/web")+"/latest", "Bearer bob-ci", "") }, false},
		{"undone", func() answer { return f.deprecate("bob-ci", "@acme/web", "", "1.0.0") }, true},
		{"a tag taken off", func() answer { return f.send(http.MethodDelete, tagsOf("@acme/web")+"/lts", "Bearer bob-ci", "") }, true},
	} {
		if _, _, err := f.twin.AdvanceClock(time.Hour); err != nil {
			t.Fatal(err)
		}
		before := look("@acme/web")
		got := c.do()
		after := look("@acme/web")
		if !c.moves {
			if after != before {
				t.Errorf("%d, %s (%d %s): %+v, was %+v", i, c.what, got.status, got.raw, after, before)
			}
			continue
		}
		now := f.twin.ReadClock().Now
		if after.etag == before.etag || after.short == before.short || after.rev == before.rev || after.times != before.times {
			t.Errorf("%d, %s (%d %s): %+v, was %+v", i, c.what, got.status, got.raw, after, before)
		}
		if after.modified != now.Format(`"2006-01-02T15:04:05.000Z"`) || after.last != now.Format(http.TimeFormat) {
			t.Errorf("%d, %s: modified %s, Last-Modified %s, at %s", i, c.what, after.modified, after.last, now)
		}
		if again := f.ask(http.MethodGet, "/@acme%2fweb", "If-None-Match", before.etag); again.status != http.StatusOK {
			t.Errorf("%d, %s: %d for the old ETag", i, c.what, again.status)
		}
	}
	if now := look("@acme/other"); now != other {
		t.Errorf("another package: %+v, was %+v", now, other)
	}
}

// TestWhoChangesAPackage is each place that a user can have to a package, by what they are
// told when they tag or deprecate one of its versions.
func TestWhoChangesAPackage(t *testing.T) {
	t.Parallel()
	f := serve(t, roles(), manual(t))
	const missing = `"Not Found"`
	for name, words := range map[string]map[string]string{
		"@acme/open": {
			"owner": "", "admin": "", "dev": "", "writer": "", "reader": denied("@acme/open"), "apart": denied("@acme/open"), "out": denied("@acme/open"),
		},
		"@acme/closed": {
			"owner": "", "admin": "", "dev": "", "writer": "", "reader": denied("@acme/closed"), "apart": notFound, "out": notFound,
		},
		"loose":     {"out": "", "dev": denied("loose")},
		"@paid/web": {"paid": "", "out": notFound},
		"@acme/new": {"dev": notFound, "out": notFound}, // which isn't there
	} {
		for _, user := range []string{"owner", "admin", "dev", "writer", "reader", "apart", "out", "paid"} {
			want, asked := words[user]
			if !asked {
				continue
			}
			for _, c := range []struct {
				what, words string
				done        int
				do          func() answer
			}{
				{"tags", tagged, 201, func() answer {
					return f.send(http.MethodPut, tagsOf(name)+"/"+user, "Bearer "+user+"-ci", `"1.0.0"`)
				}},
				{"takes one off", tagged, 201, func() answer {
					return f.send(http.MethodDelete, tagsOf(name)+"/"+user, "Bearer "+user+"-ci", "")
				}},
				{"deprecates", success, 200, func() answer { return f.deprecate(user+"-ci", name, "by "+user, "1.0.0") }},
			} {
				what := user + " " + c.what + " " + name
				if want == "" {
					ev := f.one(what, func() { f.want(what, c.do(), c.done, c.words) })
					if ev.Actor != user {
						t.Errorf("%s, by %s", what, ev.Actor)
					}
					continue
				}
				status, words := http.StatusForbidden, want
				if want == notFound {
					status = http.StatusNotFound
					if c.words == tagged {
						words = missing
					}
				}
				f.none(what, func() { f.want(what, c.do(), status, words) })
			}
		}
	}
}

// everyToken is line with each kind of token of three more who may write, by their two-factor
// setting.
func everyToken() *story.World {
	w := line()
	for user, mode := range map[string]orgdomain.TwoFactor{"none": orgdomain.NoTwoFactor, "only": orgdomain.AuthOnly, "both": orgdomain.AuthAndWrites} {
		w.Do(user, orgdomain.UserCreated{Name: user, Email: user + "@acme.test", TwoFactor: mode}).
			Do("alice", orgdomain.OrgMemberSet{Org: "acme", User: user, Role: orgdomain.Developer}).Session(user, user+"-session")
		for kind, access := range map[string]orgdomain.Permission{"writes": orgdomain.ReadWrite, "stages": orgdomain.StageOnly, "reads": orgdomain.ReadOnly} {
			for _, bypass := range []bool{false, true} {
				token := fmt.Sprintf("%s-%s-%t", user, kind, bypass)
				w.Do(user, orgdomain.TokenIssued{
					Token: token, User: user, Kind: orgdomain.Granular, Name: token, Packages: []string{"@acme/web"}, Access: access,
					Bypass2FA: bypass && access != orgdomain.ReadOnly,
				})
			}
		}
	}
	w.Do("both", ci2("both-other", "both", "@acme/other"))
	return w
}

// TestWhatATokenChanges is each kind of token, and each two-factor setting, of who may
// write: a code is for auth-and-writes alone, and a stage-only token does all but publish.
func TestWhatATokenChanges(t *testing.T) {
	t.Parallel()
	f := serve(t, everyToken(), manual(t))
	const may, code = `{"error":"You may not perform that action with these credentials."}`, `{"error":"You must provide a one-time pass."}`
	for _, c := range []struct {
		tokens []string
		words  string // "" for yes
		status int
	}{
		{[]string{"none-session", "none-writes-false", "none-writes-true", "none-stages-false", "none-stages-true"}, "", 0},
		{[]string{"only-session", "only-writes-false", "only-writes-true", "only-stages-false", "only-stages-true"}, "", 0},
		{[]string{"both-writes-true", "both-stages-true"}, "", 0},
		{[]string{"both-session", "both-writes-false", "both-stages-false"}, code, 401},
		{[]string{"none-reads-false", "only-reads-false", "both-reads-false", "both-other"}, may, 403},
	} {
		for _, token := range c.tokens {
			tag := func() answer {
				return f.send(http.MethodPut, tagsOf("@acme/web")+"/"+token, "Bearer "+token, `"1.0.0"`)
			}
			deprecate := func() answer { return f.deprecate(token, "@acme/web", token, "1.0.0") }
			if c.words == "" {
				f.one(token+" tags", func() { f.want(token+" tags", tag(), 201, tagged) })
				f.one(token+" deprecates", func() { f.want(token+" deprecates", deprecate(), 200, success) })
				continue
			}
			for _, do := range []func() answer{tag, deprecate} {
				f.none(token, func() {
					got := do()
					f.want(token, got, c.status, c.words)
					if challenge := got.header.Get("WWW-Authenticate"); (challenge == "OTP") != (c.words == code) {
						t.Errorf("%s: the challenge is %q", token, challenge)
					}
				})
			}
		}
	}
	for _, token := range []string{"bob-gone", "nobodys"} { // a deprecation goes where a publish does
		f.want(token+" tags", f.send(http.MethodPut, tagsOf("@acme/web")+"/beta", "Bearer "+token, `"1.0.0"`), 401, unauthorized)
		f.want(token+" deprecates", f.deprecate(token, "@acme/web", "x", "1.0.0"), 404, notFound)
	}
	// With a code, which the twin can't check yet; and what npm's client makes of the 401.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, f.url+tagsOf("@acme/web")+"/beta", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer both-session")
	req.Header.Set("Npm-Otp", "123456")
	if got := f.do(req); got.status != http.StatusNotImplemented || !strings.Contains(got.raw, "one-time password") {
		t.Errorf("with a code: %d %s", got.status, got.raw)
	}
	npm := npmtest.New(t, f.url, "both-session")
	for _, args := range [][]string{{"dist-tag", "add", "@acme/web@1.0.0", "beta"}, {"deprecate", "@acme/web", "x"}} {
		if out, err := npm.Run("npm", args...); err == nil || !strings.Contains(out, "EOTP") {
			t.Errorf("npm %v: %v, %s", args, err, out)
		}
	}
	// A stage-only token is still told what it can't do.
	files := f.stored()
	got, _ := f.publish("only-stages-true", "@acme/web", document(t, pack("@acme/web", "3.0.0"), nil))
	if got.status != http.StatusForbidden || !strings.Contains(got.raw, "E_STAGE_REQUIRED") {
		t.Errorf("a stage-only token's publish: %d %s", got.status, got.raw)
	}
	if f.stored() != files {
		t.Errorf("%d files are stored, and there were %d", f.stored(), files)
	}
}

// TestASeedsChangesAreJudged as a request's are, and the harness may do what anybody may.
func TestASeedsChangesAreJudged(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		w     *story.World
		wants error
	}{
		"a tag by a stranger":        {line().User("eve", "e@acme.test").Tag("eve", "@acme/web", "beta", "1.0.0"), pkgdomain.ErrPermission},
		"a tag of nothing":           {line().Tag("bob", "@acme/none", "beta", "1.0.0"), pkgdomain.ErrUnseen},
		"by the harness, of nothing": {line().Tag("twin", "@acme/none", "beta", "1.0.0"), pkgdomain.ErrUnseen},
		"no such version":            {line().Tag("bob", "@acme/web", "beta", "9.0.0"), pkgdomain.ErrNoVersion},
		"a tag where it is":          {line().Tag("bob", "@acme/web", "latest", "2.0.0"), pkgdomain.ErrUnchanged},
		"latest removed":             {line().Untag("bob", "@acme/web", "latest"), pkgdomain.ErrLatest},
		"one that isn't there":       {line().Untag("bob", "@acme/web", "beta"), pkgdomain.ErrUnchanged},
		"a deprecation by nobody":    {line().Deprecate("zed", "@acme/web", "x", "1.0.0"), pkgdomain.ErrPermission},
		"of no version":              {line().Deprecate("bob", "@acme/web", "x"), pkgdomain.ErrUnchanged},
		"of one that isn't there":    {line().Deprecate("bob", "@acme/web", "x", "1.0.0", "9.0.0"), pkgdomain.ErrNoVersion},
		"one that changes nothing":   {line().Deprecate("bob", "@acme/web", "", "1.0.0"), pkgdomain.ErrUnchanged},
	} {
		if _, err := c.w.JSONL(); !errors.Is(err, c.wants) {
			t.Errorf("%s: %v, want %v", name, err, c.wants)
		}
	}
	w := line().Tag("twin", "@acme/web", "beta", "1.0.0").Deprecate("twin", "@acme/web", "x", "1.0.0", "1.1.0").Deprecate("twin", "@acme/web", "x", "1.0.0", "2.0.0").Untag("twin", "@acme/web", "beta")
	if _, err := w.JSONL(); err != nil {
		t.Errorf("by the harness: %v", err)
	}
}
