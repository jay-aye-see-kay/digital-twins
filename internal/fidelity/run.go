package fidelity

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/fidelity/lab"
	"github.com/jay-aye-see-kay/digital-twins/internal/genfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/scope"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrStale means a recording no longer matches what its capture normalises
// to: run the fidelity record step (mise run gen).
var ErrStale = errors.New("recording is stale")

// Record normalises every replayed scenario's capture under root into its
// recording. A recording is written only when its content changes, so Go's
// cached results of the tests that replay it survive a regeneration with
// nothing changed (card 054).
func Record(root string) error {
	for _, s := range Scenarios() {
		if s.Skip != "" {
			continue
		}
		raw, err := recordingBytes(root, s)
		if err != nil {
			return err
		}
		path := s.RecordingPath(root)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return fmt.Errorf("recordings: %w", err)
		}
		if _, err := genfile.Write(path, raw, 0o600); err != nil {
			return fmt.Errorf("recordings: %w", err)
		}
	}
	return nil
}

func recordingBytes(root string, s Scenario) ([]byte, error) {
	at := s.RecordingPath(root)
	if raw, ok := normalised.Load(at); ok {
		return raw.([]byte), nil //nolint:forcetypeassert // stored below
	}
	c, err := LoadCapture(s.CaptureDir(root))
	if err != nil {
		return nil, err
	}
	rec, err := Normalise(c, filepath.ToSlash(filepath.Join("captures", s.Capture)))
	if err != nil {
		return nil, fmt.Errorf("normalise %s: %w", s.Name, err)
	}
	raw, err := rec.JSONL()
	if err == nil {
		normalised.Store(at, raw)
	}
	return raw, err
}

// normalised are recordingBytes by the recording's path: a report reads each recording twice
// and the tests more often, normalising one takes most of that, and no capture changes meanwhile.
var normalised sync.Map //nolint:gochecknoglobals // what files say that nobody writes

// CheckRecordings fails if any committed recording differs from what its
// capture normalises to now.
func CheckRecordings(root string) error {
	var errs []error
	for _, s := range Scenarios() {
		if s.Skip != "" {
			continue
		}
		want, err := recordingBytes(root, s)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		have, err := os.ReadFile(s.RecordingPath(root))
		if err != nil || !bytes.Equal(want, have) {
			errs = append(errs, fmt.Errorf("%w: %s", ErrStale, s.RecordingPath(root)))
		}
	}
	return errors.Join(errs...)
}

// Run replays every replayed scenario's recording under root against the lab
// world and explains what it can with the declarations.
func Run(ctx context.Context, root string) (*Report, error) {
	table, err := optable.Load()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrReplay, err)
	}
	return run(ctx, root, table.Effects(), nil)
}

// labPlan is the lab, told once a process: nobody changes its plan.
var labPlan = sync.OnceValues(lab.NewPlan) //nolint:gochecknoglobals // the lab is always the same

// run is Run with the table of implemented writes and a wrapper for the
// twin's handler given, so a test can implement a write without the server.
func run(ctx context.Context, root string, effects map[string][]write.Type, wrap func(http.Handler) http.Handler) (*Report, error) {
	plan, err := labPlan()
	if err != nil {
		return nil, fmt.Errorf("%w: lab world: %w", ErrReplay, err)
	}
	sf, err := loadScope(root)
	if err != nil {
		return nil, err
	}
	matcher := scope.NewMatcher(sf.ops)
	packages := sync.OnceValues(lab.NewPackagesPlan)
	decls := Declarations()
	rep := &Report{Declared: decls, Explained: make([][]StepRef, len(decls))}
	for _, s := range Scenarios() {
		if s.Skip != "" {
			rep.Skipped = append(rep.Skipped, s)
			continue
		}
		rec, err := loadRecording(root, s)
		if err != nil {
			return nil, err
		}
		// The lab without the acts of this capture that the twin's own
		// writes make: the replay sends those, and feeds the rest of the
		// lab in between. Only
		// the writes this capture sends claim their writes, so a write
		// implemented in one API doesn't take the acts another capture
		// tells with the other API's unimplemented write.
		plan, tokens := plan, personas(rec)
		if s.Packages {
			if plan, err = packages(); err != nil {
				return nil, fmt.Errorf("%w: lab world with packages: %w", ErrReplay, err)
			}
			tokens = lab.PackagesPersonas()
		}
		writes, _ := plan.Without(s.Name, claimed(sent(rec, effects, matcher)))
		world := World{
			Writes: writes, Tokens: tokens, JWTs: lab.JWTs(), Minted: lab.Minted(), Wrap: wrap,
			Implements: func(op string) bool { _, ok := effects[op]; return ok },
			Refused:    RefusedWrites[s.Name],
		}
		rec.Header.Recording = s.Name
		rep.Calls = append(rep.Calls, calls(rec)...)
		rep.Protocol = append(rep.Protocol, protocolCalls(rec)...)
		skipped := skipSteps(rec, s)
		results, err := Replay(ctx, rec, world, Area)
		if err != nil {
			return nil, err
		}
		rep.explain(s.Name, results)
		rep.Scenarios = append(rep.Scenarios, ScenarioResult{Scenario: s, Steps: results, SkippedReads: skipped})
	}
	rep.Milestones, err = milestones(root, rep.Calls, rep.Protocol, rep.Scenarios)
	if err != nil {
		return nil, err
	}
	return rep, nil
}

// explain explains what the declarations can of one scenario's results, and
// keeps the steps each declaration explained.
func (r *Report) explain(scenario string, results []StepResult) {
	for i := range results {
		for j, u := range explain(results[i].Divergences, r.Declared) {
			if u {
				r.Explained[j] = append(r.Explained[j], StepRef{Scenario: scenario, Step: results[i].Step.N})
			}
		}
	}
	inherit(results)
}

// skipSteps drops the reads the scenario doesn't replay (its SkipPaths) and
// says how many it dropped.
func skipSteps(rec *Recording, s Scenario) int {
	n := len(rec.Steps)
	rec.Steps = slices.DeleteFunc(rec.Steps, func(st Step) bool { return st.Kind == KindRead && s.skips(st) })
	return n - len(rec.Steps)
}

// personas are the tokens the replay of rec sends: the lab's personas as
// they were when its capture began (lab.PersonasAt), the first step's time.
func personas(rec *Recording) map[string]string {
	for _, s := range rec.Steps {
		if t, err := time.Parse(time.RFC3339, s.At); err == nil {
			return lab.PersonasAt(t)
		}
	}
	return lab.Personas()
}
