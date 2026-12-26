# Block effects extras

Card 078 modelled blocks and their effects on grants and invitations; cards 070 and 075 landed beside it. These interplays are believed: the pinned descriptions of the blocks say nothing of them, so each needs `org-writes.sh`'s block chapter to confirm it:

- **Team invitations**: a blocked non-member added to a team is a 422 with create-invitation's wording, as `member_invited`'s `ErrBlocked` is everywhere (believed).
- **The wording** of add-collaborator's 422 for a blocked user ("User is blocked" is believed), and whether an invitation's accept by a user blocked after it was sent is refused (the twin cancels the invitation with the block, so it can't be accepted).
- **An owner's personal block and teams:** whether a team maintainer can add a member whom an owner has personally blocked (the twin allows it: personal blocks only refuse joining the organisation).
- **The cascade of a blocked admin collaborator's sent invitations** (the twin cancels them, as `CollaboratorRemoved` does; believed).

Card [293](../done/293-blocked-user-writes.md) read [GitHub's two pages](../../docs/domain.md#a-blocked-users-writes-to-issues-and-pull-requests) item by item. What they say and the twin doesn't do:

- **Mentions**: a blocked user can't send the blocker "any notifications, including by @mentioning your username". The twin has no notifications, but their mention subscribes the blocker to the thread and adds a `mentioned` event. Whether GitHub does either isn't said.
- **Votes** on comments are deleted with the block. Whether a reaction is one isn't said, and the twin keeps them.

What the pages don't say, and the twin does silently:

- **Forks of private repositories.** A block that takes a grant on a private repository, the blocked user's or the blocker's own, leaves the fork they have of it. Removing a collaborator deletes it, by the description of `repos/remove-collaborator`, and is 501 for that. The block could be refused by name the same way, until [the cascade](membership-write-extras.md) is modelled.
