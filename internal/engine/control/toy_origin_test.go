package control_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/dated"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/signed"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The toy with an origin that streams (internal/engine/origin): a door films who rings,
// and its film, which can be long, is a blob that the event names. Whoever may ask for a
// film is sent on to a signed address (internal/engine/signed) that needs no credential.

type bellFilmed struct {
	Door string   `json:"door"`
	Film blob.Ref `json:"film"`
}

func (bellFilmed) EventType() eventlog.Type { return "bell_filmed" }
func (p bellFilmed) Blobs() []blob.Ref      { return []blob.Ref{p.Film} }

// films is the domain, and its projection, which keeps nothing.
type films struct {
	store *blob.Store
	last  map[string]digest.Digest // of each door
}

func (*films) Payloads() []eventlog.Payload { return []eventlog.Payload{bellFilmed{}} }

func (d *films) Check(ev eventlog.Event) error {
	if p, ok := ev.Payload.(bellFilmed); ok {
		if err := d.store.Check(p.Film); err != nil {
			return fmt.Errorf("%w: %w", eventlog.ErrReference, err)
		}
	}
	return nil
}

func (d *films) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(bellFilmed); ok {
		d.last[p.Door] = p.Film.Digest
	}
}

type filmsModule struct{}

func (filmsModule) Name() string                                         { return "films" }
func (filmsModule) Types() []eventlog.Type                               { return []eventlog.Type{"bell_filmed"} }
func (filmsModule) Schema() []string                                     { return nil }
func (filmsModule) Systems() []projection.System                         { return nil }
func (filmsModule) Apply(context.Context, *sql.Tx, eventlog.Event) error { return nil }

// filmingToy is the toy with two ways to answer: from memory, and as a stream.
type filmingToy struct {
	*engine.Shell

	held   engine.Held
	origin origin.Origin
	key    signed.Key
}

func newFilmingToy(t *testing.T) *filmingToy {
	t.Helper()
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	random := rng.New(7)
	tw := &filmingToy{key: signed.NewKey(random, "films")}
	tw.Shell, tw.held, err = engine.New(engine.Config{
		Clock: stepFrom(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Rand: random, Blobs: store,
		Domains: func() []eventlog.Domain {
			return append(newDoorbells(), &films{store: store, last: map[string]digest.Digest{}})
		},
		Modules: []projection.Module{doors{}, filmsModule{}},
		Around: func(*projection.Projection) (before, after []eventlog.Observer, err error) {
			return nil, nil, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	tw.origin = origin.Origin{Twin: tw.Shell, Fail: func(w http.ResponseWriter, message string) { http.Error(w, message, http.StatusInternalServerError) }}
	t.Cleanup(func() {
		if err := errors.Join(tw.Close(), store.Close()); err != nil {
			t.Error(err)
		}
	})
	return tw
}

func (tw *filmingToy) handler() http.Handler {
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch door, isFilm := strings.CutPrefix(r.URL.Path, "/films/"); {
		case isFilm && r.URL.RawQuery != "":
			tw.origin.Run(w, r, tw.film)
		case isFilm:
			tw.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) { return tw.sendOn(r, door) })
		default:
			tw.origin.Holding(http.HandlerFunc(tw.ring)).ServeHTTP(w, r)
		}
	})
	return control.ReadBody(dated.Handler(tw, control.Beside(api, control.New(tw.Shell, nil))))
}

func gone(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }

// sendOn answers with the address of a door's last film.
func (tw *filmingToy) sendOn(r *http.Request, door string) (origin.Answer, error) {
	for _, d := range tw.held.Domains() {
		all, ok := d.(*films)
		if !ok || all.last[door] == "" {
			continue
		}
		film := all.last[door].String()
		at := origin.URL(r, "") + "/films/" + film + "?" + url.Values{"key": {hex.EncodeToString(tw.key.Sign(film))}}.Encode()
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", at)
			w.WriteHeader(http.StatusFound)
		}, nil
	}
	return gone, nil
}

// film streams what a signed address leads to.
func (tw *filmingToy) film(r *http.Request) (origin.Answer, error) {
	film := strings.TrimPrefix(r.URL.Path, "/films/")
	key, err := hex.DecodeString(r.URL.Query().Get("key"))
	if err != nil || !tw.key.Good(film, key) {
		return gone, nil //nolint:nilerr // a refusal is an answer
	}
	store, err := tw.Blobs()
	if err != nil {
		return nil, err //nolint:wrapcheck // for the test to see
	}
	return origin.Blob(store, digest.Digest(film), http.Header{"Content-Type": {"video/toy"}}) //nolint:wrapcheck // as above
}

// ring rings the bell of the door that the body names, holding the twin.
func (tw *filmingToy) ring(w http.ResponseWriter, r *http.Request) {
	door, err := io.ReadAll(r.Body)
	if err == nil {
		_, err = tw.held.Append(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: string(door)}})
	}
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_, _ = io.WriteString(w, "ding "+string(door))
}

// TestToyStreams: a client that has read the start of a long film, and reads no more for
// now, holds nobody up: the server is blocked in writing to it, as a film is far more than
// the sockets hold, and the twin answers others, takes events and moves its clock.
func TestToyStreams(t *testing.T) {
	t.Parallel()
	long := bytes.Repeat([]byte("0123456789abcdef"), 2<<20) // 32 MiB
	film := digest.FromBytes(long)
	tw := newFilmingToy(t)
	h := tw.handler()
	c := caller{t, h}
	c.want(201, film.String(), "PUT", control.BlobPath+film.String(), string(long))
	c.want(200, `bell_filmed`, "POST", "/_twin/events", frontDoor+"\n"+
		fmt.Sprintf(`{"actor":"owner","type":"bell_filmed","payload":{"door":"front","film":{"digest":%q,"size":%d}}}`, film, len(long)))

	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/films/front", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Do(req) // which follows the address
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	if res.StatusCode != http.StatusOK || res.ContentLength != int64(len(long)) || res.Header.Get("Content-Type") != "video/toy" || res.Header.Get("Date") != "Thu, 01 Jan 2026 00:00:02 GMT" {
		t.Fatalf("the film is %d, %v", res.StatusCode, res.Header)
	}
	got := make([]byte, 1000, len(long))
	if _, err := io.ReadFull(res.Body, got); err != nil {
		t.Fatal(err)
	}

	c.want(200, "ding front", "POST", "/ring", "front")
	c.want(200, `"now":"2026-01-01T00:02:03Z"`, "POST", "/_twin/clock", `{"advance":"2m"}`)
	c.want(200, `"seq":4`, "GET", "/_twin/status", "")

	rest, err := io.ReadAll(res.Body)
	if err != nil || !bytes.Equal(append(got, rest...), long) {
		t.Errorf("the film ended with %d bytes more, %v", len(rest), err)
	}
}

// TestToyFilmAddress: an address is good for the film it was made for, with no credential,
// and for no other.
func TestToyFilmAddress(t *testing.T) {
	t.Parallel()
	c := caller{t, newFilmingToy(t).handler()}
	filmed := func(door, text string) string {
		return fmt.Sprintf(`{"actor":"owner","type":"bell_filmed","payload":{"door":%q,"film":{"digest":%q,"size":%d,"data":%q}}}`,
			door, digest.FromString(text), len(text), base64.StdEncoding.EncodeToString([]byte(text)))
	}
	c.want(200, `bell_filmed`, "POST", "/_twin/events", frontDoor+"\n"+filmed("front", "a cat")+"\n"+filmed("back", "a dog"))
	address := func(door string) string {
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/films/"+door, nil))
		return w.Header().Get("Location")
	}
	front, back := address("front"), address("back")
	c.want(200, "a cat", "GET", front, "")
	c.want(200, "a dog", "GET", back, "")
	c.want(404, "", "GET", strings.Replace(front, digest.FromString("a cat").String(), digest.FromString("a dog").String(), 1), "")
	c.want(404, "", "GET", strings.TrimSuffix(front, front[len(front)-2:])+"zz", "")
	c.want(404, "", "GET", "/films/side", "")
}
