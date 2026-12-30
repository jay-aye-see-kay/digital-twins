// Command catalogue writes the event types of each twin's log, from their payloads
// (docs/your-own-world.md): docs/events-github.md, docs/events-buildkite.md and
// docs/events-npm.md. Run it from the repository root; `mise run gen` does.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	bktwin "github.com/jay-aye-see-kay/digital-twins/internal/buildkite/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/catalogue"
	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/genfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	npmtwin "github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

func main() {
	if err := run("."); err != nil {
		fmt.Fprintln(os.Stderr, "catalogue:", err)
		os.Exit(1)
	}
}

func run(root string) error {
	docs, err := render(root)
	if err != nil {
		return err
	}
	for path, text := range docs {
		if _, err := genfile.Write(filepath.Join(root, path), text, 0o600); err != nil {
			return err //nolint:wrapcheck // genfile names the file
		}
	}
	return nil
}

// render is each twin's catalogue by its file.
func render(root string) (map[string][]byte, error) {
	out := map[string][]byte{}
	for path, t := range map[string]struct {
		catalogue.Twin

		titles, seeds []string
		modules       []projection.Module
	}{
		"docs/events-github.md": {
			Twin:    catalogue.Twin{Name: "github-twin", Intro: "Every type of event that a seed of `github-twin`, or a harness at `/_twin/events`, may say, generated from the payloads."},
			titles:  []string{"Accounts, organisations, repositories and Apps", "Consistency", "Git, issues, pull requests, checks and Actions", "Faults", "Webhook deliveries", "Packages", "Runner rules"},
			seeds:   []string{"internal/world/base.jsonl", "internal/world/stories/*.jsonl"},
			modules: domains.Modules(),
		},
		"docs/events-buildkite.md": {
			Twin:    catalogue.Twin{Name: "buildkite-twin", Intro: "Every type of event that a seed of `buildkite-twin`, or a harness at `/_twin/events`, may say, generated from the payloads."},
			titles:  []string{"People, organisations and tokens", "Clusters, queues and pipelines", "Builds, jobs and agents", "Runner rules", "Webhooks"},
			seeds:   []string{"internal/buildkite/world/base.jsonl"},
			modules: bktwin.Modules(), // card 397's
		},
		"docs/events-npm.md": {
			Twin: catalogue.Twin{Name: "npm-twin", Intro: "Every type of event that a seed of `npm-twin`, or a harness at `/_twin/events`, may say, generated from the payloads.", Words: map[reflect.Type]string{
				reflect.TypeFor[countdomain.Shares](): "a version that has them all, or an object with a weight for each of several",
			}},
			titles:  []string{"People, organisations, teams and tokens", "Packages", "Downloads"},
			seeds:   []string{"internal/npm/world/base.jsonl"},
			modules: npmtwin.Modules(nil),
		},
	} {
		// Some have tables and no writes.
		t.modules = slices.DeleteFunc(t.modules, func(m projection.Module) bool { return len(m.Payloads) == 0 })
		if len(t.titles) != len(t.modules) {
			return nil, fmt.Errorf("%w: %s has %d modules and %d titles", catalogue.ErrCatalogue, t.Name, len(t.modules), len(t.titles))
		}
		for i, m := range t.modules {
			t.Domains = append(t.Domains, catalogue.Domain{Title: t.titles[i], Payloads: m.Payloads})
		}
		for _, pattern := range t.seeds {
			files, err := filepath.Glob(filepath.Join(root, pattern))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", pattern, err)
			}
			for _, file := range files {
				seed, err := os.ReadFile(file) //nolint:gosec // G304: the repository's seeds
				if err != nil {
					return nil, fmt.Errorf("read a seed: %w", err)
				}
				t.Seeds = append(t.Seeds, seed)
			}
		}
		text, err := catalogue.Render(root, t.Twin)
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what of
		}
		out[path] = text
	}
	return out, nil
}
