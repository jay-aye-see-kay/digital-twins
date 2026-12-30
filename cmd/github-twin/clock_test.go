package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestAMonthAndThenRealTime: a month is told on a simulated clock, by a comment a day, with
// nothing sent but on request; then the clock is let run from there, and the twin tells the App
// of what comes next by itself.
func TestAMonthAndThenRealTime(t *testing.T) {
	t.Parallel()
	heard := make(chan string, 100)
	app := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { heard <- r.Header.Get("X-Github-Event") }))
	defer app.Close()
	addr, _, stop := runInBackground(t, "--seed-file", reviewerSeed(t, app.URL))
	twin, comments := "http://"+addr+"/__control/", "http://"+addr+"/repos/"+world.RepoLedger+"/issues/1/comments"
	type clock struct {
		Now     time.Time
		Running bool
	}
	comment := func(body string) (at time.Time) {
		var made struct {
			CreatedAt time.Time `json:"created_at"`
		}
		request(t, http.MethodPost, comments, world.Token(world.Alice), fmt.Sprintf(`{"body":%q}`, body), http.StatusCreated, &made)
		return made.CreatedAt
	}
	const days = 30
	first := comment("Day 1")
	for day := 2; day <= days; day++ {
		request(t, http.MethodPost, twin+"clock", "", `{"advance":"24h"}`, http.StatusOK, nil)
		if at := comment(fmt.Sprint("Day ", day)); at.Sub(first).Round(time.Hour) != time.Duration(day-1)*24*time.Hour {
			t.Errorf("day %d is %s after the first", day, at.Sub(first))
		}
	}
	request(t, http.MethodPost, twin+"webhooks/deliver", "", "", http.StatusOK, nil)
	if len(heard) != days {
		t.Errorf("the App heard %d times of the month", len(heard))
	}

	var from, now clock
	request(t, http.MethodPost, twin+"clock", "", `{"run":true}`, http.StatusOK, &from)
	if since := from.Now.Sub(first); !from.Running || since < (days-1)*24*time.Hour || since > days*24*time.Hour {
		t.Errorf("it runs from %+v, and the month began at %s", from, first)
	}
	if at := comment("Now"); at.Before(from.Now) || at.Sub(from.Now) > time.Minute {
		t.Errorf("a comment at %s, and it runs from %s", at, from.Now)
	}
	request(t, http.MethodPost, twin+"webhooks/wait", "", "", http.StatusOK, nil)
	if len(heard) != days+1 {
		t.Errorf("the App heard %d times", len(heard))
	}
	awaited(t, func() bool {
		request(t, http.MethodGet, twin+"clock", "", "", http.StatusOK, &now)
		return now.Now.After(from.Now.Add(time.Second))
	})
	if err := stop(); err != nil {
		t.Error(err)
	}
	for range days + 1 {
		if name := <-heard; !strings.HasPrefix(name, "issue_comment") {
			t.Errorf("the App heard of %s", name)
		}
	}
}
