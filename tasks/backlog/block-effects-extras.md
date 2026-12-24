# Block effects extras

Card 078 modelled blocks and their effects on grants and invitations; cards 070 and 075 landed beside it. These interplays are believed: the pinned descriptions of the blocks say nothing of them, so each needs `org-writes.sh`'s block chapter to confirm it:

- **Team invitations**: a blocked non-member added to a team is a 422 with create-invitation's wording, as `member_invited`'s `ErrBlocked` is everywhere (believed).
- **The wording** of add-collaborator's 422 for a blocked user ("User is blocked" is believed), and whether an invitation's accept by a user blocked after it was sent is refused (the twin cancels the invitation with the block, so it can't be accepted).
- **An owner's personal block and teams:** whether a team maintainer can add a member whom an owner has personally blocked (the twin allows it: personal blocks only refuse joining the organisation).
- **The cascade of a blocked admin collaborator's sent invitations** (the twin cancels them, as `CollaboratorRemoved` does; believed).
