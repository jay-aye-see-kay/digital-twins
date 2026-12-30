package story

import "github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"

// Card 092: an issue opened with a type, and an issue deleted or
// transferred.

// WithType opens the issue with one of the owner's issue types, by name (the
// opener needs triage).
func (i *Issue) WithType(name string) *Issue {
	if i.w.staged(i, "Issue.WithType") {
		i.opened.Type = name
	}
	return i
}

// Delete deletes a plain issue (the actor needs admin). The handle is no
// use afterwards.
func (i *Issue) Delete() {
	i.do(func() prdomain.IssueEvent { return prdomain.IssueDeleted{Repo: i.repo, Number: i.number} })
}

// TransferTo moves a plain issue to another repository of the same owner,
// "owner/name", and returns it there, with the target's next number.
func (i *Issue) TransferTo(repo string) *Issue {
	i.w.settle()
	number := i.w.nextNumber(repo)
	i.do(func() prdomain.IssueEvent { return prdomain.IssueTransferred{Repo: i.repo, Number: i.number, To: repo} })
	return &Issue{w: i.w, repo: repo, number: number, actor: i.actor, created: true}
}
