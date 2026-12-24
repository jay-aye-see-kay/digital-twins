package prdomain

import (
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What holds a branch is a list of layers (card 225,
// docs/rulesets.md#how-they-combine): its protection rule, if it has one, then
// every ruleset that matches it. A change has to satisfy each. They are never
// merged into one rule: a bypass lifts its own layer alone, and a refusal says
// which it came from. A ruleset without rules asks nothing and is no layer.

// SourceKind is what kind of thing a layer is.
type SourceKind string

// The kinds of source.
const (
	SourceProtection SourceKind = "protection"
	SourceRuleset    SourceKind = "ruleset"
)

// RuleSource is where a layer's requirements come from.
type RuleSource struct {
	Kind SourceKind
	// ID is the protection rule's database ID, or the ruleset's.
	ID int64
	// Name is the rule's pattern, or the ruleset's name.
	Name string
}

// Layer is one source's requirements of a branch.
type Layer struct {
	Source RuleSource
	// Rule is the requirements, in the settings protection has. It says what is
	// allowed as protection does, so a ruleset without a rule against force
	// pushes or deletions has ForcePushes or Deletions on.
	Rule ProtectionRule
	// Ruleset is what only a ruleset says, nil for protection.
	Ruleset *RulesetExtras
}

// RulesetExtras is what a ruleset's layer has that a protection rule hasn't.
type RulesetExtras struct {
	// Creation and Update let nobody make a matching branch, or move one, a
	// merge included.
	Creation, Update bool
	// Methods are the merge methods it allows, nil for all of them.
	Methods []gitmodel.MergeMethod
	// ChecksNotOnCreate lets a branch be made at a commit without the required
	// checks.
	ChecksNotOnCreate bool
	Bypass            LayerBypass
}

// LayerBypass is who gets past a ruleset, each list nil for nobody.
type LayerBypass struct {
	// Always is the actors past it whatever they do, and AtMerge those past it
	// when they merge a pull request alone (GitHub's mode pull_request).
	Always, AtMerge *ActorList
}

// ProtectionLayer is the layer of a protection rule.
func ProtectionLayer(id int64, pattern string, r ProtectionRule) Layer {
	return Layer{Source: RuleSource{Kind: SourceProtection, ID: id, Name: pattern}, Rule: r}
}

// RulesetLayer is the layer of a ruleset with rules, whichever branch it is
// asked about. What a rule it doesn't have would forbid is allowed. Nobody is in
// its Bypass: one with rules and bypass actors is refused (refusedParts).
func RulesetLayer(id int64, r Ruleset) Layer {
	rules := r.Rules
	out := Layer{
		Source: RuleSource{Kind: SourceRuleset, ID: id, Name: r.Name},
		Rule: ProtectionRule{
			LinearHistory: rules.LinearHistory, Signatures: rules.Signatures,
			ForcePushes: !rules.NonFastForward, Deletions: !rules.Deletion,
		},
		Ruleset: &RulesetExtras{Creation: rules.Creation, Update: rules.Update != nil},
	}
	if p := rules.PullRequest; p != nil {
		out.Rule.Reviews, out.Rule.Conversations, out.Ruleset.Methods = &p.Reviews, p.Conversations, p.Methods
	}
	if c := rules.Checks; c != nil {
		out.Rule.Checks = &ChecksRule{Strict: c.Strict, Required: c.Required}
		out.Ruleset.ChecksNotOnCreate = c.NotOnCreate != nil && *c.NotOnCreate
	}
	return out
}

// HoldsBranch says whether the ruleset is a layer of a branch, there or not: it
// is in force there (AppliesTo) and has a rule.
func (r Ruleset) HoldsBranch(defaultBranch, branch string) bool {
	return !r.Rules.none() && r.AppliesTo(defaultBranch, branch)
}

// AsksOfMerge says whether the layer can ask anything of a merge. A protection
// rule counts whatever it says, as GitHub asks only whether there is one; a
// ruleset may be about creations, deletions and force pushes alone.
func (l Layer) AsksOfMerge() bool {
	r, x := l.Rule, l.Ruleset
	return x == nil || x.Update || r.Reviews != nil || r.Checks != nil || r.Conversations || r.LinearHistory || r.Signatures
}

// layers are a branch's, there or not: its protection rule, then its rulesets
// by ID. Every gate and check asks them; effectiveRule is for what is
// protection's alone.
func (d *Domain) layers(rs *repoState, branch string) []Layer {
	var out []Layer
	if r := rs.effectiveRule(branch); r != nil {
		info := d.ruleInfo(r)
		out = append(out, ProtectionLayer(info.ID, info.Pattern, info.Rule))
	}
	info, _ := d.org.Repo(rs.fullName)
	for _, r := range rs.rulesets {
		if r.set.HoldsBranch(info.DefaultBranch, branch) {
			out = append(out, RulesetLayer(r.id, d.rulesetInfo(r).Ruleset))
		}
	}
	return out
}

// Layers are the layers of a branch of a repository, existing or not, for tests
// that compare them with the projection's.
func (d *Domain) Layers(repo, branch string) []Layer {
	rs := d.current(repo)
	if rs == nil {
		return nil
	}
	return d.layers(rs, branch)
}

// Asks is what several layers ask of a merge together, the strictest of each.
// The projection's view branch_asks is the same in SQL. The required checks are
// beside it (RequiredOnce), and what holds only some actors is WhoPasses'.
type Asks struct {
	Approvals                          int
	DismissStale, CodeOwners, LastPush bool
	// Checks says a layer has a checks rule, and Strict that one asks for the
	// head to have the base's tip.
	Checks, Strict bool
	Conversations  bool
	Signatures     bool
	LinearHistory  bool
	Lock           bool
	// Restricted says a layer says who may push.
	Restricted bool
}

// AsksOf is what the layers ask together, zero for none.
func AsksOf(layers []Layer) Asks {
	var out Asks
	for _, l := range layers {
		r, rv := l.Rule, l.Rule.reviews()
		out = Asks{
			Approvals:     max(out.Approvals, rv.Approvals),
			DismissStale:  out.DismissStale || rv.DismissStale,
			CodeOwners:    out.CodeOwners || rv.CodeOwners,
			LastPush:      out.LastPush || rv.LastPush,
			Checks:        out.Checks || r.Checks != nil,
			Strict:        out.Strict || l.strict(),
			Conversations: out.Conversations || r.Conversations,
			Signatures:    out.Signatures || r.Signatures,
			LinearHistory: out.LinearHistory || r.LinearHistory,
			Lock:          out.Lock || r.Lock,
			Restricted:    out.Restricted || r.Pushers != nil,
		}
	}
	return out
}

// Reviews says they ask for an approval of some kind.
func (a Asks) Reviews() bool { return a.Approvals > 0 || a.CodeOwners || a.LastPush }

// strict says the layer asks for the head to have the base's tip. A ruleset's
// asking "will not take effect unless at least one status check is enabled"
// (the description of strict_required_status_checks_policy).
func (l Layer) strict() bool {
	c := l.Rule.Checks
	return c != nil && c.Strict && (l.Ruleset == nil || len(c.Required) > 0)
}

// RequiredOnce is the union of the contexts several layers require, given in the
// layers' order. The same context from the same App is one, and a context
// pinned to an App by one layer and to none by another is two (R2).
func RequiredOnce(required []GateRequirement) []GateRequirement {
	out := make([]GateRequirement, 0, len(required))
	for _, q := range required {
		if !slices.Contains(out, q) {
			out = append(out, q)
		}
	}
	return out
}

// Holding splits a branch's layers by what a block of theirs does to the actor,
// if it holds: holding are those it holds them in, and possible those and the
// ones where that isn't known, for which doubt is the refusal by name (nil
// where there are none).
func Holding(a RuleActor, layers []Layer, b Block, atMerge bool) (holding, possible []Layer, doubt error) {
	for _, l := range layers {
		p := WhoPasses(a, l, b, atMerge)
		if p == Skipped {
			continue
		}
		possible = append(possible, l)
		if err := p.unknown(b); err == nil {
			holding = append(holding, l)
		} else if doubt == nil {
			doubt = err
		}
	}
	return holding, possible, doubt
}
