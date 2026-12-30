// Command fidelity scores the twin against real GitHub without a token
// (docs/fidelity.md).
//
//	fidelity record   normalise captures/ into recordings/ (mise run gen)
//	fidelity report   replay recordings/ against the lab world and print the
//	                  per-area scores and divergences by root cause
//	                  (mise run fidelity); exits 1 on unexplained divergences
//	                  or stale declarations
//	fidelity diff SCENARIO|all [STEP]
//	                  print every divergence in a scenario, or one step
//	fidelity trees SCENARIO DIR
//	                  write a diff capture's two trees (diffs, diff-lines) to
//	                  DIR/base and DIR/head (scripts/capture/diffs.sh)
//	fidelity lab-snapshot GITHUB_TWIN FILE [packages]
//	                  write the lab's world as a snapshot, for that very
//	                  executable to start from (scripts/gh-differential.sh);
//	                  "packages" adds those that the registries are replayed with
//	fidelity coverage [CAPTURE_DIR...]
//	                  list milestone 1's REST operations without a recorded
//	                  call in both API versions, and which of them the given
//	                  captures (dry runs: scripts/capture/dry-run.sh) call;
//	                  exits 1 if any version of one is neither (card 087).
//	                  MILESTONE=N picks another milestone
//	fidelity unsupported    list replay steps the twin does not fully implement
//	fidelity declarations   list every declaration with the steps it explained
//	fidelity graphql-coverage
//	                  list unrecorded GraphQL coordinates (MILESTONE=N)
//
// Run it from the repository root.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity"
	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
)

var (
	errUsage  = errors.New("usage: fidelity record | report | diff SCENARIO|all [STEP] | trees SCENARIO DIR | lab-snapshot GITHUB_TWIN FILE [packages] | coverage [CAPTURE_DIR...] | graphql-coverage | unsupported | declarations")
	errFailed = errors.New("unexplained divergences or stale declarations")
	errGaps   = errors.New("operations neither recorded nor planned in a version")
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "fidelity:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	if args[0] == "diff" {
		return diff(ctx, args[1:], out)
	}
	if args[0] == "trees" && len(args) == 3 {
		return writeTrees(args[1], args[2]) //nolint:gosec // G602: len(args) == 3 above
	}
	if args[0] == "lab-snapshot" && (len(args) == 3 || len(args) == 4 && args[3] == "packages") {
		return labSnapshot(args[1], args[2], len(args) == 4) //nolint:gosec,contextcheck // G602: there are three or four; building a twin takes no context
	}
	if args[0] == "coverage" {
		return coverage(args[1:], out)
	}
	if args[0] == "graphql-coverage" && len(args) == 1 {
		return graphqlCoverage(out)
	}
	if len(args) != 1 {
		return errUsage
	}
	switch args[0] {
	case "record":
		return fidelity.Record(".") //nolint:wrapcheck // already says what failed
	case "report", "unsupported", "declarations":
		rep, err := fidelity.Run(ctx, ".")
		if err != nil {
			return err //nolint:wrapcheck // already says what failed
		}
		if args[0] == "unsupported" {
			_, err = io.WriteString(out, rep.UnsupportedSteps())
			return err //nolint:wrapcheck // the output stream reports its own error
		}
		if args[0] == "declarations" {
			rep.WriteDeclarations(out)
			return nil
		}
		rep.WriteText(out)
		if len(rep.Unexplained()) > 0 || len(rep.Stale()) > 0 {
			return errFailed
		}
		return nil
	}
	return errUsage
}

func labSnapshot(executable, file string, packages bool) error {
	planOf := lab.NewPlan
	if packages {
		planOf = lab.NewPackagesPlan
	}
	plan, err := planOf()
	if err != nil {
		return err
	}
	build, err := command.Build(executable)
	if err != nil {
		return err //nolint:wrapcheck // as above
	}
	clk, err := clock.NewManual(plan.Writes()[0].At)
	if err != nil {
		return err //nolint:wrapcheck // as above
	}
	tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Feed: rest.NewFeedItems()})
	if err != nil {
		return err //nolint:wrapcheck // as above
	}
	defer tw.Close() //nolint:errcheck // the process ends
	if _, _, err := tw.Do(plan.Writes()...); err != nil {
		return err //nolint:wrapcheck // as above
	}
	return tw.Save(file, build) //nolint:wrapcheck // as above
}

// coverage prints a milestone's unrecorded operations and what the captures
// in dirs would add.
func coverage(dirs []string, out io.Writer) error {
	m := 1
	if v := os.Getenv("MILESTONE"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return errUsage
		}
		m = n
	}
	recorded, err := fidelity.RecordedCalls(".")
	if err != nil {
		return err //nolint:wrapcheck // already says what failed
	}
	var planned []fidelity.Call
	for _, d := range dirs {
		c, err := fidelity.LoadCapture(d)
		if err != nil {
			return err //nolint:wrapcheck // already says what failed
		}
		planned = append(planned, fidelity.CaptureCalls(c)...)
	}
	cov, err := fidelity.MilestoneCoverage(".", m, recorded, planned)
	if err != nil {
		return err //nolint:wrapcheck // already says what failed
	}
	cov.WriteText(out)
	if len(cov.Gaps()) > 0 {
		return errGaps
	}
	return nil
}

// graphqlCoverage lists unrecorded GraphQL coordinates for one milestone.
func graphqlCoverage(out io.Writer) error {
	m := 1
	if v := os.Getenv("MILESTONE"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > scope.Milestones {
			return errUsage
		}
		m = n
	}
	c, err := fidelity.RecordedGraphQL(".")
	if err != nil {
		return fmt.Errorf("graphql coverage: %w", err)
	}
	missing, err := fidelity.MissingGraphQL(".", m, c.Seen)
	if err != nil {
		return fmt.Errorf("graphql coverage: %w", err)
	}
	_, _ = fmt.Fprintf(out, "milestone %d: %d unrecorded GraphQL coordinates (%d requests ignored)\n", m, len(missing), c.Ignored)
	for _, coord := range missing {
		_, _ = fmt.Fprintln(out, "  "+coord)
	}
	notObserved, err := fidelity.MissingGraphQL(".", m, c.NonNull)
	if err != nil {
		return fmt.Errorf("graphql evidence: %w", err)
	}
	_, _ = fmt.Fprintln(out, "selected but no attributable non-null data:")
	for _, coord := range notObserved {
		if c.Seen[coord] {
			_, _ = fmt.Fprintln(out, "  "+coord)
		}
	}
	return nil
}

// writeTrees writes a diff capture's trees as files, for the capture script
// to upload byte for byte.
func writeTrees(scenario, dir string) error {
	trees, ok := lab.DiffTreeSets()[scenario]
	if !ok {
		return errUsage
	}
	for side, files := range map[string]map[string]string{"base": trees[0], "head": trees[1]} {
		for path, content := range files {
			full := filepath.Join(dir, side, filepath.FromSlash(path))
			//nolint:gosec // G703: a developer's own directory, and the lab's fixed relative paths
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				return fmt.Errorf("trees: %w", err)
			}
			//nolint:gosec // G703: as above
			if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
				return fmt.Errorf("trees: %w", err)
			}
		}
	}
	return nil
}

func diff(ctx context.Context, args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return errUsage
	}
	step := -1
	if len(args) == 2 {
		n, err := strconv.Atoi(args[1])
		if err != nil {
			return errUsage
		}
		step = n
	}
	rep, err := fidelity.Run(ctx, ".")
	if err != nil {
		return err //nolint:wrapcheck // already says what failed
	}
	for _, sc := range rep.Scenarios {
		if args[0] != "all" && sc.Scenario.Name != args[0] { //nolint:gosec // G602: len(args) checked above
			continue
		}
		for _, st := range sc.Steps {
			if step >= 0 && st.Step.N != step {
				continue
			}
			if step >= 0 {
				_, _ = fmt.Fprintf(out, "twin: %s\n", st.Twin)
			}
			for _, d := range st.Divergences {
				// "!" marks a divergence that fails the run, so
				// grep '^!' lists them.
				line := "  " + d.String()
				if !d.Explained() {
					line = "! " + d.String()
				}
				if d.Cause != "" {
					line += " {" + d.Cause + "}"
				}
				_, _ = fmt.Fprintln(out, line)
			}
		}
	}
	return nil
}
