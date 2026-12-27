package control_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

const fixesAll = `{"start_after":5,"run_for":30,"outcome":{"verdict":"fixed"}}`

// TestToyGoesOnAfterARefusal: a runner rule ends a job as the service never has it end.
// The twin drops that, says so wherever somebody looks, does what is due after it, and
// loads to the same bytes.
func TestToyGoesOnAfterARefusal(t *testing.T) {
	t.Parallel()
	going := eventlog.Refusals{GoOn: true}
	w := newWorkshopThat(t, going, manualAt(t, repairsStart()), "")
	w.rule(fixesAll)
	w.want(201, ``, "POST", "/repairs/"+cursed, "")
	w.advance("1s")
	w.want(201, ``, "POST", "/repairs/front", "")
	w.advance("1h")
	if got := strings.Join(w.story(), ", "); got != "0: 2 asked cursed, 1: 3 asked front, 5: 2 begun by rule 1, 6: 3 begun by rule 1, 36: 3 fixed" {
		t.Errorf("the log tells %s", got)
	}
	status := w.want(200, `"dropped":0,"random_seed":7,"broken":null,"refused_own":1}`, "GET", "/_twin/status", "")
	if !strings.Contains(status, `"next_due":null`) {
		t.Errorf("what was refused is due still: %s", status)
	}
	refused := w.want(200, `{"dropped":[],"refused_own":[{"after":5,"event":{"seq":0,"at":"2026-01-01T00:00:35Z","refused":"event 6 (repair_ended): not allowed: the cursed door is never fixed","actor":"mender","type":"repair_ended","payload":{"repair":2,"verdict":"fixed"}}}]}`,
		"GET", "/_twin/dropped", "")
	w.want(200, ``, "POST", "/_twin/events", `{"actor":"owner","type":"repair_ended","payload":{"repair":2,"verdict":"broken"}}`)

	saved := w.want(200, `"refused":"event 6`, "GET", "/_twin/events", "")
	for _, at := range []time.Time{repairsStart(), w.Status().Clock.Now} {
		again := newWorkshopThat(t, going, manualAt(t, at), saved)
		again.want(200, ``, "POST", "/_twin/clock", fmt.Sprintf(`{"set":%q}`, w.Status().Clock.Now.Format(time.RFC3339)))
		for path, want := range map[string]string{"/_twin/events": saved, "/_twin/dropped": refused} {
			if got := again.want(200, "", "GET", path, ""); got != want {
				t.Errorf("loaded at %s, GET %s:\n%s\nwant\n%s", at, path, got, want)
			}
		}
	}
	w.want(400, `leave the line out`, "POST", "/_twin/events", strings.Replace(strings.Split(saved, "\n")[5], `"seq":0,`, "", 1))
}

// TestToyBreaksInATest: a twin that isn't told to go on breaks, so that the test of it
// fails. Its log can still be had, and loads.
func TestToyBreaksInATest(t *testing.T) {
	t.Parallel()
	w := manualWorkshop(t)
	w.rule(fixesAll)
	w.want(201, ``, "POST", "/repairs/"+cursed, "")
	w.want(500, `the cursed door is never fixed`, "POST", "/_twin/clock", `{"advance":"1h"}`)
	w.want(500, `the twin is broken`, "GET", "/repairs/2", "")
	saved := w.want(200, `"type":"repair_begun"`, "GET", "/_twin/events", "")
	if again := newWorkshop(t, manualAt(t, repairsStart()), saved); again.Status().Broken != nil {
		t.Errorf("before what broke it: %v", again.Status().Broken)
	}
	if err := w.Status().Broken; !errors.Is(err, eventlog.ErrOwnRefused) {
		t.Errorf("broken by %v", err)
	}
}
