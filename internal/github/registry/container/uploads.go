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
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/registry"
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

// uploads are the sessions, and the blobs that no manifest names yet. They are
// transport state: in memory, gone with the process, and not in the log.
type uploads struct {
	random *rng.Source // drawn from holding the twin

	mu       sync.Mutex
	sessions map[string]*session
	// unnamed are the blobs uploaded or mounted to each package, until a manifest
	// of it names them.
	unnamed map[pkgdomain.Name]map[digest.Digest]bool
}

// session is an upload in progress. What isn't fixed is only for who has the
// turn.
type session struct {
	id   string
	name pkgdomain.Name
	// turn has room for one request: another on the same upload waits, so it
	// finds the offset the first one left, cut off or not.
	turn  chan struct{}
	bytes *blob.Upload
	ended bool
}

func newUploads(random *rng.Source) *uploads {
	return &uploads{
		random:   random.Fork("container uploads"),
		sessions: map[string]*session{}, unnamed: map[pkgdomain.Name]map[digest.Digest]bool{},
	}
}

// begin makes a session. Call it holding the twin, for the random source.
func (u *uploads) begin(n pkgdomain.Name, bytes *blob.Upload) *session {
	s := &session{
		id: fmt.Sprintf("%016x%016x", u.random.Uint64(), u.random.Uint64()), name: n,
		turn: make(chan struct{}, 1), bytes: bytes,
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.sessions[s.id] = s
	return s
}

// find is a package's session, or nil.
func (u *uploads) find(n pkgdomain.Name, id string) *session {
	u.mu.Lock()
	defer u.mu.Unlock()
	if s := u.sessions[id]; s != nil && s.name == n {
		return s
	}
	return nil
}

// end forgets a session and removes what it wrote, unless that was committed.
// The caller has the turn.
func (u *uploads) end(s *session) {
	s.ended = true
	s.bytes.Cancel()
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.sessions, s.id)
}

// add gives a package a blob that no manifest of it names yet.
func (u *uploads) add(n pkgdomain.Name, d digest.Digest) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.unnamed[n] == nil {
		u.unnamed[n] = map[digest.Digest]bool{}
	}
	u.unnamed[n][d] = true
}

func (u *uploads) has(n pkgdomain.Name, d digest.Digest) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.unnamed[n][d]
}

// named is that a manifest of the package now names the blobs, so the projection
// answers for them.
func (u *uploads) named(n pkgdomain.Name, refs []blob.Ref) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, r := range refs {
		delete(u.unnamed[n], r.Digest)
	}
}

// take waits for the turn, and is false if the request ended first. The one that
// has it is reading from its client, whose end is the turn's.
func (s *session) take(ctx context.Context) bool {
	select {
	case s.turn <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *session) release() { <-s.turn }

// begin answers a POST: a mount if it asks for one that can be, or a new session.
func (h *handler) begin(r *http.Request, on target) (registry.Answer, error) {
	p, refused, err := h.enter(r, on.repository, pkgproj.Publish)
	if err != nil || refused != nil {
		return refused, err
	}
	if answer, err := h.mount(r, p); err != nil || answer != nil {
		return answer, err
	}
	store, err := h.twin.Blobs()
	if err != nil {
		return nil, fmt.Errorf("begin an upload: %w", err)
	}
	bytes, err := store.Upload()
	if err != nil {
		return nil, fmt.Errorf("begin an upload: %w", err)
	}
	s := h.uploads.begin(p.name, bytes)
	return func(w http.ResponseWriter, r *http.Request) {
		h.progress(w, r, on.repository, s.id, 0, http.StatusAccepted)
	}, nil
}

// mount answers a POST that names a blob of another package. It is nil, for a
// session to begin instead, if the caller can't pull from there or it has no such
// blob, and doesn't say which.
func (h *handler) mount(r *http.Request, p entry) (registry.Answer, error) {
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
	h.uploads.add(p.name, d)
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
	h.origin.Run(w, r, func(r *http.Request) (registry.Answer, error) {
		p, refused, err := h.enter(r, on.repository, pkgproj.Publish)
		if err != nil || refused != nil {
			return refused, err
		}
		s := h.uploads.find(p.name, on.reference)
		if s == nil {
			return uploadUnknown, nil
		}
		return func(w http.ResponseWriter, r *http.Request) {
			if !s.take(r.Context()) {
				uploadInvalid(w, r) // nobody is there to read it
				return
			}
			defer s.release()
			if s.ended {
				uploadUnknown(w, r)
				return
			}
			step(w, r, on, s)
		}, nil
	})
}

func (h *handler) offset(w http.ResponseWriter, r *http.Request, on target, s *session) {
	h.progress(w, r, on.repository, s.id, s.bytes.Size(), http.StatusNoContent)
}

func (h *handler) cancel(w http.ResponseWriter, _ *http.Request, _ target, s *session) {
	h.uploads.end(s)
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
	h.origin.Run(w, r, func(r *http.Request) (registry.Answer, error) {
		defer h.uploads.end(s)
		p, refused, err := h.enter(r, on.repository, pkgproj.Publish)
		if err != nil || refused != nil {
			return refused, err
		}
		if err := s.bytes.Commit(d); errors.Is(err, blob.ErrMismatch) {
			return digestInvalid, nil
		} else if err != nil {
			return nil, fmt.Errorf("end an upload: %w", err)
		}
		h.uploads.add(p.name, d)
		return h.created(r, on.repository, blobs, d), nil
	})
}

// contentRange is the distribution spec's, which isn't HTTP's: no unit, no total.
var contentRange = regexp.MustCompile(`^([0-9]+)-([0-9]+)$`)

// receive adds a request's body to the upload, through a fixed buffer. The answer
// is a refusal, or nil. What a client that is cut off had sent is kept, for it to
// go on from; a body that isn't as long as it says ends the session, as its bytes
// can't be taken out again.
func (h *handler) receive(r *http.Request, s *session) registry.Answer {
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
		h.uploads.end(s)
		return tooLarge
	}
	most := room
	if length >= 0 {
		most = length
	}
	n, err := io.Copy(s.bytes, io.LimitReader(r.Body, most+1)) // one more tells a body that is too long
	switch {
	case errors.Is(err, blob.ErrStore):
		h.uploads.end(s)
		return failure(http.StatusInternalServerError, codeUnknown, "twin error: "+err.Error())
	case err != nil:
		return uploadInvalid
	case length >= 0 && n != length:
		h.uploads.end(s)
		return sizeInvalid
	case n > room:
		h.uploads.end(s)
		return tooLarge
	}
	return nil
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
func (h *handler) created(r *http.Request, repository, kind string, d digest.Digest) registry.Answer {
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
