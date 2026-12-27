package registry

import (
	"errors"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
)

// Dist-tags, one at a time (docs/npm.md, "Dist-tags"). The list is in reads.go.

// maxTagBody is the most that is read of a body that has to be a version.
const maxTagBody = 4 << 10

// tagsUpdated is what npm's registry said of either when its source was public [S].
const tagsUpdated = `{"ok":"dist-tags updated"}`

// setDistTag is the ID of the operation whose body is needed.
const setDistTag = "setDistTag"

// oneTag is asked for what is only written (O016).
func oneTag(*request) (answer, error) {
	return with(http.Header{"Allow": {"PUT, DELETE"}}, says(http.StatusMethodNotAllowed, `{"code":"MethodNotAllowedError","message":"GET is not allowed"}`)), nil
}

func (h *Handler) setTag(r *request) (answer, error) {
	if refused, err := h.enter(r, changing); err != nil || refused != nil {
		return refused, err
	}
	version, ok := text(r.body)
	if !ok {
		return invalid("a dist-tag is put on a version, sent as a JSON string")()
	}
	return h.move(r, pkgdomain.DistTagSet{Package: r.Params["package"], Tag: r.Params["tag"], Version: version})
}

func (h *Handler) removeTag(r *request) (answer, error) {
	if refused, err := h.enter(r, changing); err != nil || refused != nil {
		return refused, err
	}
	return h.move(r, pkgdomain.DistTagRemoved{Package: r.Params["package"], Tag: r.Params["tag"]})
}

// move makes a change of a dist-tag. One that is so already is answered as one that is
// made, and records nothing.
func (h *Handler) move(r *request, p eventlog.Payload) (answer, error) {
	if err := h.twin.Append(r.token.User, p); err != nil && !errors.Is(err, pkgdomain.ErrUnchanged) {
		return h.refusal(err, subject{name: r.Params["package"], tag: r.Params["tag"]})
	}
	return says(http.StatusCreated, tagsUpdated), nil
}
