// Command contracts runs registered offline workflow examples, not an API coverage survey.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

// contract is a row of contracts.txt (registry.go).
type contract struct {
	name, test, source, limitations string
	// at is the row's file and line.
	at string
}

// location defaults to server tests; a package-qualified test uses dir:TestName.
func (c contract) location() (dir, test string) {
	if dir, test, ok := strings.Cut(c.test, ":"); ok {
		return dir, test
	}
	return "internal/server", c.test
}

type event struct {
	Action  string `json:"Action"`
	Test    string `json:"Test"`
	Output  string `json:"Output"`
	Package string `json:"Package"`
}

const (
	pass = "pass"
	fail = "fail"
)

type result struct {
	status string
}

// evaluate requires a terminal pass for the exact registered name and rejects
// skipped or failed descendants even if a malformed stream reports a pass.
func evaluate(cases []contract, events []event) []result {
	results := make([]result, len(cases))
	for i, c := range cases {
		dir, test := c.location()
		status := "missing"
		for _, e := range events {
			if !strings.HasSuffix(e.Package, "/"+dir) {
				continue
			}
			// A skipped parent prevents its registered children from running.
			if e.Action == "skip" && e.Test != "" && strings.HasPrefix(test, e.Test+"/") && status != fail {
				status = "skipped"
			}
			if e.Test != test && !strings.HasPrefix(e.Test, test+"/") {
				continue
			}
			switch e.Action {
			case fail:
				status = fail
			case "skip":
				if status != fail {
					status = "skipped"
				}
			case pass:
				if e.Test == test && status == "missing" {
					status = pass
				}
			}
		}
		results[i] = result{status: status}
	}
	return results
}

func parse(r io.Reader) ([]event, error) {
	dec := json.NewDecoder(r)
	var events []event
	for {
		var e event
		if err := dec.Decode(&e); err != nil {
			if errors.Is(err, io.EOF) {
				return events, nil
			}
			return events, fmt.Errorf("decode go test JSON: %w", err)
		}
		events = append(events, e)
	}
}

func selection(cases []contract) string {
	parents := map[string]bool{}
	for _, c := range cases {
		_, test := c.location()
		parent, _, _ := strings.Cut(test, "/")
		parents[regexp.QuoteMeta(parent)] = true
	}
	names := make([]string, 0, len(parents))
	for name := range parents {
		names = append(names, name)
	}
	sort.Strings(names)
	return "^(" + strings.Join(names, "|") + ")$"
}

// packages lists the package arguments to go test, once each, in registry order.
func packages(cases []contract) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range cases {
		dir, _ := c.location()
		if !seen[dir] {
			out = append(out, "./"+dir)
			seen[dir] = true
		}
	}
	return out
}

func report(w io.Writer, cases []contract, events []event, runErr, parseErr error, stderr string) bool {
	results := evaluate(cases, events)
	ok := len(cases) > 0 && runErr == nil && parseErr == nil
	counts := map[string]int{}
	lines := []string{"Offline contract examples (registered examples only; NOT API coverage)\n"}
	for i, c := range cases {
		status := results[i].status
		counts[status]++
		if status != pass {
			ok = false
		}
		dir, test := c.location()
		lines = append(lines, fmt.Sprintf("[%s] %s — %s/%s\n  Source: %s\n  Limits: %s\n", status, c.name, dir, test, c.source, c.limitations))
	}
	lines = append(lines, fmt.Sprintf("Registered examples: %d; pass %d, fail %d, skipped %d, missing %d\n", len(cases), counts[pass], counts[fail], counts["skipped"], counts["missing"]))
	if !ok {
		lines = append(lines, fmt.Sprintf("Diagnostics: go test error: %v; JSON error: %v\n", runErr, parseErr))
		for _, e := range events {
			lines = append(lines, e.Output)
		}
		lines = append(lines, stderr)
	}
	_, err := io.WriteString(w, strings.Join(lines, ""))
	return ok && err == nil
}

func main() {
	// `contracts merged` settles what a union merge left of the table, and
	// runs nothing: the table this binary embeds may be the unsettled one.
	if len(os.Args) == 2 && os.Args[1] == "merged" {
		if err := settle(os.Stdout, tablePath, runGit); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	cases, err := registry()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	args := append([]string{"test", "-json", "-count=1", "-run", selection(cases)}, packages(cases)...)
	cmd := exec.Command("go", args...) //nolint:gosec,noctx // Arguments come from the offline registry; the runner inherits the caller's lifetime.
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	events, parseErr := parse(bytes.NewReader(stdout.Bytes()))
	diagnostics := stderr.String()
	if parseErr != nil {
		diagnostics += "\nRaw go test output:\n" + stdout.String()
	}
	if !report(os.Stdout, cases, events, runErr, parseErr, diagnostics) {
		os.Exit(1)
	}
}
