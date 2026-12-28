package story

import "github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"

// Reacts adds actor's reaction to the release, which is published (card 356).
func (s *ReleaseRef) Reacts(actor string, content prdomain.Content) *ReleaseRef {
	s.repo.w.settle()
	s.repo.w.emit(actor, prdomain.ReleaseReactionAdded{Repo: s.repo.name, Release: s.id, Content: content})
	return s
}

// Unreacts takes actor's reaction back.
func (s *ReleaseRef) Unreacts(actor string, content prdomain.Content) *ReleaseRef {
	s.repo.w.settle()
	s.repo.w.emit(actor, prdomain.ReleaseReactionRemoved{Repo: s.repo.name, Release: s.id, Content: content})
	return s
}
