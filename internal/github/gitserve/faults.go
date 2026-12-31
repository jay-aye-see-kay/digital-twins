package gitserve

import (
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
)

// fault counts the request against the fault rules, holding the twin and before
// the caller is known (docs/faults.md#git). It reports whether a rule has
// answered in place of git. A cut_off hasn't: git serves the request, a push
// included, and the answer is cut when it is sent (buffer.writeTo).
func (h *Handler) fault(w *buffer, r *http.Request, req Request) (answered bool) {
	rule := h.twin.MatchFault(r.Context(), faults.Request{
		Method: r.Method, Path: r.URL.Path,
		Git: &faults.GitMatch{Repo: req.Repo, Request: faults.GitRequest(req.Rest)},
	})
	if rule == nil {
		return false
	}
	if rule.Effect == faults.CutOff {
		n := rule.BytesOr()
		w.cutAt = &n
		return false
	}
	// believed: the status alone, with no body. Git prints a text/plain body as
	// "remote: ...", and none is known for a 502, 503 or 504 of GitHub's.
	w.WriteHeader(rule.StatusOr())
	return true
}
