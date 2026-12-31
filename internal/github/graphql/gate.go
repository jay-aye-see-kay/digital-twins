package graphql

import (
	"context"
	_ "embed"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/vektah/gqlparser/v2/ast"
)

// fields.txt lists the fields the twin implements, one schema coordinate
// (Type.field) per line, with the concrete object type: a field reached
// through an interface is listed on each type that implements it.
//
//go:embed fields.txt
var fieldsTxt string

// implementedFields are the lines of it, which every handler shares: nothing changes them.
var implementedFields = sync.OnceValues(func() (map[string]bool, error) { return parseFields(fieldsTxt) }) //nolint:gochecknoglobals // made once and never changed

// parseFields reads fields.txt, and fails on a line listed twice: the file
// is merged as a union of both sides' lines (.gitattributes), so two
// branches adding the same field leave a duplicate to remove, never a
// conflict.
func parseFields(txt string) (map[string]bool, error) {
	implemented := map[string]bool{}
	var dup []string
	for line := range strings.Lines(txt) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if implemented[line] {
			dup = append(dup, line)
		}
		implemented[line] = true
	}
	if len(dup) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrDuplicateField, strings.Join(dup, ", "))
	}
	return implemented, nil
}

// checkFields fails if an implemented field isn't an object type's field in
// the schema, so a typo or a schema refresh can't leave a field ungated.
func checkFields(schema *ast.Schema, implemented map[string]bool) error {
	var bad []string
	for coord := range implemented {
		typeName, field, ok := strings.Cut(coord, ".")
		def := schema.Types[typeName]
		if !ok || def == nil || def.Kind != ast.Object || def.Fields.ForName(field) == nil {
			bad = append(bad, coord)
		}
	}
	if len(bad) > 0 {
		slices.Sort(bad)
		return fmt.Errorf("%w: %s", ErrBadImplementedField, strings.Join(bad, ", "))
	}
	return nil
}

// gate answers "not implemented" for any field not in fields.txt. gqlgen runs
// field middleware for every field, including fields read straight from a
// model struct, so this is the one place that decides what's served, and, of a
// mutation, who may ask for it (writeGate): so a resolver can't forget to.
//
// It also runs one field at a time. gqlgen resolves the fields of a selection
// in goroutines, but the twin is single-threaded: a resolver reads the
// state, and every read runs the twin's release, which isn't safe to call
// concurrently. The server holds the twin for the whole request (Twin.
// Exclusive), so this is the only concurrency left, and the lock removes it.
// A resolver must therefore never wait on another field's resolution (it
// can't, the lock is held), nor on the twin's own lock (Twin.Exclusive, held
// by the server for the whole request): either would deadlock.
// The responses stay deterministic because writeResponse puts the errors in
// document order.
type gate struct {
	implemented map[string]bool
	mu          *sync.Mutex
	// r reads the repository a value is in, for what is asked only of a private one.
	r *Resolver
}

func (g gate) around(ctx context.Context, next gqlgen.Resolver) (any, error) {
	fc := gqlgen.GetFieldContext(ctx)
	// Introspection (__schema, __type and the __Type... objects) is served in full.
	if !strings.HasPrefix(fc.Object, "__") && !strings.HasPrefix(fc.Field.Name, "__") && !g.implemented[fc.Object+"."+fc.Field.Name] {
		return nil, notImplemented(ctx)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.refusal(ctx, fc); err != nil {
		return nil, err
	}
	v, err := next(ctx)
	if err != nil {
		return v, err
	}
	return g.reachable(ctx, fc, v)
}

// refusal is what a served field answers in place of its resolver, or nil.
func (g gate) refusal(ctx context.Context, fc *gqlgen.FieldContext) error {
	if err := scriptedError(ctx, fc); err != nil {
		return err
	}
	if err := g.installationGate(ctx, fc); err != nil {
		return err
	}
	if fc.Object == "Mutation" {
		return g.r.writeGate(ctx, fc.Field.Name)
	}
	return userUnknown(fc)
}

// guarded is around, with a panic made an error, and every error GitHub's or a fault (ownFault).
func (g gate) guarded(ctx context.Context, next gqlgen.Resolver) (v any, err error) {
	err = statedb.Caught(func() error {
		v, err = g.around(ctx, next)
		return err
	})
	return v, ownFault(err)
}

// userUnknown refuses a field of a User the twin only knows part of.
func userUnknown(fc *gqlgen.FieldContext) error {
	if err := botAsUser(fc); err != nil {
		return err
	}
	return webFlowUnknown(fc)
}

// botAsUser refuses a field of a bot shown as the User who resolved a thread
// (resolverModel) unless a Bot has it too: what GitHub answers for a bot's
// followers, say, or whether one can be followed, isn't known. A bot shown as
// a User elsewhere, among participants, answers as any User does.
func botAsUser(fc *gqlgen.FieldContext) error {
	if fc.Object != "User" || !ofThread(fc) {
		return nil
	}
	u, ok := fc.Parent.Result.(*model.User)
	if !ok || u == nil {
		return nil
	}
	if kind, _, err := ids.ParseNode(u.ID); err != nil || kind != ids.Bot {
		return nil //nolint:nilerr // not a bot: nothing to refuse
	}
	switch fc.Field.Name {
	case "id", "databaseId", "login", "url", "resourcePath", "avatarUrl", "createdAt", "updatedAt":
		return nil
	}
	return notImplementedArg("User." + fc.Field.Name + " of an App's bot")
}

// webFlowUnknown refuses a field of GitHub's web-flow account (orgdb.WebFlow)
// that no capture shows: its profile, its dates and what it owns.
func webFlowUnknown(fc *gqlgen.FieldContext) error {
	if fc.Object != "User" || fc.Parent == nil {
		return nil
	}
	if u := userOf(fc.Parent.Result); u == nil || !orgdomain.IsWebFlow(u.Login) {
		return nil
	}
	switch fc.Field.Name {
	case "id", "databaseId", "login", "url", "resourcePath", "avatarUrl":
		return nil
	}
	return notImplementedArg("User." + fc.Field.Name + " of GitHub's web-flow account")
}

// userOf is the user a field resolved to, nil if it is none: gqlgen holds a
// list's item as a pointer to it, which may be of an interface.
func userOf(result any) *model.User {
	for v := reflect.ValueOf(result); v.IsValid(); v = v.Elem() {
		if u, ok := reflect.TypeAssert[*model.User](v); ok {
			return u
		}
		if v.Kind() != reflect.Pointer && v.Kind() != reflect.Interface {
			return nil
		}
	}
	return nil
}

// ofThread says a field is of a review thread's own User, its resolvedBy.
func ofThread(fc *gqlgen.FieldContext) bool {
	return fc.Parent != nil && fc.Parent.Object == "PullRequestReviewThread"
}

// Served is the schema the twin serves and the fields it implements
// (fields.txt): the fidelity replay leaves the unimplemented fields out of a
// write before sending it, because a write is sent only once, and a non-null
// field the twin doesn't implement would null the payload around the IDs
// the later steps need (card 092).
func Served() (*ast.Schema, map[string]bool, error) {
	implemented, err := implementedFields()
	if err != nil {
		return nil, nil, err
	}
	return exec.NewExecutableSchema(exec.Config{}).Schema(), implemented, nil
}
