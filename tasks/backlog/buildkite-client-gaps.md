# What Buildkite's own clients lack in the twin

From running `go-buildkite` 5.43.0 and `bk` 3.78.0 against it ([card 330](../done/330-buildkite-backend-end.md)): what they ask for that is refused by name, or that an answer hasn't got. The whole lists are [`go-buildkite.txt`](../../cmd/buildkite-twin/testdata/go-buildkite.txt) and [`bk.txt`](../../cmd/buildkite-twin/testdata/bk.txt). In the order a consumer meets them:

1. **Annotations**: `bk build view` lists a build's, all scopes, and fails without them. Two events by an agent or a user (`annotation_created`, which can append to one of the same context, and `annotation_removed`), one a runner rule can leave, and the page's six operations. `body_html` is Markdown as Buildkite renders it, which no page describes: `body_format=raw` and `omit_body` need none of it, but `bk` asks for the HTML.
2. **A paused agent reads as idle**: `bk agent list --state paused` finds none, as it looks at `paused` in each, which no page shows ([K1](../../docs/buildkite.md#open-questions)). `go-buildkite` has five such fields, with their types. To serve them on a client's word, the description needs a mark for a field that no page has, and `compare` to take it.
3. **`GET …/rate_limit`**: documented whole, and the twin has the counts.
4. **`reprioritize`** a job: the event is in [the design](../../docs/buildkite.md#causes), and a rule's jobs need a word of it ([card 327](../done/327-buildkite-runner-rules.md)).
5. **Step uploads**, listed and one: the events are there. Refused uploads are listed too, and the twin makes no event of those.
6. **Writes of clusters and of a queue** (update, delete). The clients send a PATCH for a queue, a cluster's token and a schedule, where the pages have a PUT: whether both are taken is a capture's to say.
7. **A build's `author`, and a pipeline's two timeouts**, which the client reads and no page shows.
8. **GraphQL's four**: a user by their address, jobs by queue, inviting a user, a pipeline's webhook. With [its slice](buildkite-cards.md#not-carded-and-why).
