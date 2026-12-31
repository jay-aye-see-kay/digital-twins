package main

import (
	"fmt"
	"slices"
	"strings"
)

// trim builds the description ogen generates from: the listed operations, the
// components they reach, no examples, and query parameters loosened to plain
// strings.
func trim(src *object, later []*object, routes []route, ids []string, fields []fieldSet) (*object, error) {
	for _, id := range ids {
		if !slices.ContainsFunc(routes, func(r route) bool { return r.id == id }) {
			return nil, fmt.Errorf("%w: %s", ErrUnknownOperation, id)
		}
	}
	walk(src, stripExamples)
	if err := applyFields(src, later, fields); err != nil {
		return nil, err
	}

	srcPaths, err := src.child("paths")
	if err != nil {
		return nil, err
	}
	paths := newObject()
	for _, r := range routes { // sorted by path, then method
		if !slices.Contains(ids, r.id) {
			continue
		}
		item, err := srcPaths.child(r.path)
		if err != nil {
			return nil, err
		}
		dst, err := pathItem(paths, item, r.path)
		if err != nil {
			return nil, err
		}
		m := strings.ToLower(r.method)
		op, _ := item.get(m)
		if err := trimOperation(op); err != nil {
			return nil, fmt.Errorf("%s: %w", r.id, err)
		}
		dst.set(m, op)
	}

	out := newObject()
	for _, k := range []string{"openapi", "info"} {
		v, _ := src.get(k)
		out.set(k, v)
	}
	out.set("paths", paths)
	components, err := reachable(src, paths)
	if err != nil {
		return nil, err
	}
	out.set("components", components)
	if err := checkServed(out, fields); err != nil {
		return nil, err
	}
	walk(out, loosenQuery)
	walk(out, idOrName)
	if err := bodiesAndAnswers(out); err != nil {
		return nil, err
	}
	return out, nil
}

// bodiesAndAnswers makes the schemas of what clients send lenient, and those of what the twin
// answers strict.
//
// A request body's lose `default`. ogen's decoder fills a property the
// body left out with its default, so a handler couldn't tell "sent the
// default" from "not sent", and a PATCH would set every defaulted property
// it didn't mention (repos/update has has_issues: true, private: false and
// more). Without it an optional property is unset unless sent, and a create
// handler applies GitHub's default itself, by name. A response schema's
// defaults are already gone (tidyProperty). They lose `pattern` too: ogen would refuse a value
// that doesn't match it before the handler saw it, where GitHub answers its own 422 (card 080: an
// SSH key that isn't one is "key is invalid", and the description's pattern
// leaves out key types GitHub takes), so the handler checks the value.
//
// A 2xx answer's have ogen send just what the twin built (rest.decodeInto). They refuse a property
// that they don't have, and their strings are plain, as Go would write some another way: a URI
// template ("…/keys{/key_id}"), or a time with milliseconds and a local offset. A schema that a
// request body reaches too stays open, as a client may send more than the description has, but
// keeps what else it is given, so an answer has that as well.
func bodiesAndAnswers(spec *object) error {
	var sent, answered []*object
	paths, err := spec.child("paths")
	if err != nil {
		return err
	}
	walk(paths, func(o *object) {
		if body, err := o.child("requestBody"); err == nil {
			sent = append(sent, body)
		}
		if responses, err := o.child("responses"); err == nil {
			for _, code := range responses.keys {
				if r, err := responses.child(code); err == nil && strings.HasPrefix(code, "2") {
					answered = append(answered, r)
				}
			}
		}
	})
	bodies, err := schemasOf(spec, sent)
	if err != nil {
		return err
	}
	answers, err := schemasOf(spec, answered)
	if err != nil {
		return err
	}
	for s := range bodies {
		s.del("default")
		s.del("pattern")
	}
	for s := range answers {
		if s.str("type") == "string" && !bodies[s] {
			s.del("format")
		}
		if _, says := s.get("additionalProperties"); !says && hasProperties(s) {
			s.set("additionalProperties", bodies[s])
		}
	}
	return nil
}

// trimOperation is what trim does to each implemented operation: one error
// body per status (oneErrorBody), and the default media type only
// (defaultMedia).
func trimOperation(op any) error {
	if o, ok := op.(*object); ok {
		oneErrorBody(o)
		anyBody(o)
		anyResponse(o)
		dropRequiredOnlyChoice(o)
		checkRunBody(o)
		protectionBody(o)
	}
	return defaultMedia(op)
}

// protectionBody loosens what repos/update-branch-protection takes, where
// clients send more than the description allows
// (docs/domain-branch-protection.md#reading-and-writing-rules): `contexts` is
// optional beside the `checks` that replace it (the handler asks for one of
// the two), and any switch may be null, as enforce_admins may.
func protectionBody(op *object) {
	if op.str("operationId") != "repos/update-branch-protection" {
		return
	}
	body, ok := descend(op, "requestBody", "content", "application/json", "schema", "properties")
	if !ok {
		return
	}
	if checks, ok := descend(body, "required_status_checks"); ok {
		checks.set("required", []any{"strict"})
	}
	reviews, ok := descend(body, "required_pull_request_reviews", "properties")
	if !ok {
		return
	}
	for _, props := range []*object{body, reviews} {
		for _, name := range props.keys {
			if p, err := props.child(name); err == nil && p.str("type") == "boolean" {
				p.set("nullable", true)
			}
		}
	}
}

// descend is the object at a path of keys, and whether it is there.
func descend(o *object, keys ...string) (*object, bool) {
	for _, key := range keys {
		var err error
		if o, err = o.child(key); err != nil {
			return nil, false
		}
	}
	return o, true
}

// checkRunBody leaves the typed create/update object's fields intact but
// drops the status-dependent alternatives ogen cannot generate. They also
// exclude documented valid bodies (e.g. a conclusion without a status).
// The domain validates the relationship between status and conclusion.
func checkRunBody(op *object) {
	if id := op.str("operationId"); id != "checks/create" && id != "checks/update" {
		return
	}
	rb, err := op.child("requestBody")
	if err != nil {
		return
	}
	content, err := rb.child("content")
	if err != nil {
		return
	}
	media, err := content.child("application/json")
	if err != nil {
		return
	}
	schema, err := media.child("schema")
	if err != nil {
		return
	}
	schema.del("discriminator")
	schema.del("oneOf")
	schema.del(anyOf)
	// Let the domain enforce the per-request annotation limit and the
	// operation report it as a 422, instead of ogen's generic body refusal.
	annotations := schema
	for _, key := range []string{"properties", "output", "properties", "annotations"} {
		annotations, err = annotations.child(key)
		if err != nil {
			return
		}
	}
	annotations.del("maxItems")
}

// dropRequiredOnlyChoice drops an anyOf from the top of an
// operation's JSON request body when every branch only lists required
// properties: a rule that at least one of them is sent (pulls/request-reviewers:
// reviewers or team_reviewers), not a choice of shapes, which ogen can't
// generate ("sum types with same names"). The body is the one object with
// every property optional; the handler checks the rule itself.
func dropRequiredOnlyChoice(op *object) {
	rb, err := op.child("requestBody")
	if err != nil {
		return
	}
	content, err := rb.child("content")
	if err != nil {
		return
	}
	media, err := content.child("application/json")
	if err != nil {
		return
	}
	schema, err := media.child("schema")
	if err != nil {
		return
	}
	if list, ok := schema.vals[anyOf].([]any); ok && len(list) > 0 && !slices.ContainsFunc(list, notRequiredOnly) {
		schema.del(anyOf)
	}
}

// anyOf is the keyword of a schema satisfying at least one of its branches.
const anyOf = "anyOf"

// notRequiredOnly is whether a branch of a choice is anything but an object
// schema with only "required".
func notRequiredOnly(branch any) bool {
	o, ok := branch.(*object)
	return !ok || len(o.keys) != 1 || o.keys[0] != "required"
}

// anyResponses are the operations whose successful body is a union of some
// thirty event shapes GitHub's description lists as an anyOf of objects ogen
// can't tell apart, and whose events carry fields the shapes leave out (card
// 099: an event's `issue` object, and `intent` on only some). Their schema is
// cut to "any JSON", which ogen generates as a raw value; the handlers write
// the body past the encoder (docs/rest-codegen.md) from the event table.
var anyResponses = []string{ //nolint:gochecknoglobals // a constant list
	"issues/list-events", "issues/get-event", "issues/list-events-for-repo", "issues/list-events-for-timeline",
	// The events feed (card 265): an item's payload is a oneOf of sixteen
	// objects.
	"activity/list-public-events", "activity/list-repo-events", "activity/list-public-org-events",
	"activity/list-events-for-authenticated-user", "activity/list-public-events-for-user",
	// A file, a directory's list, a symlink or a submodule (card 111),
	// written past the encoder as its media type asks.
	"repos/get-content",
	// An asynchronous merge's result (card 121): an object whose details
	// are an anyOf of four objects ogen can't generate ("complex anyOf"),
	// in the 400 and 409 too (asyncMergeResponses).
	"pulls/merge-async", "pulls/get-merge-async-result",
	// A branch's protection and its review part (card 167), whose captured
	// key order isn't the description's, and its status checks part (card
	// 168), which the same function writes inside the whole.
	"repos/get-branch-protection", "repos/update-branch-protection",
	"repos/get-pull-request-review-protection", "repos/update-pull-request-review-protection",
	"repos/get-status-checks-protection", "repos/update-status-check-protection",
	// Who may push (card 175), whose lists the same function writes.
	"repos/get-access-restrictions", "repos/get-users-with-access-to-protected-branch",
	"repos/get-teams-with-access-to-protected-branch", "repos/get-apps-with-access-to-protected-branch",
	"repos/add-user-access-restrictions", "repos/set-user-access-restrictions", "repos/remove-user-access-restrictions",
	"repos/add-team-access-restrictions", "repos/set-team-access-restrictions", "repos/remove-team-access-restrictions",
	"repos/add-app-access-restrictions", "repos/set-app-access-restrictions", "repos/remove-app-access-restrictions",
	// A ruleset (card 227), whose rules are a oneOf of some twenty-five
	// objects, and whose keys differ by who asks.
	"repos/get-repo-rulesets", "repos/get-repo-ruleset", "repos/create-repo-ruleset", "repos/update-repo-ruleset",
	// The rules of a branch, and a ruleset's versions (card 229), whose state is
	// a ruleset too.
	"repos/get-branch-rules", "repos/get-repo-ruleset-history", "repos/get-repo-ruleset-version",
	// An environment (card 371), whose protection rules are an anyOf of three
	// objects that share their required members.
	"repos/get-all-environments", "repos/get-environment", "repos/create-or-update-environment",
	// A run's pending deployments (card 393), whose reviewers are an anyOf of a user and a team.
	"actions/get-pending-deployments-for-run",
}

// asyncMergeResponses are the operations among anyResponses whose 4xx bodies
// with their own content (merge-async's 400 and 409) are cut to any JSON too.
var asyncMergeResponses = []string{"pulls/merge-async", "pulls/get-merge-async-result"} //nolint:gochecknoglobals // a constant list

// anyResponse makes the successful body of one of anyResponses any JSON.
func anyResponse(op *object) {
	if !slices.Contains(anyResponses, op.str("operationId")) {
		return
	}
	all := slices.Contains(asyncMergeResponses, op.str("operationId"))
	if op.str("operationId") == "repos/get-content" {
		// Its description gives the GET a request body of examples and no
		// schema, which ogen refuses ("empty schema in request body").
		op.del("requestBody")
	}
	responses, err := op.child("responses")
	if err != nil {
		return
	}
	for _, code := range responses.keys {
		if !strings.HasPrefix(code, "2") && !all {
			continue
		}
		resp, err := responses.child(code)
		if err != nil {
			continue
		}
		content, err := resp.child("content")
		if err != nil {
			continue
		}
		// Every media type: get-content's object one (a content-tree) too.
		for _, mt := range content.keys {
			media, err := content.child(mt)
			if err != nil {
				continue
			}
			media.set("schema", newObject())
			media.del("examples")
		}
	}
}

// anyBodies are the operations whose request body GitHub takes in several
// shapes at once (an object with a list, the list itself, a single name): a
// oneOf of arrays and objects ogen can't tell apart ("discriminator
// inference"). Their schema is cut to "any JSON", which ogen generates as a
// raw value, and the handler reads the shapes itself (card 095: issues/add-labels
// and issues/set-labels; card 168: the names of required status checks;
// card 175: who may push).
var anyBodies = []string{ //nolint:gochecknoglobals // a constant list
	"issues/add-labels", "issues/set-labels",
	"repos/add-status-check-contexts", "repos/set-status-check-contexts", "repos/remove-status-check-contexts",
	// Who may push (card 175): the description has the list itself for teams
	// alone, and clients send it for users and Apps too.
	"repos/add-user-access-restrictions", "repos/set-user-access-restrictions", "repos/remove-user-access-restrictions",
	"repos/add-team-access-restrictions", "repos/set-team-access-restrictions", "repos/remove-team-access-restrictions",
	"repos/add-app-access-restrictions", "repos/set-app-access-restrictions", "repos/remove-app-access-restrictions",
	// A ruleset (card 227): the handler has to refuse by name a rule or a
	// parameter it doesn't know, which the decoder would drop or call a type error.
	"repos/create-repo-ruleset", "repos/update-repo-ruleset",
	// A dispatch (card 338): the decoder has no words for a list of inputs or a payload that
	// is over its limit, and would lose the payload's own text.
	"actions/create-workflow-dispatch", "repos/create-dispatch-event",
}

// anyBody makes the request body of one of anyBodies any JSON.
func anyBody(op *object) {
	if !slices.Contains(anyBodies, op.str("operationId")) {
		return
	}
	rb, err := op.child("requestBody")
	if err != nil {
		return
	}
	content, err := rb.child("content")
	if err != nil {
		return
	}
	media, err := content.child("application/json")
	if err != nil {
		return
	}
	media.set("schema", newObject())
}

// starWrapper is whether ref is one of the items of the star media type
// (application/vnd.github.star+json), which wrap a user or a repository with
// when it was starred.
func starWrapper(ref string) bool {
	return ref == "#/components/schemas/stargazer" || ref == "#/components/schemas/starred-repository"
}

// defaultMedia drops the star media type from an operation's successful
// responses, keeping the default JSON. GitHub describes the star media type's body beside it, as a
// second content type (GET /user/starred) or as an anyOf of the two arrays
// (GET /repos/{o}/{r}/stargazers, /users/{u}/starred), which ogen can't
// generate; the handlers write that representation past the encoder
// (docs/rest-codegen.md), so the generated server has the default one only.
func defaultMedia(op any) error {
	o, ok := op.(*object)
	if !ok {
		return nil
	}
	responses, err := o.child("responses")
	if err != nil {
		return nil //nolint:nilerr // an operation without responses has nothing to keep
	}
	for _, code := range responses.keys {
		resp, err := responses.child(code)
		if err != nil || !strings.HasPrefix(code, "2") {
			continue
		}
		content, err := resp.child("content")
		if err != nil {
			continue
		}
		for _, t := range slices.Clone(content.keys) {
			if strings.HasSuffix(t, ".star+json") {
				content.del(t)
			}
		}
		media, err := content.child("application/json")
		if err != nil {
			continue
		}
		schema, err := media.child("schema")
		if err != nil {
			continue
		}
		if err := dropStarBranch(schema); err != nil {
			return err
		}
	}
	return nil
}

// schemasOf are the schemas that request bodies or responses reach, inline or through a $ref, at
// any depth.
func schemasOf(spec *object, from []*object) (map[*object]bool, error) {
	components, err := spec.child("components")
	if err != nil {
		return nil, err
	}
	r := reach{schemas: map[*object]bool{}}
	for _, o := range from {
		r.content(o)
	}
	for len(r.queue) > 0 {
		ref := r.queue[0]
		r.queue = r.queue[1:]
		section, name, err := splitRef(ref)
		if err != nil {
			return nil, err
		}
		sec, err := components.child(section)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
		target, err := sec.child(name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
		if section == schemasSection {
			r.schema(target)
		} else {
			r.content(target)
		}
	}
	return r.schemas, nil
}

// reach is schemasOf's walk: the schemas met, and the components still to visit.
type reach struct {
	schemas map[*object]bool
	queue   []string
}

// content visits the schemas of a request body's or a response's media types.
func (r *reach) content(o *object) {
	if ref := o.str("$ref"); ref != "" {
		r.queue = append(r.queue, ref)
		return
	}
	content, err := o.child("content")
	if err != nil {
		return
	}
	for _, mt := range content.keys {
		if m, err := content.child(mt); err == nil {
			if s, err := m.child("schema"); err == nil {
				r.schema(s)
			}
		}
	}
}

// schema visits a schema and every schema inside it: its properties (not
// the properties map itself, where "default" could be a property's name),
// items, additionalProperties, not, and the branches of allOf, anyOf and
// oneOf.
func (r *reach) schema(s *object) {
	if s == nil || r.schemas[s] {
		return
	}
	r.schemas[s] = true
	if ref := s.str("$ref"); ref != "" {
		r.queue = append(r.queue, ref)
	}
	if props, err := s.child("properties"); err == nil {
		for _, k := range props.keys {
			if p, err := props.child(k); err == nil {
				r.schema(p)
			}
		}
	}
	for _, k := range []string{"items", "additionalProperties", "not"} {
		if c, err := s.child(k); err == nil {
			r.schema(c)
		}
	}
	for _, k := range []string{"allOf", "anyOf", "oneOf"} {
		list, _ := s.vals[k].([]any)
		for _, e := range list {
			if o, ok := e.(*object); ok {
				r.schema(o)
			}
		}
	}
}

// dropStarBranch makes an anyOf of the default array and the star media
// type's the default array.
func dropStarBranch(schema *object) error {
	v, ok := schema.get(anyOf)
	if !ok {
		return nil
	}
	list, _ := v.([]any)
	var keep []*object
	for _, b := range list {
		branch, ok := b.(*object)
		if !ok {
			return ErrMediaBranches
		}
		items, err := branch.child("items")
		if err != nil {
			return ErrMediaBranches
		}
		if !starWrapper(items.str("$ref")) {
			keep = append(keep, branch)
		}
	}
	if len(keep) != 1 || len(list) != 2 {
		return ErrMediaBranches
	}
	schema.del(anyOf)
	for _, k := range keep[0].keys {
		schema.set(k, keep[0].vals[k])
	}
	return nil
}

// applyFields cuts each listed schema down to the properties the twin serves,
// and its required list to match. A property the twin doesn't model is then
// not in the generated type at all, so a handler can't zero-fill it (ogen
// writes a required field's zero value), and the property is not "required"
// of a response that never carries it.
//
// A property that a later API version removes (has_downloads in 2026-03-10)
// is also made optional, so a handler can leave it out for that version
// instead of sending a field the version no longer has.
func applyFields(src *object, later []*object, fields []fieldSet) error {
	for _, f := range fields {
		if f.schema == unservedKey {
			continue
		}
		schema, err := resolveSet(src, f.schema)
		if err != nil {
			return fmt.Errorf("%s: %w", f.schema, err)
		}
		if err := cutSchema(schema, f, later); err != nil {
			return err
		}
	}
	return nil
}

// resolveSet finds the object a fields.txt set names in a description: a
// component schema, or an inline object inside one ("pull-request.head"),
// stepping through properties and into an array's items. An array whose
// items are a oneOf of a string and an object (an issue's labels: names in a
// request, objects in a response) is made an array of the object, which is
// all a response sends.
func resolveSet(doc *object, set string) (*object, error) {
	components, err := doc.child("components")
	if err != nil {
		return nil, err
	}
	schemas, err := components.child(schemasSection)
	if err != nil {
		return nil, err
	}
	steps := strings.Split(set, ".")
	cur, err := schemas.child(steps[0])
	if err != nil {
		return nil, err
	}
	for _, step := range steps[1:] {
		props, err := cur.child("properties")
		if err != nil {
			return nil, err
		}
		if cur, err = props.child(step); err != nil {
			return nil, err
		}
		if items, err := cur.child("items"); err == nil {
			if branch := objectBranch(items); branch != nil {
				cur.set("items", branch)
				items = branch
			}
			cur = items
		}
	}
	return cur, nil
}

// objectBranch is the one object of a oneOf whose other branches are
// strings, or nil for any other schema.
func objectBranch(schema *object) *object {
	v, ok := schema.get("oneOf")
	if !ok {
		return nil
	}
	list, _ := v.([]any)
	var found *object
	for _, b := range list {
		o, ok := b.(*object)
		if !ok {
			return nil
		}
		switch {
		case hasProperties(o) && found == nil:
			found = o
		case o.str("type") == "string":
		default:
			return nil
		}
	}
	return found
}

// hasProperties says whether a schema has properties (empty-object has none).
func hasProperties(schema *object) bool {
	props, err := schema.child("properties")
	return err == nil && len(props.keys) > 0
}

// inlineObject is the inline object a property is, directly or as an array's
// items, or nil if it is a scalar or a $ref to a component (which fields.txt
// lists under its own name).
func inlineObject(p *object) *object {
	if items, err := p.child("items"); err == nil {
		p = items
	}
	if hasProperties(p) {
		return p
	}
	return nil
}

// cutSchema keeps the properties f lists, tidies each of them (below), and
// cuts the required list to match.
func cutSchema(schema *object, f fieldSet, later []*object) error {
	props, err := schema.child("properties")
	if err != nil {
		return fmt.Errorf("%s: %w", f.schema, err)
	}
	for _, name := range f.names {
		if _, ok := props.get(name); !ok {
			return fmt.Errorf("%w: %s.%s", ErrUnknownField, f.schema, name)
		}
	}
	for _, name := range slices.Clone(props.keys) {
		if !slices.Contains(f.names, name) {
			props.del(name)
			continue
		}
		p, err := props.child(name)
		if err != nil {
			continue
		}
		if err := tidyServedProperty(p, f, name); err != nil {
			return err
		}
	}
	if req, ok := schema.get("required"); ok {
		list, _ := req.([]any)
		kept := make([]any, 0, len(list))
		for _, r := range list {
			s, _ := r.(string)
			if slices.Contains(f.names, s) && !removedLater(later, f.schema, s) {
				kept = append(kept, r)
			}
		}
		schema.set("required", kept)
	}
	return nil
}

func tidyServedProperty(p *object, f fieldSet, name string) error {
	tidyProperty(p)
	if f.schema == "check-run" && name == "conclusion" {
		// GitHub's Checks docs describe auto-staling after 14 days;
		// the response enum in both pins omits that conclusion.
		if values, ok := p.vals["enum"].([]any); ok && !slices.Contains(values, any("stale")) {
			p.set("enum", append(values, "stale"))
		}
	}
	if slices.Contains(f.nullable, name) {
		if err := markNullable(p); err != nil {
			return fmt.Errorf("%w: %s.%s", err, f.schema, name)
		}
	}
	return nil
}

// markNullable lets a property be null. A scalar says so itself; a $ref to a
// component becomes an allOf of that one component, which can carry the
// nullable flag without making every other use of the component nullable.
func markNullable(p *object) error {
	if ref, isRef := p.get("$ref"); isRef {
		p.del("$ref")
		wrapped := newObject()
		wrapped.set("$ref", ref)
		p.set("allOf", []any{wrapped})
		p.set("nullable", true)
		return nil
	}
	if p.str("type") == "" {
		return ErrNullableRef
	}
	p.set("nullable", true)
	return nil
}

// tidyProperty drops what would make ogen send something the twin didn't set:
//
//   - GitHub's schema defaults (has_downloads: true) would make ogen's decoder
//     fill a field the twin left out: the filler this project refuses to send.
//     A field is set or it isn't there.
//   - An account that may be an enterprise (an App's owner, an
//     installation's account: anyOf or oneOf simple-user and enterprise) is
//     a simple-user: the twin models no enterprises, and ogen can't generate
//     that anyOf (card 081). Nullable stays, as markNullable writes it.
func tidyProperty(p *object) {
	p.del("default")
	dropEnterprise(p)
}

const enterpriseRef = "#/components/schemas/enterprise"

func dropEnterprise(p *object) {
	for _, key := range []string{"anyOf", "oneOf"} {
		v, ok := p.get(key)
		if !ok {
			continue
		}
		list, _ := v.([]any)
		var kept []any
		dropped := false
		for _, b := range list {
			if o, ok := b.(*object); ok && o.str("$ref") == enterpriseRef {
				dropped = true
				continue
			}
			kept = append(kept, b)
		}
		if !dropped || len(kept) != 1 {
			continue
		}
		p.del(key)
		if nullable, _ := p.get("nullable"); nullable == true {
			p.set("allOf", kept)
		} else if o, ok := kept[0].(*object); ok {
			p.set("$ref", o.str("$ref"))
		}
	}
}

// removedLater reports whether a later version's description no longer has a
// property of a schema.
func removedLater(later []*object, schema, property string) bool {
	for _, doc := range later {
		s, err := resolveSet(doc, schema)
		if err != nil {
			continue
		}
		props, err := s.child("properties")
		if err != nil {
			continue
		}
		if _, ok := props.get(property); !ok {
			return true
		}
	}
	return false
}

// checkServed fails if a schema that a served (2xx) response reaches has
// properties but isn't listed in fields.txt: every object the twin sends is
// under explicit field control.
func checkServed(spec *object, fields []fieldSet) error {
	paths, err := spec.child("paths")
	if err != nil {
		return err
	}
	components, err := spec.child("components")
	if err != nil {
		return err
	}
	schemas, err := components.child(schemasSection)
	if err != nil {
		return err
	}
	var queue []string
	walk(paths, func(o *object) {
		responses, err := o.child("responses")
		if err != nil {
			return
		}
		for _, code := range responses.keys {
			if strings.HasPrefix(code, "2") {
				queue = append(queue, refs(responses.vals[code])...)
			}
		}
	})
	seen := map[string]bool{}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		if seen[ref] {
			continue
		}
		seen[ref] = true
		section, name, err := splitRef(ref)
		if err != nil {
			return err
		}
		if section != schemasSection {
			continue
		}
		schema, err := schemas.child(name)
		if err != nil {
			return fmt.Errorf("%s: %w", ref, err)
		}
		if hasProperties(schema) && !slices.ContainsFunc(fields, func(f fieldSet) bool { return f.schema == name }) {
			return fmt.Errorf("%w: %s", ErrUnlisted, name)
		}
		if err := checkInline(schema, name, fields); err != nil {
			return err
		}
		queue = append(queue, refs(schema)...)
	}
	return nil
}

// checkInline fails if an inline object among a served schema's properties
// (pull-request's head, commit's commit) isn't listed in fields.txt under its
// path, at any depth: an inline object is cut down like a component.
func checkInline(schema *object, path string, fields []fieldSet) error {
	props, err := schema.child("properties")
	if err != nil {
		return nil //nolint:nilerr // a schema without properties holds no inline object
	}
	for _, name := range props.keys {
		p, err := props.child(name)
		if err != nil {
			continue
		}
		inline := inlineObject(p)
		if inline == nil {
			continue
		}
		sub := path + "." + name
		if !slices.ContainsFunc(fields, func(f fieldSet) bool { return f.schema == sub }) {
			return fmt.Errorf("%w: %s", ErrUnlisted, sub)
		}
		if err := checkInline(inline, sub, fields); err != nil {
			return err
		}
	}
	return nil
}

// pathItem returns the trimmed path item for path, creating it with the
// path-level parameters of the original.
func pathItem(paths, src *object, path string) (*object, error) {
	if v, ok := paths.get(path); ok {
		item, ok := v.(*object)
		if !ok {
			return nil, fmt.Errorf("%s: %w", path, ErrNotObject)
		}
		return item, nil
	}
	item := newObject()
	if params, ok := src.get("parameters"); ok {
		item.set("parameters", params)
	}
	paths.set(path, item)
	return item, nil
}

// reachable copies every component that from refers to, directly or through
// other components, sorted by section and name.
func reachable(src *object, from any) (*object, error) {
	srcComponents, err := src.child("components")
	if err != nil {
		return nil, err
	}
	out := newObject()
	queue := refs(from)
	seen := map[string]bool{}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		if seen[ref] {
			continue
		}
		seen[ref] = true
		section, name, err := splitRef(ref)
		if err != nil {
			return nil, err
		}
		srcSection, err := srcComponents.child(section)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", ref, err)
		}
		v, ok := srcSection.get(name)
		if !ok {
			return nil, fmt.Errorf("%w: %s doesn't exist", ErrBadRef, ref)
		}
		dst, ok := out.vals[section].(*object)
		if !ok {
			dst = newObject()
			out.set(section, dst)
		}
		dst.set(name, v)
		queue = append(queue, refs(v)...)
	}
	slices.Sort(out.keys)
	for _, section := range out.vals {
		if o, ok := section.(*object); ok {
			slices.Sort(o.keys)
		}
	}
	return out, nil
}

// refs lists the $ref targets inside v, in document order.
func refs(v any) []string {
	var out []string
	walk(v, func(o *object) {
		if ref := o.str("$ref"); ref != "" {
			out = append(out, ref)
		}
	})
	return out
}

// schemasSection is where the components have the schemas that have a name.
const schemasSection = "schemas"

func splitRef(ref string) (section, name string, err error) {
	rest, ok := strings.CutPrefix(ref, "#/components/")
	if !ok {
		return "", "", fmt.Errorf("%w: %s", ErrBadRef, ref)
	}
	section, name, ok = strings.Cut(rest, "/")
	if !ok || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("%w: %s", ErrBadRef, ref)
	}
	name = strings.NewReplacer("~1", "/", "~0", "~").Replace(name)
	return section, name, nil
}

// walk calls fn on every object inside v, parents before children.
func walk(v any, fn func(*object)) {
	switch t := v.(type) {
	case *object:
		fn(t)
		for _, k := range t.keys {
			walk(t.vals[k], fn)
		}
	case []any:
		for _, e := range t {
			walk(e, fn)
		}
	}
}

// stripExamples drops OpenAPI example maps (media type and parameter
// "examples"). They are most of the description's size and ogen ignores them.
// The description is OpenAPI 3.0, where JSON Schema has no "examples" keyword.
func stripExamples(o *object) {
	if v, ok := o.get("examples"); ok {
		if _, isMap := v.(*object); isMap {
			o.del("examples")
		}
	}
}

// oneErrorBody cuts an error response's inline oneOf of bodies to its first
// branch: orgs/update's 422 is validation-error or validation-error-simple,
// two objects ogen can't tell apart ("type-based discrimination with same
// jxType"). The twin writes its error bodies itself (problem.go), never
// through a generated type, so only a type that generates matters.
func oneErrorBody(op *object) {
	responses, err := op.child("responses")
	if err != nil {
		return
	}
	for _, code := range responses.keys {
		if strings.HasPrefix(code, "2") {
			continue
		}
		r, err := responses.child(code)
		if err != nil {
			continue
		}
		content, err := r.child("content")
		if err != nil {
			continue
		}
		for _, mt := range content.keys {
			media, err := content.child(mt)
			if err != nil {
				continue
			}
			schema, err := media.child("schema")
			if err != nil {
				continue
			}
			if v, ok := schema.get("oneOf"); ok {
				if list, _ := v.([]any); len(list) > 0 {
					media.set("schema", list[0])
				}
			}
		}
	}
}

// idOrName makes a path parameter that is a number or a name (workflow_id: an ID
// or a file name) a plain string, which the handler tells apart: ogen can't
// generate a choice of types in a path.
func idOrName(o *object) {
	if o.str("in") != "path" || o.str("name") == "" {
		return
	}
	schema, err := o.child("schema")
	if err != nil {
		return
	}
	if _, choice := schema.get("oneOf"); choice {
		str := newObject()
		str.set("type", "string")
		o.set("schema", str)
	}
}

// loosenQuery makes a query parameter a plain optional string. GitHub ignores
// malformed or out-of-range query values (observed 2026-11-29: per_page=abc,
// page=abc and type=bogus all return 200 with the defaults), so ogen must not
// reject them; handlers parse and default them the way GitHub does.
func loosenQuery(o *object) {
	if o.str("in") != "query" || o.str("name") == "" {
		return
	}
	if _, ok := o.get("schema"); !ok {
		return
	}
	schema := newObject()
	schema.set("type", "string")
	o.set("schema", schema)
	o.del("required")
}
