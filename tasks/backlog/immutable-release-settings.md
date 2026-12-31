# Immutable releases: the settings

`immutable` is `false` of every release in the twin ([releases](../../docs/domain-releases.md)), as nothing turns immutable releases on: `repos/check-`, `enable-` and `disable-immutable-releases` and the six `orgs/*immutable-releases*` operations are refused by name (milestone 1's `later`, for the releases domain).

What it takes: a repository's setting and an organisation's (all, none, selected) as writes; a release published while it is on is immutable, for good; then its tag can't move or be deleted, its assets can't be added, replaced or deleted, and the tag's name can't be used again once the release is deleted. What stays editable: the title, the notes, prerelease and latest. GitHub's page is "Immutable releases"; the answers to each refused write aren't in it.
