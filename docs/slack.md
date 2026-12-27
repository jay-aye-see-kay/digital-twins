# Slack twin

> A design, not yet accepted by the owner, and nothing of it is built: what a twin of Slack on this engine is to be, headless, with a person as an actor like any other. So far: where the API's shape comes from, and what a method that isn't served answers.

It is the fourth service, after the exploration in [more twins](../tasks/ideas/more-twins.md#slack). [How sure each rule is](labels.md) is a label beside it: **[D*n*]** is a page of Slack's documentation, **[A]** its archived descriptions, **[J]**, **[N]**, **[B]** and **[Y]** the source of its own SDKs, all in [Sources](#sources), which says when each was read and how much of it.

**Nothing about Slack is captured.** No workspace was made and no API of Slack's was called: only public documentation and public repositories were read.

## Decisions to make

None is accepted yet. Each has what is recommended, and why.

**1. The shape comes from three sources read by program, and none is trusted alone.** An index of the reference pages' facts for what may be asked and refused, the Java SDK's samples for what an answer is made of, and Slack's archived descriptions for the older half's types. [Below](#where-the-shape-comes-from).

- _Options_: a description of our own, written by hand from the pages, as [Buildkite's](buildkite.md#the-description) is; the archive alone; types from the Node SDK.
- _Why_: 384 methods are too many to write by hand, and the pages are regular. The archive has 164 of them, as they were in 2021. The Node SDK's answers are generated from the Java one's samples.
- _Cost_: no source says which members of an answer are always there. That is believed, method by method, until a capture.
- _The owner's_: Slack's documentation reserves all rights, so no page is copied, only what each states as fact (a method's name, its scopes, its tier, its arguments' names and its errors' names). If that is too much, `specs/slack/*.json` is made at build time by `refresh.sh` and not committed, and `mise run gen` needs the network once.

**2. A method that isn't served answers HTTP 200 and `{"ok": false, "error": "twin_not_implemented"}`.** Not a 501: Slack's own Node client tries one again for half an hour. [Why, and what is against it](#not-implemented).

## Where the shape comes from

[More twins](../tasks/ideas/more-twins.md#slack) said that no maintained machine-readable description is known. That is half true: Slack stopped publishing one in 2021, but its reference pages are regular enough to read by program, and its SDKs keep samples of every answer.

### The sources, judged

Counted on 2026-12-27, against the 384 methods that have a reference page.

| Source | Age | Covers | Says | Doesn't say | Terms |
| --- | --- | --- | --- | --- | --- |
| The reference pages of docs.slack.dev [D22] [D23] [D24], each also served as Markdown [D26] | Current | 384 methods, 122 events and 32 subtypes of a message, 133 scopes | In front matter: a method's HTTP method (373 of them), rate tier (376) and scopes by kind of token; an event's scopes and APIs; a scope's kinds of token. In the page: every argument with its type and whether it is required, every error by name, an example of an answer | The answer's schema: an example is one case | "All rights reserved" |
| `slackapi/slack-api-specs` [A] | Archived; last commit 2021-09-07 | 174 methods (OpenAPI 2.0, version 1.7.0), 164 of today's 384; 66 events (AsyncAPI 1.0); the event wrapper (JSON Schema) | Schemas with types and `required`, and a list of errors for each method, of both the answer that is `ok` and the one that isn't | Anything since: 220 methods, among them `files.getUploadURLExternal`, `bookmarks.*` and `apps.connections.open`. Block Kit, by its own changelog | MIT |
| `slackapi/java-slack-sdk`, `json-logs/samples` [J] | Current: the pinned commit is of 2026-12-21 | Answers of 431 methods, 372 of the 384 (not `apps.datastore.*`, `apps.activities.list` and two of `admin.workflows.*`) and 59 that no page has any more (`channels.*`, `groups.*`, `im.*`, `mpim.*`); 96 event payloads; 9 payloads of interactivity | Every member its tests have seen in an answer, at any depth, with the values blanked: names and JSON types. The error's members too, merged in (`error`, `needed`, `provided`, `warning`) | Which members are optional or null, and which go together: a sample is the union of all it saw. `conversations.history` is 2.7 MB of every block there is | MIT |
| The same, `metadata/web-api/rate_limit_tiers.json` [J] | Current | 428 methods | The tier the SDK's own throttle holds each to | It differs from the pages for 38 of the 372 that both have ([L1](#open-questions)) | MIT |
| `slackapi/node-slack-sdk` [N] | Current | 373 bound methods; request types by hand; events, Block Kit and views by hand (`packages/types`) | Which arguments exclude each other, as TypeScript unions: the best statement of a request there is | Its response types say they are generated, from the Java SDK's samples: no second source. TypeScript, so a Go generator can't read it without a parser of TypeScript | MIT |
| `slackapi/bolt-js`, `src/types` [B] | Current | The payloads of `block_actions`, view submissions and closes, shortcuts, slash commands, options requests | What a consumer reads of each | By hand, and a client's view | MIT |
| `slackapi/python-slack-sdk` [Y] | Current | 419 methods of one class | Names and arguments | No answer's type | MIT |

So no source has all of it, and the three that a program can read have different halves: **the pages say what may be asked and what may be refused, the SDK's samples what an answer is made of, and the archive how sure a member is to be there, for the older half.**

### What is copied

`specs/slack/`, checked by `specs/slack/refresh.sh`, which `mise run gen` runs. `pins.env` has the commits, the checksums and the day the pages were read.

| File | What | From | Changed by |
| --- | --- | --- | --- |
| `methods.json` | A line for each method: its page, HTTP method, tier, scopes by kind of token, arguments (name, type, required), errors and warnings by name | The pages, by `pages.awk` | `refresh.sh update` |
| `events.json`, `message-subtypes.json`, `scopes.json` | An event's scopes and APIs; the subtypes that have a page; a scope's kinds of token | The same | The same |
| `sdk/rate_limit_tiers.json`, `sdk/events/`, `sdk/app-backend/` | The SDK's tiers and its samples of events and of interactivity's payloads | [J], at `SDK_COMMIT` | The same |
| `sdk/api/` | Its samples of the Web API's answers: 431 files, 46 MB | The same | `refresh.sh samples`. Not committed, as [GitHub's descriptions](rest-codegen.md) aren't; `SDK_API_SHA256` is of them |
| `archive/` | The OpenAPI and AsyncAPI descriptions and the wrapper's schema | [A], at its last commit | Nobody: it has stopped |
| `LICENSE.java-slack-sdk`, `LICENSE.slack-api-specs` | The MIT notices of the two | Their repositories |  |

- **No page of the documentation is copied**, as its site reserves all rights, where Buildkite's is MIT and [copied](buildkite.md#the-description). The indexes hold what the pages state as fact: names, types, scopes, tiers. No summary, description or example is in them, so a card still reads its pages on the site. Whether an index of facts is the owner's to keep is [his decision](#decisions-to-make).
- **The pages have no version**, so the pin is the day they were read. `refresh.sh diff` reads the 671 pages again, in about four minutes, and says what they state otherwise, by method.
- **The Node and Bolt types aren't copied**: nothing would be generated from them. A card that builds a payload reads them at the commits in [Sources](#sources).
- **An argument's type is the page's word**: `string`, `boolean`, `integer`, `number`, `array`, `object`, or none, for 195 arguments. `blocks` is a `string` there, as it is in a form; in a JSON body it is an array [D1].

### What is generated, and what stays by hand

Nothing is generated yet. The cards build it as [Buildkite's](buildkite.md#the-description) and [npm's](npm.md#the-route-table) are:

- **The route table**, `internal/slack/webapi/routes_gen.go`, from `methods.json` by `mise run gen` (a task `gen:slack`, whose sources are the index, the generator and `served.txt`): for each method its name, the HTTP method its page has, its tier, its scopes by kind of token, its arguments and its errors, and whether it is served. Every method's address is `/api/` and its name [D1].
- **`served.txt`** lists the methods that have a handler, one a line, appended to by each card and merged as a union, as [GitHub's operations table](rest-codegen.md) is.
- **No server is generated.** A method takes its arguments as a query, a form or a JSON body [D1] and answers an object of a few members; what ogen makes of GitHub's description has nothing here to be made from. A handler reads its arguments through the table: one the page hasn't got is refused as Slack does ([L2](#open-questions)), one the twin doesn't model [as below](#not-implemented).
- **Answers are held to the SDK's samples**, in tests: a member the twin sends that the method's sample hasn't got fails, with the member's name; so does one of another JSON type. What a sample can't say (that a member is required, or may be null) comes from the archive for the 164 methods it has, and is believed for the rest. The same for an event's payload against `sdk/events/` and the archive's AsyncAPI, and for interactivity's against `sdk/app-backend/`.
- **An error is held to the page.** A served method may answer only an error its page lists, or the twin's own two [below](#not-implemented); a test names one that isn't there.
- **`ours.yaml`, as npm's twin has**, is where a card writes down what no source has and it had to decide: which scope of a method's list goes with which kind of conversation, which members of an answer are always there. Each entry says where it is from, and a capture corrects it.

### Not implemented

Slack answers nearly everything with HTTP 200 and says in the body whether it worked: `{"ok": false, "error": "..."}`, a short code that a program reads [D1]. Its own SDK's source says "Slack's Web API doesn't use meaningful status codes besides 429 and 200" [N]. The other twins answer a 501; here that is the wrong answer, and the twin has **one error code of its own, in Slack's shape**:

    HTTP/1.1 200 OK
    Content-Type: application/json; charset=utf-8
    X-Twin-Not-Implemented: pins.add

    {"ok":false,"error":"twin_not_implemented","twin":{"method":"pins.add","page":"https://docs.slack.dev/reference/methods/pins.add"}}

For an argument of a served method that the twin doesn't model, the same, with `"argument":"metadata"` beside the method, and nothing is recorded.

| Candidate | What Slack's own clients do with it | Verdict |
| --- | --- | --- |
| HTTP 501 | The Node client treats any status but 200 and 429 as a failed request and tries again: ten times, over about thirty minutes, by default [N]. The Python one raises at once [Y]. npm's twin has the same trouble with its 501, and says so in [its page](npm.md#pointing-npm-at-it) | No: half an hour of silence is the opposite of saying so |
| HTTP 200, `ok: false`, an error of Slack's own (`unknown_method`, `method_deprecated`, `not_allowed_token_type`) | Raised at once, by name | No: each says something of Slack that isn't so. `unknown_method` is "This method does not exist" [D22], and it does |
| HTTP 200, `ok: true`, and an empty answer | Nothing is noticed | Never: that is the fake |
| **HTTP 200, `ok: false`, `twin_not_implemented`** | Raised at once, by every client, as a platform error with the code in its message | Taken |

- **The risk** is a consumer that catches every platform error alike and goes on. Three things are against it: the code begins with `twin_`, which no error of the 384 pages does (a test of the index holds that); the header is there for a proxy or a log to see; and `GET /_twin/unserved` lists every such answer the twin has given, by method and argument, so a test can end by asking that there were none.
- **`unknown_method` is for a name no page has** (believed: the code is documented [D22], and that Slack answers it with a 200 is remembered). A method that Slack has and the index hasn't got yet is then told as Slack's refusal, wrongly, until `refresh.sh update`: the same gap as a new endpoint of Buildkite's.
- **The token is judged first** (twin): no token, or one the twin doesn't know, is `not_authed` or `invalid_auth` whatever the method, as those are the same for every method [D22]. Scopes aren't: which of a method's scopes is needed can depend on what it is asked about, so `twin_not_implemented` comes before any scope is looked at.
- **It is never rate limited** (twin): it is the twin's answer and not Slack's, and has to be seen each time.
- **What Slack sends can't say "not implemented".** An app that subscribes to an event type the twin never makes, or sets a feature it doesn't play (a workflow step, a link to unfurl), is refused by name when its `app_created` is loaded, before anything is recorded.

## Open questions

Until one is settled, the last column holds.

|  | Question | Answer so far | What settles it, and until then |
| --- | --- | --- | --- |
| L1 | Which tier has a method, where the page and the Java SDK differ? 38 do, such as `apps.connections.open` (Tier 3 and Tier 1), `users.conversations` (3 and 2), `calls.*` (3 and 2) | Open | Nothing can but a 429 from Slack, which gives no tier. The page's |
| L2 | What does Slack answer to an argument a method hasn't got? `invalid_arg_name` is of a name that is malformed [D22], which an unknown one isn't | Remembered: it is ignored, and some methods add a warning (`superfluous_charset`, `missing_charset`) under `response_metadata` | Capture. Ignored, without a warning |

## Sources

Pages are under `https://docs.slack.dev/` and were read as Markdown, the same address with `.md`.

- **D1, D2 and D4** were read whole on 2026-12-27.
- **D22 to D24** were read by program, all 671 pages, on 2026-12-27: `specs/slack/` has what they state. `chat.postMessage` was read whole; the others for the rules cited.
- **D26** was read whole on 2026-12-27.
- **[A]** at `bc08db49`: the README, the changelog and the description's paths, and `chat.postMessage` in it, were read. **[J]** at `30ec11f4`: the tiers, and the samples by name and size; `auth.test`, `chat.postMessage` and `reaction_added` were read. **[N]** at `d1ef38fe`: `packages/web-api/src/WebClient.ts` for what it does with a status, `retry-policies.ts`, and the lists of files. **[B]** at `659be9df` and **[Y]** at `555d2d6a`: the lists of files, and `slack_sdk/web/slack_response.py` and `http_retry/builtin_handlers.py` for the same.

|     | Page                                                     |
| --- | -------------------------------------------------------- |
| D1  | `apis/web-api`                                           |
| D2  | `apis/web-api/rate-limits`                               |
| D4  | `apis/events-api`                                        |
| D22 | `reference/methods/` and a method's name                 |
| D23 | `reference/events/` and an event's name                  |
| D24 | `reference/scopes/` and a scope's name, with `.` for `:` |
| D26 | `llms.txt`, `llms-sitemap.md`                            |
| A   | `github.com/slackapi/slack-api-specs`                    |
| J   | `github.com/slackapi/java-slack-sdk`                     |
| N   | `github.com/slackapi/node-slack-sdk`                     |
| B   | `github.com/slackapi/bolt-js`                            |
| Y   | `github.com/slackapi/python-slack-sdk`                   |
