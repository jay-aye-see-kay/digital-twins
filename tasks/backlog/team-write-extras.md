# Team write extras

Card 077 implemented the seven REST team writes, `updateTeamsRepository` and `updateTeamReviewAssignment`, and card 272 a team's default permission and the edit's 201 ([teams](../../docs/domain.md#teams)). What is left is "not implemented", or believed, because neither GitHub's pinned description nor its docs settle it. Each needs a capture (`org-writes.sh`'s `team_pass`, with a test org) before it is modelled:

- **A non-member added as a maintainer** is 501. The description says an owner's add "will send an invitation" and the membership is "pending", nothing of the team role: does GitHub's invitation carry it?
- **A pending invitee and another team.** Adding a pending invitee to a team their invitation hasn't, or removing one from a team it has, is 501: does GitHub change the invitation? The description speaks of someone "who is not an organization member", and says nothing of one already invited.
- **The `moderate` role and an organisation's custom repository roles** on a repository permission are 501: no document says what `permissions`' five flags or GraphQL's `RepositoryPermission` are for them.
- **An edit without `permission`** leaves the team's default as it is (believed). The description gives the field a default, `pull`, and says only of `privacy` and `notification_setting` that they stay when left out: does GitHub reset it?
- **Maintainers who aren't members** on create are a 422 in the twin (the description: "GitHub usernames for organization members who will become team maintainers"); its wording, and whether GitHub invites them instead, aren't known.
- **Whether a member, repository, child team or review assignment change bumps the team's `updated_at`** (none does in the twin).
- **The wording of every refusal**, and every write in `2026-03-10` but the create's deprecation headers.
- **Review assignment's reads while it is off** (the twin's algorithm and count are null then; the schema only says they are nullable), and whether excluded members must be in the team.
