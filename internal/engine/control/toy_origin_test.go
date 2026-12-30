package control_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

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

// films is the module, which finds the films in store.
func films(store blob.Source) projection.Module {
	return projection.Module{
		Name:     "films",
		Payloads: []eventlog.Payload{bellFilmed{}},
		Schema:   []string{`CREATE TABLE films (door TEXT PRIMARY KEY, digest TEXT NOT NULL) STRICT`},
		Check: func(_ projection.DB, ev eventlog.Event) error {
			if p, ok := ev.Payload.(bellFilmed); ok {
				if err := store.Check(p.Film); err != nil {
					return fmt.Errorf("%w: %w", eventlog.ErrReference, err)
				}
			}
			return nil
		},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			if p, ok := ev.Payload.(bellFilmed); ok {
				tx.Exec(`INSERT OR REPLACE INTO films VALUES (?, ?)`, p.Door, string(p.Film.Digest))
			}
			return nil
		},
	}
}

// filmingToy is the toy with two ways to answer: from memory, and as a stream.
type filmingToy struct {
	*toy

	origin origin.Origin
	key    signed.Key
}

func newFilmingToy(t *testing.T) *filmingToy {
	t.Helper()
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // after the twin's
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	tw := &filmingToy{
		toy: toyOf(t, engine.Config{Clock: stepFrom(t, start()), Blobs: store}, films(store)),
		key: signed.NewKey(rng.New(7), "films", base64.URLEncoding),
	}
	tw.origin = origin.Origin{Twin: tw.Shell, Fail: func(w http.ResponseWriter, message string) { http.Error(w, message, http.StatusInternalServerError) }}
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
	var film string
	err := tw.state.Ask(r.Context(), func(db projection.DB) error {
		db.Get(`SELECT digest FROM films WHERE door = ?`, []any{door}, &film)
		return nil
	})
	if err != nil || film == "" {
		return gone, err //nolint:wrapcheck // for the test to see
	}
	at := origin.URL(r, "") + "/films/" + film + "?" + url.Values{"key": {tw.key.Sign(film)}}.Encode()
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", at)
		w.WriteHeader(http.StatusFound)
	}, nil
}

// film streams what a signed address leads to.
func (tw *filmingToy) film(r *http.Request) (origin.Answer, error) {
	film := strings.TrimPrefix(r.URL.Path, "/films/")
	if !tw.key.Good(film, r.URL.Query().Get("key")) {
		return gone, nil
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
		_, _, err = tw.held.Do(eventlog.Draft{Actor: "visitor", Payload: bellRung{Door: string(door)}})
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
