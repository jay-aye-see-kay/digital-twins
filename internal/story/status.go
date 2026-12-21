package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// StatusRef is a commit status being posted (card 139):
// w.Repo("acme/api").Status(sha, "ci/build").By("alice").Pending(). Who
// posts it is any actor with the right (a user with write, or an App's bot
// with statuses write); nothing about it is a particular CI system's.
type StatusRef struct {
	repo        *RepoRef
	actor       string
	sha         string
	context     string
	description *string
	targetURL   *string
}

// Status starts a status on a commit for a context. The repository's actor
// posts it unless By says otherwise.
func (r *RepoRef) Status(sha, context string) *StatusRef {
	return &StatusRef{repo: r, actor: r.actor, sha: sha, context: context}
}

// By sets who posts it.
func (s *StatusRef) By(actor string) *StatusRef {
	s.actor = actor
	return s
}

// Description sets the status's description.
func (s *StatusRef) Description(d string) *StatusRef {
	s.description = &d
	return s
}

// TargetURL sets the link the status points at.
func (s *StatusRef) TargetURL(u string) *StatusRef {
	s.targetURL = &u
	return s
}

// Pending posts it pending.
func (s *StatusRef) Pending() *RepoRef { return s.post(prdomain.StatusPending) }

// Success posts it successful.
func (s *StatusRef) Success() *RepoRef { return s.post(prdomain.StatusSuccess) }

// Failure posts it failed.
func (s *StatusRef) Failure() *RepoRef { return s.post(prdomain.StatusFailure) }

// Error posts it errored.
func (s *StatusRef) Error() *RepoRef { return s.post(prdomain.StatusError) }

func (s *StatusRef) post(state prdomain.StatusState) *RepoRef {
	s.repo.w.settle()
	s.repo.w.emit(s.actor, prdomain.StatusPosted{
		Repo: s.repo.name, SHA: s.sha, State: state, Context: s.context, Description: s.description, TargetURL: s.targetURL,
	})
	return s.repo
}
