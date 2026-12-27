# Capture Slack

Needs a workspace: a new one on the Free plan, made for this, and the roles of [Evidence](../../docs/slack.md#evidence), none of which there is. Nothing of the Slack twin is built either, so there is nothing to rehearse on yet: this is the order for when both are there. No recording format or replay exists for this twin; the first card makes one, as [GitHub's](../../docs/fidelity.md).

The questions are [L1 on](../../docs/slack.md#open-questions). By role, and in the order of what they would change most. Reads first, as [everywhere](../../AGENTS.md#fidelity): a probe of what is there before anything is made.

1. **`bot-app`, reads alone**, about 40 requests at Tier 2 and up: each served read once in a workspace with a few messages typed by hand, whole answers and headers kept. For which members are always there and which are null (what no source says), IDs' letters and lengths (L7), `X-OAuth-Scopes` and `X-Accepted-OAuth-Scopes` (L3), every list at `limit` 1 and 2 for its cursor and its order, an argument no page has (L2), a `limit` over the maximum (L4), a cursor made up.
2. **`bot-app`, a message's text** (L15), before anything else is written: a post with `&`, `<`, `>`, a bare URL, `<@U…>`, `<!here>` and an emoji's name, read back by `conversations.history`.
3. **`narrow-app`**: `missing_scope` for a method with one scope, with several and with two `types`; a channel it isn't in, and one that isn't there, for which comes first (L3).
4. **`bot-app`, writes**: post, reply, reply to a reply, broadcast, edit, delete; a parent deleted that has replies (L8); `conversations.replies`' order; reactions to their refusals (L9, without looking for the limits); a channel's name to each of its refusals.
5. **`receiver`, by Socket Mode first** as it needs no address, then HTTP: the events of step 4, whole, with their wrappers; whether an edit mentions (L11); the same event both ways; the headers; a receiver that answers 500, for the retries' times, headers and bodies (L14); one that sleeps four seconds; one slow receiver and ten messages, for order (L12). A handful of failures only: an app that fails most of its deliveries is turned off.
6. **`member` and `owner`, by hand**, from a script of steps while the receiver records: a person's message, edit and reaction; `cant_update_message` for the bot; then, when slice 2 is wanted, a click, a command, a modal submitted and dismissed, the Home tab opened, with a `response_url` used a sixth time and after 30 minutes (L10), and a `trigger_id` used at 4 seconds.
7. **The relations**, run against Slack as they are against the twin: each needs no expected answer, and a break is a finding.

Never: finding a rate limit by hitting it (L1, L5). A 429 that happens is kept.

What a Free workspace can't show, and whether a developer sandbox can be had, is L13: read the two pages before making the workspace.
