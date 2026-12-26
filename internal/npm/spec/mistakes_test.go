package spec_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/seen"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/spec"
	"github.com/jay-aye-see-kay/digital-twins/internal/restdesc"
)

// mistake is a change to the text of ours.yaml that makes it wrong.
type mistake struct {
	name, after string // what it is, and the text it comes after
	old, new    string
}

// mistakes is one or more of each kind that compare is to see. Those that made another
// description's tests pass (tasks/done/298) are all here: a parameter dropped, invented or
// retyped, its default and its most, a member removed or retyped, a value replaced,
// required changed, a status added, an answer's schema removed, a header removed.
func mistakes() []mistake {
	return slices.Concat(memberMistakes(), requiredMistakes(), valueMistakes(), answerMistakes(), headerMistakes(), requestMistakes(), sourceMistakes())
}

func memberMistakes() []mistake {
	return []mistake{
		{"a packument's member removed", "\n    Packument:", "        readmeFilename: { type: string, x-seen: 2, x-from: R2 }\n", ""},
		{"one seen in one file alone removed", "\n    Packument:", "        contributors: { type: array, items: { $ref: \"#/components/schemas/Person\" }, x-seen: 29, x-from: R2 }\n", ""},
		{"one whose value wasn't kept removed", "\n    Packument:", "        users: {", "        stars: {"},
		{"a version's member removed", "\n    Manifest:", "        _hasShrinkwrap: { type: boolean, x-seen: 24, x-from: R2 }\n", ""},
		{"a version's member renamed", "\n    Manifest:", "        _npmOperationalInternal:", "        _npmInternal:"},
		{"deprecated removed", "\n    Manifest:", "        deprecated: { type: string, x-seen: 28, x-from: R2 }\n", ""},
		{"a publisher's own member dropped", "\n    Manifest:", "greenkeeper, ", ""},
		{"a publisher's own member invented", "\n    Manifest:", "greenkeeper, ", "greenkeeper, husky, "},
		{"an install's member removed", "\n    AbbreviatedVersion:", "        engines: {", "        engine: {"},
		{"an install's member that only R2 has removed", "\n    AbbreviatedVersion:", "        cpu: { type: array, items: { type: string }, x-from: R2 }\n", ""},
		{"an install's member that isn't there added", "\n    AbbreviatedVersion:", "        deprecated: {", "        _hasShrinkwrap: { type: boolean, x-from: R2 }\n        deprecated: {"},
		{"a member invented", "\n    Point:", "        package: {", "        by: { type: string, x-from: R1 }\n        package: {"},
		{"a dist's member removed", "\n    Dist:", "        unpackedSize: { type: integer, x-seen: 24, x-from: R2 }\n", ""},
		{"a rare one of search's removed", "\n    SearchPublisher:", "        actor: {", "        by: {"},
		{"a member retyped", "\n    Dist:", "fileCount: { type: integer", "fileCount: { type: string"},
		{"a member whose value wasn't kept retyped", "\n    Packument:", "readme: { type: string", "readme: { type: boolean"},
		{"a member that only a source has retyped", "\n    AbbreviatedVersion:", "hasInstallScript: { type: boolean", "hasInstallScript: { type: string"},
		{"a list's items retyped", "\n    SearchPackage:", "keywords: { type: array, items: { type: string }", "keywords: { type: array, items: { type: integer }"},
		{"dependents a number, as npm has it", "\n    SearchResult:", "anyOf: [{ type: integer }, { type: string, pattern: '^\\d+$' }]", "type: integer"},
		{"a person a text no more", "\n    Person:", "        - { type: string }\n", ""},
		{"another schema", "\n    Packument:", "time: { $ref: \"#/components/schemas/Times\"", "time: { $ref: \"#/components/schemas/DistTags\""},
		{"a schema opened", "\n    ByVersion:", "      type: object\n", "      type: object\n      additionalProperties: true\n"},
		{"a schema closed", "\n    Manifest:", "      additionalProperties: true\n", ""},
		{"a map's values retyped", "\n    ByVersion:", "additionalProperties: { type: integer }, x-seen: 86", "additionalProperties: { type: string }, x-seen: 86"},
		{"a null forgotten", "\n    Key:", "expires: { nullable: true, ", "expires: { "},
		{"a null forgotten in a map", "\n    PointByPackage:", "nullable: true, ", ""},
		{"a null invented", "\n    Point:", "package: { type: string,", "package: { type: string, nullable: true,"},
		{"an object with no name", "\n    Whoami:", "username: { type: string,", "username: { type: object, properties: { a: { type: string } },"},
	}
}

func requiredMistakes() []mistake {
	return []mistake{
		{"required dropped", "\n    Packument:", "required: [_id, _rev, ", "required: [_id, "},
		{"required added", "\n    Dist:", "required: [tarball, ", "required: [fileCount, tarball, "},
		{"required of what isn't described", "\n    Point:", "required: [downloads, ", "required: [downloads, count, "},
		{"required dropped of a refusal", "\n    ErrorAndMessage:", "required: [error, message]", "required: [error]"},
		{"required dropped, never seen", "\n    TotalByDay:", "required: [start, end, downloads]", "required: [start, end]"},
		{"a reason for what isn't on every one", "\n    Packument:", "        readme: Likewise\n", "        readme: Likewise\n        license: Likewise\n"},
		{"a reason dropped", "\n    SearchPackage:", "        license: Likewise\n", ""},
		{"required dropped of a request", "\n    SentManifest:", "required: [_id, name, version, dist, _nodeVersion]", "required: [_id, name, version, dist]"},
	}
}

func valueMistakes() []mistake {
	return []mistake{
		{"a value replaced", "\n    AccessByName:", "enum: [write, read]", "enum: [read-write, read]"},
		{"a value invented", "\n    Key:", "keytype: { type: string, enum: [ecdsa-sha2-nistp256]", "keytype: { type: string, enum: [ecdsa-sha2-nistp256, rsa]"},
		{"an unseen value dropped", "\n    TrustedPublisher:", "enum: [github, gitlab, circleci]", "enum: [github, gitlab]"},
		{"a number's value", "\n    Flags:", "enum: [0]", "enum: [1]"},
		{"a form", "\n    Time:", `\.\d{3}Z$`, `Z$`},
		{"a form that takes anything", "\n    Time:", `pattern: '^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$'`, `pattern: '.*'`},
		{"a revision's form", "\n    Packument:", `^\d+-[0-9a-f]{32}$`, `^\d+$`},
		{"the form of an old identifier forgotten", "\n    TrustedPublisher:", "(oidc:)?", ""},
		{"a form dropped", "\n    Manifest:", `pattern: '^.+@\d+\.\d+\.\d+.*$', `, ""},
		{"a source's values retyped", "\n    Funding:", "- { type: string }", "- { type: integer }"},
		{"one of two types dropped", "\n    Bundled:", "        - { type: boolean }\n", ""},
		{"a null that only a source has dropped", "\n    RangeByPackage:", "nullable: true, ", ""},
		{"an address's form", "\n    Dist:", `/-/[^/]+\.tgz$`, `/[^/]+\.tgz$`},
	}
}

func answerMistakes() []mistake {
	return []mistake{
		{"a status dropped", "operationId: getDistTags", "        \"404\":", "        \"403\":"},
		{"a status added", "operationId: getDistTags", "        \"404\":", "        \"410\": { description: Gone }\n        \"404\":"},
		{"a status added to one never seen", "operationId: whoami", "        \"401\":", "        \"403\": { description: Forbidden }\n        \"401\":"},
		{"304 dropped", "operationId: getPackument", "        \"304\":", "        \"305\":"},
		{"an answer's schema removed", "operationId: getKeys", "content: { application/json: { schema: { $ref: \"#/components/schemas/Keys\" } } }", "x-content: {}"},
		{"another answer", "operationId: getDistTags", "{ $ref: \"#/components/schemas/DistTags\" }", "{ $ref: \"#/components/schemas/Error\" }"},
		{"a schema alone removed", "operationId: getKeys", "{ schema: { $ref: \"#/components/schemas/Keys\" } }", "{}"},
		{"an answer that only a source has, emptied", "operationId: whoami", "          content: { application/json: { schema: { $ref: \"#/components/schemas/Whoami\" } } }\n", ""},
		{"a schema of anything", "operationId: whoami", "{ $ref: \"#/components/schemas/Whoami\" }", "{}"},
		{"a success dropped", "operationId: getProfile", "        default: {", "        \"403\": {"},
		{"a media type", "operationId: getPackument", "            application/vnd.npm.install-v1+json:", "            application/vnd.npm.install-v2+json:"},
		{"a media type invented", "operationId: getVersion", "content: { application/json: { schema: { $ref: \"#/components/schemas/Manifest\" } } }", "content: { application/json: { schema: { $ref: \"#/components/schemas/Manifest\" } }, text/html: { schema: { type: string } } }"},
		{"a body where there is none", "operationId: listTokens", "          headers: { npm-notice: { $ref: \"#/components/headers/npm-notice\" } }\n", "          headers: { npm-notice: { $ref: \"#/components/headers/npm-notice\" } }\n          content: { application/json: { schema: { $ref: \"#/components/schemas/Error\" } } }\n"},
		{"a refusal's words", "operationId: getPackageDownloads\n", "error: invalid date", "error: Invalid date"},
		{"a refusal's words in a component", "\n  examples:", "error: Not found }", "error: Not Found }"},
		{"a refusal's words dropped", "operationId: getPackageDownloads\n", "                size: { value: { error: exceeded max bulk size of 128 }, x-seen: 85 }\n", ""},
		{"a refusal's words invented", "operationId: getPackageDownloads\n", "                size: {", "                other: { value: { error: no } }\n                size: {"},
		{"words from another file", "operationId: getVersion\n", "x-seen: 13 }", "x-seen: 12 }"},
		{"a text for an object", "operationId: getVersion\n", "{ type: string, pattern: '^(Not Found|version not found: .+)$' }", "{ $ref: \"#/components/schemas/Error\" }"},
		{"the content type of an origin", "x-content-types:", "application/json; charset=utf-8", "application/json"},
		{"why it isn't described dropped", "operationId: logout", ", x-unknown: \"The client reads nothing of a success\"", ""},
		{"a token asked for", "operationId: getPackageDownloads\n", "      security: []\n", "      security: [{ token: [] }]\n"},
		{"a token asked for, as npm has it", "operationId: getPackageCollaborators", "[{}, { token: [] }]", "[{ token: [] }]"},
		{"a token not asked for", "operationId: whoami", "[{ token: [] }]", "[]"},
		{"nothing said of a token", "operationId: ping", "      security: []\n", ""},
		{"a difference forgotten", "operationId: getPackageVisibility", "          x-differs: \"npm's description has a map of packages to public or private\"\n", ""},
		{"a difference that is none", "operationId: getsearch", "        \"400\":\n", "        \"400\":\n          x-differs: \"Other words\"\n"},
	}
}

func headerMistakes() []mistake {
	return []mistake{
		{"a header dropped", "operationId: getPackument", "            ETag: { $ref: \"#/components/headers/ETag\", x-optional: \"Not with write=true (O090)\" }\n", ""},
		{"a header invented", "operationId: getVersion\n", "            Vary:", "            ETag: { $ref: \"#/components/headers/ETag\" }\n            Vary:"},
		{"an optional header invented", "operationId: getVersion\n", "            Vary:", "            Age: { schema: { type: string } }\n            Vary:"},
		{"a header not on every answer", "operationId: getPackument", "Last-Modified: { $ref: \"#/components/headers/Last-Modified\", x-optional: \"Not with write=true (O090)\" }", "Last-Modified: { $ref: \"#/components/headers/Last-Modified\" }"},
		{"a header on every answer said not to be", "\n    AnyOrigin:", "required: true, ", ""},
		{"a header's value", "\n    PublicFiveMinutes:", "max-age=300", "max-age=600"},
		{"another header's value", "operationId: getTarball", "#/components/headers/ImmutableYear", "#/components/headers/PublicYear"},
		{"a header's form", "\n    ETag:", "[0-9a-f]{32}", "[0-9a-f]{40}"},
		{"a header of an origin dropped", "\nx-every-answer:", "    Request-Id: {", "    X-Request-Id: {"},
		{"a header of an origin's value", "\nx-every-answer:", "GET, HEAD, ", "GET, "},
		{"the methods allowed", "operationId: getDistTag\n", "PUT, DELETE", "PUT, POST"},
		{"a header that only a source has dropped", "operationId: loginDone", "            Retry-After: {", "            Retry-Before: {"},
		{"a header of an origin not on every answer", "\nx-every-answer:", "Request-Id: { required: true, ", "Request-Id: { "},
		{"the news of the day dropped", "operationId: getPackageVisibility", "          headers: { npm-notice: { $ref: \"#/components/headers/npm-notice\" } }\n", ""},
	}
}

func requestMistakes() []mistake {
	return []mistake{
		{"a parameter dropped", "operationId: getsearch", "        - { name: from, in: query,", "        - { name: form, in: query,"},
		{"a parameter that the client alone sends dropped", "operationId: getsearch", "        - { name: maintenance, in: query, schema: { type: number }, x-from: R3#get-v1search }\n", ""},
		{"a parameter invented", "operationId: getsearch", "        - { name: from, ", "        - { name: sort, in: query, schema: { type: string }, x-from: R3#get-v1search }\n        - { name: from, "},
		{"a parameter's type", "- { name: from, in: query", "schema: { type: integer }", "schema: { type: string }"},
		{"a parameter's default", "operationId: getsearch", "default: 20", "default: 25"},
		{"a parameter's most", "operationId: getsearch", "maximum: 250", "maximum: 100"},
		{"a request's header dropped", "operationId: getPackument", "name: If-None-Match,", "name: If-Match,"},
		{"a parameter needn't be there", "operationId: getsearch", "name: text, in: query, required: true,", "name: text, in: query,"},
		{"a parameter that only a source has dropped", "operationId: listHooks", "        - { name: offset, in: query, schema: { type: integer }, x-from: R5#get-v1hooks }\n", ""},
		{"a parameter's file forgotten", "operationId: getsearch", "x-seen: 52, x-from", "x-from"},
		{"a body needn't be there", "operationId: setDistTag", "        required: true\n", ""},
		{"a parameter seen where it wasn't", "operationId: getsearch", "x-seen: 52, x-from", "x-seen: 50, x-from"},
		{"a period refused", "\n    period:", "|last-year", ""},
		{"any period taken", "\n    period:", `^(last-day|last-week|last-month|last-year|\d{4}-\d\d-\d\d(:\d{4}-\d\d-\d\d)?)$`, `.*`},
		{"a request's member dropped", "\n    TokenRequest:", "        packages_all: {", "        all_packages: {"},
		{"a request's member retyped", "\n    TokenRequest:", "expires: { type: integer", "expires: { type: string"},
		{"a request's member invented", "\n    Publish:", "        access: {", "        readme: { type: string, x-from: \"C lib/commands/publish.js\" }\n        access: {"},
		{"a request's null forgotten", "\n    Publish:", "nullable: true, ", ""},
		{"a request's value", "\n    AccessChange:", "enum: [public, restricted]", "enum: [public, private]"},
		{"a request's body dropped", "operationId: setDistTag", "      requestBody:\n        required: true\n        content: { application/json: { schema: { type: string, description: \"The version, as a JSON string\" } } }\n", ""},
		{"a request's body invented", "operationId: logout", "      responses:\n", "      requestBody: { content: { application/json: { schema: { type: string } } } }\n      responses:\n"},
		{"a request's shape dropped", "operationId: publish\n", "                - $ref: \"#/components/schemas/Star\"\n", ""},
		{"a request that isn't said to differ", "operationId: deleteTeamPackageGrant", "      x-differs:", "      x-differed:"},
	}
}

func sourceMistakes() []mistake {
	return []mistake{
		{"a wrong file", "operationId: getVersion", "x-seen: [10, 11, 28]", "x-seen: [10, 11, 24]"},
		{"a file forgotten", "operationId: getPackument", "x-seen: [18, 19, 48, 82, 91]", "x-seen: [18, 19, 48, 91]"},
		{"a member's wrong file", "\n    Manifest:", "deprecated: { type: string, x-seen: 28,", "deprecated: { type: string, x-seen: 24,"},
		{"a member's file forgotten", "\n    Dist:", "attestations: { $ref: \"#/components/schemas/AttestationsLink\", x-seen: 24 }", "attestations: { $ref: \"#/components/schemas/AttestationsLink\", x-from: D17 }"},
		{"a source nobody has", "\n    Point:", "package: { type: string, x-seen: 60, x-from: R1 }", "package: { type: string, x-seen: 60, x-from: R9 }"},
		{"a member that npm's description hasn't got", "\n    SearchPublisher:", "approver: {", "approver: { x-from: A, "},
		{"a member that R2 hasn't got", "\n    Manifest:", "gitHead: { type: string, x-seen: 24 }", "gitHead: { type: string, x-seen: 24, x-from: R2 }"},
		{"a member of R2's under another source", "\n    Packument:", "bugs: { $ref: \"#/components/schemas/Bugs\", x-seen: 24, x-from: R2 }", "bugs: { $ref: \"#/components/schemas/Bugs\", x-seen: 24 }"},
		{"what is left out, dropped", "\nx-left-out:", "  - { what: \"GET /-/\", from: R3#table-of-contents, why: \"Likewise\" }\n", ""},
		{"an operation's source", "operationId: getKeys", "      x-from: D17\n", ""},
		{"a member's source", "\n    Whoami:", "username: { type: string, x-from: \"C lib/utils/get-identity.js\" }", "username: { type: string }"},
		{"an answer's source", "operationId: login\n", "          x-from: \"C node_modules/npm-profile/lib/index.js\"\n", ""},
	}
}

func applied(t *testing.T, npm *restdesc.Description, text string, m mistake) (*spec.API, error) {
	t.Helper()
	i := strings.Index(text, m.after)
	if i < 0 || !strings.Contains(text[i:], m.old) {
		t.Fatalf("%q isn't in the description after %q", m.old, m.after)
	}
	ours, err := restdesc.Parse([]byte(text[:i] + strings.Replace(text[i:], m.old, m.new, 1)))
	if err != nil {
		t.Fatal(err)
	}
	return spec.Join(npm, ours) //nolint:wrapcheck // a test's
}

func TestMistakesAreSeen(t *testing.T) {
	t.Parallel()
	text, npm := read(t, specs+"/ours.yaml"), load(t).NPM
	answers, requests := seen.Read(t, root), sent(t)
	if diffs := compare(load(t), answers, requests); len(diffs) > 0 {
		t.Fatalf("seen with no mistake made, so nothing can be said of any: %q", diffs)
	}
	for _, m := range mistakes() {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			api, err := applied(t, npm, text, m)
			if err != nil {
				t.Fatal(err)
			}
			diffs := compare(api, answers, requests)
			if len(diffs) == 0 {
				t.Error("not seen")
			}
			t.Logf("%d: %.200q", len(diffs), diffs[:min(1, len(diffs))])
		})
	}
}

// A mistake in a path or an ID is seen as the two are joined, or by the lists of what the
// client asks for and the pages have.
func TestMistakesInPathsAreSeen(t *testing.T) {
	t.Parallel()
	text, npm := read(t, specs+"/ours.yaml"), load(t).NPM
	answers, requests := seen.Read(t, root), sent(t)
	for _, m := range []mistake{
		{"a wrong path", "", "  /-/whoami:", "  /-/whoareyou:"},
		{"an endpoint of a source's dropped", "", "  /-/npm/v1/hooks/hook:\n", "  /-/npm/v1/hooks/hooks:\n"},
		{"an endpoint of the client's dropped", "", "  /-/user/token/{token}:\n", "  /-/user/tokens/{token}:\n"},
		{"an endpoint dropped", "", "  /-/ping:\n    get:\n", "  /-/ping:\n    put:\n"},
		{"another ID than npm's", "", "operationId: getPackageVisibility", "operationId: visibility"},
		{"an ID twice", "", "operationId: getTarball", "operationId: deleteToken"},
		{"another origin", "/downloads/point/{period}/{package}", "https://api.npmjs.org", "https://registry.npmjs.org"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			api, err := applied(t, npm, text, m)
			if err == nil && len(compare(api, answers, requests)) == 0 {
				t.Error("not seen")
			}
		})
	}
}
