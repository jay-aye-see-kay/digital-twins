package main

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"
)

const serverPackage = "github.com/jay-aye-see-kay/digital-twins/internal/server"

func TestEvaluate(t *testing.T) {
	cases := []struct {
		name   string
		events []event
		want   string
	}{
		{"pass", []event{{Test: "TestX/a", Action: "pass"}}, "pass"},
		{"missing", []event{{Test: "TestX", Action: "pass"}, {Test: "TestX/ab", Action: "pass"}}, "missing"},
		{"started but incomplete", []event{{Test: "TestX/a", Action: "run"}}, "missing"},
		{"skip", []event{{Test: "TestX/a", Action: "skip"}}, "skipped"},
		{"parent skip", []event{{Test: "TestX", Action: "skip"}}, "skipped"},
		{"child skip", []event{{Test: "TestX/a/child", Action: "skip"}, {Test: "TestX/a", Action: "pass"}}, "skipped"},
		{"child failure", []event{{Test: "TestX/a/child", Action: "fail"}, {Test: "TestX/a", Action: "pass"}}, "fail"},
		{"failure dominates skip", []event{{Test: "TestX/a", Action: "fail"}, {Test: "TestX/a", Action: "skip"}}, "fail"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for i := range tc.events {
				tc.events[i].Package = serverPackage
			}
			got := evaluate([]contract{{test: "TestX/a"}}, tc.events)[0].status
			if got != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestReportAndParse(t *testing.T) {
	cases := []contract{{name: "example", test: "TestX", source: "spec", limitations: "limited"}}
	events, err := parse(strings.NewReader(`{"Action":"output","Output":"diagnostic\n"}` + "\n" +
		`{"Action":"pass","Test":"TestX","Package":"` + serverPackage + `"}` + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if !report(&out, cases, events, nil, nil, "") || !strings.Contains(out.String(), "pass 1, fail 0, skipped 0, missing 0") {
		t.Fatalf("pass report: %s", out.String())
	}
	for _, tc := range []struct {
		name             string
		events           []event
		runErr, parseErr error
	}{
		{name: "missing"},
		{name: "skipped", events: []event{{Test: "TestX", Action: "skip", Package: serverPackage}}},
		{name: "failed", events: []event{{Test: "TestX", Action: "fail", Package: serverPackage}}},
		{name: "process failed despite pass", events: events, runErr: io.ErrClosedPipe},
		{name: "invalid JSON despite pass", events: events, parseErr: io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			withOutput := append([]event{{Output: "diagnostic\n"}}, tc.events...)
			if report(&b, cases, withOutput, tc.runErr, tc.parseErr, "stderr diagnostic\n") {
				t.Fatal("unexpected success")
			}
			if !strings.Contains(b.String(), "diagnostic") || !strings.Contains(b.String(), "stderr diagnostic") {
				t.Fatalf("missing diagnostics: %s", b.String())
			}
		})
	}
	if _, err := parse(strings.NewReader("not json")); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	if report(&out, nil, nil, nil, nil, "") {
		t.Fatal("empty registry accepted")
	}
}

func TestMergeGateContractRegistration(t *testing.T) {
	const name = "TestConsumerGatesMergeOnChecks"
	cases, err := registry()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, c := range cases {
		if c.test == name {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("want exactly one required contract for %s, got %d", name, count)
	}
}

func TestSelection(t *testing.T) {
	got := selection([]contract{{test: "TestB/a"}, {test: "cmd/github-twin:TestA"}, {test: "TestB/b"}})
	if got != "^(TestA|TestB)$" {
		t.Fatal(got)
	}
}

func TestQualifiedPackage(t *testing.T) {
	cases := []contract{{test: "TestX"}, {test: "cmd/github-twin:TestX"}, {test: "TestY"}}
	if got := packages(cases); !slices.Equal(got, []string{"./internal/server", "./cmd/github-twin"}) {
		t.Fatalf("packages: %v", got)
	}
	got := evaluate(cases, []event{{Test: "TestX", Action: "pass", Package: serverPackage}})
	if !slices.Equal(got, []result{{status: pass}, {status: "missing"}, {status: "missing"}}) {
		t.Fatalf("same-named test in another package satisfied the CLI contract: %v", got)
	}
}
