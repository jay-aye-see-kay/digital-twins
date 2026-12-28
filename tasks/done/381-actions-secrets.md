# 381: Secrets of repositories and organisations

Depends on: 379

## Goal

`gh secret set`, Terraform and a backend write GitHub Actions' secrets of a repository and of an organisation over REST as on GitHub: a real public key to seal a value with, the secret kept without ever being shown, and what a job would have of them.

## Context

[Actions configuration](../../docs/actions-config.md) has variables, which secrets share their names' rules, visibilities and table with. No capture: the pinned descriptions, GitHub's pages and gh's source.

## In scope

- The 16 operations of `actions/secrets` that aren't an environment's, in both versions: the public keys, a repository's four, an organisation's four with its selected repositories (four), and the organisation's secrets that a repository can read.
- A Curve25519 key for each repository and organisation, from the twin's seed, and its `key_id`. The twin opens what was sealed with it, to keep the value for a runner.
- `gh secret set` and `gh variable set` as contract examples.
- What a job has of secrets and variables, for the card that hands a job to a runner.

## Out of scope

- An environment's secrets; Dependabot's, Codespaces' and agents' secrets; hiding a secret in a log, which is a runner's work.

## Done when

- [x] Each operation answers as documented, or refuses by name what no page says. No answer has a secret's value.
- [x] The pinned gh sets a secret and a variable, and the twin has the value that gh sealed.
- [x] A saved log replays to the same secrets under another seed.
- [x] `mise run verify` passes.

## Outcome

**Built.** The 15 operations of a repository's and an organisation's secrets, in both REST versions; five event types (`actions_secret_set`, `_deleted`, `_repositories_set`, `_repository_added`, `_repository_removed`); `internal/github/sealedbox`, libsodium's sealed box over `golang.org/x/crypto/nacl/box`; and `orgdomain.Domain.ActionsSecrets`, what a repository's jobs have. The rules, each with what it rests on, and V10 to V14: [secrets](../../docs/actions-config.md#secrets) and [what a job has](../../docs/actions-config.md#what-a-job-has).

**The key** is a real Curve25519 key for each repository and each organisation, made of the twin's seed and the owner's ID (`twin.Draws.Seed`, which is no draw from the stream, so a read of it can be verified). The pinned gh seals with it and the twin opens what gh sealed: the contract "Set variables and secrets with gh" (`TestConsumerConfiguresActionsWithGh`), which also sets variables with `gh variable set` and sees a job's `if: vars.DEPLOY == 'true'` skip and then queue it.

**Decisions**

- **The twin opens a secret as it is sent and the event has its value**, so a seed's author writes `"value"` and needs no key, and a saved log has the same secrets under another seed. GitHub keeps it sealed until a job reads it. The log holds made-up secrets, as it holds made-up tokens; the doc says that a real one doesn't belong there.
- **What doesn't open is taken, and is a secret nobody can read** (`"sealed": true`), believed from GitHub's own account of when it decrypts (V10). A `key_id` that isn't the key's is a 422, in the twin's words (V11).
- **Listing the selected repositories of a secret that isn't `selected` is a 409**, though the description gives the 409 only to its sibling operations (V14).
- **A new dependency**: `golang.org/x/crypto` v0.58.0, the newest that moves no other module of `go.mod`. For the owner to confirm.

**Refused by name** (501): an empty secret, more secrets than the limit, `selected_repository_ids` with another visibility, a selected repository that isn't the organisation's.

**Scope.** `actions/secrets`: 15 in, an environment's 5 later; milestone 9 is at 66 in and 15 later, 596 in none.

**For the card that hands a job to a runner**: `ActionsSecrets(repo)` gives name, value and `Sealed`. A fork's pull request gets none but `GITHUB_TOKEN`, which is that card's to ask of the run.

**Other packages touched.** `internal/github/hidden` names `{secret_name}` among what no App of its lab may read. `service_milestone.go` got a constant for `"title"`, which the generated list of omitted fields now has five times.

**The agreement suite** selects, samples and skips as before: eight reads in `checkRESTUnmatched` with a reason, seven writes sent by `TestSecretsReadBack`, five bump cases that expect nothing.

**Found on the way**: every `nix develop -c` on a dirty tree copies the tree into `/nix/store`; 166 copies had filled the disk. `nix print-dev-env` once, and sourcing it, avoids that. Told to the main session.

**Deferred.** An environment's secrets; Dependabot's, Codespaces' and agents' secrets, which are other categories of the API; the first-100 and 256 KB cut-offs of what a workflow reads. Steps 6 to 9 of [the capture](../backlog/capture-actions-config.md).
