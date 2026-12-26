// Package rules is what every scripted rule of a harness's has, whatever it does
// to what it matches: which of the things it matches it is for, counted from when
// it came into force, and which rule wins. A twin's fault rules use it, and the
// engine's runner rules (internal/engine/runners). It knows no service.
package rules

// Window is which of the things a rule matches it is for: it lets the first After
// pass, and is for the next Times, or for every one after if Times is unset. So the
// nth is {after: n-1, times: 1}, the next N {times: N}, and every one from the kth
// on {after: k-1}.
type Window struct {
	After int  `json:"after,omitempty"`
	Times *int `json:"times,omitempty"`
}

// InWindow reports whether the rule is for the nth thing it matched, from 1.
func (w Window) InWindow(n int64) bool {
	if n <= int64(w.After) {
		return false
	}
	return w.Times == nil || n <= int64(w.After)+int64(*w.Times)
}

// WindowProblem is what is wrong with the window, or "".
func (w Window) WindowProblem() string {
	switch {
	case w.After < 0:
		return "after must be 0 or more"
	case w.Times != nil && *w.Times < 1:
		return "times must be 1 or more, or left out for every one"
	}
	return ""
}

// Hits is what a rule has done since it came into force.
type Hits struct {
	// Matched is how many things the rule matched, in its window or not.
	Matched int64
	// Fired is how many of them it did something to (Counts.Fire).
	Fired int64
}

// Counts are the rules' hits, by ID.
type Counts map[int64]Hits

// Fire counts one more that the rule did something to.
func (c Counts) Fire(id int64) {
	h := c[id]
	h.Fired++
	c[id] = h
}

// Rule is a rule in force.
type Rule interface {
	// RuleID is the sequence number of the event that scripted it.
	RuleID() int64
	InWindow(n int64) bool
}

// Count counts one thing against the rules, oldest first, and returns the one that
// is for it, or nil. Every rule that matches counts it, whether or not it is for it,
// so that a rule's window doesn't depend on the other rules. Of the rules whose
// window holds it, the oldest is for it. That it fired is the caller's to count.
func Count[R Rule](c Counts, inForce []R, matches func(R) bool) (fired *R) {
	for i, r := range inForce {
		if !matches(r) {
			continue
		}
		h := c[r.RuleID()]
		h.Matched++
		c[r.RuleID()] = h
		if fired == nil && r.InWindow(h.Matched) {
			fired = &inForce[i]
		}
	}
	return fired
}
