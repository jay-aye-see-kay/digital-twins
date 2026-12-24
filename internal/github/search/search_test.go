package search

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

func TestTokens(t *testing.T) {
	got, err := tokens(`org:acme  "two words" -topic:go in:"name" plain`)
	if err != nil {
		t.Fatal(err)
	}
	want := []token{
		{key: "org", value: "acme"}, {value: "two words", quoted: true}, {negated: true, key: "topic", value: "go"},
		{key: "in", value: "name"}, {value: "plain"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("tokens: %+v", got)
	}
	if _, err := tokens(`"open`); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("an unclosed quote: %v", err)
	}
}

func TestWordsMatchInOrder(t *testing.T) {
	for _, c := range []struct {
		text, term string
		want       bool
	}{
		{"ghtwin-alpha", "ghtwin", true},
		{"ghtwin-alpha", "ghtwin-alpha", true},
		{"ghtwin-bravo", "ghtwin-alpha", false},
		{"private-sandbox", "sandbox", true},
		{"sandbox", "sand", false},
		{"The public API", "public api", true},
		{"The public API", "api public", false},
	} {
		if got := contains(c.text, words(c.term)); got != c.want {
			t.Errorf("%q has %q: %v", c.text, c.term, got)
		}
	}
}

func TestIntRanges(t *testing.T) {
	for v, want := range map[string][]int{
		"3":     {3},
		">3":    {4, 5},
		">=3":   {3, 4, 5},
		"<3":    {0, 1, 2},
		"<=3":   {0, 1, 2, 3},
		"2..4":  {2, 3, 4},
		"2..*":  {2, 3, 4, 5},
		"*..1":  {0, 1},
		"*..*":  {0, 1, 2, 3, 4, 5},
		"10..2": nil,
	} {
		in, err := intRange(token{key: "stars", value: v})
		if err != nil {
			t.Fatalf("%s: %v", v, err)
		}
		var got []int
		for n := range 6 {
			if in(n) {
				got = append(got, n)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", v, got, want)
		}
	}
	for _, v := range []string{"", "x", ">", "1..x", "1.5"} {
		if _, err := intRange(token{key: "stars", value: v}); !errors.Is(err, ErrNotImplemented) {
			t.Errorf("%q: %v", v, err)
		}
	}
}

func TestDateRanges(t *testing.T) {
	day := func(s string) time.Time {
		d, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	start, last, next := day("2025-04-08T00:00:00Z"), day("2025-04-08T23:59:59Z"), day("2025-04-09T00:00:00Z")
	for v, want := range map[string][3]bool{
		// A date is its whole day, in UTC.
		"2025-04-08":             {true, true, false},
		">2025-04-08":            {false, false, true},
		">=2025-04-08":           {true, true, true},
		"<2025-04-08":            {false, false, false},
		"<=2025-04-08":           {true, true, false},
		"2025-04-01..2025-04-08": {true, true, false},
		"2025-04-08..*":          {true, true, true},
		// A time is its second, with its offset.
		"2025-04-08T23:59:59Z":      {false, true, false},
		"2025-04-09T01:00:00+01:00": {false, false, true},
		">2025-04-08T00:00:00":      {false, true, true},
	} {
		in, err := dateRange(token{key: "created", value: v})
		if err != nil {
			t.Fatalf("%s: %v", v, err)
		}
		if got := [3]bool{in(start), in(last), in(next)}; got != want {
			t.Errorf("%s: %v, want %v", v, got, want)
		}
	}
	if _, err := dateRange(token{key: "created", value: "yesterday"}); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("a word: %v", err)
	}
}

func TestParseErrors(t *testing.T) {
	for q, want := range map[string]error{
		"":                                    ErrMissing,
		"   ":                                 ErrMissing,
		strings.Repeat("a", 257):              ErrTooLong,
		"a AND b":                             ErrNotImplemented,
		"language:go":                         ErrNotImplemented,
		"a OR b":                              ErrNotImplemented,
		"a NOT":                               ErrNotImplemented,
		"NOT stars:1":                         ErrNotImplemented,
		"NOT -a":                              ErrNotImplemented,
		"NOT ":                                ErrNotImplemented,
		"NOT 42":                              ErrNotImplemented,
		"NOT a NOT b NOT c NOT d NOT e NOT f": ErrNotImplemented,
		"mirror:maybe":                        ErrNotImplemented,
		"good-first-issues:>1":                ErrNotImplemented,
		"user:@me":                            ErrNotImplemented,
		"sort:followers":                      ErrNotImplemented,
		"sort:stars-down":                     ErrNotImplemented,
		"sort:stars sort:forks":               ErrNotImplemented,
		"-sort:stars":                         ErrNotImplemented,
		"in:readme a":                         ErrNotImplemented,
		"is:internal":                         ErrNotImplemented,
		"fork:false":                          ErrNotImplemented,
		"-repo:a/b":                           ErrNotImplemented,
		"repo:noslash":                        ErrNotImplemented,
		"-in:name a":                          ErrNotImplemented,
	} {
		if _, err := ParseRepos(q); !errors.Is(err, want) {
			t.Errorf("repositories %q: %v, want %v", q, err, want)
		}
	}
	for _, q := range []string{"is:sponsorable", "language:go", "type:bot", "in:readme x", "user:alice", "org:acme", "sort:stars"} {
		if _, err := ParseUsers(q); !errors.Is(err, ErrNotImplemented) {
			t.Errorf("users %q: %v", q, err)
		}
	}
	if _, err := ParseRepos(strings.Repeat("a", 256)); err != nil {
		t.Errorf("256 characters: %v", err)
	}
}

func repo(id int64, owner, name string, fork bool) orgproj.SearchRepo {
	var r orgproj.SearchRepo
	r.ID, r.Owner, r.Name = id, orgproj.Actor{Login: owner, Kind: orgproj.KindOrganization}, name
	r.Visibility, r.Fork = orgdomain.Public, fork
	return r
}

func TestForksAreLeftOut(t *testing.T) {
	src, fork := repo(1, "acme", "api", false), repo(2, "acme", "api-fork", true)
	for q, want := range map[string][2]bool{
		"org:acme":           {true, false},
		"org:acme fork:true": {true, true},
		"org:acme fork:only": {false, true},
	} {
		p, err := ParseRepos(q)
		if err != nil {
			t.Fatal(err)
		}
		if got := [2]bool{p.Match(src), p.Match(fork)}; got != want {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
}

// TestNotNegatesAWord: NOT is "-" before a word (GitHub's docs), and in
// quotes, or lower case, a word itself.
func TestNotNegatesAWord(t *testing.T) {
	plain, both := repo(1, "acme", "api", false), repo(2, "acme", "not-api-docs", false)
	for q, want := range map[string][2]bool{
		"api":                  {true, true},
		"api NOT docs":         {true, false},
		"api -docs":            {true, false},
		`api NOT "api docs"`:   {true, false},
		"NOT docs api":         {true, false},
		`"NOT" api`:            {false, true},
		"not api":              {false, true},
		"NOT docs NOT missing": {true, false},
	} {
		p, err := ParseRepos(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if got := [2]bool{p.Match(plain), p.Match(both)}; got != want {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
}

func TestTemplatesAndMirrors(t *testing.T) {
	plain, tmpl := repo(1, "acme", "api", false), repo(2, "acme", "starter", false)
	tmpl.IsTemplate = true
	for q, want := range map[string][2]bool{
		"template:true":  {false, true},
		"template:false": {true, false},
		"-template:true": {true, false},
		"mirror:true":    {false, false},
		"mirror:false":   {true, true},
		"-mirror:true":   {true, true},
	} {
		p, err := ParseRepos(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if got := [2]bool{p.Match(plain), p.Match(tmpl)}; got != want {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
}

func TestSortTieBreak(t *testing.T) {
	rs := []orgproj.SearchRepo{repo(3, "a", "c", false), repo(1, "a", "a", false), repo(2, "a", "b", false)}
	rs[0].Stars, rs[1].Stars, rs[2].Stars = 1, 1, 2
	ids := func() []int64 {
		out := make([]int64, 0, len(rs))
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	if err := SortRepos(rs, SortStars, ""); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, []int64{2, 3, 1}) {
		t.Errorf("stars desc: %v", got)
	}
	if err := SortRepos(rs, SortStars, "asc"); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, []int64{1, 3, 2}) {
		t.Errorf("stars asc: %v", got)
	}
	if err := SortRepos(rs, "", "desc"); err != nil {
		t.Fatal(err)
	}
	if got := ids(); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Errorf("best match: %v", got)
	}
}

// TestUserSortTiesInBestMatch: equal keys come in best match's order (public
// repositories, then ID, both descending) whichever way the sort runs
// (captured: search 071, 072 and 074).
func TestUserSortTiesInBestMatch(t *testing.T) {
	acct := func(id int64, repos int) orgproj.SearchAccount {
		return orgproj.SearchAccount{ID: id, PublicRepos: repos}
	}
	as := []orgproj.SearchAccount{acct(47, 0), acct(39, 2), acct(58, 0)}
	ids := func() []int64 {
		out := make([]int64, 0, len(as))
		for _, a := range as {
			out = append(out, a.ID)
		}
		return out
	}
	for _, c := range []struct {
		sort, order string
		want        []int64
	}{
		{SortFollowers, "", []int64{39, 58, 47}},
		{SortFollowers, "asc", []int64{39, 58, 47}},
		{SortRepositories, "asc", []int64{58, 47, 39}},
		{"", "asc", []int64{39, 58, 47}},
	} {
		SortUsers(as, c.sort, c.order)
		if got := ids(); !slices.Equal(got, c.want) {
			t.Errorf("sort=%s order=%s: %v, want %v", c.sort, c.order, got, c.want)
		}
	}
}

// TestUserQueryRules: a login keyword's last word matches by prefix (search
// 067), and -type: filters nothing (search 066).
func TestUserQueryRules(t *testing.T) {
	user := func(login, kind string) orgproj.SearchAccount {
		return orgproj.SearchAccount{Login: login, Kind: kind}
	}
	alpha, bravo, lab := user("ghtwin-alpha", orgproj.KindUser), user("ghtwin-bravo", orgproj.KindUser), user("ghtwin-lab", orgproj.KindOrganization)
	for q, want := range map[string][3]bool{
		"ghtwin-al":        {true, false, false},
		"ghtwin-a":         {true, false, false},
		"gh-alpha":         {false, false, false},
		"ghtwin -type:org": {true, true, true},
		"ghtwin type:org":  {false, false, true},
	} {
		u, err := ParseUsers(q)
		if err != nil {
			t.Fatal(err)
		}
		if got := [3]bool{u.Match(alpha), u.Match(bravo), u.Match(lab)}; got != want {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
}
