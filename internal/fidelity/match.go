package fidelity

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Divergence kinds.
const (
	DivValue    = "value"     // a different value
	DivMissing  = "missing"   // GitHub has it, the twin doesn't
	DivExtra    = "extra"     // the twin has it, GitHub doesn't
	DivType     = "type"      // a different JSON type
	DivFormat   = "format"    // a placeholder's format (timestamp, node prefix)
	DivIdentity = "identity"  // one of GitHub's IDs is two twin values, or the reverse
	DivOrder    = "order"     // timestamps stand in a different order
	DivUnbound  = "unbound"   // a request needs a value the twin never gave
	DivTieOrder = "tie-order" // the same items, reordered only among equal timestamps
)

// A Divergence is one place where the twin's answer differs from GitHub's
// recorded one, after normalisation.
type Divergence struct {
	Scenario string
	Step     int
	File     string
	Area     string
	// Request is the step's request, "METHOD path?query" as recorded.
	Request string
	// Where is "status", "header <name>" or "body<path>", such as
	// body.data.repository.pullRequests.edges[0].node.number.
	Where  string
	Kind   string
	GitHub string
	Twin   string
	// Values is how many of GitHub's recorded values it covers: a missing
	// object counts every value in it.
	Values int
	// NotImplemented is the operation or field the twin said "not
	// implemented" for, when the divergence is under it.
	NotImplemented string
	// Repeats is where the divergence it repeats first was ("step 176
	// body.updated_at"): the same twin time for the same moment of GitHub's,
	// read again. A repeat is explained exactly when its first is.
	Repeats string
	// Cause and Reason come from the declaration that explains it; empty
	// if none does.
	Cause, Reason string
}

func (d Divergence) String() string {
	s := fmt.Sprintf("%s step %03d %s: %s %s", d.Scenario, d.Step, d.Where, d.Kind, d.detail())
	if d.NotImplemented != "" {
		s += " [not implemented: " + d.NotImplemented + "]"
	}
	return s
}

func (d Divergence) detail() string {
	switch d.Kind {
	case DivMissing:
		return "GitHub " + clip(d.GitHub)
	case DivExtra:
		return "twin " + clip(d.Twin)
	}
	return "GitHub " + clip(d.GitHub) + ", twin " + clip(d.Twin)
}

func clip(s string) string {
	const maxLen = 160
	if len(s) > maxLen {
		return s[:maxLen] + "…"
	}
	return s
}

// binder holds what the replay has learnt of the twin's values for GitHub's
// placeholders, across one recording: IDs, node IDs and SHAs must stay a
// bijection, timestamps must keep GitHub's order, and cursors are remembered
// so a later request can send the twin's back.
type binder struct {
	strict  map[string]map[int]string // class → key → twin value
	owner   map[string]map[string]int // class → twin value → key
	firstAt map[string]string         // "class:key" → where first bound
	cursors map[int]string
	etags   map[int]string // GitHub's ETag key → the twin's latest tag
	times   []boundTime    // sorted by rank
	// failed is, per rank that didn't fit, the twin time and where it first
	// failed: the same time at the same rank later is a repeat of that
	// divergence, not a new one (a moment shown on every later read).
	failed map[int]boundTime
	// gave is, per class (clsToken, clsLocation), what a registry of the twin's
	// gave at each step.
	gave map[string]map[int]string
}

// repeatPrefix starts the message of a divergence that repeats an earlier
// one; what follows is where the first was ("step 176 body.updated_at").
const repeatPrefix = "repeats "

type boundTime struct {
	rank  int
	t     time.Time
	where string
}

func newBinder() *binder {
	return &binder{
		strict: map[string]map[int]string{}, owner: map[string]map[string]int{},
		firstAt: map[string]string{}, cursors: map[int]string{}, etags: map[int]string{}, failed: map[int]boundTime{},
		gave: map[string]map[int]string{},
	}
}

// bind records that GitHub's placeholder is this twin value, or says why it
// can't be.
func (b *binder) bind(class string, key int, twin, where string) string {
	if b.strict[class] == nil {
		b.strict[class], b.owner[class] = map[int]string{}, map[string]int{}
	}
	id := fmt.Sprintf("%s:%d", class, key)
	if have, ok := b.strict[class][key]; ok {
		if have != twin {
			return fmt.Sprintf("GitHub's {{%s}} was the twin's %s at %s", id, have, b.firstAt[id])
		}
		return ""
	}
	if other, ok := b.owner[class][twin]; ok {
		oid := fmt.Sprintf("%s:%d", class, other)
		return fmt.Sprintf("the twin's %s is also GitHub's {{%s}} at %s", twin, oid, b.firstAt[oid])
	}
	b.strict[class][key], b.owner[class][twin], b.firstAt[id] = twin, key, where
	return ""
}

// lookup is the twin's value for a placeholder, for a request.
func (b *binder) lookup(p placeholder) (string, bool) {
	switch p.class {
	case clsToken, clsLocation:
		v, ok := b.gave[p.class][p.key]
		return v, ok
	case clsCursor:
		v, ok := b.cursors[p.key]
		return v, ok
	case clsETag:
		v, ok := b.etags[p.key]
		return v, ok
	case clsTime:
		// The twin's moment for GitHub's, in the placeholder's format (an
		// If-Modified-Since): only HTTP dates are sent.
		for _, t := range b.times {
			if t.rank == p.key && p.tag == fmtHTTP {
				return t.t.UTC().Format(http.TimeFormat), true
			}
		}
		return "", false
	}
	v, ok := b.strict[p.class][p.key]
	if ok && p.class == clsID && p.tag == tagPred {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return "", false
		}
		return strconv.FormatInt(n-1, 10), true
	}
	return v, ok
}

// bindTime checks a twin timestamp against GitHub's rank: equal ranks must be
// equal times, and a lower rank an earlier time. It says why not, or "".
func (b *binder) bindTime(rank int, t time.Time, where string) string {
	if f, ok := b.failed[rank]; ok && f.t.Equal(t) {
		return repeatPrefix + f.where
	}
	msg := b.placeTime(rank, t, where)
	if msg != "" {
		if _, ok := b.failed[rank]; !ok {
			b.failed[rank] = boundTime{rank: rank, t: t, where: where}
		}
	}
	return msg
}

func (b *binder) placeTime(rank int, t time.Time, where string) string {
	i := sort.Search(len(b.times), func(i int) bool { return b.times[i].rank >= rank })
	if i < len(b.times) && b.times[i].rank == rank {
		if !b.times[i].t.Equal(t) {
			return fmt.Sprintf("GitHub has the same moment at %s, where the twin has %s", b.times[i].where, iso(b.times[i].t))
		}
		return ""
	}
	if i > 0 && !b.times[i-1].t.Before(t) {
		p := b.times[i-1]
		return fmt.Sprintf("GitHub has it after %s at %s, the twin not after %s", ph(p.rank), p.where, iso(p.t))
	}
	if i < len(b.times) && !b.times[i].t.After(t) {
		n := b.times[i]
		return fmt.Sprintf("GitHub has it before %s at %s, the twin not before %s", ph(n.rank), n.where, iso(n.t))
	}
	b.times = slices.Insert(b.times, i, boundTime{rank: rank, t: t, where: where})
	return ""
}

func ph(rank int) string { return fmt.Sprintf("{{time:%d}}", rank) }

func iso(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// comparison compares one step's response with GitHub's, collecting
// divergences and counting the values compared.
type comparison struct {
	b        *binder
	step     Step   // its request, and the origin it went to
	stepAt   string // "step 017" for binding messages
	compared int
	divs     []Divergence
	// bestMatch is a request ordered by best match (no sort, or
	// sort=best-match), where equal search scores are a tie (shareMoment).
	bestMatch bool
}

// bestMatch says whether a request's results are ordered by best match: it
// sends no sort, or sort=best-match. A search with any other sort orders
// by that key, so an equal score is no tie.
func bestMatch(path string) bool {
	_, query, _ := strings.Cut(path, "?")
	v, err := url.ParseQuery(query)
	if err != nil {
		return false
	}
	by := v.Get("sort")
	return by == "" || by == "best-match"
}

func (c *comparison) diverge(where, kind, github, twin string, values int) {
	c.divs = append(c.divs, Divergence{Where: where, Kind: kind, GitHub: github, Twin: twin, Values: values})
}

func (c *comparison) at(where string) string { return c.stepAt + " " + where }

// leaves counts the values in a recorded JSON value.
func leaves(v any) int {
	switch v := v.(type) {
	case map[string]any:
		n := 0
		for _, x := range v {
			n += leaves(x)
		}
		return max(n, 1)
	case []any:
		n := 0
		for _, x := range v {
			n += leaves(x)
		}
		return max(n, 1)
	}
	return 1
}

func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// value compares a recorded value with the twin's at a path.
func (c *comparison) value(where string, rec, twin any) {
	switch r := rec.(type) {
	case map[string]any:
		c.object(where, r, twin)
	case []any:
		c.array(where, r, twin)
	case string:
		c.str(where, r, twin)
	default:
		c.compared++
		if show(rec) != show(twin) {
			kind := DivValue
			if fmt.Sprintf("%T", rec) != fmt.Sprintf("%T", twin) {
				kind = DivType
			}
			c.diverge(where, kind, show(rec), show(twin), 1)
		}
	}
}

func (c *comparison) object(where string, rec map[string]any, twin any) {
	t, ok := twin.(map[string]any)
	if !ok {
		n := leaves(rec)
		c.compared += n
		c.diverge(where, DivType, clip(show(rec)), show(twin), n)
		return
	}
	for _, k := range slices.Sorted(maps.Keys(rec)) {
		tv, ok := t[k]
		if !ok {
			n := leaves(rec[k])
			c.compared += n
			c.diverge(where+"."+k, DivMissing, show(rec[k]), "", n)
			continue
		}
		c.value(where+"."+k, rec[k], tv)
	}
	for _, k := range slices.Sorted(maps.Keys(t)) {
		if _, ok := rec[k]; !ok {
			c.compared++
			c.diverge(where+"."+k, DivExtra, "", show(t[k]), 1)
		}
	}
}

func (c *comparison) array(where string, rec []any, twin any) {
	t, ok := twin.([]any)
	if !ok {
		n := leaves(rec)
		c.compared += n
		c.diverge(where, DivType, clip(show(rec)), show(twin), n)
		return
	}
	if t2, perm, ok := c.untie(rec, t); ok {
		for i, j := range perm {
			if i != j {
				c.compared++
				c.diverge(fmt.Sprintf("%s[%d]", where, i), DivTieOrder, fmt.Sprintf("at %d", i), fmt.Sprintf("at %d", j), 1)
			}
		}
		t = t2
	}
	for i := range min(len(rec), len(t)) {
		c.value(fmt.Sprintf("%s[%d]", where, i), rec[i], t[i])
	}
	for i := len(t); i < len(rec); i++ {
		n := leaves(rec[i])
		c.compared += n
		c.diverge(fmt.Sprintf("%s[%d]", where, i), DivMissing, show(rec[i]), "", n)
	}
	for i := len(rec); i < len(t); i++ {
		c.compared++
		c.diverge(fmt.Sprintf("%s[%d]", where, i), DivExtra, "", show(t[i]), 1)
	}
}

func (c *comparison) str(where, rec string, twin any) {
	c.compared++
	if p, ok := parseWhole(rec); ok {
		if msg, kind := c.whole(where, p, twin); msg != "" {
			c.diverge(where, kind, rec, show(twin)+": "+msg, 1)
			if origin, ok := strings.CutPrefix(msg, repeatPrefix); ok {
				c.divs[len(c.divs)-1].Repeats = origin
			}
		}
		return
	}
	ts, ok := twin.(string)
	if !ok {
		c.diverge(where, DivType, show(rec), show(twin), 1)
		return
	}
	if !strings.Contains(rec, "{{") {
		if rec != ts {
			c.diverge(where, DivValue, show(rec), show(ts), 1)
		}
		return
	}
	if msg := c.template(where, rec, ts); msg != "" {
		c.diverge(where, DivValue, show(rec), show(ts)+msg, 1)
	}
}

// whole compares the twin's value with a placeholder that is the whole
// recorded value. It returns why they differ and the kind, or "".
func (c *comparison) whole(where string, p placeholder, twin any) (string, string) {
	if p.class == clsID && p.tag == tagNum {
		n, ok := twin.(json.Number)
		if !ok {
			return "not a number", DivType
		}
		return c.bindOne(where, p, n.String())
	}
	s, ok := twin.(string)
	if !ok {
		return "not a string", DivType
	}
	return c.bindOne(where, p, s)
}

// bindOne checks one twin string against a placeholder's format and binds it.
func (c *comparison) bindOne(where string, p placeholder, s string) (string, string) {
	formats := map[string]*regexp.Regexp{
		clsID: intRE, clsSHA: shaRE, clsDate: httpDateRE, clsInt: intRE,
		clsRequestID: requestIDRE, clsETag: etagRE, clsIP: ipRE,
	}
	if re, ok := formats[p.class]; ok && !re.MatchString(s) {
		return "not in the format of " + p.String(), DivFormat
	}
	switch p.class {
	case clsID, clsSHA, clsUpload:
		return c.b.bind(p.class, p.key, s, c.at(where)), DivIdentity
	case clsNode:
		if !isNode(s) || nodeTag(s) != p.tag {
			if t, ok := strings.CutPrefix(p.tag, tagLegacy); ok {
				return "not a legacy node ID of the type " + t, DivFormat
			}
			return "not a node ID with the prefix " + p.tag, DivFormat
		}
		return c.b.bind(p.class, p.key, s, c.at(where)), DivIdentity
	case clsToken:
		if s == "" {
			return "an empty token", DivFormat
		}
	case clsCursor:
		if s == "" {
			return "an empty cursor", DivFormat
		}
		c.b.cursors[p.key] = s
	case clsTime:
		if f := timeFormat(s); f != p.tag {
			return "a timestamp in the format " + p.tag + " was expected", DivFormat
		}
		t, err := parseTime(s)
		if err != nil {
			return err.Error(), DivFormat
		}
		return c.b.bindTime(p.key, t, c.at(where)), DivOrder
	case clsETag:
		// The twin's latest tag for GitHub's is remembered for a later
		// If-None-Match, which is how an ETag is checked: the 304 or 200 it
		// gets. Tags aren't bound strictly like IDs, since GitHub's change
		// with fields the twin doesn't serve.
		if p.key > 0 {
			c.b.etags[p.key] = opaqueTag(s)
		}
		if (p.tag == "weak") != strings.HasPrefix(s, "W/") {
			return "a " + p.tag + " ETag was expected", DivFormat
		}
	}
	return "", ""
}

// template matches a twin string against a recorded one with placeholders
// inside (a URL), binding each.
func (c *comparison) template(where, rec, twin string) string {
	marks := placeholderRE.FindAllStringSubmatchIndex(rec, -1)
	var re strings.Builder
	re.WriteString("^")
	last := 0
	ps := make([]placeholder, 0, len(marks))
	for _, m := range marks {
		re.WriteString(regexp.QuoteMeta(rec[last:m[0]]))
		p := fromMatch(submatches(rec, m))
		ps = append(ps, p)
		switch p.class {
		case clsID:
			re.WriteString(`(\d+)`)
		case clsSHA:
			re.WriteString(`([0-9a-f]{40})`)
		case clsUpload:
			re.WriteString(`([^/?#]+)`)
		case clsCursor:
			re.WriteString(`([^&>]+)`) // in a URL's query
		default:
			re.WriteString(`(.+?)`)
		}
		last = m[1]
	}
	re.WriteString(regexp.QuoteMeta(rec[last:]) + "$")
	got := regexp.MustCompile(re.String()).FindStringSubmatch(twin)
	if got == nil {
		return " (differs outside the placeholders)"
	}
	for i, p := range ps {
		if msg, _ := c.bindOne(where, p, got[i+1]); msg != "" {
			return ": " + msg
		}
	}
	return ""
}

func submatches(s string, idx []int) []string {
	out := make([]string, len(idx)/2)
	for i := range out {
		if idx[2*i] >= 0 {
			out[i] = s[idx[2*i]:idx[2*i+1]]
		}
	}
	return out
}

// untie puts the twin's list in GitHub's order when it holds every item
// GitHub's does (by IDs already bound) and differs only among items with an
// equal timestamp: GitHub's item at i and the one at the twin item's place
// share a created or updated moment. Then only the moves count
// (DivTieOrder), and every field is still compared item by item. Items the
// twin has beyond GitHub's (an account GitHub hides) go after GitHub's, in
// the twin's order, where they are compared as extra; a twin item's place
// among GitHub's is counted without them, so an extra item moves nothing.
// The []int is where the twin had GitHub's item i among GitHub's items.
func (c *comparison) untie(rec, twin []any) ([]any, []int, bool) {
	if len(rec) > len(twin) || len(rec) < 2 {
		return nil, nil, false
	}
	at := map[string]int{}
	for j, v := range twin {
		id, ok := twinItemID(v)
		if !ok {
			return nil, nil, false
		}
		at[id] = j
	}
	perm := make([]int, len(rec))
	used := make([]bool, len(twin))
	for i, v := range rec {
		key, ok := recItemID(v)
		if !ok {
			return nil, nil, false
		}
		bound, ok := c.b.strict[clsID][key]
		if !ok {
			return nil, nil, false
		}
		j, ok := at[bound]
		if !ok || used[j] {
			return nil, nil, false
		}
		perm[i], used[j] = j, true
	}
	// place is where each of GitHub's items is among GitHub's items in the
	// twin's list: its rank by twin index.
	place := make([]int, len(rec))
	for i, j := range perm {
		for _, k := range perm {
			if k < j {
				place[i]++
			}
		}
	}
	moved := len(twin) > len(rec)
	out := make([]any, 0, len(twin))
	for i, j := range perm {
		if p := place[i]; i != p {
			if !shareMoment(rec[i], rec[p], c.bestMatch) {
				return nil, nil, false
			}
			moved = true
		}
		out = append(out, twin[j])
	}
	if !moved {
		return nil, nil, false
	}
	for j, v := range twin {
		if !used[j] {
			out = append(out, v)
		}
	}
	return out, place, true
}

// item is a list element's own object: itself, or its node in an edge.
func item(v any) map[string]any {
	m, _ := v.(map[string]any)
	if n, ok := m["node"].(map[string]any); ok {
		return n
	}
	return m
}

func recItemID(v any) (int, bool) {
	m := item(v)
	for _, k := range idKeys {
		if s, ok := m[k].(string); ok {
			if p, ok := parseWhole(s); ok && p.class == clsID {
				return p.key, true
			}
		}
	}
	return 0, false
}

func twinItemID(v any) (string, bool) {
	m := item(v)
	for _, k := range idKeys {
		if n, ok := m[k].(json.Number); ok {
			return n.String(), true
		}
	}
	return "", false
}

// shareMoment says whether two recorded items have the same created or
// updated moment (the same rank), so a sort on it can't tell them apart, or,
// when the results are by best match, the same search score: best match
// ranks by score, and GitHub's order among equal scores follows no rule the
// captures show (card 071). A search sorted by another key orders by it, so
// equal scores tie nothing there.
func shareMoment(a, b any, bestMatch bool) bool {
	ma, mb := item(a), item(b)
	for _, k := range []string{"created_at", "updated_at", "createdAt", "updatedAt"} {
		if x, ok := ma[k].(string); ok && x == mb[k] && strings.HasPrefix(x, "{{"+clsTime+":") {
			return true
		}
	}
	if x, ok := ma["score"].(json.Number); ok && bestMatch {
		if y, ok := mb["score"].(json.Number); ok && x == y {
			return true
		}
	}
	return false
}

// idKeys are the keys a list item's database ID is under, REST and GraphQL.
var idKeys = []string{"id", keyDatabaseID} //nolint:gochecknoglobals // a constant list
