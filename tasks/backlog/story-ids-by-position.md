# A story's IDs that don't move with the base world

Since card 276 a story's seed file is its own events over `base.jsonl`, and nine of the ten are untouched by a change to the base world. `page-edge-nested` is the tenth: its 199 replies carry `reply_to`, a review comment's ID, which is made from the sequence number of the review that holds it. So its file pins the base world's length (`"after"` in its header, [how a story file is read](../../docs/base-world.md#how-a-story-file-is-read)), and every card that adds or removes a base-world event rewrites those lines and conflicts with the next one there.

Options, none chosen:

- **Tell it first.** Nothing in the story needs the base world's later events, but the story is dated after them, and a story told before the base world isn't layered on it.
- **IDs relative to the delta.** A delta's line could name a comment by how far back its event is, and the join could rewrite it. The join would have to know which payload fields hold IDs, per event type: a new duty for every event type that names one (`reply_to` today; a deleted or edited comment by ID tomorrow), and `world.StoryFile`'s second telling is the test that none is missed.
- **A cause that names its target otherwise**, such as a reply to "the first comment of bob's review of #2". It changes an event's shape, so fixtures are regenerated.
- **Leave it.** One file of ten, and `mise run gen` resolves the conflict.

A second story that replies to a thread, or edits or deletes a comment by ID in its seed, joins `page-edge-nested` (`TestAStoryFileFollowsTheBaseWorldOrSaysItCant` lists them), which is when this is worth doing.
