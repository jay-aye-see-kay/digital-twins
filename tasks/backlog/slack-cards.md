# Slack cards

[The Slack twin](../../docs/slack.md) is the design each of these builds and updates, and its [decisions](../../docs/slack.md#decisions-to-make) are the owner's to accept first: none is yet. In order, for the main session to number. Card 378 made the list. None is done.

Every card also: reads again the pages its rules come from, whole, and corrects what the design says of them; labels every rule believed, as nothing is captured; takes its refusals from the design's open questions by number; answers `twin_not_implemented` for every argument of its methods that it doesn't model; appends its methods to `served.txt`; and ends with `mise run verify`. A card of the twin registers a [contract](../../docs/contracts.md) for the workflow it serves.

```mermaid
flowchart LR
    s1[S1 routes and the frame] --> s4[S4 the command, tokens, scopes]
    s3[S3 who there is] --> s4
    s2[S2 answers held to the samples] --> s4
    s4 --> s5[S5 limits and faults]
    s4 --> s6[S6 conversations]
    s6 --> s7[S7 messages and threads]
    s7 --> s8[S8 reactions]
    s6 --> s9[S9 the Events API]
    s7 --> s10[S10 message and reaction events]
    s8 --> s10
    s9 --> s10
    s10 --> s11[S11 a Bolt app end to end]
    s5 --> s11
    s10 --> s12[S12 the relations]
    s10 --> s13[S13 the example world, released]
    e1[E1 a held connection] --> t1[T1 Socket Mode]
    s10 --> t1
```

**Can run side by side**: S1, S2, S3 and E1, which touch nothing of each other; S5 with S6; S7 with S9; S8 once S7 is in; S11, S12 and S13. S4 is alone: it is the frame every later card stands on. S7 is alone among the cards of the model: it makes `ts`, which S8 to S10 name things by.

## The engine, opened

Slice 1 needs nothing of the engine that it hasn't got: the outbox keeps an answer's status, headers and body, which is all that URL verification, `X-Slack-No-Retry` and a redirect ask for, and a retry is a call owed for an attempt. The depguard rule gains a fourth twin with S3.

### E1. The outbox sends by a connection the consumer holds

Depends on: none. For slice 2; can be built beside slice 1.

A call's target may be a connection that a consumer opened and the twin's origin holds, where today it is a URL: the outbox takes the oldest due call, a twin's transport writes it and waits for the answer that names it, and the attempt is recorded as an HTTP one is, with the same faults. A websocket on an origin, outside the lock, by `github.com/coder/websocket`, which the module has indirectly already. What waits when no connection is open, and for how long, is the twin's rule.

Done when: the doorbells of `toy_outbox_test.go` ring through a websocket, acknowledged by an ID; an attempt replays from a saved log with nobody connected; a connection that closes mid-call is an attempt that failed, by name; no webhook test of the other twins changes.

Files: `internal/engine/outbox`, `internal/engine/origin`, `docs/server.md`, `docs/webhooks.md`.

## Slice 1: an app that hears and answers

### S1. A route for every method, and the frame

Depends on: none.

`internal/slack/webapi`: `routes_gen.go` from `specs/slack/methods.json` by a generator and a `gen:slack` task (the method's name, HTTP method, tier, scopes by kind of token, arguments, errors, whether in `served.txt`). The frame: `/api/<method>` by `GET` and `POST`; arguments from a query, a form or a JSON body, with `invalid_json`, `json_not_object` and the token's place; the answer's envelope; `twin_not_implemented` with its header, for a method and for an argument; `unknown_method`; `/__control/unserved`. Who a token is comes through an interface, a toy in the tests.

Done when: each of the 384 methods answers `twin_not_implemented` with its name and page; a name no page has answers `unknown_method`; a test names a method of the index that has no route, an error beginning `twin_` on any page, and a served method whose handler reads an argument its page hasn't got; the Node SDK's `WebClient`, pointed at the frame, raises the error at once and by name.

### S2. Answers held to the samples

Depends on: none.

`internal/slack/shape`: given a method and a body, an event's payload, or a payload of interactivity, it names every member that the SDK's sample of it hasn't got, and every one of another JSON type, at any depth; for the 164 methods of the archive, also a required member that is missing. `specs/slack/ours.yaml` begins, for what a card decides that no source has. `refresh.sh samples` in the test's setup, with the samples' absence a skip that `TWIN_SLACK_REQUIRED` turns into a failure.

Done when: `mistakes_test.go` breaks a good answer one way at a time (a member too many, a number for a string, a required member gone, an array's element) and each is named; the documentation's own example of `chat.postMessage`, `auth.test` and `conversations.history`, typed into the test, passes or the difference is written down.

### S3. Who there is

Depends on: none.

`internal/slack`'s first domain, projection and story builder, on the engine with no HTTP: `team_created`, `user_created`, `user_changed`, `user_deactivated`, `app_created` (a bot's name, the scopes it asks for; a request URL and bot events, kept and not yet acted on), `app_installed` with its bot's user, scopes and token, `token_revoked`. IDs from the sequence. The refusals of an `app_created` by name: an event type nobody sends, Socket Mode, a user's scopes. The depguard rule for a fourth twin.

Done when: a seed loads and saves to the same bytes; an installation's scopes add up across two installs; each refusal of the design's table that is this domain's fails a load by name.

### S4. The command, tokens and scopes

Depends on: S1, S2, S3. Alone.

`cmd/slack-twin` on the engine, the real clock by default. A token to its installation: `not_authed`, `invalid_auth`, `token_revoked`, `not_allowed_token_type`. A method's scope against the token's: `missing_scope` with `needed` and `provided`, `X-OAuth-Scopes` and `X-Accepted-OAuth-Scopes`. The cursor: opaque, a keyset, `limit` with each method's default and maximum, `invalid_cursor`. `api.test`, `auth.test`, `team.info`, `users.list`, `users.info`, `bots.info`.

Done when: a token without `users:read` is refused in Slack's shape, with both headers; `users.list` paged at every `limit` is the whole list in the same order, while a user is added between two pages; every body passes S2; `/__control` works as the other twins' does.

### S5. Limits and faults

Depends on: S4.

The tiers from the route table, for an app in a workspace, a minute of the clock at a time; the 429 with `Retry-After`; `chat.postMessage` by channel; `limits_set` and `/__control/rate-limits`. `/__control/faults`: `ratelimited`, `error` with a code, `http` with a status, `timeout`, by method, for the nth call, the next N or from now on.

Done when: the 51st `conversations.info` of a minute is a 429 whose `Retry-After` is what is left of the minute, and `conversations.list` is still answered; the Node SDK's client waits and goes on, on the real clock; a manual clock's test raises the limit and replays; a fault's `fatal_error` is answered once and not again.

### S6. Conversations and who is in them

Depends on: S4.

`channel_created`, public and private, `member_joined`, `member_left`. `conversations.list` with `types` and `exclude_archived`, `.info`, `.members`, `.create` with every refusal of a name, `.join`, `.invite`, and `users.conversations`. Which scope goes with which kind (`ours.yaml`). What a bot's token may see and what it may not: `channel_not_found`, `not_in_channel`, `method_not_supported_for_channel_type`.

Done when: a table test has each kind of conversation against each scope family; `#general` is there from `team_created`; a private channel isn't in a list for a bot outside it, and is for one inside; a channel made over the API and one from a seed are the same event.

### S7. Messages and threads

Depends on: S6. Alone among the cards of the model.

`message_posted`, `message_changed`, `message_deleted`, and `ts` as [the design has it](../../docs/slack.md#a-messages-ts). `chat.postMessage` (text, `thread_ts`, `reply_broadcast`, `chat:write.public`), `chat.update`, `chat.delete`, with who may. `conversations.history` by cursor and by `oldest`, `latest` and `inclusive`, and `conversations.replies`; a parent's `reply_count`, `reply_users`, `latest_reply`. A seed's `key` for a message.

Done when: two messages of one second have two `ts` in the log's order, on each clock, and the same after a save and a load; a `ts` isn't used again after a deletion; history paged while a message is posted neither repeats nor loses one; a bot can't edit a person's message; the refusals of L8 are refused.

### S8. Reactions

Depends on: S7.

`reaction_added`, `reaction_removed`; `reactions.add`, `.remove`, `.get`, and `reactions` on a message in history. Slack's list of emoji names, found and pinned in `specs/slack/` with its licence (L9), and skin tones.

Done when: `already_reacted`, `no_reaction`, `invalid_name`, `message_not_found` each come in their case; a reaction's `users` are in the order they reacted; a name outside the list is refused.

### S9. The Events API

Depends on: S6. Can run beside S7.

Slack's rules for [the outbox](../../docs/server.md#the-outbox): an app's request URL and its verification; the wrapper; the signature and its timestamp as the call is sent; the 3 seconds; three retries at their times with `X-Slack-Retry-Num` and `-Reason`; `X-Slack-No-Retry`; two redirects; `delivery_attempted`. `member_joined_channel` and `member_left_channel` as the first events sent, to a bot that is a member with `channels:read` or `groups:read`. `/__control/webhooks` with `deliver` and `wait`.

Done when: a URL that doesn't echo the challenge is sent no event, and `/__control/webhooks` says why; a signature verifies as the documentation's example does, with its own numbers; a receiver that fails twice gets the third attempt five minutes of the clock after the second, with the right headers and the first body; a saved log replays its attempts and calls nobody.

### S10. Message and reaction events

Depends on: S7, S8, S9.

`message` for the four subscriptions with `message_changed`, `message_deleted` and `thread_broadcast`; `app_mention`; `reaction_added`, `reaction_removed`. Who is told: subscription, scope, membership. An app is told of its own bot's messages. Each payload passes S2.

Done when: a table test has an event against a bot that lacks the subscription, the scope, the membership, and none of them; a mention sends two requests, in the log's order; an edit by a person reaches the app as `message_changed` with the message before and after.

### S11. A Bolt app end to end

Depends on: S5, S10.

`examples/slack`: a consumer in Go to copy, which verifies signatures by hand, answers a mention in a thread, reacts, and keeps a copy of a channel from the events alone. A Bolt for JavaScript app, pinned by a lock file with its integrity hashes, started by a test against the twin on the real clock: it answers a mention and adds a reaction, and a person's messages come from `/__control/events`. The README's part for the twin, run by a test. Contracts for both.

Done when: both pass with outbound access to the twin alone; Bolt's own signature check passes, and fails when the twin's clock is started an hour back; where either meets `twin_not_implemented`, the method is listed in a backlog file as [Buildkite's client gaps](buildkite-client-gaps.md) are.

### S12. The relations

Depends on: S10.

[The design's relations](../../docs/slack.md#relations), over worlds from a seeded generator: people post, reply, edit, delete and react in channels a bot is and isn't in, and the events the bot was sent, replayed onto an empty copy, are held against the Web API's reads; every list is paged at every limit.

Done when: each relation of slice 1 has a test that a deliberate break of the twin fails, one break for each, as [the agreement suite's mutation gate](../../docs/mutation.md) does by hand; a failing world is shrunk to its smallest.

### S13. The example world, the catalogue, and a release

Depends on: S10.

A small world to talk about: a workspace, five people, a deploy bot, three channels, a week of messages with threads and reactions. `docs/events-slack.md`, generated, and Slack's part of [your own world](../../docs/your-own-world.md). `slack-twin` in the release beside the other three, with its image.

Done when: the page's commands are run by a test; the release test names four twins.

## Slice 2: an app people use

In this order; each is a card or two. Depends on slice 1 unless said.

- **T1. Socket Mode.** Depends on: E1. App-level tokens, `apps.connections.open`, `hello`, envelopes and acknowledgements, `disconnect` on the clock, ten connections. The same events as HTTP, and Bolt in Socket Mode end to end.
- **T2. Direct messages.** `conversations.open` and `.close`, `message.im` and `message.mpim`, who may open one with whom.
- **T3. Block Kit, validated.** A validator written from the pages of a list of blocks (`section`, `actions`, `divider`, `context`, `header`, `image`, `input`) and elements (`button`, `static_select`, `overflow`, `plain_text_input`, `checkboxes`, `datepicker`) and of the text and option objects, with the documented limits; `invalid_blocks`; any other `type` is `twin_not_implemented`. `blocks` in `chat.postMessage` and `chat.update`. Alone: T4 to T7 stand on it.
- **T4. A click.** `action_taken`, `block_actions`, `trigger_id` and `response_url` on the clock, a post to a `response_url`, `/__control/interactions`.
- **T5. Slash commands.** `command_run`, the form, the answer as a message, `chat.postEphemeral` and `/__control/ephemeral`.
- **T6. Modals.** `views.open`, `.update`, `.push`, the stack of three, `view_submitted` and `view_closed`, `response_action`, `hash`, `/__control/views`.
- **T7. Shortcuts and the App Home.** `shortcut_used`, `views.publish`, `home_opened` and `app_home_opened`.
- **T8. Incoming webhooks.** `webhook_added`, the post, its refusals as plain text.
- **T9. Files.** The external upload against the blob store, `files.info`, `.list`, `.delete`, `url_private` behind the token, `file_shared`.
- **T10. Channels that change.** Rename, archive, topic, purpose, kick, leave, and their events and messages' subtypes; pins and bookmarks.
- **T11. Scheduled messages.** `chat.scheduleMessage`, its list and deletion, the post on the clock.
- **T12. An app that fails.** Subscriptions turned off at 95% failures, `app_rate_limited`, and the Marketplace's limits by an app's `distribution`.

## Slice 3: an app that is distributed

- **U1. OAuth v2.** `/oauth/v2/authorize`, `/__control/authorizations`, `oauth.v2.access`, several workspaces in a log, `apps.uninstall`, `auth.revoke`, `app_uninstalled` and `tokens_revoked`.
- **U2. A user's token.** User scopes, what a user sees, workspace events, `apps.event.authorizations.list`.
- **U3. Rotation.** `oauth.v2.exchange`, refresh tokens, 12 hours on the clock.
- **U4. User groups, reminders, Do Not Disturb, presence and profiles.**
- **U5. Unfurls and metadata.** `link_shared`, `chat.unfurl`, message metadata and its events.
- **U6. Guests.** Who a guest sees.

## Not carded, and why

- **Captures**: [their own plan](capture-slack.md), which needs a workspace and the owner's word.
- **Enterprise Grid, Slack Connect, search, canvases, lists, workflows, calls, the agent methods**: [not planned](../../docs/slack.md#later).
- **A link to the other twins** (a build's result posted to a channel): each twin calls the other over real HTTP, so it is an incoming webhook (T8) or `chat.postMessage`, and needs nothing of its own but [two twins on one clock](buildkite-cards.md#not-carded-and-why), which no twin has yet.
- **A manifest as an `app_created`**: `slackapi/manifest-schema` wasn't read. The first card that finds the event's own members awkward reads it.
