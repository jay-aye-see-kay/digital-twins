package main

import (
	"os"
	"os/exec"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/testinput"
)

// TestReviewBotsOwnTests is examples/review-bot as a consumer in TypeScript has it: Node runs the
// bot's own tests, which set a world up by requests, take a snapshot, and start each scenario from
// that. Offline and believed, no recording:
// https://docs.github.com/en/rest/pulls/reviews#create-a-review-for-a-pull-request
func TestReviewBotsOwnTests(t *testing.T) {
	t.Parallel()
	node := flakeTool(t, "node")
	testinput.Files(t, "../../examples/review-bot")
	addr, _, stop := runInBackground(t)
	cmd := exec.CommandContext(t.Context(), node, "--test", "../../examples/review-bot/bot.test.ts") //nolint:gosec // G204: the flake's node
	cmd.Env = append(os.Environ(), "TWIN=http://"+addr)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if err := stop(); err != nil {
		t.Error(err)
	}
}
