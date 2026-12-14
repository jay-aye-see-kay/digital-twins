# GraphQL legacy node IDs

`node(id:)` and `nodes(ids:)` should accept the legacy format (`MDEwOlJlcG9zaXRvcnkx...`, the base64 of `010:Repository1`): GitHub resolves it to the same object, returns the new ID in `id`, and adds a warning to the response (observed 2026-11-29):

```json
"extensions": { "warnings": [ { "type": "DEPRECATION", "message": "The id MDEw... is deprecated. Update your cache to use the next_global_id from the data payload.", "data": { "legacy_global_id": "MDEw...", "next_global_id": "R_kgDOV_KiMQ" }, "link": "https://docs.github.com" } ] }
```

Card 010 answers "not found" for them. Needs: the legacy prefixes for user (`04:User`), organisation (`012:Organization`), repository (`010:Repository`) and bot (`03:Bot`, believed); one warning per legacy ID in `extensions.warnings` (gqlgen's `RegisterExtension` replaces a key, so a per-request collector is needed); and the ID the legacy form maps to for a type whose new ID prefix differs. Also observed: an ID with the wrong type prefix and an ID in the other space (`R_` plus an organisation's ID) resolve in GitHub's own ID spaces, which the twin doesn't share.

Commits too (the scopes capture, 2026-12-01): REST's `pulls/list-commits` gave the lab's commit dated 2020-01-02 the legacy `MDY6Q29tbWl0...` (`06:Commit<repo id>:<sha>`) and its 2026 commits next-generation `C_kwDO...` IDs, in one repository. The git commits API answered the same for commits dated 2020 and 2021. So which format a commit gets seems to depend on its date, with a cutoff somewhere between 2021-03-04 and 2026-11-29. Card 108 gives a commit committed before 2022 (`ids.LegacyCommitsBefore`, believed) the legacy ID in both APIs, and `ids.ParseCommitNode` reads either. Finding the real cutoff, and whether the author or committer date decides, needs commits with dates between those (writes in `sandbox-a`).

Accounts are done (card 086): the twin gives an account created before 2021 (`orgproj.LegacyNodesBefore`, believed) its legacy ID (`04:User1`, `012:Organization81`, believed `03:Bot`) in both APIs, REST gives the new form with `X-Github-Next-Global-ID: 1`, and `node(id:)` (with every mutation's ID argument, through `ids.ParseNode`) takes an account's ID in either form; the normaliser records a legacy ID as `{{node:K:legacy-User}}` and leaves its insides alone (recording version 9). Left: legacy IDs of repositories and other types on input, the deprecation warning, GraphQL's `X-Github-Next-Global-ID` (GitHub's migration guide says GraphQL takes it too; the twin's GraphQL ignores it), and commits' exact cutoff above.
