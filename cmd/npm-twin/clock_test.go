package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// TestAMonthAndThenRealTime: a month of downloads is told on a simulated clock, by downloading;
// then the clock is let run from there, which leaves the days as they were told.
func TestAMonthAndThenRealTime(t *testing.T) {
	t.Parallel()
	s := serveCommand(t, "--seed-file", exampleWorld, "--clock-start", "2027-01-01T08:00:00Z") // after all that the world counted
	const days = 30
	want := make([]int, 0, days)
	for day := range days {
		want = append(want, 1+day%3)
		for range want[day] {
			if status, body := get(t, s.registry+"/acme-cli/-/acme-cli-1.0.0.tgz"); status != http.StatusOK {
				t.Fatalf("%d %s", status, body)
			}
		}
		s.harness(http.MethodPost, "clock", `{"advance":"24h"}`)
	}

	type clock struct {
		Now     time.Time `json:"now"`
		Running bool      `json:"running"`
	}
	read := func(method, body string) (c clock) {
		if err := json.Unmarshal([]byte(s.harness(method, "clock", body)), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	from := read(http.MethodPost, `{"run":true}`)
	if day := from.Now.Format(time.DateOnly); !from.Running || day != "2027-01-31" {
		t.Errorf("it runs from %+v", from)
	}
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	for read(http.MethodGet, "").Now.Before(from.Now.Add(2 * time.Second)) {
		if ctx.Err() != nil {
			t.Fatal("it doesn't run")
		}
	}
	var month struct {
		Start     string `json:"start"`
		End       string `json:"end"`
		Downloads []struct {
			Downloads int `json:"downloads"`
		} `json:"downloads"`
	}
	_, body := get(t, s.downloads+"/downloads/range/last-month/acme-cli")
	if err := json.Unmarshal([]byte(body), &month); err != nil {
		t.Fatal(err)
	}
	if month.Start != "2027-01-01" || month.End != "2027-01-30" || len(month.Downloads) != days {
		t.Fatalf("the month is %s", body)
	}
	for day, n := range want {
		if got := month.Downloads[day].Downloads; got != n {
			t.Errorf("day %d has %d, want %d", day+1, got, n)
		}
	}
}
