package pipedomain

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Buildable is what of a pipeline, as it is, decides whether it can be built and what
// a build of it is.
type Buildable struct {
	Archived      bool
	Configuration string
	// Branches is the pipeline's own filter of branches, or nil.
	Branches *string
	// BuildBranches is that builds of branches aren't turned off, and Filtered that
	// the pipeline has a condition for them.
	BuildBranches, Filtered bool
	// SkipQueued and CancelRunning are what a new build does to earlier ones of its
	// branch.
	SkipQueued, CancelRunning Intermediate
	Dispatch
}

// Dispatch is where the jobs of a pipeline go.
type Dispatch struct {
	// Clustered is that the pipeline is in a cluster, which has Queues, by their keys,
	// each with whether its dispatch is paused, and maybe a DefaultQueue. From a Domain,
	// Queues is the cluster's own, to be read alone, and says how they are later too.
	Clustered    bool
	Queues       map[string]bool
	DefaultQueue string
}

// Replaces says whether a new build does something to earlier ones, so that whoever
// asks has to know of them.
func (b Buildable) Replaces() bool { return b.SkipQueued.On || b.CancelRunning.On }

// Intermediate is one of the two settings for the builds that a newer one replaces.
type Intermediate struct {
	On       bool
	Branches *string // which it is for, or nil for all
}

// For says whether the setting is on for a branch.
func (i Intermediate) For(branch string) bool { return i.On && MatchBranch(i.Branches, branch) }

// set does what an event's options say.
func (b *pipeline) set(o Options, settings Settings) {
	if o.BranchConfiguration.Given {
		b.Branches = o.BranchConfiguration.Value
	}
	for _, i := range []struct {
		to       *Intermediate
		on       *bool
		branches Nullable[string]
	}{
		{&b.SkipQueued, o.SkipQueuedBranchBuilds, o.SkipQueuedBranchBuildsFilter},
		{&b.CancelRunning, o.CancelRunningBranchBuilds, o.CancelRunningBranchBuildsFilter},
	} {
		if i.on != nil {
			i.to.On = *i.on
		}
		if i.branches.Given {
			i.to.Branches = i.branches.Value
		}
	}
	b.BuildBranches, b.Filtered = settings.Builds()
}

// Builds is what the settings say of builds: whether those of branches are made at
// all, and whether a condition is asked first.
func (s Settings) Builds() (branches, filtered bool) {
	return s["build_branches"] != false, s["filter_enabled"] == true
}

// MatchBranch says whether a branch is one that a filter is for, such as
// "main features/* !features/beta": "any positive pattern must match, and every
// negative pattern must not match". None is for every branch
// (docs/buildkite.md, B70).
func MatchBranch(filter *string, branch string) bool {
	if filter == nil {
		return true
	}
	wanted, found := false, false
	for pattern := range strings.FieldsSeq(*filter) {
		if not, negative := strings.CutPrefix(pattern, "!"); negative {
			if matchPattern(not, branch) {
				return false
			}
			continue
		}
		wanted, found = true, found || matchPattern(pattern, branch)
	}
	return found || !wanted
}

// matchPattern has * for any text, a slash in it too, and nothing else special.
func matchPattern(pattern, branch string) bool {
	parts := strings.Split(pattern, "*")
	first, last := parts[0], parts[len(parts)-1]
	if len(parts) == 1 {
		return pattern == branch
	}
	rest, ok := strings.CutPrefix(branch, first)
	if !ok {
		return false
	}
	if rest, ok = strings.CutSuffix(rest, last); !ok {
		return false
	}
	for _, part := range parts[1 : len(parts)-1] {
		_, after, ok := strings.Cut(rest, part)
		if !ok {
			return false
		}
		rest = after
	}
	return true
}

// Buildable is a pipeline as it is, and a number of its own, which it keeps when its
// slug changes and which no later one has.
func (d *Domain) Buildable(organization, slug string) (id int, b Buildable, err error) {
	p, err := d.pipeline(organization, slug)
	if err != nil {
		return 0, Buildable{}, err
	}
	b = p.Buildable
	b.Dispatch = p.cluster.dispatch()
	return p.id, b, nil
}

func (c *cluster) dispatch() Dispatch {
	if c == nil {
		return Dispatch{}
	}
	return Dispatch{Clustered: true, Queues: c.paused, DefaultQueue: c.defaultQueue}
}

// ClusterOf is the number of the cluster that a pipeline is in, which no other
// organisation's cluster of the name has, or 0 for none.
func (d *Domain) ClusterOf(organization, slug string) int {
	p, err := d.pipeline(organization, slug)
	if err != nil || p.cluster == nil {
		return 0
	}
	return p.cluster.id
}

// Dispatch is where jobs go in a cluster, by its number, or in none, by 0.
func (d *Domain) Dispatch(cluster int) Dispatch {
	if cluster == 0 {
		return Dispatch{}
	}
	return d.numbered[cluster-1].dispatch()
}

// Has says whether there is still the pipeline of a number that Buildable gave.
func (d *Domain) Has(id int) bool { return d.there[id] }

// Queue is the queue that an agent of a cluster is in, and the cluster's number: that of
// its queue tag, or the cluster's default one. An agent that has neither "will fail to connect"
// (docs/buildkite.md, B43).
func (d *Domain) Queue(organization, cluster, key string) (number int, queue string, err error) {
	c, err := d.cluster(organization, cluster)
	if err != nil {
		return 0, "", err
	}
	if key == "" {
		key = c.defaultQueue
	}
	if key == "" {
		return 0, "", fmt.Errorf("%w: the agent has no queue tag, and cluster %q no default queue", eventlog.ErrInvalid, cluster)
	}
	_, err = d.queue(organization, cluster, key)
	return c.id, key, err
}

// RequireCluster refuses a cluster, by its name, that the organisation hasn't.
func (d *Domain) RequireCluster(organization, name string) error {
	_, err := d.cluster(organization, name)
	return err
}
