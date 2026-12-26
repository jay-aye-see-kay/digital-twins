# The example reviewer's test passes from Go's cache when only the example changed

`TestReviewerAppOnAWallClock` (`cmd/github-twin/example_reviewer_test.go`) builds `examples/reviewer` with `go build` and runs it, so Go doesn't know that the test reads it. After a change to `examples/reviewer/main.go` alone, `mise run t -- ./cmd/github-twin` prints a cached `ok` (seen, card 289). `examples/reviewer/app` has tests of its own, and so has less to hide.

One line closes it, in `startReviewer`: `testinput.Built(t, "github.com/jay-aye-see-kay/digital-twins/examples/reviewer")`. Card 289 left it, being about scripts.
