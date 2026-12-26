package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/ogen-go/ogen"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/restdesc"
)

var (
	// ErrServed means served.txt names an operation twice, or one the
	// description lacks.
	ErrServed = errors.New("bad list of served operations")
	// ErrRef means a $ref to something other than a component.
	ErrRef = errors.New("unsupported $ref")
)

// byHand is what follows the name of an operation that isn't generated.
const byHand = " by hand"

// readServed reads the names of the operations the twin serves (served.txt), and which
// of them are served by hand.
func readServed(file string, ops []restdesc.Operation) (ids, hand []string, err error) {
	data, err := os.ReadFile(file) //nolint:gosec // G304: the path is the generator's flag
	if err != nil {
		return nil, nil, fmt.Errorf("read: %w", err)
	}
	for line := range strings.Lines(string(data)) {
		id, own := strings.CutSuffix(strings.TrimSpace(line), byHand)
		if id == "" || strings.HasPrefix(id, "#") {
			continue
		}
		if slices.Contains(ids, id) {
			return nil, nil, fmt.Errorf("%w: %s: %s is listed twice", ErrServed, file, id)
		}
		if !slices.ContainsFunc(ops, func(op restdesc.Operation) bool { return op.ID == id }) {
			return nil, nil, fmt.Errorf("%w: %s: no operation %s", ErrServed, file, id)
		}
		ids = append(ids, id)
		if own {
			hand = append(hand, id)
		}
	}
	return ids, hand, nil
}

// trim is the description ogen generates the server from: the served operations
// and the schemas they reach, without what the twin decides by hand:
//
//   - refusals: every error goes through one path (problem.go), and its status
//     needn't be one the pages list;
//   - query parameters: a handler reads the query as sent, where branch and
//     branch[] are two names, which ogen would give one, and what isn't a number
//     isn't an error ogen should answer;
//   - request bodies: what is wrong with one is said in one place (body.go), held
//     against a table of its own (bodies.go here);
//   - response headers and security, which are the exchange's;
//   - defaults. The decoder would fill them in, so the check of an
//     answer (rep.go) couldn't tell what was left out of one.
//
// Two schemas change: an agent's job has one of its own (agentJob), and a number in a path is
// a text (pathText).
func trim(data []byte, served []string) ([]byte, error) {
	spec, err := ogen.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", restdesc.ErrInvalid, err)
	}
	agentJob(spec)
	pathText(spec)
	out := &ogen.Spec{OpenAPI: spec.OpenAPI, Info: ogen.Info{Title: spec.Info.Title, Version: spec.Info.Version}, Paths: ogen.Paths{}}
	keep := &reached{from: spec.Components, to: &ogen.Components{Schemas: map[string]*ogen.Schema{}, Parameters: map[string]*ogen.Parameter{}}}
	for _, path := range slices.Sorted(maps.Keys(spec.Paths)) {
		item := spec.Paths[path]
		kept := false
		for _, op := range []**ogen.Operation{&item.Get, &item.Head, &item.Post, &item.Put, &item.Patch, &item.Delete} {
			if *op == nil {
				continue
			}
			if !slices.Contains(served, (*op).OperationID) {
				*op = nil
				continue
			}
			kept = true
			if *op, err = keep.operation(*op); err != nil {
				return nil, err
			}
		}
		if !kept {
			continue
		}
		if err := keep.parameters(item.Parameters); err != nil {
			return nil, err
		}
		out.Paths[path] = item
	}
	out.Components = keep.to
	trimmed, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return append(trimmed, '\n'), nil
}

// agentJob gives an agent's job a schema of its own, which is a job's with an agent that
// is null, as the pages' example has it. A job has an agent and an agent a job, and
// ogen's code of that loop, with a null in it, wouldn't compile.
func agentJob(spec *ogen.Spec) {
	const name = "AgentJob"
	job := *spec.Components.Schemas["Job"]
	job.Properties = slices.Clone(job.Properties)
	for i, p := range job.Properties {
		if p.Name == "agent" {
			job.Properties[i].Schema = &ogen.Schema{Type: "string", Nullable: true}
		}
	}
	for i, p := range spec.Components.Schemas["Agent"].Properties {
		if p.Name == "job" {
			spec.Components.Schemas["Agent"].Properties[i].Schema = &ogen.Schema{AllOf: []*ogen.Schema{{Ref: "#/components/schemas/" + name}}, Nullable: true}
		}
	}
	spec.Components.Schemas[name] = &job
}

// pathText makes a parameter of a path the text that was asked for. ogen would answer
// for one that isn't a number, and a build nobody has is a 404, whatever it is called.
func pathText(spec *ogen.Spec) {
	for _, p := range spec.Components.Parameters {
		if p.In == "path" {
			p.Schema = &ogen.Schema{Type: "string"}
		}
	}
}

// reached copies the components the served operations reach.
type reached struct{ from, to *ogen.Components }

func (r *reached) operation(op *ogen.Operation) (*ogen.Operation, error) {
	out := &ogen.Operation{OperationID: op.OperationID, Summary: op.Summary, Responses: ogen.Responses{}}
	for _, p := range op.Parameters {
		if named, err := r.parameter(p); err != nil {
			return nil, err
		} else if named.In != "query" {
			out.Parameters = append(out.Parameters, p)
		}
	}
	if err := r.parameters(out.Parameters); err != nil {
		return nil, err
	}
	for status, response := range op.Responses {
		if !strings.HasPrefix(status, "2") && !strings.HasPrefix(status, "3") {
			continue
		}
		if response.Ref != "" {
			return nil, fmt.Errorf("%w: %s: its %s", ErrRef, op.OperationID, status)
		}
		out.Responses[status] = &ogen.Response{Description: response.Description, Content: response.Content}
		if err := r.content(response.Content); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *reached) parameter(p *ogen.Parameter) (*ogen.Parameter, error) {
	if p.Ref == "" {
		return p, nil
	}
	name, ok := strings.CutPrefix(p.Ref, "#/components/parameters/")
	if !ok || r.from.Parameters[name] == nil {
		return nil, fmt.Errorf("%w: %s", ErrRef, p.Ref)
	}
	return r.from.Parameters[name], nil
}

func (r *reached) parameters(ps []*ogen.Parameter) error {
	for _, p := range ps {
		named, err := r.parameter(p)
		if err != nil {
			return err
		}
		if p.Ref != "" {
			r.to.Parameters[named.Name] = named
		}
	}
	return nil
}

func (r *reached) content(content map[string]ogen.Media) error {
	for _, media := range slices.Sorted(maps.Keys(content)) {
		if err := r.schema(content[media].Schema); err != nil {
			return err
		}
	}
	return nil
}

// schema copies what a schema refers to, and drops its defaults.
func (r *reached) schema(s *ogen.Schema) error {
	if s == nil {
		return nil
	}
	if s.Ref != "" {
		name, ok := strings.CutPrefix(s.Ref, "#/components/schemas/")
		if !ok || r.from.Schemas[name] == nil {
			return fmt.Errorf("%w: %s", ErrRef, s.Ref)
		}
		if r.to.Schemas[name] != nil {
			return nil
		}
		r.to.Schemas[name] = r.from.Schemas[name]
		return r.schema(r.from.Schemas[name])
	}
	s.Default = nil
	inner := slices.Concat(s.AllOf, s.OneOf, s.AnyOf)
	for _, p := range s.Properties {
		inner = append(inner, p.Schema)
	}
	if s.Items != nil {
		inner = append(inner, s.Items.Item)
	}
	if s.AdditionalProperties != nil {
		inner = append(inner, &s.AdditionalProperties.Schema)
	}
	for _, in := range inner {
		if err := r.schema(in); err != nil {
			return err
		}
	}
	return nil
}
