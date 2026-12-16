package lab

import "time"

const diffsChapter = "diffs"

// reviewSource attributes the lab's review submissions to the operation that
// caused each act, as captured by the scripts. A submission event also models
// replies, standalone comments and submitting pending reviews: its payload or
// type alone cannot tell replay which operation owns it. Times identify acts
// within a chapter, not requests to be matched by time during replay.
// tell fails closed if a new submission is not attributed here.
func reviewSource(chapter string, at time.Time) string {
	const (
		create  = "pulls/create-review"
		comment = "pulls/create-review-comment"
		reply   = "pulls/create-reply-for-review-comment"
		submit  = "pulls/submit-review"
	)
	switch chapter {
	case "pr-bumps":
		switch at {
		case at29(3, 51, 28), at29(3, 52, 32), at29(3, 52, 52), at29(3, 52, 59):
			return create
		case at29(3, 51, 35):
			return reply
		}
	case "review-decision":
		switch at {
		case at29(3, 51, 46), at29(3, 51, 53), at29(3, 52, 0), at29(3, 52, 7), at29(3, 52, 14), at29(3, 52, 33), at29(3, 52, 48), at29(3, 53, 21), at29(3, 53, 28):
			return create
		}
	case "bump-timing":
		switch at {
		case at29(3, 56, 17), at29(3, 58, 35), at29(3, 59, 5), at29(3, 59, 10), at29(3, 59, 16), at29(3, 59, 29), at29(4, 0, 12):
			return create
		case at29(3, 56, 54):
			return reply
		}
	case diffsChapter:
		if at.Equal(dec1(21, 23)) {
			return create
		}
	case "merge-gate":
		if at.Equal(dec2(4, 3, 2)) {
			return create
		}
	case "merge-ok":
		if at.Equal(dec2(4, 5, 44)) || at.Equal(dec2(4, 6, 41)) {
			return create
		}
	case "review-extras":
		switch at {
		case dec2(4, 9, 11):
			return submit
		case dec2(4, 9, 25), dec2(4, 9, 38):
			return comment
		case dec2(4, 10, 13):
			return create
		}
	}
	return ""
}
