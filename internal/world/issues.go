package world

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
)

// The base world's plain issues (card 089, docs/base-world.md#plain-issues): a
// few, told among the last pull requests, numbered after each repository's
// pull requests (the counter is shared) so that no pull request's number or
// story moved, in the public repository and the private one, so the issue
// list mixes the two and a viewer who can't read ops sees none of its
// issues.

// api#13 is a plain issue after api#12: erin, who can only read, reports a
// bug; bob confirms it, alice labels, assigns and milestones it, and erin
// reacts. It is closed later (late).
func (p *pulls) apiIssue13() {
	p.hour(time.May, 19, 10, 0)
	p.issue13 = p.api(Erin).OpenIssue(Erin, "The health check answers 405 to HEAD").
		Body("Our load balancer probes with `HEAD /healthz`, and every probe fails.")
	p.issue13.Number()
	p.hour(time.May, 19, 11, 0)
	p.issue13.By(Bob).Comment("Confirmed: the router only sends GET to the handler.")
	p.issue13.By(Alice).Label("bug").Assign(Bob).Milestone(p.v11.Number())
	p.issue13.By(Erin).React(prdomain.ThumbsUp)
}

// api#14 is dana's question, after the pull requests: mia (maintain) labels
// it, and it stays open, unassigned.
func (p *pulls) apiIssue14() {
	p.hour(time.May, 21, 9, 30)
	is := p.api(Dana).OpenIssue(Dana, "Document the rate limits").Body("What should a client expect before it is throttled?")
	is.Number()
	p.hour(time.May, 21, 10, 0)
	is.By(Mia).Label("docs")
}

// ops#4 is a plain issue in the private repository: tom (triage) opens it,
// alice comments, and tom closes it as not planned.
func (p *pulls) opsIssue4() {
	p.hour(time.May, 28, 12, 0)
	is := p.ops(Tom).OpenIssue(Tom, "Renew the staging certificate by hand")
	is.Number()
	p.hour(time.May, 28, 12, 30)
	is.By(Alice).Comment("The rotation script in ops#3 will cover staging too.")
	p.hour(time.May, 28, 13, 0)
	is.By(Tom).Close(prdomain.NotPlanned)
}
