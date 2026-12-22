# 163: Docs that cost less to read

Depends on: 159, 160, 161, 162

## Goal

An agent picking up a card reads what is true now, once, and doesn't pay for history.

## Context

The docs are 1.2 MB, and the median feature commit touches 8 docs or task files. `milestones.md` is 27 KB, was edited in 124 of 296 commits, and repeats numbers `mise run fidelity` prints. AGENTS.md is 27 KB, loaded into every session, and about half of it is a long index of the docs. Git and `tasks/done/` already keep the history.

## In scope

- **`tasks/milestones.md`**: a short table (milestone, status, scope link, what is left, next cards) with no per-card history and no scores. A card no longer edits it when it finishes, only when a milestone's status changes; the workflow in `tasks/README.md` and AGENTS.md says so.
- **AGENTS.md**: one short line per doc in the index. The rules and decisions keep their meaning.
- **`docs/`**: remove card-by-card history, dated score snapshots, and a fact's second and third copies, leaving a link to the one home. State what a doc is the home of where that isn't obvious.
- **What a feature card must update** in the docs, written down in one place, as short as it can be.

## Out of scope

Dropping evidence: what was captured, where, what is believed, and open questions all stay. `docs/initial-brief.md`, `docs/releases/` and `tasks/done/` are records, and aren't edited. Card numbers in Go comments.

## Done when

- [x] `milestones.md` is under 5 KB and AGENTS.md under 18 KB.
- [x] Every link and anchor in AGENTS.md, `docs/` and `tasks/ready/` resolves, and so does every doc anchor named in Go comments that resolved before.
- [x] No captured or believed rule, capture reference or open question is lost: the Outcome says how that was checked.
- [x] `mise run verify` passes.

## Outcome

| File                 | Before    | After     |
| -------------------- | --------- | --------- |
| AGENTS.md            | 27,746    | 17,987    |
| tasks/milestones.md  | 27,073    | 4,382     |
| docs/\*.md, all      | 1,203,296 | 1,152,448 |
| raw-captures         | 69,337    | 55,565    |
| domain               | 99,527    | 90,757    |
| fidelity             | 41,136    | 33,948    |
| domain-pull-requests | 106,664   | 101,432   |
| test-org             | 48,720    | 46,459    |

Every session now loads 10 KB less, and a card no longer reads or edits `milestones.md`. `docs/` itself is only 4% smaller: most of it is rules with their evidence.

**What a feature card updates** is written once, in [AGENTS.md](../../AGENTS.md#updating-the-docs): one domain doc, and the others only if they apply. `milestones.md` changes only with a milestone's status.

**Removed, by kind**: score tables and dated scores; the story of each capture run (attempts, "next batch", "ready to run"); "card NNN added this" for finished cards, in 28 docs; claims that had gone stale (write endpoints listed as not implemented, "v1", "nothing replays it yet"); questions already answered, cut to their answer under the same number; `domain.md`'s second copy of the REST list rules, now links to [REST organisation](../../docs/rest-organisation.md); superseded request counts in `mutation.md`; and, in `fidelity.md`, which card implemented which write, three rows for causes no longer declared, and the finished cards' cause table.

**Left, and why**

- `rest-organisation`, `domain-issues`, `rest-pull-requests`, `graphql-organisation`, `graphql-pull-requests` and `app-writers` lost only narration (each under 2%). They were searched for history, stale words and runs of 14 repeated words, not read end to end. The search found few copies; a fact told twice in different words would not show.
- Records of a decision (`writes-now`, `agreement-scaling`, `organisation-domain-first`, `tools-and-shipping`, `test-org-setup`) keep their history.
- "Card 049, 050 and 051 progress" keep their headings in `raw-captures.md`, as code, scripts and done cards link to them and the cards are open.

**How evidence was checked.** Two scripts, outside the repo, ran before and after.

- _Links_: 33 broken before, 20 after, none new, and none in AGENTS.md, `docs/` or `tasks/`. The 20 are in code and scripts: six are fixture paths, not docs, one is an anchor in `rest/fields.txt` (a generator input, left alone), and the rest quote a phrase that was never a heading. Three anchors in Go comments and one path in a `mise.toml` comment were corrected.
- _Evidence_: every capture reference, date, code span, and sentence marked captured, observed, believed or open, compared across all docs. Three references and two dates are gone. `diffs` 062 is still in [the pull request domain](../../docs/domain-pull-requests.md), worded differently; `pr-bumps` 400 and 512 were counts of divergences, not steps; the dates were those of score entries. The marked sentences reported as changed were filtered to those that lost 45% or more of their words, and that list was read: rewording, merged copies, answered questions, or history. For the others, less card numbers and links, the runs of words found nowhere in the docs afterwards were read (21 sentences): the same kinds, and nothing of evidence.

**Rule sentences reworded in AGENTS.md** (old, then new). Everything else in the rules is as it was.

1. "A single binary (run however people like, for example in Docker; how it ships)": the parenthesis is now only the link.
2. "each domain is taken to 100% for reads and writes together. The first domain is organisations: … including what each kind of viewer can see. The second is pull requests: …": "each domain is taken to 100% for reads and writes together, organisations first, including what each kind of viewer can see." The lists are in the milestones table and the scopes.
3. "the seed file, the `/_twin` control endpoints, and later API writes and git push hooks": "the seed file, the `/_twin` control endpoints, API writes and git pushes".
4. "Generate the API's shape from GitHub's published specs" and "Field names, nullability, enums and connection shapes come from the specs": "Generate the API's shape (field names, nullability, enums, connections) from GitHub's published specs".
5. The "Shape" and "Decided for both" bullets, which said the same thing twice: one bullet for GraphQL and one for REST.
6. "`mergeable` from a real test merge …, made again whenever either moves (mergeability)": the link is gone.
7. "with exact author and committer dates: `gitmodel`'s objects, which it hashes as git does, as loose objects (not go-git; git)": "with exact author and committer dates, as `gitmodel`'s loose objects, hashed as git does (not go-git)".
8. "`git http-backend` (shelling out is not cgo) serves clones": without the parenthesis.
9. "never linked in: git isn't a library, and libgit2 has no server side and needs cgo": "never linked in", with a link to why.
10. "Git 2.31 or later is needed for pushes": "They need git 2.31 or later".
11. Seeding's "all through the one append function": gone, as the append rule says it.
12. The list of boundary stories ("100 vs 101 items at page edges …"): a link to [the stories](../../docs/base-world.md#boundary-stories).
13. "Mark unobserved rules believed and track concrete verification gaps": gone, as sentence 15 says it.
14. "Passing contracts, agreement or schema checks never counts as recorded evidence" and "Milestone MET retains its existing meaning": "… never counts as recorded evidence, nor towards MET".
15. "implement behaviour supported by GitHub's pinned specs, documentation and the model. Label those rules believed, document which states are unsupported, test them offline and leave a concrete capture task": "implement what GitHub's pinned specs, documentation and the model support, label those rules believed, document which states are unsupported, test offline and leave a concrete capture task".
16. "(in the spirit of octokit/fixtures)" and one link to the fidelity doc: gone.
17. "For timestamps compare format (ISO 8601, `Z`, whole seconds), relations (…) and order, not exact values": "Compare timestamps by format, relations and order, not value".
18. "Facts to pin down first: …" with the raw captures paragraph: gone, as most are settled and in the domain docs.
19. The vocabulary's "Digital twin" row: gone, as the opening paragraph says it.
20. "take the lowest-numbered card in `ready/` …": left to the tasks README, linked.
21. "When a card finishes, update its milestone's row": replaced by the new rule, on a change of status.
22. The four `mise run` comments, shortened. "or direnv with `.envrc`", "pinned by `flake.lock`" and "CI smoke-tests images on main and runs the release gate on version tags": gone.
23. The mutation gate: "and commits `scores.txt`: `check` must keep killing every mutant `verify` kills" and "The harness refuses to start unless `MUTANTS_I_AM_MAIN=1` is set" are left to [the mutation doc](../../docs/mutation.md), linked.
24. "Codegen and cold builds are slow (gqlgen's output takes minutes to compile and lint)": "Codegen and cold builds take minutes".
25. "and the other generators write only what changed, so a gen with nothing changed takes about a second and leaves every mtime alone": gone.
26. "their generators and loaders refuse a line listed twice, naming it": "a line listed twice is refused, by name".
27. "err113 bans ad hoc errors and `==` comparisons": "no ad hoc errors or `==`". "generated code is exempt, and any other exception goes in its allowed list": "an exception goes in its allowed list".
28. Docs: "Each fact has one home; elsewhere, link to it" is new.

Nothing changed in what the agreement suite selects, samples or skips.
