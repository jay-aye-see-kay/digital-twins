# Stars and watches when access goes

A repository made private loses its stars and watchers since card 274, believed from GitHub's page on visibility, from memory ([stars and watching](../../docs/domain.md#stars-and-watching)); `collaborator_removed` takes back the star, from the description of remove-collaborator. Left:

- **A member removed, or a team's access taken away**: the twin keeps the star and the subscription, and the counts count them. No document says what GitHub does, so nothing changed.
- **A removed collaborator's subscription**: the description speaks of the star alone.
- **Read the visibility page again**, for its exact words, and for whether someone who ignores the repository still does.

Settle them with `org-writes.sh`: star and watch a private repository as a collaborator and as a member, remove each, and read the counts and the lists as an owner; and make a starred, watched and ignored public repository private, then public. See whether each bumps `updated_at`, and whether `star` `deleted` is sent (W118, [webhooks](../../docs/webhooks.md#open-questions)).
