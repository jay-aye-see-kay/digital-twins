package prdomain

import (
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What holds a branch is a list of layers (card 225,
// docs/rulesets.md#how-they-combine): its protection rule, if it has one, then
// every ruleset that matches it. A tag has rulesets alone. A change has to satisfy
// each. They are never merged into one rule: a bypass lifts its own layer alone,
// and a refusal says which it came from. A ruleset without rules asks nothing and is no layer.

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

// Layer is one source's requirements of a branch, or of a tag.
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
	// FetchAndMerge lets a fork's branch take its upstream's commits past Update.
	FetchAndMerge bool
	// Methods are the merge methods it allows, nil for all of them.
	Methods []gitmodel.MergeMethod
	// ChecksNotOnCreate lets a branch be made at a commit without the required
	// checks.
	ChecksNotOnCreate bool
	// Bypass is who gets past it, and when (WhoPasses).
	Bypass []BypassActor
}

// ProtectionLayer is the layer of a protection rule.
func ProtectionLayer(id int64, pattern string, r ProtectionRule) Layer {
	return Layer{Source: RuleSource{Kind: SourceProtection, ID: id, Name: pattern}, Rule: r}
}

// RulesetLayer is the layer of a ruleset with rules, whichever branch it is
// asked about. What a rule it doesn't have would forbid is allowed.
func RulesetLayer(id int64, r Ruleset) Layer {
	rules := r.Rules
	out := Layer{
		Source: RuleSource{Kind: SourceRuleset, ID: id, Name: r.Name},
		Rule: ProtectionRule{
			LinearHistory: rules.LinearHistory, Signatures: rules.Signatures,
			ForcePushes: !rules.NonFastForward, Deletions: !rules.Deletion, MergeQueue: rules.MergeQueue,
		},
		Ruleset: &RulesetExtras{Creation: rules.Creation, Update: rules.Update != nil, Bypass: r.Bypass},
	}
	if u := rules.Update; u != nil {
		out.Ruleset.FetchAndMerge = u.FetchAndMerge != nil && *u.FetchAndMerge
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

// Holds says whether the ruleset is a layer of a branch or a tag, named in full,
// there or not: it is in force there (AppliesTo) and has a rule.
func (r Ruleset) Holds(defaultBranch, ref string) bool {
	return !r.Rules.none() && r.AppliesTo(defaultBranch, ref)
}

// AsksOfMerge says whether the layer can ask anything of a merge. A protection
// rule counts whatever it says, as GitHub asks only whether there is one; a
// ruleset may be about creations, deletions and force pushes alone.
func (l Layer) AsksOfMerge() bool {
	r, x := l.Rule, l.Ruleset
	return x == nil || x.Update || r.MergeQueue != nil || r.Reviews != nil || r.Checks != nil || r.Conversations || r.LinearHistory || r.Signatures
}

// layers are a branch's, there or not: its protection rule, then its rulesets
// by ID. Every gate and check asks them; effectiveRule is for what is
// protection's alone.
func (d *Domain) layers(rs *repoState, branch string) []Layer {
	info, _ := d.org.Repo(rs.fullName)
	return d.layersWith(rs, info.DefaultBranch, branch)
}

// layersWith is layers if the repository had this default branch.
func (d *Domain) layersWith(rs *repoState, defaultBranch, branch string) []Layer {
	var out []Layer
	if r := rs.effectiveRule(branch); r != nil {
		info := d.ruleInfo(r)
		out = append(out, ProtectionLayer(info.ID, info.Pattern, info.Rule))
	}
	return append(out, d.rulesetLayersWith(rs, defaultBranch, gitmodel.HeadsPrefix+branch)...)
}

// rulesetLayers are the layers that rulesets make of a branch or a tag, named in
// full: all that a tag has.
func (d *Domain) rulesetLayers(rs *repoState, ref string) []Layer {
	info, _ := d.org.Repo(rs.fullName)
	return d.rulesetLayersWith(rs, info.DefaultBranch, ref)
}

// rulesetLayersWith is rulesetLayers if the repository had this default branch.
func (d *Domain) rulesetLayersWith(rs *repoState, defaultBranch, ref string) []Layer {
	var out []Layer
	for _, r := range rs.rulesets {
		if r.set.Holds(defaultBranch, ref) {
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
	// Update says a layer lets nobody move the branch.
	Update bool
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
			Update:        out.Update || l.Ruleset != nil && l.Ruleset.Update,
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

// Holding are the branch's layers in which a block, if it holds, holds the actor.
// doubt is the refusal by name of the first where that isn't known, nil for none.
func Holding(a RuleActor, layers []Layer, b Block, atMerge bool) (holding []Layer, doubt error) {
	for _, l := range layers {
		p := WhoPasses(a, l, b, atMerge)
		if p == Applies {
			holding = append(holding, l)
		} else if doubt == nil {
			doubt = p.unknown(b)
		}
	}
	return holding, doubt
}
