package server

import (
	"errors"
	"io"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/origin"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

// omittedFilesHeader says which files GitHub's archive has and the twin's hasn't, as REST's
// X-Twin-Omitted-Fields does of a body.
const omittedFilesHeader = "X-Twin-Omitted-Files"

// linkServer answers links that REST gives, to logs (logDownloads) and artifacts
// (artifactDownloads). On GitHub that is another host's work, so it asks for no
// credential, spends no budget and has none of the API's headers. The twin is held to see
// where the link leads, and not while that is read and sent, which can take as long as
// its reader does.
type linkServer struct {
	twin *twin.Twin
	in   *injector
	// what is what a link leads to, such as a log, and answer decides on it, holding the
	// twin.
	what   string
	answer origin.Decide
}

// logDownloads answers the links that a job's logs and a run's archive are had from
// (docs/actions.md#logs).
type logDownloads struct {
	twin  *twin.Twin
	links joblog.Links
}

// download is what a link leads to.
type download struct {
	contentType, omitted string
	parts                []joblog.Part
	write                func(w io.Writer) error
}

// held is the origin that answers in two steps.
func held(t *twin.Twin) origin.Origin { return origin.Origin{Twin: t, Fail: failTwin} }

func (l *linkServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		linkRefused(w, http.StatusMethodNotAllowed, l.what+" is read with GET")
		return
	}
	freq := faultRequest(r, false)
	held(l.twin).Run(w, r, func(r *http.Request) (origin.Answer, error) { //nolint:contextcheck // the request carries it
		n, err := countOf(l.twin)()
		if err != nil {
			return nil, err
		}
		id := requestID(n)
		buf := origin.NewBuffer()
		r, faulted, err := l.in.inject(buf, r, freq, id)
		if err != nil {
			return nil, err
		}
		if rule, ok := faults.Deferred(r.Context()); ok {
			faults.Write(buf, rule, faults.Request{Now: l.twin.Clock().Now(), RequestID: id})
			faulted = true
		}
		if faulted {
			githubHeaders(buf.Head, r, buf.Status, false, n)
			return buf.Send, nil
		}
		return l.answer(r)
	})
}

// errLink means a link isn't one of the twin's as it was made, or its minute is over.
var errLink = errors.New("this link isn't good, or has expired: links last a minute, so ask the API for another")

// answer is the log that a link leads to, or why it isn't there.
func (l *logDownloads) answer(r *http.Request) (origin.Answer, error) {
	d, err := l.follow(r)
	if err != nil {
		return func(w http.ResponseWriter, _ *http.Request) { l.refuse(w, err) }, nil //nolint:nilerr // a refusal is an answer
	}
	return func(w http.ResponseWriter, r *http.Request) { l.send(w, r, d) }, nil
}

// follow finds what a link leads to, holding the twin. What there is may have changed
// since the link was given.
func (l *logDownloads) follow(r *http.Request) (*download, error) {
	now := l.twin.Clock().Now()
	t, ok := l.links.Good(r.URL.Path, r.URL.Query(), now)
	if !ok {
		return nil, errLink
	}
	if t.Run != 0 {
		jobs, over, err := l.twin.Pulls().RunLogs(r.Context(), t.Run, t.Attempt)
		if err != nil {
			return nil, err //nolint:wrapcheck // refuse asks which it is
		}
		files, err := joblog.Archive(jobs, over, now)
		if err != nil {
			return nil, err //nolint:wrapcheck // as above
		}
		d := &download{contentType: "application/zip", omitted: joblog.Omitted, write: func(w io.Writer) error {
			return joblog.WriteArchive(w, l.twin.Blobs().Source, files)
		}}
		for _, f := range files {
			d.parts = append(d.parts, f.Parts...)
		}
		return d, nil
	}
	job, err := l.twin.Pulls().JobLog(r.Context(), t.Job)
	if err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	var parts []joblog.Part
	if t.Step != 0 {
		parts, err = joblog.Step(job, t.Step, now)
	} else {
		parts, err = joblog.Job(job, now)
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	return &download{contentType: "text/plain; charset=utf-8", parts: parts, write: func(w io.Writer) error {
		return joblog.Write(w, l.twin.Blobs().Source, parts)
	}}, nil
}

func (l *logDownloads) refuse(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errLink):
		linkRefused(w, http.StatusForbidden, err.Error())
	case errors.Is(err, prproj.ErrNotFound), errors.Is(err, joblog.ErrNone), errors.Is(err, joblog.ErrExpired), errors.Is(err, joblog.ErrUntold):
		linkRefused(w, http.StatusNotFound, "the log is gone since the link to it was made: "+err.Error())
	default:
		writeTwinError(w, err)
	}
}

// send writes a log without holding the twin. An answer that can't be ended is cut off,
// so that nobody takes it for whole.
func (l *logDownloads) send(w http.ResponseWriter, r *http.Request, d *download) {
	if err := joblog.Check(l.twin.Blobs().Source, d.parts); err != nil {
		writeTwinError(w, err)
		return
	}
	w.Header().Set("Content-Type", d.contentType)
	if d.omitted != "" {
		w.Header().Set(omittedFilesHeader, d.omitted)
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if err := d.write(w); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func linkRefused(w http.ResponseWriter, status int, why string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, why+"\n")
}
