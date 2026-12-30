package faults_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

func TestMatches(t *testing.T) {
	t.Parallel()
	get := func(path string) faults.Request { return faults.Request{Method: http.MethodGet, Path: path} }
	for _, tc := range []struct {
		rule faults.Rule
		req  faults.Request
		want bool
	}{
		{faults.Rule{Path: "/repos/{owner}/{repo}/pulls"}, get("/repos/acme/api/pulls"), true},
		{faults.Rule{Path: "/repos/{owner}/{repo}/pulls"}, get("/repos/ACME/api/pulls/"), true},
		{faults.Rule{Path: "/Repos/acme/api"}, get("/repos/acme/api"), true},
		{faults.Rule{Path: "/repos/{owner}/{repo}/pulls"}, get("/repos/acme/api/pulls/1"), false},
		{faults.Rule{Path: "/repos/{owner}/{repo}/pulls"}, get("/repos/acme/api"), false},
		{faults.Rule{Path: "/repos/*/api"}, get("/repos//api"), false},
		{faults.Rule{Path: "/repos/**"}, get("/repos"), true},
		{faults.Rule{Path: "/repos/**"}, get("/repos/a/b/c"), true},
		{faults.Rule{Path: "/repos/**"}, get("/orgs/a"), false},
		{faults.Rule{Path: "/**"}, get("/"), true},
		{faults.Rule{Path: "/"}, get("/"), true},
		{faults.Rule{Path: "/"}, get("/user"), false},
		{faults.Rule{Path: "/user", Method: http.MethodPost}, get("/user"), false},
		{faults.Rule{Path: "/user", Method: http.MethodGet}, get("/user"), true},
		{faults.Rule{Path: "/graphql"}, faults.Request{Method: http.MethodPost, Path: "/graphql", Operation: "Q"}, true},
		{faults.Rule{Operation: "Q"}, faults.Request{Method: http.MethodPost, Path: "/graphql", Operation: "Q"}, true},
		{faults.Rule{Operation: "Q"}, faults.Request{Method: http.MethodPost, Path: "/graphql", Operation: "q"}, false},
		{faults.Rule{Operation: "Q"}, faults.Request{Method: http.MethodPost, Path: "/graphql"}, false},
		{faults.Rule{Operation: "Q"}, faults.Request{Method: http.MethodGet, Path: "/graphql", Operation: "Q"}, false},
		{faults.Rule{Operation: "Q"}, faults.Request{Method: http.MethodPost, Path: "/user", Operation: "Q"}, false},
		{faults.Rule{Webhook: &faults.WebhookMatch{}}, get("/"), false},
	} {
		if got := tc.rule.Matches(tc.req); got != tc.want {
			t.Errorf("%+v matches %+v: %v, want %v", tc.rule, tc.req, got, tc.want)
		}
	}
}

func TestMatchesDelivery(t *testing.T) {
	t.Parallel()
	opened := faults.Delivery{Event: "pull_request", Action: "opened", App: "reviewer"}
	for _, tc := range []struct {
		match *faults.WebhookMatch
		d     faults.Delivery
		want  bool
	}{
		{nil, opened, false},
		{&faults.WebhookMatch{}, opened, true},
		{&faults.WebhookMatch{Event: "pull_request", Action: "opened", App: "Reviewer"}, opened, true},
		{&faults.WebhookMatch{Event: "pull_request_review"}, opened, false},
		{&faults.WebhookMatch{Action: "closed"}, opened, false},
		{&faults.WebhookMatch{App: "other"}, opened, false},
		{&faults.WebhookMatch{Action: "opened"}, faults.Delivery{Event: "push", App: "reviewer"}, false},
	} {
		if got := (faults.Rule{Webhook: tc.match}).MatchesDelivery(tc.d); got != tc.want {
			t.Errorf("%+v matches %+v: %v, want %v", tc.match, tc.d, got, tc.want)
		}
	}
}

func TestInWindow(t *testing.T) {
	t.Parallel()
	one, three := 1, 3
	for _, tc := range []struct {
		name string
		rule faults.Rule
		want string // calls 1..6, x for faulted
	}{
		{"every call", faults.Rule{}, "xxxxxx"},
		{"the 3rd", faults.Rule{After: 2, Times: &one}, "..x..."},
		{"the next 3", faults.Rule{Times: &three}, "xxx..."},
		{"from the 5th", faults.Rule{After: 4}, "....xx"},
	} {
		var b strings.Builder
		for n := int64(1); n <= 6; n++ {
			if tc.rule.InWindow(n) {
				b.WriteByte('x')
			} else {
				b.WriteByte('.')
			}
		}
		if got := b.String(); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, b.String(), tc.want)
		}
	}
}

func by(actor string, p write.Payload) write.Write {
	return write.Write{Seq: 1, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Actor: actor, Payload: p}
}

// refusal is why the state doesn't take a write.
func refusal(t *testing.T, w write.Write) error {
	t.Helper()
	p, err := statedb.New(faults.Module())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close() //nolint:errcheck // a test
	p.Bind(func() time.Time { return w.At })
	return p.Ask(t.Context(), func(db statedb.DB) error { return p.Check(db, w) }) //nolint:wrapcheck // for the test to see
}

func TestCheck(t *testing.T) {
	t.Parallel()
	ok := faults.FaultScripted{Path: "/user", Effect: faults.Timeout}
	if err := refusal(t, by("twin", ok)); err != nil {
		t.Errorf("valid rule: %v", err)
	}
	if err := refusal(t, by("twin", faults.FaultsCleared{})); err != nil {
		t.Errorf("clear: %v", err)
	}
	for _, p := range []write.Payload{ok, faults.FaultsCleared{}} {
		if err := refusal(t, by("alice", p)); !errors.Is(err, write.ErrNotAllowed) {
			t.Errorf("%T by a user: %v", p, err)
		}
	}
	neg, zero := -1, 0
	for name, r := range map[string]faults.Rule{
		"no effect":           {Path: "/user"},
		"neither":             {Effect: faults.Timeout},
		"both":                {Path: "/graphql", Operation: "Q", Effect: faults.Timeout},
		"lower-case method":   {Path: "/user", Method: "get", Effect: faults.Timeout},
		"operation not POST":  {Operation: "Q", Method: http.MethodGet, Effect: faults.Timeout},
		"relative path":       {Path: "user", Effect: faults.Timeout},
		"query string":        {Path: "/user?x=1", Effect: faults.Timeout},
		"negative after":      {Path: "/user", After: -1, Effect: faults.Timeout},
		"zero times":          {Path: "/user", Times: &zero, Effect: faults.Timeout},
		"wrong status":        {Path: "/user", Status: 500, Effect: faults.PrimaryRateLimit},
		"502 with status 503": {Path: "/user", Status: 503, Effect: faults.BadGateway},
		"retry on primary":    {Path: "/user", RetryAfter: &zero, Effect: faults.PrimaryRateLimit},
		"negative retry":      {Path: "/user", RetryAfter: &neg, Effect: faults.SecondaryRateLimit},
		"reset on secondary":  {Path: "/user", ResetAfter: &zero, Effect: faults.SecondaryRateLimit},
		"** not last":         {Path: "/**/user", Effect: faults.Timeout},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); !errors.Is(err, write.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestCheckWebhookRules: each rule of deliveries, and that neither kind of rule
// takes what is the other's.
func TestCheckWebhookRules(t *testing.T) {
	t.Parallel()
	zero := 0
	every, pulls := &faults.WebhookMatch{}, &faults.WebhookMatch{Event: "pull_request", Action: "opened", App: "reviewer"}
	for _, r := range []faults.Rule{
		{Webhook: every, Effect: faults.Drop},
		{Webhook: pulls, Effect: faults.Delay, Seconds: faults.MaxDeliveryDelay},
		{Webhook: pulls, Effect: faults.Reorder, After: 1},
		{Webhook: every, Effect: faults.Duplicate},
		{Webhook: every, Effect: faults.DeliveryTimeout},
		{Webhook: every, Effect: faults.ConnectionFailed},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); err != nil {
			t.Errorf("%s: %v", r.Effect, err)
		}
	}
	for name, r := range map[string]faults.Rule{
		"webhook and path":           {Webhook: every, Path: "/user", Effect: faults.Drop},
		"webhook and operation":      {Webhook: every, Operation: "Q", Effect: faults.Drop},
		"a call's effect on webhook": {Webhook: every, Effect: faults.Timeout},
		"a webhook's effect on path": {Path: "/user", Effect: faults.Drop},
		"no effect on webhook":       {Webhook: every},
		"an event there isn't":       {Webhook: &faults.WebhookMatch{Event: "pull_requests"}, Effect: faults.Drop},
		"webhook with a method":      {Webhook: every, Method: http.MethodPost, Effect: faults.Drop},
		"webhook with a status":      {Webhook: every, Status: 504, Effect: faults.DeliveryTimeout},
		"webhook negative after":     {Webhook: every, After: -1, Effect: faults.Drop},
		"webhook zero times":         {Webhook: every, Times: &zero, Effect: faults.Drop},
		"delay without seconds":      {Webhook: every, Effect: faults.Delay},
		"delay too long":             {Webhook: every, Effect: faults.Delay, Seconds: faults.MaxDeliveryDelay + 1},
		"seconds of a drop":          {Webhook: every, Effect: faults.Drop, Seconds: 1},
		"seconds of a call's":        {Path: "/user", Effect: faults.Timeout, Seconds: 1},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); !errors.Is(err, write.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestCheckRegistryRules: each rule of a registry's requests, that it takes none
// of the API's effects nor the API its own, and that neither matches the other's.
func TestCheckRegistryRules(t *testing.T) {
	t.Parallel()
	zero, neg, none, less := 0, -1, int64(0), int64(-1)
	docker, npm := faults.RegistryContainer, faults.RegistryNPM
	for _, r := range []faults.Rule{
		{Registry: docker, Path: "/v2/**", Effect: faults.TooManyRequests, RetryAfter: &zero},
		{Registry: npm, Path: "/**", Method: http.MethodGet, Effect: faults.BadGateway},
		{Registry: docker, Path: "/_blobs/*", Effect: faults.ServiceUnavailable, After: 2},
		{Registry: docker, Path: "/_blobs/*", Effect: faults.CutOff, Bytes: &none},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); err != nil {
			t.Errorf("%s: %v", r.Effect, err)
		}
	}
	for name, r := range map[string]faults.Rule{
		"a registry there isn't":     {Registry: "maven", Path: "/**", Effect: faults.BadGateway},
		"no path":                    {Registry: docker, Effect: faults.BadGateway},
		"an operation":               {Registry: docker, Operation: "Q", Effect: faults.BadGateway},
		"a webhook":                  {Registry: docker, Webhook: &faults.WebhookMatch{}, Effect: faults.Drop},
		"an effect of the API's":     {Registry: docker, Path: "/**", Effect: faults.SecondaryRateLimit},
		"the API with a registry's":  {Path: "/**", Effect: faults.TooManyRequests},
		"the API cut off":            {Path: "/**", Effect: faults.CutOff, Bytes: &none},
		"cut off with no bytes":      {Registry: docker, Path: "/**", Effect: faults.CutOff},
		"cut off below 0":            {Registry: docker, Path: "/**", Effect: faults.CutOff, Bytes: &less},
		"bytes of another":           {Registry: docker, Path: "/**", Effect: faults.BadGateway, Bytes: &none},
		"cut off with a status":      {Registry: docker, Path: "/**", Effect: faults.CutOff, Bytes: &none, Status: 502},
		"cut off with a retry":       {Registry: docker, Path: "/**", Effect: faults.CutOff, Bytes: &none, RetryAfter: &zero},
		"too many, a negative retry": {Registry: docker, Path: "/**", Effect: faults.TooManyRequests, RetryAfter: &neg},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); !errors.Is(err, write.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	origins := []faults.Registry{"", docker, npm}
	for _, of := range origins {
		for _, to := range origins {
			rule, q := faults.Rule{Registry: of, Path: "/**"}, faults.Request{Registry: to, Path: "/x"}
			if rule.Matches(q) != (of == to) {
				t.Errorf("a rule of %q matches a request to %q: %t", of, to, of != to)
			}
		}
	}
}

// TestCheckGitRules: each rule of git's requests, what is refused of one, and
// that neither it nor an API rule matches the other's requests.
func TestCheckGitRules(t *testing.T) {
	t.Parallel()
	none := int64(0)
	every := &faults.GitMatch{}
	pack := &faults.GitMatch{Repo: "acme/api", Request: faults.GitUploadPack}
	for _, r := range []faults.Rule{
		{Git: every, Effect: faults.BadGateway},
		{Git: pack, Effect: faults.ServiceUnavailable, After: 2},
		{Git: pack, Effect: faults.Timeout, Status: http.StatusGatewayTimeout},
		{Git: &faults.GitMatch{Repo: "acme/*"}, Effect: faults.CutOff, Bytes: &none},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); err != nil {
			t.Errorf("%s: %v", r.Effect, err)
		}
	}
	for name, r := range map[string]faults.Rule{
		"git and path":             {Git: every, Path: "/**", Effect: faults.BadGateway},
		"git and a registry":       {Git: every, Registry: faults.RegistryNPM, Effect: faults.BadGateway},
		"git and a webhook":        {Git: every, Webhook: &faults.WebhookMatch{}, Effect: faults.Drop},
		"a method":                 {Git: every, Method: http.MethodGet, Effect: faults.BadGateway},
		"an effect of the API's":   {Git: every, Effect: faults.SecondaryRateLimit},
		"an effect of a registry":  {Git: every, Effect: faults.TooManyRequests},
		"cut off with no bytes":    {Git: every, Effect: faults.CutOff},
		"cut off with a status":    {Git: every, Effect: faults.CutOff, Bytes: &none, Status: 502},
		"a status not its own":     {Git: every, Effect: faults.Timeout, Status: 500},
		"a repo with no owner":     {Git: &faults.GitMatch{Repo: "api"}, Effect: faults.BadGateway},
		"a repo with a path":       {Git: &faults.GitMatch{Repo: "acme/api/info"}, Effect: faults.BadGateway},
		"a repo of **":             {Git: &faults.GitMatch{Repo: "acme/**"}, Effect: faults.BadGateway},
		"a repo with its .git":     {Git: &faults.GitMatch{Repo: "acme/api.git"}, Effect: faults.BadGateway},
		"a request there isn't":    {Git: &faults.GitMatch{Request: "HEAD"}, Effect: faults.BadGateway},
		"the API on info/refs":     {Path: "/acme/api.git/info/refs", Effect: faults.BadGateway},
		"the API on a pack":        {Path: "/{owner}/{repo}/git-upload-pack", Effect: faults.BadGateway},
		"the API on a push's pack": {Path: "/acme/api/git-receive-pack", Effect: faults.BadGateway},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); !errors.Is(err, write.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	req := func(repo string, request faults.GitRequest) faults.Request {
		return faults.Request{Path: "/" + repo + ".git/" + string(request), Git: &faults.GitMatch{Repo: repo, Request: request}}
	}
	for _, tc := range []struct {
		rule faults.Rule
		req  faults.Request
		want bool
	}{
		{faults.Rule{Git: every}, req("acme/api", faults.GitInfoRefs), true},
		{faults.Rule{Git: pack}, req("Acme/API", faults.GitUploadPack), true},
		{faults.Rule{Git: pack}, req("acme/api", faults.GitReceivePack), false},
		{faults.Rule{Git: pack}, req("acme/web", faults.GitUploadPack), false},
		{faults.Rule{Git: &faults.GitMatch{Repo: "acme/*"}}, req("acme/web", faults.GitUploadPack), true},
		{faults.Rule{Git: &faults.GitMatch{Repo: "{owner}/web"}}, req("acme/api", faults.GitUploadPack), false},
		{faults.Rule{Git: every}, faults.Request{Path: "/repos/acme/api"}, false},
		{faults.Rule{Path: "/**"}, req("acme/api", faults.GitInfoRefs), false},
	} {
		if got := tc.rule.Matches(tc.req); got != tc.want {
			t.Errorf("%+v matches %+v: %v, want %v", tc.rule, tc.req, got, tc.want)
		}
	}
}

// TestCheckGraphQLRules: each rule that is GraphQL's alone, what is refused of
// one, and that a size rule matches only an answer, and only one over its size.
func TestCheckGraphQLRules(t *testing.T) {
	t.Parallel()
	none, less := int64(0), int64(-1)
	at := func(path string) *faults.FieldError { return &faults.FieldError{Path: path} }
	typed := func(typ, message string) *faults.FieldError {
		return &faults.FieldError{Path: "viewer", Type: typ, Message: message}
	}
	const put, timeout = faults.GraphQLError, faults.QueryTimeout
	for _, r := range []faults.Rule{
		{Operation: "Q", Effect: put, Error: at("repository.pullRequests.nodes[10].title")},
		{Operation: "Q", Effect: put, Error: typed("RATE_LIMITED", "")},
		{Path: "/graphql", Method: http.MethodPost, Effect: put, Error: typed("NOT_FOUND", "No.")},
		{Operation: "Q", Effect: timeout, Status: http.StatusBadGateway},
		{Path: "/graphql", Effect: timeout, OverNodes: &none},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	for name, r := range map[string]faults.Rule{
		"an error on REST":            {Path: "/user", Effect: put, Error: at("viewer")},
		"an error on GET":             {Path: "/graphql", Method: http.MethodGet, Effect: put, Error: at("viewer")},
		"an error with a status":      {Operation: "Q", Effect: put, Error: at("viewer"), Status: 502},
		"no error":                    {Operation: "Q", Effect: put},
		"no path":                     {Operation: "Q", Effect: put, Error: at("")},
		"a path to an item":           {Operation: "Q", Effect: put, Error: at("nodes[0]")},
		"a path with a slash":         {Operation: "Q", Effect: put, Error: at("repository/name")},
		"a path with a wildcard":      {Operation: "Q", Effect: put, Error: at("nodes[*].id")},
		"a type there isn't":          {Operation: "Q", Effect: put, Error: typed("BROKEN", "No.")},
		"a type with no message":      {Operation: "Q", Effect: put, Error: typed("FORBIDDEN", "")},
		"an error of another effect":  {Operation: "Q", Effect: timeout, Error: at("viewer")},
		"an error of a webhook":       {Webhook: &faults.WebhookMatch{}, Effect: faults.Drop, Error: at("viewer")},
		"an error of git":             {Git: &faults.GitMatch{}, Effect: faults.BadGateway, Error: at("viewer")},
		"a query timeout on REST":     {Path: "/**", Effect: timeout},
		"a query timeout with 504":    {Operation: "Q", Effect: timeout, Status: 504},
		"a size below 0":              {Operation: "Q", Effect: timeout, OverNodes: &less},
		"a size of another effect":    {Operation: "Q", Effect: faults.Timeout, OverNodes: &none},
		"a size of a registry's rule": {Registry: faults.RegistryNPM, Path: "/**", Effect: faults.BadGateway, OverNodes: &none},
	} {
		if err := refusal(t, by("twin", faults.FaultScripted{Rule: r})); !errors.Is(err, write.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	two, three := int64(2), int64(3)
	answer := faults.Request{Method: http.MethodPost, Path: "/graphql", Operation: "Q"}
	for _, tc := range []struct {
		over, nodes *int64
		want        bool
	}{{nil, nil, true}, {nil, &two, false}, {&two, nil, false}, {&two, &two, false}, {&two, &three, true}} {
		answer.Nodes = tc.nodes
		if got := (faults.Rule{Operation: "Q", OverNodes: tc.over}).Matches(answer); got != tc.want {
			t.Errorf("over %v matches %v: %v, want %v", tc.over, tc.nodes, got, tc.want)
		}
	}
}
