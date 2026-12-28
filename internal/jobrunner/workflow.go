package jobrunner

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/go-faster/yaml"
)

// What a runner reads of a workflow file: the steps of its job, and the env and defaults
// around them. The twin has read the rest, and has refused a file that GitHub would
// (docs/actions.md#reading-a-workflow-file).

// ErrFile is a workflow file that the runner can't read the steps of.
var ErrFile = errors.New("the workflow file")

// scalar is a plain value of the file as it is written: a text, a number or a flag.
type scalar string

// UnmarshalYAML implements yaml.Unmarshaler.
func (s *scalar) UnmarshalYAML(n *yaml.Node) error {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("%w: line %d: a list or a map where a plain value belongs", ErrFile, n.Line)
	}
	*s = scalar(n.Value)
	if n.Tag == "!!null" {
		*s = ""
	}
	return nil
}

// pairs are a map of plain values, in the file's order.
type pairs []pair

type pair struct{ name, value string }

// UnmarshalYAML implements yaml.Unmarshaler.
func (p *pairs) UnmarshalYAML(n *yaml.Node) error {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("%w: line %d: a map of plain values belongs here: one that is an expression isn't read", ErrFile, n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		var value scalar
		if err := value.UnmarshalYAML(n.Content[i+1]); err != nil {
			return err
		}
		*p = append(*p, pair{n.Content[i].Value, string(value)})
	}
	return nil
}

type runDefaults struct {
	Run struct {
		Shell            scalar `yaml:"shell"`
		WorkingDirectory scalar `yaml:"working-directory"`
	} `yaml:"run"`
}

type workflowFile struct {
	Env      pairs              `yaml:"env"`
	Defaults runDefaults        `yaml:"defaults"`
	Jobs     map[string]fileJob `yaml:"jobs"`
}

type fileJob struct {
	Env      pairs       `yaml:"env"`
	Defaults runDefaults `yaml:"defaults"`
	Outputs  pairs       `yaml:"outputs"`
	// Environment is the job's `environment`: a name, or a map with a `url`.
	Environment *yaml.Node `yaml:"environment"`
	Steps       []fileStep `yaml:"steps"`
	Container   *yaml.Node `yaml:"container"`
	Services    *yaml.Node `yaml:"services"`
}

type fileStep struct {
	ID               scalar `yaml:"id"`
	Name             scalar `yaml:"name"`
	If               scalar `yaml:"if"`
	Uses             scalar `yaml:"uses"`
	Run              scalar `yaml:"run"`
	Shell            scalar `yaml:"shell"`
	WorkingDirectory scalar `yaml:"working-directory"`
	With             pairs  `yaml:"with"`
	Env              pairs  `yaml:"env"`
	ContinueOnError  scalar `yaml:"continue-on-error"`
	TimeoutMinutes   scalar `yaml:"timeout-minutes"`
	// What a runner of GitHub's does with these isn't built: a step that has one is refused.
	Background *yaml.Node `yaml:"background"`
	Wait       *yaml.Node `yaml:"wait"`
	WaitAll    *yaml.Node `yaml:"wait-all"`
	Cancel     *yaml.Node `yaml:"cancel"`
	Parallel   *yaml.Node `yaml:"parallel"`
}

// unbuilt are the attributes of a step that the runner doesn't run, by name.
func (s fileStep) unbuilt() []string {
	var out []string
	for name, n := range map[string]*yaml.Node{"background": s.Background, "wait": s.Wait, "wait-all": s.WaitAll, "cancel": s.Cancel, "parallel": s.Parallel} {
		if n != nil {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// readJob reads a job of a workflow file by its ID in the file, with the file's own env and
// defaults.
func readJob(text, key string) (workflowFile, fileJob, error) {
	var f workflowFile
	if err := yaml.Unmarshal([]byte(text), &f); err != nil {
		return f, fileJob{}, fmt.Errorf("%w: %w", ErrFile, err)
	}
	for id, j := range f.Jobs {
		if strings.EqualFold(id, key) {
			return f, j, nil
		}
	}
	return f, fileJob{}, fmt.Errorf("%w: it has no job %q", ErrFile, key)
}

// environmentURL is the `url` of the job's environment as the file has it, "" for none.
func (j fileJob) environmentURL() string {
	if j.Environment == nil || j.Environment.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(j.Environment.Content); i += 2 {
		if j.Environment.Content[i].Value == "url" {
			return j.Environment.Content[i+1].Value
		}
	}
	return ""
}
