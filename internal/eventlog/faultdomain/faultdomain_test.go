package faultdomain_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
)

func TestMatches(t *testing.T) {
	t.Parallel()
	get := func(path string) faultdomain.Request { return faultdomain.Request{Method: http.MethodGet, Path: path} }
	for _, tc := range []struct {
		rule faultdomain.Rule
		req  faultdomain.Request
		want bool
	}{
		{faultdomain.Rule{Path: "/repos/{owner}/{repo}/pulls"}, get("/repos/acme/api/pulls"), true},
		{faultdomain.Rule{Path: "/repos/{owner}/{repo}/pulls"}, get("/repos/ACME/api/pulls/"), true},
		{faultdomain.Rule{Path: "/Repos/acme/api"}, get("/repos/acme/api"), true},
		{faultdomain.Rule{Path: "/repos/{owner}/{repo}/pulls"}, get("/repos/acme/api/pulls/1"), false},
		{faultdomain.Rule{Path: "/repos/{owner}/{repo}/pulls"}, get("/repos/acme/api"), false},
		{faultdomain.Rule{Path: "/repos/*/api"}, get("/repos//api"), false},
		{faultdomain.Rule{Path: "/repos/**"}, get("/repos"), true},
		{faultdomain.Rule{Path: "/repos/**"}, get("/repos/a/b/c"), true},
		{faultdomain.Rule{Path: "/repos/**"}, get("/orgs/a"), false},
		{faultdomain.Rule{Path: "/**"}, get("/"), true},
		{faultdomain.Rule{Path: "/"}, get("/"), true},
		{faultdomain.Rule{Path: "/"}, get("/user"), false},
		{faultdomain.Rule{Path: "/user", Method: http.MethodPost}, get("/user"), false},
		{faultdomain.Rule{Path: "/user", Method: http.MethodGet}, get("/user"), true},
		{faultdomain.Rule{Path: "/graphql"}, faultdomain.Request{Method: http.MethodPost, Path: "/graphql", Operation: "Q"}, true},
		{faultdomain.Rule{Operation: "Q"}, faultdomain.Request{Method: http.MethodPost, Path: "/graphql", Operation: "Q"}, true},
		{faultdomain.Rule{Operation: "Q"}, faultdomain.Request{Method: http.MethodPost, Path: "/graphql", Operation: "q"}, false},
		{faultdomain.Rule{Operation: "Q"}, faultdomain.Request{Method: http.MethodPost, Path: "/graphql"}, false},
		{faultdomain.Rule{Operation: "Q"}, faultdomain.Request{Method: http.MethodGet, Path: "/graphql", Operation: "Q"}, false},
		{faultdomain.Rule{Operation: "Q"}, faultdomain.Request{Method: http.MethodPost, Path: "/user", Operation: "Q"}, false},
		{faultdomain.Rule{Webhook: &faultdomain.WebhookMatch{}}, get("/"), false},
	} {
		if got := tc.rule.Matches(tc.req); got != tc.want {
			t.Errorf("%+v matches %+v: %v, want %v", tc.rule, tc.req, got, tc.want)
		}
	}
}

func TestMatchesDelivery(t *testing.T) {
	t.Parallel()
	opened := faultdomain.Delivery{Event: "pull_request", Action: "opened", App: "reviewer"}
	for _, tc := range []struct {
		match *faultdomain.WebhookMatch
		d     faultdomain.Delivery
		want  bool
	}{
		{nil, opened, false},
		{&faultdomain.WebhookMatch{}, opened, true},
		{&faultdomain.WebhookMatch{Event: "pull_request", Action: "opened", App: "Reviewer"}, opened, true},
		{&faultdomain.WebhookMatch{Event: "pull_request_review"}, opened, false},
		{&faultdomain.WebhookMatch{Action: "closed"}, opened, false},
		{&faultdomain.WebhookMatch{App: "other"}, opened, false},
		{&faultdomain.WebhookMatch{Action: "opened"}, faultdomain.Delivery{Event: "push", App: "reviewer"}, false},
	} {
		if got := (faultdomain.Rule{Webhook: tc.match}).MatchesDelivery(tc.d); got != tc.want {
			t.Errorf("%+v matches %+v: %v, want %v", tc.match, tc.d, got, tc.want)
		}
	}
}

func TestInWindow(t *testing.T) {
	t.Parallel()
	one, three := 1, 3
	for _, tc := range []struct {
		name string
		rule faultdomain.Rule
		want string // calls 1..6, x for faulted
	}{
		{"every call", faultdomain.Rule{}, "xxxxxx"},
		{"the 3rd", faultdomain.Rule{After: 2, Times: &one}, "..x..."},
		{"the next 3", faultdomain.Rule{Times: &three}, "xxx..."},
		{"from the 5th", faultdomain.Rule{After: 4}, "....xx"},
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

func ev(actor string, p eventlog.Payload) eventlog.Event {
	return eventlog.Event{Seq: 1, At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Actor: actor, Payload: p}
}

func TestCheck(t *testing.T) {
	t.Parallel()
	ok := faultdomain.FaultScripted{Path: "/user", Effect: faultdomain.Timeout}
	if err := faultdomain.Check(ev("twin", ok)); err != nil {
		t.Errorf("valid rule: %v", err)
	}
	if err := faultdomain.Check(ev("twin", faultdomain.FaultsCleared{})); err != nil {
		t.Errorf("clear: %v", err)
	}
	for _, p := range []eventlog.Payload{ok, faultdomain.FaultsCleared{}} {
		if err := faultdomain.Check(ev("alice", p)); !errors.Is(err, eventlog.ErrNotAllowed) {
			t.Errorf("%T by a user: %v", p, err)
		}
	}
	neg, zero := -1, 0
	for name, r := range map[string]faultdomain.Rule{
		"no effect":           {Path: "/user"},
		"neither":             {Effect: faultdomain.Timeout},
		"both":                {Path: "/graphql", Operation: "Q", Effect: faultdomain.Timeout},
		"lower-case method":   {Path: "/user", Method: "get", Effect: faultdomain.Timeout},
		"operation not POST":  {Operation: "Q", Method: http.MethodGet, Effect: faultdomain.Timeout},
		"relative path":       {Path: "user", Effect: faultdomain.Timeout},
		"query string":        {Path: "/user?x=1", Effect: faultdomain.Timeout},
		"negative after":      {Path: "/user", After: -1, Effect: faultdomain.Timeout},
		"zero times":          {Path: "/user", Times: &zero, Effect: faultdomain.Timeout},
		"wrong status":        {Path: "/user", Status: 500, Effect: faultdomain.PrimaryRateLimit},
		"502 with status 503": {Path: "/user", Status: 503, Effect: faultdomain.BadGateway},
		"retry on primary":    {Path: "/user", RetryAfter: &zero, Effect: faultdomain.PrimaryRateLimit},
		"negative retry":      {Path: "/user", RetryAfter: &neg, Effect: faultdomain.SecondaryRateLimit},
		"reset on secondary":  {Path: "/user", ResetAfter: &zero, Effect: faultdomain.SecondaryRateLimit},
		"** not last":         {Path: "/**/user", Effect: faultdomain.Timeout},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestCheckWebhookRules: each rule of deliveries, and that neither kind of rule
// takes what is the other's.
func TestCheckWebhookRules(t *testing.T) {
	t.Parallel()
	zero := 0
	every, pulls := &faultdomain.WebhookMatch{}, &faultdomain.WebhookMatch{Event: "pull_request", Action: "opened", App: "reviewer"}
	for _, r := range []faultdomain.Rule{
		{Webhook: every, Effect: faultdomain.Drop},
		{Webhook: pulls, Effect: faultdomain.Delay, Seconds: faultdomain.MaxDeliveryDelay},
		{Webhook: pulls, Effect: faultdomain.Reorder, After: 1},
		{Webhook: every, Effect: faultdomain.Duplicate},
		{Webhook: every, Effect: faultdomain.DeliveryTimeout},
		{Webhook: every, Effect: faultdomain.ConnectionFailed},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); err != nil {
			t.Errorf("%s: %v", r.Effect, err)
		}
	}
	for name, r := range map[string]faultdomain.Rule{
		"webhook and path":           {Webhook: every, Path: "/user", Effect: faultdomain.Drop},
		"webhook and operation":      {Webhook: every, Operation: "Q", Effect: faultdomain.Drop},
		"a call's effect on webhook": {Webhook: every, Effect: faultdomain.Timeout},
		"a webhook's effect on path": {Path: "/user", Effect: faultdomain.Drop},
		"no effect on webhook":       {Webhook: every},
		"an event there isn't":       {Webhook: &faultdomain.WebhookMatch{Event: "pull_requests"}, Effect: faultdomain.Drop},
		"webhook with a method":      {Webhook: every, Method: http.MethodPost, Effect: faultdomain.Drop},
		"webhook with a status":      {Webhook: every, Status: 504, Effect: faultdomain.DeliveryTimeout},
		"webhook negative after":     {Webhook: every, After: -1, Effect: faultdomain.Drop},
		"webhook zero times":         {Webhook: every, Times: &zero, Effect: faultdomain.Drop},
		"delay without seconds":      {Webhook: every, Effect: faultdomain.Delay},
		"delay too long":             {Webhook: every, Effect: faultdomain.Delay, Seconds: faultdomain.MaxDeliveryDelay + 1},
		"seconds of a drop":          {Webhook: every, Effect: faultdomain.Drop, Seconds: 1},
		"seconds of a call's":        {Path: "/user", Effect: faultdomain.Timeout, Seconds: 1},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestCheckRegistryRules: each rule of a registry's requests, that it takes none
// of the API's effects nor the API its own, and that neither matches the other's.
func TestCheckRegistryRules(t *testing.T) {
	t.Parallel()
	zero, neg, none, less := 0, -1, int64(0), int64(-1)
	docker, npm := faultdomain.RegistryContainer, faultdomain.RegistryNPM
	for _, r := range []faultdomain.Rule{
		{Registry: docker, Path: "/v2/**", Effect: faultdomain.TooManyRequests, RetryAfter: &zero},
		{Registry: npm, Path: "/**", Method: http.MethodGet, Effect: faultdomain.BadGateway},
		{Registry: docker, Path: "/_blobs/*", Effect: faultdomain.ServiceUnavailable, After: 2},
		{Registry: docker, Path: "/_blobs/*", Effect: faultdomain.CutOff, Bytes: &none},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); err != nil {
			t.Errorf("%s: %v", r.Effect, err)
		}
	}
	for name, r := range map[string]faultdomain.Rule{
		"a registry there isn't":     {Registry: "maven", Path: "/**", Effect: faultdomain.BadGateway},
		"no path":                    {Registry: docker, Effect: faultdomain.BadGateway},
		"an operation":               {Registry: docker, Operation: "Q", Effect: faultdomain.BadGateway},
		"a webhook":                  {Registry: docker, Webhook: &faultdomain.WebhookMatch{}, Effect: faultdomain.Drop},
		"an effect of the API's":     {Registry: docker, Path: "/**", Effect: faultdomain.SecondaryRateLimit},
		"the API with a registry's":  {Path: "/**", Effect: faultdomain.TooManyRequests},
		"the API cut off":            {Path: "/**", Effect: faultdomain.CutOff, Bytes: &none},
		"cut off with no bytes":      {Registry: docker, Path: "/**", Effect: faultdomain.CutOff},
		"cut off below 0":            {Registry: docker, Path: "/**", Effect: faultdomain.CutOff, Bytes: &less},
		"bytes of another":           {Registry: docker, Path: "/**", Effect: faultdomain.BadGateway, Bytes: &none},
		"cut off with a status":      {Registry: docker, Path: "/**", Effect: faultdomain.CutOff, Bytes: &none, Status: 502},
		"cut off with a retry":       {Registry: docker, Path: "/**", Effect: faultdomain.CutOff, Bytes: &none, RetryAfter: &zero},
		"too many, a negative retry": {Registry: docker, Path: "/**", Effect: faultdomain.TooManyRequests, RetryAfter: &neg},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	origins := []faultdomain.Registry{"", docker, npm}
	for _, of := range origins {
		for _, to := range origins {
			rule, q := faultdomain.Rule{Registry: of, Path: "/**"}, faultdomain.Request{Registry: to, Path: "/x"}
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
	every := &faultdomain.GitMatch{}
	pack := &faultdomain.GitMatch{Repo: "acme/api", Request: faultdomain.GitUploadPack}
	for _, r := range []faultdomain.Rule{
		{Git: every, Effect: faultdomain.BadGateway},
		{Git: pack, Effect: faultdomain.ServiceUnavailable, After: 2},
		{Git: pack, Effect: faultdomain.Timeout, Status: http.StatusGatewayTimeout},
		{Git: &faultdomain.GitMatch{Repo: "acme/*"}, Effect: faultdomain.CutOff, Bytes: &none},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); err != nil {
			t.Errorf("%s: %v", r.Effect, err)
		}
	}
	for name, r := range map[string]faultdomain.Rule{
		"git and path":             {Git: every, Path: "/**", Effect: faultdomain.BadGateway},
		"git and a registry":       {Git: every, Registry: faultdomain.RegistryNPM, Effect: faultdomain.BadGateway},
		"git and a webhook":        {Git: every, Webhook: &faultdomain.WebhookMatch{}, Effect: faultdomain.Drop},
		"a method":                 {Git: every, Method: http.MethodGet, Effect: faultdomain.BadGateway},
		"an effect of the API's":   {Git: every, Effect: faultdomain.SecondaryRateLimit},
		"an effect of a registry":  {Git: every, Effect: faultdomain.TooManyRequests},
		"cut off with no bytes":    {Git: every, Effect: faultdomain.CutOff},
		"cut off with a status":    {Git: every, Effect: faultdomain.CutOff, Bytes: &none, Status: 502},
		"a status not its own":     {Git: every, Effect: faultdomain.Timeout, Status: 500},
		"a repo with no owner":     {Git: &faultdomain.GitMatch{Repo: "api"}, Effect: faultdomain.BadGateway},
		"a repo with a path":       {Git: &faultdomain.GitMatch{Repo: "acme/api/info"}, Effect: faultdomain.BadGateway},
		"a repo of **":             {Git: &faultdomain.GitMatch{Repo: "acme/**"}, Effect: faultdomain.BadGateway},
		"a repo with its .git":     {Git: &faultdomain.GitMatch{Repo: "acme/api.git"}, Effect: faultdomain.BadGateway},
		"a request there isn't":    {Git: &faultdomain.GitMatch{Request: "HEAD"}, Effect: faultdomain.BadGateway},
		"the API on info/refs":     {Path: "/acme/api.git/info/refs", Effect: faultdomain.BadGateway},
		"the API on a pack":        {Path: "/{owner}/{repo}/git-upload-pack", Effect: faultdomain.BadGateway},
		"the API on a push's pack": {Path: "/acme/api/git-receive-pack", Effect: faultdomain.BadGateway},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	req := func(repo string, request faultdomain.GitRequest) faultdomain.Request {
		return faultdomain.Request{Path: "/" + repo + ".git/" + string(request), Git: &faultdomain.GitMatch{Repo: repo, Request: request}}
	}
	for _, tc := range []struct {
		rule faultdomain.Rule
		req  faultdomain.Request
		want bool
	}{
		{faultdomain.Rule{Git: every}, req("acme/api", faultdomain.GitInfoRefs), true},
		{faultdomain.Rule{Git: pack}, req("Acme/API", faultdomain.GitUploadPack), true},
		{faultdomain.Rule{Git: pack}, req("acme/api", faultdomain.GitReceivePack), false},
		{faultdomain.Rule{Git: pack}, req("acme/web", faultdomain.GitUploadPack), false},
		{faultdomain.Rule{Git: &faultdomain.GitMatch{Repo: "acme/*"}}, req("acme/web", faultdomain.GitUploadPack), true},
		{faultdomain.Rule{Git: &faultdomain.GitMatch{Repo: "{owner}/web"}}, req("acme/api", faultdomain.GitUploadPack), false},
		{faultdomain.Rule{Git: every}, faultdomain.Request{Path: "/repos/acme/api"}, false},
		{faultdomain.Rule{Path: "/**"}, req("acme/api", faultdomain.GitInfoRefs), false},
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
	at := func(path string) *faultdomain.FieldError { return &faultdomain.FieldError{Path: path} }
	typed := func(typ, message string) *faultdomain.FieldError {
		return &faultdomain.FieldError{Path: "viewer", Type: typ, Message: message}
	}
	const put, timeout = faultdomain.GraphQLError, faultdomain.QueryTimeout
	for _, r := range []faultdomain.Rule{
		{Operation: "Q", Effect: put, Error: at("repository.pullRequests.nodes[10].title")},
		{Operation: "Q", Effect: put, Error: typed("RATE_LIMITED", "")},
		{Path: "/graphql", Method: http.MethodPost, Effect: put, Error: typed("NOT_FOUND", "No.")},
		{Operation: "Q", Effect: timeout, Status: http.StatusBadGateway},
		{Path: "/graphql", Effect: timeout, OverNodes: &none},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}
	for name, r := range map[string]faultdomain.Rule{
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
		"an error of a webhook":       {Webhook: &faultdomain.WebhookMatch{}, Effect: faultdomain.Drop, Error: at("viewer")},
		"an error of git":             {Git: &faultdomain.GitMatch{}, Effect: faultdomain.BadGateway, Error: at("viewer")},
		"a query timeout on REST":     {Path: "/**", Effect: timeout},
		"a query timeout with 504":    {Operation: "Q", Effect: timeout, Status: 504},
		"a size below 0":              {Operation: "Q", Effect: timeout, OverNodes: &less},
		"a size of another effect":    {Operation: "Q", Effect: faultdomain.Timeout, OverNodes: &none},
		"a size of a registry's rule": {Registry: faultdomain.RegistryNPM, Path: "/**", Effect: faultdomain.BadGateway, OverNodes: &none},
	} {
		if err := faultdomain.Check(ev("twin", faultdomain.FaultScripted{Rule: r})); !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	two, three := int64(2), int64(3)
	answer := faultdomain.Request{Method: http.MethodPost, Path: "/graphql", Operation: "Q"}
	for _, tc := range []struct {
		over, nodes *int64
		want        bool
	}{{nil, nil, true}, {nil, &two, false}, {&two, nil, false}, {&two, &two, false}, {&two, &three, true}} {
		answer.Nodes = tc.nodes
		if got := (faultdomain.Rule{Operation: "Q", OverNodes: tc.over}).Matches(answer); got != tc.want {
			t.Errorf("over %v matches %v: %v, want %v", tc.over, tc.nodes, got, tc.want)
		}
	}
}
