package rest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/joblog"
)

// noStore is why a twin can't serve what it was told.
const noStore = "logs and artifacts, by a twin that was made without a blob store"

// The forms that a job's log and its environment have.
const (
	formJSON = "application/json"
	formText = "text/plain"
	formHTML = "text/html"
)

// form is which of some forms the request asks for: "using Accept header or file
// extension". Of several that it accepts, it is the one it would rather have, and then
// the first. One that accepts none of them gets the first form (believed).
func (x *exchange) form(forms ...string) string {
	for extension, form := range map[string]string{"-as-txt": formText, "-as-html": formHTML} {
		if strings.HasSuffix(strings.TrimSuffix(x.op.id, "-in-build"), extension) {
			return form
		}
	}
	best, most := forms[0], 0.0
	for accepted := range strings.SplitSeq(strings.Join(x.asked.Header.Values("Accept"), ","), ",") {
		media, params, _ := strings.Cut(accepted, ";")
		media = strings.ToLower(strings.TrimSpace(media))
		weight := 1.0
		if _, q, ok := strings.Cut(strings.ReplaceAll(params, " ", ""), "q="); ok {
			weight, _ = strconv.ParseFloat(q, 64) // what isn't a number is 0
		}
		if slices.Contains(forms, media) && weight > most {
			best, most = media, weight
		}
	}
	return best
}

// log is the job of the path and the parts of its log so far.
func (s *service) log(ctx context.Context) (located, []joblog.Part, error) {
	l, err := s.command(ctx)
	if err != nil {
		return l, nil, err
	}
	if s.Blobs == nil {
		return l, nil, exchangeFrom(ctx).notImplemented(noStore)
	}
	got, err := s.Read.Builds.Log(ctx, l.job.ID)
	if err != nil {
		return l, nil, err //nolint:wrapcheck // it says what it is
	}
	parts := make([]joblog.Part, len(got))
	for i, p := range got {
		parts[i] = joblog.Part{Digest: p.Digest, Size: p.Size, At: p.WrittenAt}
	}
	return l, parts, nil
}

// jobLog answers a job's log in each of its forms. What it holds the twin for is which
// parts the log has. They are read and sent afterwards, and nothing that is told
// meanwhile changes them.
func (s *service) jobLog(ctx context.Context) error {
	x := exchangeFrom(ctx)
	l, parts, err := s.log(ctx)
	if err != nil {
		return err
	}
	form := x.form(formJSON, formText, formHTML)
	if asked := x.asked.Header.Get("Range"); asked != "" {
		return s.logTail(x, parts, asked)
	}
	url := l.api + "/jobs/" + l.job.UUID + "/log"
	x.after = func(w http.ResponseWriter, r *http.Request) {
		log := joblog.NewReader(s.Blobs, parts, 0)
		defer log.Close() //nolint:errcheck // it reads
		if form == formHTML {
			s.logAsHTML(x, w, r, parts)
			return
		}
		w.Header().Set("Content-Type", form+"; charset=utf-8")
		if form == formText {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.FormatInt(joblog.Size(parts), 10))
		}
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		if form == formText {
			_, err := io.Copy(w, log)
			whole(err)
			return
		}
		whole(joblog.WriteJSON(w, url, parts, log))
	}
	return nil
}

// whole cuts off an answer that couldn't be written to its end, so that nobody takes it
// for one that was.
func whole(err error) {
	if err != nil {
		panic(http.ErrAbortHandler)
	}
}

func (s *service) logAsHTML(x *exchange, w http.ResponseWriter, r *http.Request, parts []joblog.Part) {
	log := joblog.NewReader(s.Blobs, parts, 0)
	control, err := joblog.Control(log)
	_ = log.Close() // it reads
	if err == nil && control != "" {
		err = x.notImplemented("a log as HTML that has " + control + ": the page says that Buildkite's terminal-to-html renders it, and not what it makes of that. The other forms have it as it was written")
	}
	if err != nil {
		failed(context.WithValue(r.Context(), exchangeKey{}, x), w, r, err)
		return
	}
	w.Header().Set("Content-Type", formHTML+"; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	log = joblog.NewReader(s.Blobs, parts, 0)
	defer log.Close() //nolint:errcheck // it reads
	whole(joblog.WriteHTML(w, log))
}

// logTail answers a request for the last bytes of a log. "Only suffix ranges (bytes=-N)
// are supported", and only with Accept: text/plain, which the page's 400 asks for even of
// log.txt.
func (s *service) logTail(x *exchange, parts []joblog.Part, asked string) error {
	const bad = http.StatusBadRequest
	if !slices.ContainsFunc(strings.Split(strings.Join(x.asked.Header.Values("Accept"), ","), ","), func(accepted string) bool {
		media, _, _ := strings.Cut(accepted, ";")
		return strings.EqualFold(strings.TrimSpace(media), formText)
	}) {
		return x.fail(bad, "Range requests are only supported with Accept: text/plain")
	}
	suffix, ok := strings.CutPrefix(asked, "bytes=-")
	n, err := strconv.ParseInt(suffix, 10, 64) // the largest there is, of a number that is larger
	if !ok || err != nil && !errors.Is(err, strconv.ErrRange) || n <= 0 || strings.HasPrefix(suffix, "+") {
		return x.fail(bad, "Only suffix byte ranges, such as bytes=-100, are supported")
	}
	size := joblog.Size(parts)
	if size == 0 {
		return x.fail(http.StatusRequestedRangeNotSatisfiable, "The job log is empty")
	}
	n = min(n, size)
	x.after = func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", formText+"; charset=utf-8")
		h.Set("Accept-Ranges", "bytes")
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", size-n, size-1, size))
		h.Set("Content-Length", strconv.FormatInt(n, 10))
		w.WriteHeader(http.StatusPartialContent)
		if r.Method == http.MethodHead {
			return
		}
		log := joblog.NewReader(s.Blobs, parts, size-n)
		defer log.Close() //nolint:errcheck // it reads
		_, err := io.Copy(w, log)
		whole(err)
	}
	return nil
}

// jobLogSize answers a HEAD of the log, whose Content-Length is "the total size of the
// raw stored log bytes", whatever form is asked for.
func (s *service) jobLogSize(ctx context.Context) error {
	x := exchangeFrom(ctx)
	_, parts, err := s.log(ctx)
	if err != nil {
		return err
	}
	form := x.form(formJSON, formText, formHTML)
	x.after = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", form+"; charset=utf-8")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.FormatInt(joblog.Size(parts), 10))
		w.WriteHeader(http.StatusOK)
	}
	return nil
}
