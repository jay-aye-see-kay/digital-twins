# Slack twin

> A design, not yet accepted by the owner, and nothing of it is built: what a twin of Slack on this engine is to be, headless, with a person as an actor like any other. The decisions for the owner, the surfaces, a workspace as causes and derived state, what the twin does by itself, what it sends to an app, how a person is played, a first slice, refusals, where the API's shape comes from, and what evidence needs.

It was written before [one state](one-state.md): what it has a seed or an event say is for a call of `/__control` to say, when this twin is built.

It is the fourth service, after the exploration in [more twins](../tasks/ideas/more-twins.md#slack), and follows [Buildkite's](buildkite.md) and [npm's](npm.md) designs in form. The cards are [Slack cards](../tasks/backlog/slack-cards.md).

[How sure each rule is](labels.md) is a label beside it: **[D*n*]** is a page of Slack's documentation, **[A]** its archived descriptions, **[J]**, **[N]**, **[B]** and **[Y]** the source of its own SDKs, all in [Sources](#sources), which says when each was read and how much of it. **Remembered** is from memory with nothing read: a card reads it up before it relies on it.

**Nothing about Slack is captured.** No workspace was made and no API of Slack's was called: only public documentation and public repositories were read. Slack's documentation is prose and examples, so more of this page is believed than of Buildkite's.

## Decisions to make

None is accepted yet. Each has what is recommended, and why. [The five that most need an answer](#what-most-needs-an-answer) are at the end.

**1. The shape comes from three sources read by program, and none is trusted alone.** An index of the reference pages' facts for what may be asked and refused, the Java SDK's samples for what an answer is made of, and Slack's archived descriptions for the older half's types. [Below](#where-the-shape-comes-from).

- _Options_: a description of our own, written by hand from the pages, as [Buildkite's](buildkite.md#the-description) is; the archive alone; types from the Node SDK.
- _Why_: 384 methods are too many to write by hand, and the pages are regular. The archive has 164 of them, as they were in 2021. The Node SDK's answers are generated from the Java one's samples.
- _Cost_: no source says which members of an answer are always there. That is believed, method by method, until a capture.
- _The owner's_: Slack's documentation reserves all rights, so no page is copied, only what each states as fact (a method's name, its scopes, its tier, its arguments' names and its errors' names). If that is too much, `specs/slack/*.json` is made at build time by `refresh.sh` and not committed, and `mise run gen` needs the network once.

**2. A method that isn't served answers HTTP 200 and `{"ok": false, "error": "twin_not_implemented"}`.** Not a 501: Slack's own Node client tries one again for half an hour. [Why, and what is against it](#not-implemented).

**3. In this repository, a binary of its own, a world of its own, one listener.** `slack-twin` beside the other three, its packages under `internal/slack`, on [the engine](server.md#the-engine), as [Buildkite's first two decisions](buildkite.md#decisions-to-make). The lint rule that keeps twins apart has a fourth.

- _One listener_, where npm's twin has two: Slack has four hosts (`slack.com`, `hooks.slack.com`, `files.slack.com`, a websocket's), but a client is told only the first. Every other address reaches it inside an answer or a payload (`response_url`, `upload_url`, `url_private`, a websocket's `url`, an incoming webhook's `url`), so the twin writes its own origin there (twin). The SDKs take the first as one setting (`slackApiUrl`, `base_url`) [N] [Y].
- _To change later_: a listener for each host is flags, and changes no event.

**4. The twin plays Slack's half, and a person is an event.** Slack decides what a message's `ts` is, who is told of it, when a trigger has expired. An app is the consumer, and is never played. A person (posting, clicking a button, submitting a modal, running a command, opening the App Home) is an actor of the log like any other: a call of `/__control`, or our own tests' story builder, says what Alice did. There is no UI.

- _Why_: as [Buildkite's fifth](buildkite.md#decisions-to-make), and [more twins](../tasks/ideas/more-twins.md#slack) had it already. A click is a cause: nothing derives it.
- _Cost_: what a person sees is nobody's to check. An ephemeral message, a modal on a screen and the Home tab are state that only [`/__control`](#a-person-headless) shows, in the twin's own words.

**5. A workspace is one team; the model has `team_id` everywhere; Enterprise Grid and Slack Connect are refused.** A log may hold several workspaces, as an app that is distributed is installed in many. Slice 1 serves one.

- _Why_: an organisation of workspaces changes who a token is for (`enterprise_id`, an installation for the whole organisation, `team_id` as an argument of half the methods), and 135 of the 384 methods are `admin.*`, most of them for it. Nothing at hand needs it.
- _To change later_: Grid is new events and a new kind of installation. Hard, and nothing here is in its way but the assumption that a user is in one team.

**6. Events over HTTP first, Socket Mode at the start of slice 2.** The Events API's request URL is [the outbox](server.md#the-outbox) as it stands. Socket Mode is the same payloads through a websocket that the app opens [D6], which the outbox can't send by yet: [one engine card](../tasks/backlog/slack-cards.md#the-engine-opened).

- _Against_: a Bolt app's quickest start is Socket Mode, and its samples use it. But an app in production is on HTTP: Socket Mode apps "are not currently allowed in the public Slack Marketplace" [D6].

**7. Standard limits by default, at the documented floor, on the real clock.** Each method's tier, a minute at a time, for each app in each workspace: 1, 20, 50 and 100 requests, and a 429 with `Retry-After` past it [D2]. No burst above them, since Slack doesn't say how much it allows. Anything else (a limit for abuse, a 429 out of turn, an error of Slack's servers) only by [an injected fault](#faults). And `slack-twin`'s clock runs, at the machine's time, unless it is told otherwise, as [`buildkite-twin`'s](buildkite.md#rate-limits). [The rules](#rate-limits).

- _Why the clock_: Buildkite's lesson, and one more. A consumer told to wait 30 seconds waits by its own clock, and a simulated clock doesn't move meanwhile. And an app checks that a request of Slack's is signed within five minutes of its own time [D7]: Bolt refuses one that isn't [B]. So on a clock that starts in 2026 and steps, no Bolt app would accept a delivery.
- _A test that replays_ says `--clock-run=false` with `--clock-start` at the real time, moves the clock itself, and turns the limits off at `/__control/rate-limits`.

**8. A message's `ts` is its event's time to the microsecond, and one microsecond after the channel's last if that isn't later.** So it is unique in its channel [D23], ordered as the log is, the same on every replay, and unchanged by what a story adds to other channels. [Below](#a-messages-ts).

- _Options_: the event's sequence number as the six digits. A story that gains an event anywhere would then move every later `ts`, and a `ts` is what a fixture names a message by.
- _To change later_: fixtures are regenerated.

**9. Blocks are validated strictly or refused.** Slack checks `blocks` and answers `invalid_blocks` [D22]; no source has Block Kit as a schema ([A]'s changelog says so of itself). Slice 1 takes text alone. Slice 2 has a validator written from the pages of a list of blocks and elements, and any other block's `type` is `twin_not_implemented`. The twin never keeps a block it hasn't checked.

- _Why_: an app whose blocks Slack would refuse must not pass against the twin. Keeping whatever is sent is the plausible default this project is against.

**10. Search isn't planned.** `search.messages` is for a user's token, and its order and matching are Slack's own. Refused by name until a consumer needs it.

**11. A workspace on the Free plan, when captures are wanted.** Until then every rule is believed. [What it has to be](#evidence).

### What most needs an answer

1. Decision 1: may an index of what Slack's pages state be committed?
2. Decision 2: `twin_not_implemented` inside a 200.
3. Decision 7: limits at the floor, and the real clock by default.
4. Decision 8: how a `ts` is made. Every fixture depends on it.
5. Decision 6: HTTP before Socket Mode.

## Surfaces

| Surface | On Slack | Who uses it | Slice |
| --- | --- | --- | --- |
| Web API | `https://slack.com/api/` and a method's name [D1] | Every app: 384 methods in 37 families | 1: [21 methods](#a-first-slice); a route for each of the rest |
| Events API, over HTTP | Slack posts to the app's request URL [D4] [D5] | An app in production | 1 |
| Socket Mode | The app opens a websocket from `apps.connections.open` [D6] | An app behind a firewall or in development | 2 |
| Interactivity | Slack posts `block_actions`, `view_submission`, `view_closed`, shortcuts and options requests to the app's interactivity URL [D11] [D25] | An app with buttons, modals or shortcuts | 2 |
| Slash commands | Slack posts a form to the command's URL [D12] | An app with commands | 2 |
| `response_url` | The app posts a message to an address from a payload [D11] | The same | 2 |
| Incoming webhooks | The app posts a message to `hooks.slack.com/services/…` [D18] | Scripts, CI | 2 |
| Files | `files.getUploadURLExternal`, a post of the bytes, `files.completeUploadExternal` [D19] | An app that uploads | 2 |
| OAuth v2 | `slack.com/oauth/v2/authorize`, then `oauth.v2.access` [D8] | An app that is distributed | 3 |
| RTM | A websocket of the older kind | Legacy apps | Not planned |
| SCIM, audit logs, legal holds, the status API | Other hosts and pages | Administrators | Not planned |

### The Web API's conventions

All [D1] unless said.

- **A method is `POST` or `GET` to `/api/` and its name.** Its page names one of the two; the twin takes either for any method (believed: the page says arguments may be a query, a form, "or a mix of both").
- **Arguments** are a query, a form (`application/x-www-form-urlencoded`), or, for most methods that write, a JSON body, which Slack reads only under `Content-type: application/json`. A JSON body's token must be in the `Authorization` header. A body that isn't JSON is `invalid_json`, and one that is no object `json_not_object`. A `null` is the argument's default. A `multipart/form-data` body is refused by name until files (twin).
- **The token** is `Authorization: Bearer`, or the `token` argument of a form; never the query. None is `not_authed`, an unknown one `invalid_auth`, a revoked one `token_revoked`, a kind the method doesn't take `not_allowed_token_type` [D22].
- **Every answer is a JSON object with `ok`.** `error` is a code when it is false; `warning`, and `response_metadata.warnings`, may be there when it is true.
- **The status is 200**, but for a 429. What else Slack answers otherwise (a malformed request, its own failures) comes [by a fault](#faults) alone.
- **31 errors are on every method's page**, from `not_authed` to `two_factor_setup_required` (`specs/slack/methods.json`). The twin answers seven of them by itself: `not_authed`, `invalid_auth`, `token_revoked`, `token_expired`, `not_allowed_token_type`, `missing_scope` and `ratelimited`. The rest are Slack's states that the twin hasn't got (an organisation, a workspace being moved) or failures, which a fault can inject.

### Scopes

- **A token has scopes, and a method needs one of its own** [D8]. A bot's token (`xoxb-`) and a user's (`xoxp-`) have their own lists; a method's page gives the scopes for each kind, and a kind with none can't call it [D9] [D22].
- **Where a page lists several**, the one needed goes with what is asked about: `channels:` for a public channel, `groups:` for a private one, `im:` and `mpim:` for direct messages [D22, `conversations.history`: "relevant `*:history` scope"]. Which goes with which is a table of ours ([`ours.yaml`](#what-is-generated-and-what-stays-by-hand)), believed.
- **A method that lists what it may see** (`conversations.list` with `types`) needs the scope of each type asked for (remembered; [L3](#open-questions)).
- **`missing_scope`** has `needed` and `provided` beside the error: both are in the SDK's sample of every method [J], and in the archive's examples [A]. `provided` is the token's scopes, comma-separated; `needed` the one scope that would have done, or the first of the page's list where several would (believed; L3).
- **`X-OAuth-Scopes`** is on every answer to a token the twin knows, with its scopes, comma-separated [D8]. `X-Accepted-OAuth-Scopes`, the method's, is beside it: Slack's Node client reads both [N]; no page has it (L3).
- **Scopes add up**: installing again with other scopes adds them to the token, and none can be taken away but by revoking it [D8].
- **Being in a conversation is not a scope.** A bot's token reads the history of a conversation only if the bot is a member of it; a user's token reads every public channel and the private ones its user is in [D22, `conversations.history`]. Otherwise `not_in_channel`, or `channel_not_found` for what it may not know of (believed, which of the two).
- **`chat:write.public`** lets a bot post in a public channel it isn't in [D22, `chat.postMessage`].

### Pagination

- **Cursors** [D3]: `limit` and `cursor` in; `response_metadata.next_cursor` out, an empty string at the end. Fewer than `limit` may come though more are left. A cursor that "does not compute" is `invalid_cursor`.
- **A cursor is opaque and a keyset** (twin), as [the GitHub twin's](../AGENTS.md#api-layer): the sort key and the ID of the last thing, in base64, as Slack's own example is (`dXNlcjpVMEc5V0ZYTlo=`, "user:U0G9WFXNZ"). So a list that changes between pages neither repeats nor loses what was there throughout.
- **Cursors expire** "within a reasonable amount of time", not "hours or days" [D3]. No number is given: the twin's never do (twin; L4).
- **Limits**: 1,000 at most "and may vary per method" [D3]; `conversations.history` 999, `conversations.list` "under 1000" [D22]. Each method's default and maximum are its page's, and one over the maximum is refused or cut down as its page says (L4).
- **Without a `limit`**, a method that pages still answers its default page: Slack then applies "stricter rate limits" that it doesn't number [D2], and the twin applies none (twin).
- **`conversations.history` and `conversations.replies` also go by time**: `oldest`, `latest` and `inclusive`, with `has_more` [D3] [D22].
- **Older methods count pages** (`page` and `count`: `files.list`, `reactions.list`, `search.*`) [D3]. With their cards.

### Rate limits

[D2] unless said.

| Tier    | A minute  | Of the 384                      |
| ------- | --------- | ------------------------------- |
| 1       | 1         | 16                              |
| 2       | 20        | 198                             |
| 3       | 50        | 118                             |
| 4       | 100       | 33                              |
| Special | By method | 11, and 8 whose page gives none |

- **Counted "per API method per workspace/team per app"**, a minute at a time. A 429 for `conversations.info` stops that method alone, for every token of that app in that workspace; other methods, and the same method in another workspace, go on.
- **The 429** has `Retry-After`, in seconds, and the body `{"ok":false,"error":"ratelimited"}` (the code is on every page [D22]; that it is this answer's body is remembered). There are no headers that count down: Slack has none.
- **A window is a minute of the clock**, for everybody at once, and `Retry-After` is what is left of it (twin: Slack says "per minute" and no more).
- **The numbers are floors**: "20+", with "occasional bursts" that Slack "does not share" the size of. The twin allows exactly the floor (twin): an app that keeps within it is safe on Slack, and one that the twin limits may not be limited there. That is the conservative side for a consumer under test.
- **`chat.postMessage`**: "1 message per second" for a channel, with short bursts, and a limit for the workspace of "several hundred messages per minute". The twin: 60 a minute for a channel, which is the mildest reading of both, and none for the workspace (twin).
- **`users.profile.set`**: 10 a minute for one user's profile, 30 profiles a minute for a token.
- **The other special methods** (`auth.test`, `chat.getPermalink`, `oauth.v2.access` and so on) have no number on their pages that was read: no limit, and each is listed (twin; [L5](#open-questions)).
- **An app that isn't on the Marketplace** and is installed outside its own organisation has Tier 1 and at most 15 messages for `conversations.history` and `conversations.replies`, if it was made after 2025-05-29 [D22]. An app has a `distribution` (`internal`, `unlisted`, `marketplace`), `internal` unless its `app_created` says otherwise (twin).
- **Events sent**: 30,000 an hour for an app in a workspace, and past them `app_rate_limited` each minute [D4]. With [the events](#what-is-sent).
- **Incoming webhooks**: one a second, as messages are.
- **The counts are no writes**, as [the other twins'](rate-limits.md) aren't. `PUT /__control/rate-limits`, which turns the limits off and on in every twin, raises or lowers a tier or a method for an app too.

### Faults

`/__control/faults`, as [every twin's](faults.md): a rule matches a method by name (or a delivery by its kind), for the nth call, the next N, or from now on. Nothing is random, and no header of the consumer's asks for one.

| Effect | What is answered | How sure of the shape |
| --- | --- | --- |
| `ratelimited` | A 429 with `Retry-After: N`, whatever the count | [D2] |
| `error`, with a code | 200 and `{"ok":false,"error":"<code>"}`: `fatal_error`, `internal_error`, `service_unavailable`, `request_timeout`, or any on the method's page | The codes: [D22]. That they come with a 200: believed (L6) |
| `http`, with a status | 500, 502, 503 or 504 with a body that isn't JSON | Remembered that Slack does so in an incident; the bodies aren't known, and the twin's says it is the twin's |
| `timeout` | Nothing, until the client gives up | (twin) |
| `drop`, `delay`, `duplicate`, `reorder` of a delivery | [The outbox's](webhooks.md#faults-and-disorder) | As there |
| `disconnect`, of a websocket | A `disconnect` message with a reason, then the close | [D6]; slice 2 |

A secondary limit like GitHub's doesn't exist by name on Slack: "we reserve the right to rate limit other functionality to prevent abuse" [D2] is all, and that is the `ratelimited` effect.

## The model

```mermaid
flowchart LR
    P["a person, by the seed,<br/>a story or /__control"] -->|"message_posted, reaction_added,<br/>action_taken, command_run, view_submitted"| W["the workspace:<br/>conversations, members,<br/>messages, threads"]
    A["an app, over the Web API,<br/>a response_url or a webhook"] -->|"the same events,<br/>by its bot or its user"| W
    C["the clock"] -->|"a scheduled message's time,<br/>a reminder's, a retry's"| W
    W --> R["which installed apps see it:<br/>subscription, scope, membership"]
    R --> O["the outbox: a signed request,<br/>or an envelope on a websocket"]
    O -->|"the answer, as an event:<br/>an ack, a message, a view"| W
```

### Causes

Every event has its actor: a user, a bot's user, or the harness. Slice by slice; the names are a first guess, and a card may change one.

| Event | Actor | What it says | Slice |
| --- | --- | --- | --- |
| `team_created` | The harness | A workspace: its name, its domain. Makes `#general` (twin: with the event, so that nothing is told of it) | 1 |
| `user_created`, `user_changed`, `user_deactivated` | The harness, an admin | A person: name, real name, email, time zone, whether an admin, an owner, a guest | 1; a guest in 3 |
| `app_created`, `app_changed` | The harness | An app, as its settings page or its manifest has it: its bot's name, the scopes it asks for, its request URL and the bot events it subscribes to, its signing secret; later its interactivity URL, commands, shortcuts, redirect URLs, client secret, Socket Mode | 1, and more with each slice |
| `app_installed`, `app_uninstalled`, `token_revoked` | The user who installs | An installation in a workspace: the scopes granted, the bot's user, and the tokens' values, which the seed gives as [the other twins'](server.md) do. Installing again adds scopes | 1; by OAuth in 3 |
| `app_token_issued` | The harness | An app-level token (`xapp-`) with `connections:write` | 2 |
| `channel_created`, `channel_renamed`, `channel_archived`, `channel_unarchived`, `topic_set`, `purpose_set`, `channel_converted` | A member, or a bot | A public or a private channel | Created in 1; the rest in 2 |
| `im_opened`, `mpim_opened`, `conversation_closed` | A user or a bot | A direct message between two, or among several [D22, `conversations.open`] | 2 |
| `member_joined`, `member_left` | The member, or who invited or removed them | Membership. `inviter` is there when another did it | 1 |
| `message_posted` | Who posted: a user, or a bot's user | A message in a conversation: its text, and `thread_ts` and `reply_broadcast` for a reply; later its blocks, attachments, files and metadata | 1; blocks in 2 |
| `message_changed`, `message_deleted` | Who did | An edit and a deletion, of a message named by channel and `ts` | 1 |
| `reaction_added`, `reaction_removed` | Who reacted | An emoji's name on a message | 1 |
| `ephemeral_posted` | A bot | A message one user sees, and no history has | 2 |
| `action_taken` | A user | A click or a choice in a message's or a view's block: its `action_id`, `block_id` and value | 2 |
| `command_run` | A user | A slash command and its text, in a conversation | 2 |
| `shortcut_used` | A user | A global shortcut, or one on a message | 2 |
| `view_opened`, `view_updated`, `view_pushed`, `view_published` | An app | A modal for one user, from a trigger; a Home tab for one user | 2 |
| `view_submitted`, `view_closed`, `home_opened` | A user | The values of a modal's inputs; a modal dismissed; the App Home looked at | 2 |
| `webhook_added`, `webhook_removed` | The user who installs | An incoming webhook for one channel | 2 |
| `file_uploaded`, `file_shared`, `file_deleted` | Who did | A file, its bytes a [blob](packages.md#the-blob-store) named by digest, and where it is shared | 2 |
| `pin_added`, `pin_removed`, `bookmark_added`, `bookmark_changed`, `bookmark_removed` | Who did | As named | 2 |
| `message_scheduled`, `scheduled_message_deleted` | An app | A message to post at a time | 2 |
| `usergroup_created`, `usergroup_changed`, `usergroup_members_set` | An admin | A user group (`@team`) | 3 |
| `reminder_added`, `reminder_completed`, `reminder_deleted` | A user | A reminder | 3 |
| `presence_set`, `dnd_set`, `dnd_ended`, `status_set` | A user | Away or automatic; Do Not Disturb; a profile's status | 3 |
| `authorization_granted`, `code_exchanged`, `token_exchanged`, `token_refreshed` | A user; the app | The OAuth flow: a person approved scopes, the app took its code, and rotation | 3 |
| `unfurled` | An app | A preview attached to a link in a message | 3 |
| `delivery_attempted` | The harness, recorded by the twin alone | What an app answered to a request of Slack's, or that it didn't: an [attempt](server.md#the-outbox) | 1 |
| `limits_set`, `fault_scripted`, `faults_cleared` | The harness | [Rate limits](#rate-limits) and [faults](#faults) | 1 |

- **A click is recorded though it changes nothing of the workspace**: it is why a request is owed to the app, and a replay has to owe it again.
- **What an app answers is a cause too.** A slash command's answer may be a message; a `view_submission`'s may be errors or a new view [D12] [D14]. The attempt's event has the answer, and what it leads to (`message_posted` by the app's bot, `view_updated`) is [a follow-up](#what-the-twin-does-by-itself).
- **A seed names a message by a key of its own** (twin): a `message_posted` may have a `key`, and a later line has `"message":"deploy-1"` where the API would have a `ts`. The story builder returns the key. An event from the API has none.
- **Not events**: reading. `conversations.mark` (a user's read cursor) is one when it is built; nothing that a `GET`-like method does is.

### Derived state

**IDs** (twin, after the letters Slack uses, which are remembered): a letter and the sequence number of the event that made the thing, in base 36, upper case, padded to ten: `T` a workspace, `U` a user and a bot's user, `B` a bot, `A` an app, `C` a channel, public or private, `G` a group direct message, `D` a direct message, `F` a file, `S` a user group, `V` a view, `Ev` an event sent. They say nothing of order to a client, and are the same on every replay ([L7](#open-questions)).

#### A message's `ts`

"`ts` is the unique (per-channel) timestamp" of a message [D23], sixteen digits with a point after the tenth: seconds and microseconds. It is the message's identity (with its channel), its time, and its place in the order.

- **Made by the projection** (twin): the event's time in microseconds. If that isn't after the channel's last `ts`, one microsecond after that. The last `ts` is kept through a deletion, so none is used twice.
- **So**: two messages of one second, on a clock whose step is 0, are `1767225600.000000` and `1767225600.000001`, in the log's order. Ordering by `ts` is ordering by sequence, in a channel. Timestamps never decrease, as [everywhere](../AGENTS.md#architecture-rules).
- **It depends on the log alone**, and on the channel's own messages alone.
- **A thread's replies have a `ts` of the channel's**, not the thread's: a reply is a message of the channel (believed, from `conversations.replies` taking the channel and the parent's `ts` [D22]).
- **`event_ts`**, of an event sent that is no message (`reaction_added`), is its cause's time in microseconds; of a message, the message's `ts` (believed). `event_id` is `Ev` and the delivery's own number (twin).
- **A person's message has `client_msg_id`**, a UUID; an app's has `bot_id` and `app_id` (remembered; the sample has all three [J]). The UUID is made from the sequence, as [Buildkite's twin makes its own](buildkite.md#derived-state).

**A conversation** [D22] (the conversation object's page was read for its example alone):

| Kind | `is_channel`, `is_group`, `is_im`, `is_mpim`, `is_private` | Scope family | Who may read it |
| --- | --- | --- | --- |
| Public channel | `is_channel` | `channels:` | A user's token: all. A bot's: all for `conversations.info` and `.list`; its history only as a member |
| Private channel | `is_group` and `is_private` (believed; L7) | `groups:` | Members |
| Direct message | `is_im`, `is_private` | `im:` | The two |
| Group direct message | `is_mpim`, `is_private` | `mpim:` | Its members |

- **A channel's name** is lower-case letters, digits, hyphens and underscores, 80 characters at most, and unique in the workspace; each breach has an error of its own (`invalid_name_specials`, `invalid_name_maxlength`, `name_taken`) [D22, `conversations.create`].
- **`#general`** is there from the start, can't be left or archived, and every full member is in it (remembered; refused by name where it matters).
- **`num_members`, `is_member`, `is_archived`, `topic`, `purpose`, `created`, `creator`, `updated`** are derived. `is_member` is of the token's user.
- **A bot is a user** (`is_bot`), with a `bot_id` beside its user ID; `bots.info` reads the bot, `users.info` its user [D22].

**Threads** (the fields' names from the SDK's samples [J]; the rules believed, from [D17] and [D22]):

- **A reply** is a message with `thread_ts`, the parent's `ts`. A reply to a reply is a reply to its parent (remembered: Slack takes the reply's `thread_ts` as given and files it under the root). A parent in another channel, or none, is `thread_not_found` or `cannot_reply_to_message`.
- **The parent, once it has a reply**, has `thread_ts` equal to its own `ts`, `reply_count`, `reply_users`, `reply_users_count`, `latest_reply` and, for the token's user, `subscribed`. All derived.
- **`conversations.history` has parents and unthreaded messages**, newest first; a reply is in it only when it was broadcast (`reply_broadcast`, subtype `thread_broadcast`). **`conversations.replies` has the parent first and then its replies**, oldest first (believed; [L8](#open-questions)).
- **A deleted parent with replies** stays as a tombstone (remembered; refused until captured: L8).

**Edits and deletes** [D22]:

- **`chat.update`**: only the author's own message; a bot its own. Otherwise `cant_update_message`. The message gains `edited` (`user`, `ts`). With `text` and no `blocks`, the blocks go.
- **`chat.delete`**: a bot only its own; a user what that user may delete. Otherwise `cant_delete_message`. A `ts` that isn't there is `message_not_found`.
- **`edit_window_closed`** is a workspace's setting: none in the twin until an event sets one.

**Reactions** [D22]:

- **One of a name for each user on a message**: again is `already_reacted`; removing one that isn't there `no_reaction`. A message has `reactions`: each `name`, its `count` and its `users`, in the order first added (believed).
- **A name** is of Slack's emoji or the workspace's own: `invalid_name` otherwise. Which names Slack has is in no source that was read: the card of reactions finds the list and pins it in `specs/slack/` (remembered: the `iamcal/emoji-data` project has Slack's short names; [L9](#open-questions)). Skin tones are `::skin-tone-2` to `-6` after a name.
- **Limits** exist (`too_many_emoji`, `too_many_reactions`) without numbers on the page: not enforced, and listed (L9).

**Later slices**, in a line each:

- **Pins and bookmarks**: of a channel; a pin posts a message of subtype `pinned_item`.
- **Files**: `files.getUploadURLExternal` gives a `file_id` and an `upload_url`; the bytes are posted there and go to the blob store; `files.completeUploadExternal` makes the file and shares it. Not completing aborts it [D19] [D22]. `url_private` needs the token.
- **User groups**: a handle, members, and a mention that reaches them.
- **Scheduled messages**: up to 120 days ahead; not over 30 for one channel in five minutes (`restricted_too_many`); `time_in_past`, `time_too_far` [D22, `chat.scheduleMessage`].
- **Presence**: `active` or `away`; away by itself after 10 minutes without activity, not for a bot [D21]. A person's activity is what the log has of them.
- **Unfurls**: a message with a link of a domain an app registered sends it `link_shared`; `chat.unfurl` attaches the preview [D20].

## What the twin does by itself

As [follow-ups](event-log.md#an-event-the-twin-makes) and [deadlines](event-log.md#a-deadline), which need no change in the engine.

**In the same tick**, derived and not recorded: a message's `ts`, a thread's counts, who is told of what.

**As a follow-up**, an event of its own:

- **A message that an app's answer carries**: the body of its answer to a slash command, with `response_type` `in_channel`, is a `message_posted` by its bot [D12]; with `ephemeral`, the default, an `ephemeral_posted`.
- **A view that an answer carries**: `response_action` `update` or `push` to a `view_submission` [D14].
- **A join's message**: a member who joins a channel posts a message of subtype `channel_join` (remembered; with the card of membership, or refused).
- **An uninstallation's revocations**: `app_uninstalled` revokes the installation's tokens.

**On the clock**, as deadlines:

| Deadline | When | What it makes | Slice |
| --- | --- | --- | --- |
| A delivery's retries | At once, after 1 minute, after 5 minutes [D4] | [Calls owed](#deliveries-and-retries) | 1 |
| A scheduled message | Its `post_at` | `message_posted`, by the app's bot | 2 |
| A reminder | Its time | A message from Slackbot to its user | 3 |
| Do Not Disturb, a status | Its end | `dnd_ended`; the status cleared | 3 |
| Away | 10 minutes after a person's last event [D21] | Nothing recorded: read off the clock | 3 |

**Read off the clock, never an event**, as [`mergeable`'s delay](consistency.md) is:

| What | Lives | Past it |
| --- | --- | --- |
| A `trigger_id` | 3 seconds from when it was sent [D14] | `views.open` answers `expired_trigger_id` [D22]. Used twice: `exchanged_trigger_id` (the code is on the page; when, believed) |
| A `response_url` | 30 minutes, and 5 uses [D11] | A 404 with a body of the twin's (the answer isn't documented; [L10](#open-questions)) |
| An authorisation code | 10 minutes [D8], one use | `code_expired`; used already, `invalid_code` (the codes: [D22]; which is when, believed) |
| A token under rotation | 12 hours: `expires_in` 43200 [D10] | `token_expired` |
| An upload URL never completed | Not said [D19] | Never (twin; L10) |
| A websocket | "Refreshes regularly", `approximate_connection_time` 3600 in the example [D6] | A `disconnect` of reason `refresh_requested`, 10 seconds after a `warning` |

On a simulated clock three seconds pass only when the test says so, so a trigger lives until then: a test of an app that is slow moves the clock and sees `expired_trigger_id`.

## What is sent

One rule for every surface: **an event of the log, an app installed in its workspace, and three conditions: the app subscribes to the event type, its installation has the type's scope, and its bot can see the thing.** What is then owed is a call of [the outbox](server.md#the-outbox), over HTTP, or over a websocket in Socket Mode: the same payload either way [D6].

### The Events API

| Cause | Event type sent | Scope [D23] | To an app whose bot |
| --- | --- | --- | --- |
| `message_posted` in a public channel | `message`, subscribed to as `message.channels` | `channels:history` | Is a member |
| The same in a private channel, a direct message, a group one | `message` (`message.groups`, `message.im`, `message.mpim`) | `groups:history`, `im:history`, `mpim:history` | Is a member |
| `message_posted` whose text mentions the bot (`<@U…>`) | `app_mention`, beside the `message` | `app_mentions:read` | Is a member (believed; [L11](#open-questions)) |
| `message_changed`, `message_deleted` | `message` with subtype `message_changed`, `message_deleted` | As the message's | Is a member |
| A reply with `reply_broadcast` | `message` with subtype `thread_broadcast` | As the message's | Is a member |
| `reaction_added`, `reaction_removed` | The same names | `reactions:read` | Is a member of the item's channel (believed) |
| `member_joined`, `member_left` | `member_joined_channel`, `member_left_channel` | `channels:read`, `groups:read` | Is a member, or is the one who joined |
| `channel_created` and the like | `channel_created`, `channel_rename`, `channel_archive`, … | `channels:read` | Any (slice 2) |
| `home_opened` | `app_home_opened` | None | Is the app |
| `app_uninstalled`, `token_revoked` | `app_uninstalled`, `tokens_revoked` | None | Is the app (slice 3) |
| A link of a registered domain | `link_shared` | `links:read` | Any (slice 3) |

- **96 event types are the Events API's**, and 26 only RTM's (`specs/slack/events.json`). An app's subscription to one the twin doesn't make is [refused by name](#not-implemented).
- **An app is told of its own bot's messages**: Bolt filters them out by default (`ignoreSelf`), so Slack sends them [B].
- **One request for one event** [D4], though several installations see it: `authorizations` has one of them, and `apps.event.authorizations.list` the rest. The twin has one installation for an app in a workspace until user-token subscriptions, so the list is of one.
- **Only bot events** until slice 3. The events of a user's token ("workspace events", for what the installing user can see [D4]) are refused in an `app_created`.
- **The wrapper** [D4]: `type` `event_callback`, `token` (the deprecated verification token, which the seed gives), `team_id`, `api_app_id`, `event`, `event_id`, `event_time`, `event_context`, `authorizations`, `is_ext_shared_channel` false, `context_team_id`, `context_enterprise_id` null. The inner event has `type`, `event_ts`, and what its page shows. Held to `specs/slack/sdk/events/` and the archive's schema.
- **Order** (twin): by the log, one request in flight at a time for the whole twin, as [the outbox](webhooks.md#the-decision) sends. Slack promises no order and sends at once; an app that is slow to answer holds the others up here, and wouldn't there ([L12](#open-questions)).

### The request, and its signature

All [D7] unless said.

- **`POST`, `Content-Type: application/json`** for an event [D4]; a form with one member, `payload`, for interactivity [D11]; a plain form for a slash command [D12].
- **`X-Slack-Request-Timestamp`**: the time of sending, in seconds, off the twin's clock, made as the call is taken to be sent ([`Call.Stamp`](server.md#the-outbox), as Buildkite's).
- **`X-Slack-Signature`**: `v0=` and the hex HMAC-SHA256, by the app's signing secret, of `v0:`, the timestamp, `:` and the body's bytes.
- **`User-Agent`** `Slackbot 1.0 (+https://api.slack.com/robots)` (remembered).
- **URL verification** [D5]: when an `app_created` or `app_changed` sets a request URL, the twin owes it `{"token", "challenge", "type": "url_verification"}`, signed. The answer must be a 200 with the challenge, as plain text, a form or JSON. Until it has come the URL isn't verified and no event is sent to it. On Slack the settings page won't save such a URL; here the event is recorded, and `/__control/webhooks` shows why nothing is owed (twin).
- **`ssl_check=1`**: Slack sometimes posts it to a command's URL [D12]. The twin never does (twin): there is no certificate to check.

### Deliveries and retries

All [D4].

- **An answer is due in 3 seconds**: the outbox's timeout. A 2xx is success. A 301 or a 302 is followed, twice at most.
- **Three retries**: "nearly immediately", after 1 minute, after 5 minutes. The twin: at once, 60 seconds after the first failure, 300 seconds after the second (believed: the page doesn't say what each is counted from).
- **A retry has** `X-Slack-Retry-Num` (1, 2, 3) and `X-Slack-Retry-Reason`: `http_timeout`, `too_many_redirects`, `connection_failed`, `ssl_error`, `http_error`, `unknown_error`. Its body is the first's, and its timestamp and signature are new (believed).
- **`X-Slack-No-Retry: 1`** in a failing answer ends them, for that event.
- **Each attempt is an event** (`delivery_attempted`), and what it leads to is the outbox's rule, as [the engine has it](server.md#the-outbox): no setting for retries.
- **Disabling**: an app that fails more than 95% of its deliveries in 60 minutes, and has over 1,000 events an hour, has its subscriptions turned off, and its owner is sent an email. Derived from the attempts on the clock; turning them on again is an `app_changed`. Slice 2, and until then no app is ever disabled, which the page of the first slice says.
- **30,000 an hour**: past it, `app_rate_limited` each minute, a payload of its own shape. Slice 2.
- **Delayed events** (hourly retries for a day) is a setting: refused in an `app_created`.

### Socket Mode

Slice 2. [D6] unless said.

- **`apps.connections.open`**, with an app-level token (`xapp-`, scope `connections:write`), answers a `url` for a websocket: on the twin its own origin, `ws://…/link/?ticket=…`, the ticket signed by [the seed's key](server.md#the-engine) and good once.
- **On connecting**: `{"type":"hello","num_connections":1,"connection_info":{"app_id"},"debug_info":{"host","build_number","approximate_connection_time"}}`. Ten connections at most for an app; each payload goes to any one of them. The twin: the one that connected first and is still open (twin).
- **An envelope**: `envelope_id`, `type` (`events_api`, `interactive`, `slash_commands`), `payload` (what HTTP would have had as its body), `accepts_response_payload`, and `retry_attempt` and `retry_reason` for an event [N].
- **The acknowledgement**: `{"envelope_id": …}`, with a `payload` where an answer's body would have said something (a command's message, a view's `response_action`). Due in 3 seconds, and retried as over HTTP (believed: the page says only that Slack must know "whether to retry").
- **No signature**: the socket is authenticated.
- **`disconnect`**, of reason `warning`, `refresh_requested` or `link_disabled`. The first two on the clock, the last when an `app_changed` turns Socket Mode off. `?debug_reconnects=true` makes a connection last 360 seconds.
- **With Socket Mode on, nothing goes over HTTP**; with no connection open, what is owed waits (believed: "you may lose events until you establish a connection").

### Interactivity

Slice 2. A person's act, an event of the log, owes the app a request; the app's answer, and what it then calls, are the rest.

| A person | The log has | The app is sent | It may answer, in 3 seconds |
| --- | --- | --- | --- |
| Clicks a button or chooses in a menu, in a message or a view | `action_taken` | `block_actions`: `user`, `team`, `api_app_id`, `trigger_id`, `container`, the `message` or `view`, `actions`, `state`, and `response_url` for a message [D25] | 200, empty |
| Runs `/deploy api` | `command_run` | A form: `command`, `text`, `user_id`, `channel_id`, `team_id`, `api_app_id`, `trigger_id`, `response_url` [D12] | 200, empty; or a message, ephemeral unless `response_type` is `in_channel` |
| Uses a shortcut | `shortcut_used` | `shortcut`, or `message_action` with the message and a `response_url` [D13] | 200 |
| Submits a modal | `view_submitted` | `view_submission`: the `view`, with `state.values` by block and action [D25] | 200, empty, which closes it; or `response_action`: `errors`, `update`, `push`, `clear` [D14] |
| Dismisses a modal | `view_closed` | `view_closed`, if the view has `notify_on_close` [D25] | 200 |
| Opens the App Home | `home_opened` | The `app_home_opened` event, by the Events API [D15] | As any event |
| Types in a menu with an external source | `options_asked` | `block_suggestion` | The options |

- **A person can do only what is there.** `action_taken` on a message with no such `action_id`, a submission of a view that isn't open for that user, a command no installed app has: each fails the event's check by name, as a comment on a pull request that doesn't exist does. That is what stands in for the screen.
- **An answer that isn't a 200 in time** is, for a command, the `operation_timeout` a person would be shown [D12]. Nobody is shown it: `/__control/interactions` lists each act with what came of it.
- **No retry** of an interaction or a command (believed: the pages name none, and a click isn't an event of the Events API).
- **`response_url`**: the twin's own origin, `/actions/…` or `/commands/…`, signed, 30 minutes, 5 uses [D11]. A post there is a message as an incoming webhook's is, with `replace_original`, `delete_original` and `response_type`.
- **`trigger_id`**: opaque, 3 seconds, one use, for `views.open` and `views.push`.
- **A modal**: three views at most in its stack [D14]; `views.update` by `view_id` or `external_id`, with `hash` to refuse a stale one [D25]; `private_metadata`, `callback_id`, `notify_on_close`, `clear_on_close`. A view's blocks are [validated](#decisions-to-make) as a message's are.
- **`views.publish`** sets the Home tab for one user, 100 blocks at most [D15].

### Incoming webhooks, files and OAuth

- **An incoming webhook** [D18]: `POST` of `{"text": …}`, or blocks, to the twin's `/services/T…/B…/…`, a secret in a path. It posts to the one channel it was made for, and can't choose another, a name or an icon. It answers the plain text `ok`, or a code as plain text (`invalid_payload`, `no_text`, `channel_is_archived`, `action_prohibited`, `no_service`) with a status that the page doesn't give for each (L10).
- **A file's bytes** go to `/upload/v1/…` on the twin's origin, signed, and from there to [the blob store](packages.md#the-blob-store) outside the lock, as a package's do.
- **OAuth v2** [D8]: `GET /oauth/v2/authorize` with `client_id`, `scope`, `user_scope`, `redirect_uri` and `state`. On Slack a person then reads and approves. Here the request is listed at `/__control/authorizations` and answered with the twin's own page; the harness approves it as a user (`authorization_granted`), and that answers where the redirect goes, with `code` and `state`. Then `oauth.v2.access`, with the client's ID and secret as Basic authentication or as arguments, gives the tokens once. A test that needs no browser asks `/__control` for the redirect directly.
- **Token kinds** [D9] [D10]: `xoxb-` a bot's, one for an installation; `xoxp-` a user's; `xapp-` the app's own, for `apps.connections.open` and `apps.event.authorizations.list`; under rotation `xoxe.xoxb-…` with a refresh token `xoxe-…`, 12 hours each, and the old refresh token revoked by the new. Configuration tokens (`xoxe.xoxp-` for manifests) and workflow tokens (`xwfp-`) aren't planned.

## A person, headless

No call of Slack's API is a person at a client, so each act is a call of `/__control`, with the person as `actor`. Which paths it has is for its first card, by [the rules for one](server.md#control-plane). It must be able to say:

| An act              | What it says                       |
| ------------------- | ---------------------------------- |
| A message           | The channel, the text, the thread  |
| A reaction          | The message, the name              |
| A click             | The message, the `action_id`       |
| A command           | The channel, the command, its text |
| A modal submitted   | The view, its values               |
| The App Home opened | The app                            |

People, channels and apps go by their names there; the API has IDs.

In Go, `w.Team("acme").Channel("deploys").By("alice").Post("…").React("bob", "eyes")`, for our own tests.

What a person would look at, and no API of Slack's gives an app, is on the control plane, in the twin's words:

| `/__control/…` | Shows |
| --- | --- |
| `webhooks`, with `deliver` and `wait` | Every request owed to an app, its attempts and answers: [the outbox's](webhooks.md#driving-it) |
| `interactions` | Each click, command and submission: the request it caused, and what the person would have seen (nothing, a message, a modal, an error) |
| `views?user=` | The modal stack and the Home tab a user has, per app |
| `ephemeral?user=&channel=` | The ephemeral messages a user was sent |
| `authorizations` | OAuth requests waiting for a person |
| `unserved` | Every [`twin_not_implemented`](#not-implemented) answered |
| `rate-limits`, `faults` | [Above](#rate-limits) |

A person may also act through the Web API, with a user's token: that is an app acting for them, and a different path of Slack's (it needs scopes; a person in a client needs none).

## A first slice

**A Bolt app, over HTTP, in a workspace with people: it hears a message or a mention in a channel it is in, answers in a thread, reacts, edits and deletes what it posted, and reads what it needs to do so. The people are played by `/__control`.**

- **Served**, 21 methods: `api.test`, `auth.test`, `team.info`; `users.list`, `users.info`, `bots.info`; `conversations.list`, `.info`, `.members`, `.history`, `.replies`, `.create`, `.join`, `.invite`, and `users.conversations`; `chat.postMessage` (text, `thread_ts`, `reply_broadcast`), `chat.update`, `chat.delete`; `reactions.add`, `.remove`, `.get`. Every other method is routed and answers [`twin_not_implemented`](#not-implemented), as does every argument of these that isn't modelled (`blocks`, `attachments`, `metadata`, `as_user` and so on).
- **Sent**, over HTTP: URL verification; `message` (the four subscriptions, with `message_changed`, `message_deleted` and `thread_broadcast`), `app_mention`, `reaction_added`, `reaction_removed`, `member_joined_channel`, `member_left_channel`; signed, retried, with the retry's headers.
- **Who there is**: one workspace, users, apps installed with a bot's token and its scopes, public and private channels. Scope checks with `missing_scope` and the headers; cursor pagination; the tiers and the 429; faults.
- **A person can**: post, reply, edit, delete, react, join and leave.
- **Checked with**: a consumer in Go to copy (`examples/slack`), which verifies signatures by hand; a Bolt for JavaScript app, pinned, started by a test against the twin on a real clock, which answers a mention in a thread and adds a reaction; and the Node SDK's `WebClient` for pagination and the 429. The Python SDK's would be a third, and the dev shell has no Python.

**Why this and not more.** It is what nearly every app does first, it needs nothing of the engine that isn't there, and it exercises each hard rule once: `ts`, threads, scopes by kind of conversation, who is told of what, signatures on the real clock, retries. Interactivity is most of what makes Slack apps interesting, and comes second because it needs Block Kit validated, three more kinds of request and state that only `/__control` can show. Text alone is thin, and honest.

**Not in it, though near**: direct messages (`conversations.open`, `message.im`), which most bots also use, wait for slice 2's first card because who may open one with whom has rules of its own (`user_not_visible`, a bot with a bot); `chat.postEphemeral`; `users.lookupByEmail`, which needs `users:read.email` and nothing else new, and can ride with the users' card if it is quick.

## Later

**Slice 2: an app people use.** Socket Mode. Block Kit validated for a list of blocks and elements; `block_actions`, `response_url`; slash commands; modals (`views.open`, `.update`, `.push`, `view_submission`, `view_closed`); shortcuts; the App Home (`views.publish`, `app_home_opened`); `chat.postEphemeral`; direct messages; incoming webhooks; files by the external upload; scheduled messages; pins and bookmarks; channels renamed, archived and their events; an app's subscriptions disabled, and `app_rate_limited`.

**Slice 3: an app that is distributed.** OAuth v2 and several workspaces; user tokens and what a user sees; rotation; uninstalling and `tokens_revoked`; user groups; reminders, Do Not Disturb, presence and profiles; unfurls; message metadata; guests.

**Not planned**: Enterprise Grid and `admin.*`; Slack Connect; search; canvases, lists and workflows; calls and huddles; the agent and assistant methods (`agents.*`, `assistant.*`, `chat.startStream`); RTM; legacy attachments' buttons and dialogs; SCIM and audit logs. Each is routed where it is a method, and says so.

## Relations

Slack has one API, so [the agreement suite](api-agreement.md) has nothing to compare. These stand in for it: each is two ways to the same fact, and holds for any world, so a generated world can be checked without knowing the answer.

| Relation | Holds |
| --- | --- |
| A `message` event's inner event, and the same message in `conversations.history` | The same members and values, but for `event_ts`, `channel` and `channel_type`, which only the event has (believed; a capture says which) |
| `conversations.history` with `limit` 1, `inclusive`, `latest` a `ts`, and `conversations.replies` of that `ts`, first message | The same message |
| A parent's `reply_count`, `reply_users_count` and `latest_reply`, and `conversations.replies` of it | The count, the distinct users, the last `ts` |
| `chat.postMessage`'s answer `message`, and that `ts` read back | The same |
| `reactions.get`, and `reactions` of the message in history | The same names, counts and users |
| `conversations.members`, the `member_joined_channel` and `member_left_channel` events sent, and `num_members` | The same set, and its size |
| `conversations.list`, `users.conversations` for each user, and `is_member` in `conversations.info` | Agree |
| `users.info` for each of `users.list`, and `bots.info` for each `bot_id` | The same user |
| Any list, paged at every `limit`, and whole | The same things in the same order |
| The events an app was sent, replayed onto an empty copy, and the Web API's reads | The same workspace, for what the app's bot can see: the consumer's own invariant, "an app that keeps what it is sent has what it could read" |
| The same event over HTTP and over Socket Mode | The same payload (slice 2) |
| `auth.test` with each token, and the installation | Who and which bot |

The last but two is the strongest, and the one a consumer's sync is built on. Where Slack itself doesn't hold it (an edit of a message's unfurl comes as an event with no cause an app can read), a capture finds out, and the relation gains an exception with its reason.

## Refusals

By name, before anything is recorded.

| Case | Until |
| --- | --- |
| Every documented method outside the slice, and an argument of a served one that isn't modelled | Its card: [`twin_not_implemented`](#not-implemented) |
| `blocks`, `attachments`, files and metadata in a message | Slice 2, 2, 2 and 3 |
| An event type an app subscribes to that the twin doesn't send; workspace events of a user's token; delayed events | Its card; slice 3; not planned |
| Socket Mode, an interactivity URL, a command, a shortcut, in an `app_created` | Slice 2 |
| A user's token | Slice 3: slice 1 has bots' alone |
| A second installation of an app in one workspace, an installation for an organisation | Slice 3; not planned |
| A guest, a deactivated user who acts, a user in two workspaces | Slice 3; not planned |
| A direct message or a group one | Slice 2 |
| A shared channel (`is_ext_shared`, `is_org_shared`), a channel converted between public and private | Not planned; slice 2 |
| A reply to a deleted parent, a deleted parent that has replies, a message of over 4,000 characters, which Slack may split or truncate [D22] | A capture (L8); the last, slice 2 |
| `link_names`, `parse`, `mrkdwn` false, `unfurl_links`, `unfurl_media` | Slice 2. Text is kept as sent, and `<@U…>` in it is read for a mention: what Slack rewrites isn't known (L15) |
| A custom emoji, an alias | Slice 3 |
| `edit_window_closed`, and any other setting of a workspace's that restricts posting | Not planned |
| A request URL that isn't `http://` or `https://`, or that outbound access [doesn't allow](webhooks.md#outbound-access) | Never |
| A classic app, a legacy bot's token, `as_user`, the `bot` scope | Not planned |
| GovSlack | Not planned |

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

- **The risk** is a consumer that catches every platform error alike and goes on. Three things are against it: the code begins with `twin_`, which no error of the 384 pages does (a test of the index holds that); the header is there for a proxy or a log to see; and `GET /__control/unserved` lists every such answer the twin has given, by method and argument, so a test can end by asking that there were none.
- **`unknown_method` is for a name no page has** (believed: the code is documented [D22], and that Slack answers it with a 200 is remembered). A method that Slack has and the index hasn't got yet is then told as Slack's refusal, wrongly, until `refresh.sh update`: the same gap as a new endpoint of Buildkite's.
- **The token is judged first** (twin): no token, or one the twin doesn't know, is `not_authed` or `invalid_auth` whatever the method, as those are the same for every method [D22]. Scopes aren't: which of a method's scopes is needed can depend on what it is asked about, so `twin_not_implemented` comes before any scope is looked at.
- **It is never rate limited** (twin): it is the twin's answer and not Slack's, and has to be seen each time.
- **What Slack sends can't say "not implemented".** An app that subscribes to an event type the twin never makes, or sets a feature it doesn't play (a workflow step, a link to unfurl), is refused by name when its `app_created` is loaded, before anything is recorded.

## Evidence

Nothing is evidence until it is recorded from Slack. What recording would take, with accounts from a configuration file as [capture plans](capture-plans.md#configuration) are:

| Role | Who or what | For |
| --- | --- | --- |
| `workspace` | A new workspace on the Free plan, made for this, with nobody's real conversations in it | Everything |
| `owner` | The person who made it, signed in | Making apps and installing them; a person's acts, by hand or through a user's token |
| `member` | A second person, with a second email address | A message by someone else; `cant_update_message`; who is told of what |
| `bot-app` | An internal app with a bot's token and every scope of slice 1 | The Web API's shapes |
| `narrow-app` | A second app with `chat:write` alone | `missing_scope` with `needed` and `provided`, the headers, `not_in_channel` against `channel_not_found` |
| `user-token` | The first app, installed with user scopes too | A person's acts by API; what a user sees that a bot doesn't |
| `receiver` | An address on the internet that keeps what it is sent, or Socket Mode, which needs none | Event payloads, headers, retries, order |
| `app-token` | An app-level token | Socket Mode's envelopes, the same events both ways |

- **The Free plan** was not read up on (the pricing pages aren't the developer documentation). Remembered: 90 days of history, ten apps, no user groups, no shared channels with guests of every kind, no Grid. So user groups and guests can't be shown there, and an organisation never. Slack has a developer programme with sandboxes of Enterprise Grid, which the page of `agent-setup` and the quickstart mention and wasn't read: [L13](#open-questions).
- **A request URL has to be reachable from Slack**, as Buildkite's `hook` role does. Socket Mode needs nothing reachable and has the same payloads [D6]: the capture of events can start there, and HTTP adds the headers.
- **Slack has no list of deliveries** that an API reads, as GitHub has. What was sent is what the receiver kept.
- **A person's acts need a person, or a user's token.** Posting, reacting and joining can be done by `user-token`. A click, a command, a submission and opening the Home tab can't: somebody does them in a client, from a script of steps, while the receiver records.
- **The budget** is no trouble: Tier 3 is 50 a minute. But a non-Marketplace app's `conversations.history` is Tier 1 unless the app is internal to its workspace, which this one is [D22].
- **A recording format and a replay** don't exist for this twin: the first capture card makes them, as [GitHub's](fidelity.md). The [relations](#relations) are run against Slack first, since each needs no expected answer.
- **Without an account**: the pages, the SDKs' samples, and the SDKs' own tests, which have recorded answers in places and weren't read for them.

The plan is [in the backlog](../tasks/backlog/capture-slack.md).

## Open questions

Until one is settled, the last column holds.

|  | Question | Answer so far | What settles it, and until then |
| --- | --- | --- | --- |
| L1 | Which tier has a method, where the page and the Java SDK differ? 38 do, such as `apps.connections.open` (Tier 3 and Tier 1), `users.conversations` (3 and 2), `calls.*` (3 and 2) | Open | Nothing can but a 429 from Slack, which gives no tier. The page's |
| L2 | What does Slack answer to an argument a method hasn't got? `invalid_arg_name` is of a name that is malformed [D22], which an unknown one isn't | Remembered: it is ignored, and some methods add a warning (`superfluous_charset`, `missing_charset`) under `response_metadata` | Capture, `bot-app`. Ignored, without a warning |
| L3 | `missing_scope`: what is `needed` where several scopes would do, or several are needed (`conversations.list` with two `types`)? Is `X-Accepted-OAuth-Scopes` on every answer? Does a missing scope come before `channel_not_found`? | Open | Capture, `narrow-app`. The first of the page's list; the header on every answer; the scope first |
| L4 | When does a cursor expire, and is a `limit` over a method's maximum refused (`invalid_limit`) or cut down? | [D3]: "hours or days" is too long. Both codes exist | Capture. Never; refused where the page has `invalid_limit`, cut down elsewhere |
| L5 | The numbers of the special tier's methods, and of the workspace's limit on messages | Open: "several hundred" | Slack doesn't say, and finding out is abuse. None |
| L6 | With which status do `fatal_error`, `internal_error` and `service_unavailable` come, and what is the body of a 5xx? | Open | An incident, which nobody can ask for. 200 for a code; the twin's own body for a status |
| L7 | The letters of IDs: is a new private channel's `C` or `G`? How long is an ID? What are `is_group` and `is_channel` for a private channel? | Remembered: `C` since 2021 or so, `G` for group direct messages; nine to eleven characters | Capture. As [above](#derived-state) |
| L8 | The order of `conversations.replies`; whether a broadcast reply is twice in a channel's history; a deleted parent with replies | Remembered | Capture, `bot-app` and `member`. As [above](#derived-state); the last refused |
| L9 | Slack's list of emoji names, and the numbers behind `too_many_emoji` and `too_many_reactions` | Remembered: 23 different emoji for one user on a message, 50 on a message in all | The list: a card finds it. The numbers: capture. Not enforced |
| L10 | What a `response_url` answers past its time or its uses; the statuses of an incoming webhook's refusals; whether an upload URL expires | Remembered: a 404 `{"ok":false,"error":"expired_url"}`, a 4xx with the code as text | Capture. Those |
| L11 | Is `app_mention` sent for a mention in a channel the bot isn't in? For one in an edit? In a direct message? | Remembered: not in a direct message, where `message.im` has it | Capture, `receiver`. Members' channels only; not for an edit |
| L12 | Does Slack send events of one channel in order, and how many at once? | Open: the page promises neither [D4] | Capture, with a slow receiver. In the log's order, one at a time |
| L13 | What can a Free workspace not show of slices 1 to 3, and is a developer sandbox to be had without a paid plan? | Open | The pricing page and the developer programme's, read. Nothing of slice 1 |
| L14 | A retry's times: counted from the first attempt or the last? Is a retry's body byte for byte the first's? | Open | Capture, a receiver that fails. From the failure before; the same bytes |
| L15 | What does Slack do to a message's text? An app is to escape `&`, `<` and `>` itself [D28]; what is stored of one that didn't, of a bare URL and of `<@U…>` isn't said | Remembered: it escapes the three, wraps a URL in `<>`, and `chat.postMessage`'s answer shows the text as stored [D22: "your message may mutate"] | Capture, first of all: every relation with a text in it depends on it. Kept as sent |

## Sources

Pages are under `https://docs.slack.dev/` and were read as Markdown, the same address with `.md`, on 2026-12-27.

- **D1, D2, D4 and D5** were read whole.
- **D6 and D7** were read whole but for their code in three languages; D6's examples of payloads in part.
- **D3, D8 to D15, D17 to D21, D25 and D28** were read for the rules cited here, by searching them, and not whole: a card reads its pages again.
- **D22 to D24** were read by program, all 671 pages: `specs/slack/` has what they state. `chat.postMessage` was read whole; `conversations.history`, `.replies`, `.create`, `.list` and `.open`, `chat.update`, `chat.delete`, `chat.scheduleMessage`, `reactions.add`, `views.update`, `oauth.v2.access`, the two of the external upload, and the events `message`, `reaction_added` and `app_mention`, for their usage and the rules cited; of the others only the index.
- **D26** was read whole.
- **[A]** at `bc08db49`: the README, the changelog, the description's paths, and `chat.postMessage` in it. **[J]** at `30ec11f4`: the tiers; the samples by name and size; `auth.test`, `chat.postMessage` and `reaction_added`. **[N]** at `d1ef38fe`: `packages/web-api/src/WebClient.ts` for what it does with a status and with the scopes' headers, `retry-policies.ts`, `packages/socket-mode/src/SocketModeClient.ts` for an envelope's members, and the lists of files. **[B]** at `659be9df`: `src/receivers/verify-request.ts`, `HTTPModuleFunctions.ts` and `src/middleware/builtin.ts` (`ignoreSelf`), and the list of `src/types`. **[Y]** at `555d2d6a`: `slack_sdk/web/slack_response.py` and `http_retry/builtin_handlers.py`.

|  | Page |
| --- | --- |
| D1 | `apis/web-api` |
| D2 | `apis/web-api/rate-limits` |
| D3 | `apis/web-api/pagination` |
| D4 | `apis/events-api` |
| D5 | `apis/events-api/using-http-request-urls` |
| D6 | `apis/events-api/using-socket-mode` |
| D7 | `authentication/verifying-requests-from-slack` |
| D8 | `authentication/installing-with-oauth` |
| D9 | `authentication/tokens` |
| D10 | `authentication/using-token-rotation` |
| D11 | `interactivity/handling-user-interaction` |
| D12 | `interactivity/implementing-slash-commands` |
| D13 | `interactivity/implementing-shortcuts` |
| D14 | `surfaces/modals` |
| D15 | `surfaces/app-home` |
| D17 | `messaging/retrieving-messages` |
| D18 | `messaging/sending-messages-using-incoming-webhooks` |
| D19 | `messaging/working-with-files` |
| D20 | `messaging/unfurling-links-in-messages` |
| D21 | `apis/web-api/user-presence-and-status` |
| D22 | `reference/methods/` and a method's name |
| D23 | `reference/events/` and an event's name |
| D24 | `reference/scopes/` and a scope's name, with `.` for `:` |
| D25 | `reference/interaction-payloads/` and `block_actions-payload`, `view-interactions-payload`, `shortcuts-interaction-payload` |
| D26 | `llms.txt`, `llms-sitemap.md` |
| D28 | `messaging/formatting-message-text` |
| A | `github.com/slackapi/slack-api-specs` |
| J | `github.com/slackapi/java-slack-sdk` |
| N | `github.com/slackapi/node-slack-sdk` |
| B | `github.com/slackapi/bolt-js` |
| Y | `github.com/slackapi/python-slack-sdk` |

### Not read

So what this page says of them is believed or remembered:

- The 83 pages of Block Kit, and the reference of views but for a search.
- The pages of the conversation, user and file objects, but for the first's example.
- The app manifest's reference and its JSON schema (`slackapi/manifest-schema`), which an `app_created` would do well to follow.
- Enterprise Grid's, Slack Connect's and the Marketplace's pages; the changelog, but for the entry on GET requests with a body that D1 quotes; the legacy pages.
- Pricing, and what each plan has; the developer programme and its sandboxes.
- The SDKs' tests, which hold recorded answers in places; Bolt for Python and for Java.
