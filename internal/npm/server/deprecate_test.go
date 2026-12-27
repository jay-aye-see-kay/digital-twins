package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const (
	notStrings = `{"success":false,"error":"deprecations must be strings"}`
	unchanged  = `{"error":"Unprocessable Entity"}`
)

// packument is one as npm's client holds it between reading it and sending it back.
type packument map[string]any

func (p packument) version(number string) map[string]any {
	v, _ := p["versions"].(map[string]any)[number].(map[string]any)
	return v
}

func (p packument) say(message any, versions ...string) packument {
	for _, v := range versions {
		p.version(v)["deprecated"] = message
	}
	return p
}

// read is what npm deprecate reads before it writes.
func (f *fixture) read(token, name string) packument {
	f.t.Helper()
	got := f.ask(http.MethodGet, path(name)+"?write=true", "Authorization", "Bearer "+token)
	var p packument
	if err := json.Unmarshal([]byte(got.raw), &p); err != nil {
		f.t.Fatalf("%v in %d %.200s", err, got.status, got.raw)
	}
	return p
}

func (f *fixture) sendBack(token, name string, p packument) answer {
	f.t.Helper()
	raw, err := npmdoc.Encode(p)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.send(http.MethodPut, path(name), "Bearer "+token, string(raw))
}

// deprecate is npm deprecate of some versions, by whoever may read them. Of a package that
// a token can't see, it is sent what it might have been.
func (f *fixture) deprecate(token, name, message string, versions ...string) answer {
	f.t.Helper()
	if got := f.ask(http.MethodGet, path(name), "Authorization", "Bearer "+token); got.status != http.StatusOK {
		p := packument{"_id": name, "name": name, "versions": map[string]any{}}
		for _, v := range versions {
			p["versions"].(map[string]any)[v] = map[string]any{"deprecated": message} //nolint:forcetypeassert // likewise
		}
		return f.sendBack(token, name, p)
	}
	return f.sendBack(token, name, f.read(token, name).say(message, versions...))
}

// said is what a package's versions are deprecated with.
func (f *fixture) said(name string) map[string]string {
	f.t.Helper()
	out := map[string]string{}
	p := f.read("bob-ci", name)
	for number := range p["versions"].(map[string]any) { //nolint:forcetypeassert // likewise
		if message, ok := p.version(number)["deprecated"].(string); ok {
			out[number] = message
		}
	}
	return out
}

func (f *fixture) deprecated(what string, want map[string]string) {
	f.t.Helper()
	if got := f.said("@acme/web"); !maps.Equal(got, want) {
		f.t.Errorf("%s: deprecated %v, want %v", what, got, want)
	}
}

// TestDeprecatingFromAnOldPackument: two people read a package, and both write. npm refuses
// the second, whose packument lacks what the first said; and they hold both once it is read
// again.
func TestDeprecatingFromAnOldPackument(t *testing.T) {
	t.Parallel()
	f := serve(t, line(), manual(t))
	ann, bob := f.read("bob-ci", "@acme/web"), f.read("bob-ci", "@acme/web")
	f.want("the first", f.sendBack("bob-ci", "@acme/web", ann.say("one", "1.0.0")), 200, success)
	f.none("the second", func() {
		f.want("the second", f.sendBack("bob-ci", "@acme/web", bob.say("two", "1.1.0")), 400, notStrings)
	})
	f.deprecated("the first holds", map[string]string{"1.0.0": "one"})
	f.want("read again", f.deprecate("bob-ci", "@acme/web", "two", "1.1.0"), 200, success)
	f.deprecated("both hold", map[string]string{"1.0.0": "one", "1.1.0": "two"})

	// An old one that says something of a version says it, though it was said otherwise since.
	old := f.read("bob-ci", "@acme/web")
	f.want("said otherwise", f.deprecate("bob-ci", "@acme/web", "ONE", "1.0.0"), 200, success)
	ev := f.one("the old one", func() {
		f.want("the old one", f.sendBack("bob-ci", "@acme/web", old.say("three", "2.0.0")), 200, success)
	})
	if want := (pkgdomain.VersionsDeprecated{Package: "@acme/web", Versions: map[string]string{"1.0.0": "one", "2.0.0": "three"}}); !reflect.DeepEqual(ev.Payload, want) {
		t.Errorf("%+v, want %+v", ev.Payload, want)
	}
	// And one that was undone since is said again.
	old = f.read("bob-ci", "@acme/web")
	f.want("undone", f.deprecate("bob-ci", "@acme/web", "", "1.0.0", "1.1.0", "2.0.0"), 200, success)
	f.want("an old one again", f.sendBack("bob-ci", "@acme/web", old.say("four", "2.0.0")), 200, success)
	f.deprecated("said again", map[string]string{"1.0.0": "one", "1.1.0": "two", "2.0.0": "four"})
}

// TestAReleaseWhileDeprecating: what happens between the reading and the writing (a version
// published, a tag moved, a team changed) stays, and isn't deprecated.
func TestAReleaseWhileDeprecating(t *testing.T) {
	t.Parallel()
	f := serve(t, line(), manual(t))
	old := f.read("bob-ci", "@acme/web").say("all", "1.0.0", "1.1.0", "2.0.0-rc.1", "2.0.0")
	if got, _ := f.publish("bob-ci", "@acme/web", document(t, pack("@acme/web", "2.1.0"), nil)); got.raw != success {
		t.Fatal(got)
	}
	if got := f.send(http.MethodPut, tagsOf("@acme/web")+"/lts", "Bearer bob-ci", `"1.1.0"`); got.raw != tagged {
		t.Fatal(got)
	}
	if got := f.send(http.MethodPost, "/_twin/events", "", `{"actor":"zed","type":"user_created","payload":{"name":"zed","email":"z@acme.test"}}`+"\n"+
		`{"actor":"alice","type":"org_member_set","payload":{"org":"acme","user":"zed","role":"developer"}}`); got.status != 200 {
		t.Fatal(got)
	}
	before := f.read("bob-ci", "@acme/web")
	f.want("all that there were", f.sendBack("bob-ci", "@acme/web", old), 200, success)
	f.deprecated("but the new one", map[string]string{"1.0.0": "all", "1.1.0": "all", "2.0.0-rc.1": "all", "2.0.0": "all"})
	after := f.read("bob-ci", "@acme/web")
	for _, key := range []string{"dist-tags", "maintainers", "description"} {
		if !reflect.DeepEqual(before[key], after[key]) || after[key] == nil {
			t.Errorf("%s: %v, was %v", key, after[key], before[key])
		}
	}
	if after.version("2.1.0") == nil {
		t.Error("the new version is gone")
	}
}

// TestAPackumentThatChangesMore than its deprecations is refused by name, and records
// nothing. What an old one may differ in is let be, so each is tried with the _rev that is
// now and with another.
func TestAPackumentThatChangesMore(t *testing.T) {
	t.Parallel()
	f := serve(t, line().Deprecate("bob", "@acme/web", "old", "1.0.0").Publish("alice", pack("@acme/other", "1.0.0"), story.Public), manual(t))
	const now, whatever, old = "now", "whatever", "old"
	of := func(key string, v any) func(packument) { return func(p packument) { p[key] = v } }
	in := func(number, key string, v any) func(packument) {
		return func(p packument) { p.version(number)[key] = v }
	}
	for _, c := range []struct {
		what   string
		change func(packument)
		rev    string // that it is refused with; with another it is taken
		status int
		words  string
	}{
		{"a tag", of("dist-tags", map[string]string{"latest": "1.0.0"}), now, 501, "another dist-tags"},
		{"who maintains it", of("maintainers", []any{}), now, 501, "another maintainers"},
		{"its readme", of("readme", "# x"), now, 501, "another readme"},
		{"its description", of("description", "x"), now, 501, "another description"},
		{"its times", of("time", map[string]string{}), now, 501, "another time"},
		{"a member of the publisher's that it hasn't", of("homepage", "x"), now, 501, "another homepage"},
		{"a member that none has", of("access", "restricted"), whatever, 501, "another access"},
		{"who starred it", of("users", map[string]bool{"bob": true}), whatever, 501, "another users"},
		{"a version taken out", func(p packument) { delete(p["versions"].(map[string]any), "2.0.0") }, now, 501, "version 2.0.0 taken out"},                          //nolint:forcetypeassert // likewise
		{"a version put in", func(p packument) { p["versions"].(map[string]any)["3.0.0"] = p.version("2.0.0") }, whatever, 501, "a version that isn't there, 3.0.0"}, //nolint:forcetypeassert // likewise
		{"a version's member", in("2.0.0", "description", "x"), whatever, 501, "another description of version 2.0.0"},
		{"one more", in("2.0.0", "scripts", map[string]string{"install": "x"}), whatever, 501, "another scripts of version 2.0.0"},
		{"one fewer", func(p packument) { delete(p.version("2.0.0"), "_npmUser") }, whatever, 501, "another _npmUser of version 2.0.0"},
		{"its tarball's hash", func(p packument) { p.version("2.0.0")["dist"].(map[string]any)["shasum"] = "x" }, whatever, 501, "another dist"},                       //nolint:forcetypeassert // likewise
		{"its tarball's address", func(p packument) { p.version("2.0.0")["dist"].(map[string]any)["tarball"] = "http://x.test/y.tgz" }, whatever, 501, "another dist"}, //nolint:forcetypeassert // likewise
		{"a version that is no object", func(p packument) { p["versions"].(map[string]any)["2.0.0"] = 1 }, whatever, 400, "2.0.0 isn't an object"},                     //nolint:forcetypeassert // likewise
		{"another package's name", of("name", "@acme/other"), whatever, 400, `it is of \"@acme/other\"`},
		{"another's _id", of("_id", "@acme/other"), whatever, 400, "was sent to @acme/web"},
		{"versions that are a list", of("versions", []string{"1.0.0"}), whatever, 400, "its versions"},
		{"versions that are null", of("versions", nil), whatever, 400, "its versions are null"},
		{"a deprecation that is no text", in("2.0.0", "deprecated", true), whatever, 400, notStrings},
		{"one that is null", in("2.0.0", "deprecated", nil), whatever, 400, notStrings},
		{"the deprecation there is, left out", func(p packument) { delete(p.version("1.0.0"), "deprecated") }, whatever, 400, notStrings},
		{"nothing, but its _rev", func(packument) {}, whatever, 422, unchanged},
	} {
		for _, rev := range []string{now, old} {
			p := f.read("bob-ci", "@acme/web").say("new", "1.1.0")
			if c.status == 422 {
				p = f.read("bob-ci", "@acme/web")
			}
			c.change(p)
			if rev == old {
				p["_rev"] = "1-00000000000000000000000000000000"
			}
			what := c.what + ", with the _rev " + rev
			if c.rev == now && rev == old {
				f.one(what, func() { f.want(what, f.sendBack("bob-ci", "@acme/web", p), 200, success) })
				f.want("undone", f.deprecate("bob-ci", "@acme/web", "", "1.1.0"), 200, success)
				continue
			}
			f.none(what, func() {
				if got := f.sendBack("bob-ci", "@acme/web", p); got.status != c.status || !strings.Contains(got.raw, c.words) {
					t.Errorf("%s: %d %.300s, want %d %s", what, got.status, got.raw, c.status, c.words)
				}
			})
		}
	}
	f.deprecated("after all of them", map[string]string{"1.0.0": "old"})
	if tags := f.send(http.MethodGet, tagsOf("@acme/web"), "", "").raw; tags != `{"latest":"2.0.0"}` {
		t.Errorf("the tags: %s", tags)
	}
}

// TestWhatAnotherClientMaySend: no more than is needed, in its own order and through
// another address of the registry's, and several messages at once.
func TestWhatAnotherClientMaySend(t *testing.T) {
	t.Parallel()
	numbers := npmpack.Package{Name: "@acme/web", Version: "3.0.0", Fields: []npmdoc.Member{
		{Key: "config", Value: json.RawMessage(`{"a":1.50,"b":1e2,"c":"\u2028<&>","d":"\b"}`)}, {Key: "deprecated", Value: false},
	}}
	said := npmpack.Package{Name: "@acme/web", Version: "3.1.0", Fields: []npmdoc.Member{{Key: "deprecated", Value: "from the start"}}}
	f := serve(t, line().Publish("bob", numbers).Publish("bob", said), manual(t))
	f.deprecated("as published", map[string]string{"3.1.0": "from the start"})
	p := f.read("bob-ci", "@acme/web").say("", "3.1.0").say("a", "1.0.0", "2.0.0-rc.1").say("b", "1.1.0")
	for number := range p["versions"].(map[string]any) { //nolint:forcetypeassert // likewise
		dist, _ := p.version(number)["dist"].(map[string]any)
		dist["tarball"] = strings.Replace(fmt.Sprint(dist["tarball"]), f.url, "https://registry.npmjs.org", 1)
	}
	delete(p["versions"].(map[string]any), "2.0.0") //nolint:forcetypeassert // likewise
	ev := f.one("three things", func() {
		f.want("three things", f.sendBack("bob-ci", "@acme/web", packument{"name": "@acme/web", "versions": p["versions"]}), 200, success)
	})
	if want := (pkgdomain.VersionsDeprecated{Package: "@acme/web", Versions: map[string]string{"1.0.0": "a", "2.0.0-rc.1": "a", "1.1.0": "b", "3.1.0": ""}}); !reflect.DeepEqual(ev.Payload, want) {
		t.Errorf("%+v, want %+v", ev.Payload, want)
	}
	f.deprecated("then", map[string]string{"1.0.0": "a", "2.0.0-rc.1": "a", "1.1.0": "b"})
	f.want("the one that says false", f.deprecate("bob-ci", "@acme/web", "x", "3.0.0"), 200, success)
	if raw := f.ask(http.MethodGet, "/@acme%2fweb/3.0.0").raw; !strings.Contains(raw, `"deprecated":"x"`) || !strings.Contains(raw, `{"a":1.50,"b":1e2,"c":"`) {
		t.Errorf("it is %s", raw)
	}
}

// TestADeprecationIsAMember of the version alone, in its place in each form, and leaves no
// trace once it is undone.
func TestADeprecationIsAMember(t *testing.T) {
	t.Parallel()
	f := serve(t, line(), manual(t))
	manifests := func() [3]string {
		return [3]string{
			string(parse(t, string(parse(t, f.ask(http.MethodGet, "/@acme%2fweb").raw)["versions"]))["1.0.0"]),
			string(parse(t, string(parse(t, f.ask(http.MethodGet, "/@acme%2fweb", "Accept", shortForm).raw)["versions"]))["1.0.0"]),
			f.ask(http.MethodGet, "/@acme%2fweb/1.0.0").raw,
		}
	}
	before := manifests()
	f.want("deprecated", f.deprecate("bob-ci", "@acme/web", "old", "1.0.0"), 200, success)
	for i, now := range manifests() {
		if strings.Replace(now, `"deprecated":"old",`, "", 1) != before[i] || now == before[i] {
			t.Errorf("%d: %s, was %s", i, now, before[i])
		}
	}
	if got := manifests()[1]; !strings.HasPrefix(got, `{"name":"@acme/web","version":"1.0.0","deprecated":"old",`) {
		t.Errorf("for an install: %s", got)
	}
	f.want("undone", f.deprecate("bob-ci", "@acme/web", "", "1.0.0"), 200, success)
	if now := manifests(); now != before {
		t.Errorf("%v, was %v", now, before)
	}
}

// TestRandomChangesAreKeptRight: after each of many random writes over HTTP, some of them
// from packuments read long before, the twin that kept its pieces has what a plain model of
// the rules has, and says the same to the byte as a twin made anew from its log. Between them
// what latest is on is downloaded, and downloads of it are told: they are counted for the
// version it was on then, wherever it goes, and change nothing of the package.
func TestRandomChangesAreKeptRight(t *testing.T) {
	t.Parallel()
	for seed := range uint64(6) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			randomChanges(t, rng.New(seed))
		})
	}
}

// sentTo is the status of a packument that is sent back to a package whose versions say
// this, and what they say then.
func (p packument) sentTo(said map[string]string) (int, map[string]string) {
	next := maps.Clone(said)
	for number := range p["versions"].(map[string]any) { //nolint:forcetypeassert // likewise
		switch message, ok := p.version(number)["deprecated"].(string); {
		case !ok && said[number] != "":
			return http.StatusBadRequest, said
		case message == "":
			delete(next, number)
		default:
			next[number] = message
		}
	}
	if maps.Equal(next, said) {
		return http.StatusUnprocessableEntity, said
	}
	return http.StatusOK, next
}

func randomChanges(t *testing.T, r *rng.Source) { //nolint:funlen // one loop
	t.Helper()
	token := ci2("bob-long", "bob", "@acme")
	token.ExpiresAt = new(newYear().AddDate(0, 0, 60))
	f := serve(t, base().Do("bob", token).Publish("bob", pack("@acme/web", "1.0.0"), story.Public), manual(t))
	counts := counted{}
	versions, tags, said := []string{"1.0.0"}, map[string]string{"latest": "1.0.0"}, map[string]string{}
	held := []packument{}
	done := map[string]int{}
	for step := range 60 {
		v, tag := versions[r.IntN(len(versions))], []string{"latest", "next", "lts"}[r.IntN(3)]
		var what string
		var got answer
		want := 201
		switch r.IntN(8) {
		case 0:
			what, want = "publish", 200
			v = fmt.Sprintf("%d.0.%d", 1+r.IntN(3), step+1)
			got, _ = f.publish("bob-long", "@acme/web", document(t, pack("@acme/web", v), nil, func(doc map[string]any) { doc["dist-tags"] = map[string]string{tag: v} }))
			versions, tags[tag] = append(versions, v), v
		case 1:
			what = "tag"
			got = f.send(http.MethodPut, tagsOf("@acme/web")+"/"+tag, "Bearer bob-long", `"`+v+`"`)
			tags[tag] = v
		case 2:
			what = "untag"
			got = f.send(http.MethodDelete, tagsOf("@acme/web")+"/"+tag, "Bearer bob-long", "")
			if tag == "latest" {
				want = 400
			} else {
				delete(tags, tag)
			}
		case 3:
			what, want = "read", 200
			held, got.status = append(held, f.read("bob-long", "@acme/web")), 200
		case 6:
			what, want = "download", 200
			got = f.untouched(what, func() answer { return f.download("@acme/web", "latest") })
			counts.add(tags["latest"], f.twin.ReadClock().Now, 1)
		case 7:
			what, want = "told", 200
			now, days := f.twin.ReadClock().Now, []int64{int64(r.IntN(50)), int64(r.IntN(50))}
			got = f.untouched(what, func() answer {
				return f.send(http.MethodPost, "/_twin/events", "", fmt.Sprintf(
					`{"actor":"twin","type":"downloads_counted","payload":{"package":"@acme/web","from":"%s","days":[%d,%d],"versions":"%s"}}`,
					now.Format(time.DateOnly), days[0], days[1], tags["latest"]))
			})
			counts.add(tags["latest"], now, days[0])
			counts.add(tags["latest"], now.AddDate(0, 0, 1), days[1])
		default:
			what = "deprecate"
			p := f.read("bob-long", "@acme/web")
			if len(held) > 0 && r.IntN(3) == 0 {
				what, p = "deprecate from an old one", held[r.IntN(len(held))]
			}
			message := []string{"", "a", "b"}[r.IntN(3)]
			some := slices.Collect(maps.Keys(p["versions"].(map[string]any))) //nolint:forcetypeassert // likewise
			slices.Sort(some)
			for range 1 + r.IntN(3) {
				p.say(message, some[r.IntN(len(some))])
			}
			want, said = p.sentTo(said)
			got = f.sendBack("bob-long", "@acme/web", p)
		}
		done[fmt.Sprint(what, " ", got.status)]++
		if got.status != want {
			t.Fatalf("step %d, %s: %d %s, want %d", step, what, got.status, got.raw, want)
		}
		f.deprecated(fmt.Sprintf("step %d, %s", step, what), said)
		var now map[string]string
		if err := json.Unmarshal([]byte(f.send(http.MethodGet, tagsOf("@acme/web"), "", "").raw), &now); err != nil || !maps.Equal(now, tags) {
			t.Fatalf("step %d, %s: %v, %v, want %v", step, what, err, now, tags)
		}
		if _, _, err := f.twin.AdvanceClock([]time.Duration{0, time.Second, 2 * time.Second, 11 * time.Hour}[r.IntN(4)]); err != nil {
			t.Fatal(err)
		}
		if step%5 == 4 {
			f.lastWeek(fmt.Sprintf("step %d", step), counts)
			f.domainHas(fmt.Sprintf("step %d", step), versions, tags, said)
			f.asAnew(fmt.Sprintf("step %d", step))
		}
	}
	t.Log(done)
}

// counted is how often each version was downloaded on each day.
type counted map[string]map[string]int64

func (c counted) add(version string, at time.Time, n int64) {
	if c[version] == nil {
		c[version] = map[string]int64{}
	}
	c[version][at.Format(time.DateOnly)] += n
}

// untouched does what may change nothing of @acme/web, its _rev and ETag among it.
func (f *fixture) untouched(what string, do func() answer) answer {
	f.t.Helper()
	before := f.ask(http.MethodGet, "/@acme%2fweb")
	got := do()
	if after := f.ask(http.MethodGet, "/@acme%2fweb"); after.raw != before.raw || after.header.Get("ETag") != before.header.Get("ETag") {
		f.t.Errorf("%s: the package is %.2000s, and was %.2000s", what, after.raw, before.raw)
	}
	return got
}

// download follows the address that a version of a package, or a tag, has.
func (f *fixture) download(name, version string) answer {
	f.t.Helper()
	var v struct {
		Dist struct {
			Tarball string `json:"tarball"`
		} `json:"dist"`
	}
	if err := json.Unmarshal([]byte(f.ask(http.MethodGet, path(name)+"/"+version).raw), &v); err != nil {
		f.t.Fatal(err)
	}
	return f.via(http.DefaultClient, http.MethodGet, v.Dist.Tarball, "", "")
}

// lastWeek holds the downloads of @acme/web, by version and by day, to what they were.
func (f *fixture) lastWeek(what string, counts counted) {
	f.t.Helper()
	want, days := map[string]int64{}, map[string]int64{}
	for back := 1; back <= 7; back++ {
		day := f.twin.ReadClock().Now.AddDate(0, 0, -back).Format(time.DateOnly)
		for version, on := range counts {
			days[day] += on[day]
			if want[version] += on[day]; want[version] == 0 {
				delete(want, version)
			}
		}
	}
	var got struct {
		Downloads map[string]int64 `json:"downloads"`
	}
	raw := f.count("/versions/@acme%2fweb/last-week").raw
	if err := json.Unmarshal([]byte(raw), &got); err != nil || !maps.Equal(got.Downloads, want) {
		f.t.Errorf("%s, by version: %v, %s, want %v", what, err, raw, want)
	}
	for _, d := range f.byDay("last-week", "@acme/web").Downloads {
		if d.Downloads != days[d.Day] {
			f.t.Errorf("%s, on %s: %d, want %d", what, d.Day, d.Downloads, days[d.Day])
		}
	}
}

// domainHas holds what the log goes by to the same: to say of the package what it says
// already is refused, as it changes nothing.
func (f *fixture) domainHas(what string, versions []string, tags, said map[string]string) {
	f.t.Helper()
	all := map[string]string{}
	for _, v := range versions {
		all[v] = said[v]
	}
	same := []any{map[string]any{"type": pkgdomain.TypeVersionsDeprecated, "payload": pkgdomain.VersionsDeprecated{Package: "@acme/web", Versions: all}}}
	for tag, version := range tags {
		same = append(same, map[string]any{"type": pkgdomain.TypeDistTagSet, "payload": pkgdomain.DistTagSet{Package: "@acme/web", Tag: tag, Version: version}})
	}
	for _, tag := range []string{"next", "lts"} {
		if tags[tag] == "" {
			same = append(same, map[string]any{"type": pkgdomain.TypeDistTagRemoved, "payload": pkgdomain.DistTagRemoved{Package: "@acme/web", Tag: tag}})
		}
	}
	for _, event := range same {
		raw, err := json.Marshal(event)
		if err != nil {
			f.t.Fatal(err)
		}
		f.none(what, func() {
			if got := f.send(http.MethodPost, "/_twin/events", "", strings.Replace(string(raw), "{", `{"actor":"bob",`, 1)); got.status < 400 || !strings.Contains(got.raw, pkgdomain.ErrUnchanged.Error()) {
				f.t.Errorf("%s: %s is %d %s", what, raw, got.status, got.raw)
			}
		})
	}
}

// asAnew holds each form of the package, and one version of it, against what a twin made
// from the log says, and its downloads.
func (f *fixture) asAnew(what string) {
	f.t.Helper()
	var saved bytes.Buffer
	if err := f.twin.Save(&saved); err != nil {
		f.t.Fatal(err)
	}
	fresh := loadWith(f.t, saved.Bytes(), manual(f.t), f.blobs)
	if _, _, err := fresh.twin.SetClock(f.twin.ReadClock().Now); err != nil {
		f.t.Fatal(err)
	}
	for _, c := range [][2]string{{"/@acme%2fweb", ""}, {"/@acme%2fweb", shortForm}, {"/@acme%2fweb/latest", ""}, {tagsOf("@acme/web"), ""}} {
		ask := func(f *fixture) string {
			return strings.ReplaceAll(f.ask(http.MethodGet, c[0], "Accept", c[1]).raw, f.url, "http://twin")
		}
		if a, b := ask(f), ask(fresh); a != b || a == "" {
			f.t.Errorf("%s, %s: kept\n%.2000s\nand made anew\n%.2000s", what, c[0], a, b)
		}
	}
	for _, path := range []string{"/versions/@acme%2fweb/last-week", "/downloads/range/last-month/@acme/web"} {
		if a, b := f.count(path).raw, fresh.count(path).raw; a != b {
			f.t.Errorf("%s, %s: %s, and made anew %s", what, path, a, b)
		}
	}
}
