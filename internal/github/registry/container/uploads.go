package container

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Uploading (docs/packages.md#pushing): a POST begins a session, PATCHes add to
// it in order, and a PUT with the digest ends it, with the last bytes or all of
// them. Or a POST mounts a blob another package has. None of it is an event: a
// manifest that names the blob is (pushes.go).

// maxLayer is the largest layer ghcr takes, "10 GB" in its documentation: which
// of the two is meant isn't said, so the twin allows the larger (K12).
const maxLayer = 10 << 30

// uploadStream is the random stream that sessions' IDs are drawn from.
const uploadStream = "container uploads"

// The sessions, and the blobs that were uploaded or mounted to a package and that no manifest of
// it names yet, are rows that requests use up (served.Module): they are nobody's write. What isn't
// is whose turn it is.

// session is an upload in progress.
type session struct {
	id string
	// blob is the ID of the upload that has its bytes, and bytes that, for who has the turn.
	blob  int64
	bytes *blob.Upload
}

// turns has room for one request on each session: another waits, so it
// finds the offset the first one left, cut off or not.
type turns struct {
	mu sync.Mutex
	of map[string]chan struct{}
}

// take waits for the turn, and is false if the request ended first. The one that
// has it is reading from its client, whose end is the turn's.
func (t *turns) take(ctx context.Context, id string) (release func(), ok bool) {
	t.mu.Lock()
	turn := t.of[id]
	if turn == nil {
		turn = make(chan struct{}, 1)
		t.of[id] = turn
	}
	t.mu.Unlock()
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, true
	case <-ctx.Done():
		return nil, false
	}
}

func (t *turns) forget(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.of, id)
}

// open makes a session, holding the twin.
func (h *handler) open(n pkgdomain.Name) (id string, err error) {
	if err := h.twin.Draws().From(uploadStream, func(from *rng.Source) {
		id = fmt.Sprintf("%016x%016x", from.Uint64(), from.Uint64())
	}); err != nil {
		return "", fmt.Errorf("begin an upload: %w", err)
	}
	return id, h.twin.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		tx.Exec(`INSERT INTO registry_uploads (id, package, blob) VALUES (?, ?, ?)`, id, n.String(), blob.Begin(tx))
		return nil
	})
}

// find is a package's session, holding the twin, or nil.
func (h *handler) find(r *http.Request, n pkgdomain.Name, id string) (*session, error) {
	s, there := session{id: id}, false
	err := h.twin.Ask(r.Context(), func(db projection.DB) error {
		there = db.Get(`SELECT blob FROM registry_uploads WHERE id = ? AND package = ?`, []any{id, n.String()}, &s.blob)
		return nil
	})
	if err != nil || !there {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	return &s, nil
}

// close forgets a session, holding the twin, and removes what it wrote, unless that is a blob
// now. The caller has the turn.
func (h *handler) close(s *session) error {
	h.turns.forget(s.id)
	return h.twin.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		blob.Cancel(tx, s.blob)
		tx.ExecAll(`DELETE FROM registry_uploads WHERE id = ?`, s.id)
		return nil
	})
}

// end is close for who doesn't hold the twin.
func (h *handler) end(s *session) error {
	return h.twin.Exclusive(func() error { return h.close(s) }) //nolint:wrapcheck // it says what it is
}

// add gives a package a blob that no manifest of it names yet.
func (h *handler) add(n pkgdomain.Name, d digest.Digest) error {
	return h.twin.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		tx.ExecAll(`INSERT INTO registry_unnamed (package, digest) VALUES (?, ?) ON CONFLICT DO NOTHING`, n.String(), string(d))
		return nil
	})
}

// named is that a manifest of the package now names the blobs, so the packages' rows
// answer for them.
func (h *handler) named(n pkgdomain.Name, refs []blob.Ref) error {
	return h.twin.UseUp(func(tx projection.Tx) error { //nolint:wrapcheck // it says what it is
		for _, r := range refs {
			tx.ExecAll(`DELETE FROM registry_unnamed WHERE package = ? AND digest = ?`, n.String(), string(r.Digest))
		}
		return nil
	})
}

// begin answers a POST: a mount if it asks for one that can be, or a new session.
func (h *handler) begin(r *http.Request, on target) (origin.Answer, error) {
	p, refused, err := h.enter(r, on.repository, pkgproj.Publish)
	if err != nil || refused != nil {
		return refused, err
	}
	if answer, err := h.mount(r, p); err != nil || answer != nil {
		return answer, err
	}
	id, err := h.open(p.name)
	if err != nil {
		return nil, err
	}
	return func(w http.ResponseWriter, r *http.Request) {
		h.progress(w, r, on.repository, id, 0, http.StatusAccepted)
	}, nil
}

// mount answers a POST that names a blob of another package. It is nil, for a
// session to begin instead, if the caller can't pull from there or it has no such
// blob, and doesn't say which.
func (h *handler) mount(r *http.Request, p entry) (origin.Answer, error) {
	q := r.URL.Query()
	from, ok := packageName(q.Get("from"))
	d := digest.Digest(q.Get("mount"))
	if !ok || blob.CheckDigest(d) != nil {
		return nil, nil //nolint:nilnil,nilerr // no mount
	}
	g, cred, refused, err := h.bearer(r, denied)
	if err != nil || refused != nil {
		return refused, err
	}
	if !g.on(from).pull {
		return nil, nil //nolint:nilnil // no mount
	}
	err = h.twin.Packages().Authorise(r.Context(), cred, pkgproj.ViaRegistry, pkgproj.Pull, from)
	if refused, failed := refusal(err); failed != nil || errors.Is(err, pkgdomain.ErrDeclined) {
		return refused, failed
	} else if refused != nil {
		return nil, nil //nolint:nilnil // no mount
	}
	if has, err := h.has(p, from, d); err != nil || !has {
		return nil, err
	}
	if err := h.add(p.name, d); err != nil {
		return nil, err
	}
	return h.created(r, p.repository, blobs, d), nil
}

// session answers a request on an upload: a PATCH or PUT with its bytes, a GET of
// its offset, or a DELETE that cancels it.
func (h *handler) session(w http.ResponseWriter, r *http.Request, on target) {
	var step func(w http.ResponseWriter, r *http.Request, on target, s *session)
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		step = h.offset
	case http.MethodPatch:
		step = h.chunk
	case http.MethodPut:
		step = h.finish
	case http.MethodDelete:
		step = h.cancel
	default:
		notImplemented(w, r)
		return
	}
	h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
		p, refused, err := h.enter(r, on.repository, pkgproj.Publish)
		if err != nil || refused != nil {
			return refused, err
		}
		s, err := h.find(r, p.name, on.reference)
		if err != nil {
			return nil, err
		}
		if s == nil {
			return uploadUnknown, nil
		}
		return func(w http.ResponseWriter, r *http.Request) {
			release, ok := h.turns.take(r.Context(), s.id)
			if !ok {
				uploadInvalid(w, r) // nobody is there to read it
				return
			}
			defer release()
			var err error
			if s.bytes, err = h.twin.Blobs().Resume(s.blob); errors.Is(err, blob.ErrMissing) { // it ended meanwhile
				h.turns.forget(s.id)
				uploadUnknown(w, r)
				return
			} else if err != nil {
				failed(err)(w, r)
				return
			}
			step(w, r, on, s)
		}, nil
	})
}

func (h *handler) offset(w http.ResponseWriter, r *http.Request, on target, s *session) {
	h.progress(w, r, on.repository, s.id, s.bytes.Size(), http.StatusNoContent)
}

func (h *handler) cancel(w http.ResponseWriter, r *http.Request, _ target, s *session) {
	if err := h.end(s); err != nil {
		failed(err)(w, r)
		return
	}
	w.Header().Set("Docker-Upload-Uuid", s.id)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) chunk(w http.ResponseWriter, r *http.Request, on target, s *session) {
	if refused := h.receive(r, s); refused != nil {
		refused(w, r)
		return
	}
	h.progress(w, r, on.repository, s.id, s.bytes.Size(), http.StatusAccepted)
}

// finish takes the last bytes, if there are any, and then the twin again, to
// store the blob if its client may still push and it is what the client says.
// Whatever the answer, the session has ended, but for a digest that is refused
// before the bytes are read.
func (h *handler) finish(w http.ResponseWriter, r *http.Request, on target, s *session) {
	d, refused := parseDigest(r.URL.Query().Get("digest"))
	if refused == nil {
		refused = h.receive(r, s)
	}
	if refused != nil {
		refused(w, r)
		return
	}
	h.origin.Run(w, r, func(r *http.Request) (origin.Answer, error) {
		p, refused, err := h.enter(r, on.repository, pkgproj.Publish)
		switch ref := s.bytes.Ref(); {
		case err != nil:
			return nil, err
		case refused != nil:
		case ref.Digest != d:
			refused = digestInvalid
		default:
			err = errors.Join(h.twin.UseUp(func(tx projection.Tx) error { return blob.Keep(tx, ref) }), h.add(p.name, d))
			refused = h.created(r, on.repository, blobs, d)
		}
		return refused, errors.Join(err, h.close(s))
	})
}

// contentRange is the distribution spec's, which isn't HTTP's: no unit, no total.
var contentRange = regexp.MustCompile(`^([0-9]+)-([0-9]+)$`)

// receive adds a request's body to the upload, through a fixed buffer. The answer
// is a refusal, or nil. What a client that is cut off had sent is kept, for it to
// go on from; a body that isn't as long as it says ends the session, as its bytes
// can't be taken out again.
func (h *handler) receive(r *http.Request, s *session) origin.Answer {
	length := r.ContentLength // -1 if it isn't said
	if said := r.Header.Get("Content-Range"); said != "" {
		m := contentRange.FindStringSubmatch(said)
		if m == nil {
			return rangeInvalid
		}
		start, err := strconv.ParseInt(m[1], 10, 64)
		end, err2 := strconv.ParseInt(m[2], 10, 64)
		if errors.Join(err, err2) != nil || start != s.bytes.Size() || end < start {
			return rangeInvalid
		}
		if length >= 0 && length != end-start+1 {
			return sizeInvalid
		}
		length = end - start + 1
	}
	room := maxLayer - s.bytes.Size()
	if length > room {
		return h.over(s, tooLarge)
	}
	most := room
	if length >= 0 {
		most = length
	}
	body := &sent{from: io.LimitReader(r.Body, most+1)} // one more tells a body that is too long
	n, err := io.Copy(s.bytes, body)
	if body.err == nil && err != nil {
		return failed(err)
	}
	if err := s.bytes.Flush(); err != nil {
		return failed(err)
	}
	switch {
	case err != nil:
		return uploadInvalid
	case length >= 0 && n != length:
		return h.over(s, sizeInvalid)
	case n > room:
		return h.over(s, tooLarge)
	}
	return nil
}

// sent is what a client sends, and what went wrong with that, which is no fault of the twin's.
type sent struct {
	from io.Reader
	err  error
}

func (s *sent) Read(p []byte) (int, error) {
	n, err := s.from.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		s.err = err
	}
	return n, err //nolint:wrapcheck // the client's own
}

// over ends a session with an answer.
func (h *handler) over(s *session, answer origin.Answer) origin.Answer {
	if err := h.end(s); err != nil {
		return failed(err)
	}
	return answer
}

// failed is the answer to a fault of the twin's.
func failed(err error) origin.Answer {
	return failure(http.StatusInternalServerError, codeUnknown, origin.Failure(err))
}

// progress is how far an upload is, and where it goes on. An offset of 0 and of 1
// are the same Range, as distribution has it.
func (h *handler) progress(w http.ResponseWriter, r *http.Request, repository, id string, size int64, status int) {
	w.Header().Set("Location", h.at(r, repository, sessions, id))
	w.Header().Set("Docker-Upload-Uuid", id)
	w.Header().Set("Range", "0-"+strconv.FormatInt(max(size-1, 0), 10))
	w.WriteHeader(status)
}

// created is the answer to a blob or a manifest that is there now.
func (h *handler) created(r *http.Request, repository, kind string, d digest.Digest) origin.Answer {
	location := h.at(r, repository, kind, d.String())
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", location)
		w.Header().Set("Docker-Content-Digest", d.String())
		w.WriteHeader(http.StatusCreated)
	}
}

// at is the address of a path on a repository, on the origin a client uses.
func (h *handler) at(r *http.Request, repository, kind, reference string) string {
	return h.origin.URL(r) + (&url.URL{Path: "/v2/" + repository + "/" + kind + "/" + reference}).EscapedPath()
}

func uploadUnknown(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, codeUploadUnknown, "blob upload unknown to registry")
}

func uploadInvalid(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusBadRequest, codeUploadInvalid, "blob upload invalid")
}

func rangeInvalid(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusRequestedRangeNotSatisfiable, codeRangeInvalid, "invalid content range")
}

func sizeInvalid(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusBadRequest, codeSizeInvalid, "provided length did not match content length")
}

func tooLarge(w http.ResponseWriter, r *http.Request) {
	declined("a layer over 10 GB (K12)")(w, r)
}
