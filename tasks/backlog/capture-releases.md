# Capture releases

Needs test org: yes, with a member who can push (alpha), a member who only reads, somebody outside, nobody, and for the last steps the writer App and a workflow. No admin, but for the tag ruleset. The questions are [RL1 on](../../docs/domain-releases.md#open-questions): nothing of a release is captured, and the twin refuses by name what these would settle.

In a public repository with three commits on `main`, one on a branch, and a private one beside it, whole answers kept, over both REST versions:

1. **A release at once**: `POST releases` with a tag that isn't there, read by ID, by tag, as the latest and in the list, as each viewer; `git/ref/tags/…`, and whether the tag is annotated. Its `created_at` beside the commit's date, `updated_at`, `node_id`, the scopes headers. (RL1, RL3, RL4, RL14)
2. **A draft**: made, read by ID and by its tag as each viewer, its `html_url`, `tarball_url`, `created_at` and `target_commitish` with none given; then published, and read again. The draft's tag pushed with git before it is published. (RL12, RL14)
3. **The list's order**: releases of an older commit made after a newer one's, a draft among them, two in one second. (RL2)
4. **The latest**: `make_latest` `"false"` on the first release of a repository, on the latest, `"legacy"` with tags `v1.10.0` and `v1.9.0` made out of order, `"true"` for a prerelease and for a draft; a prerelease made a release; the latest deleted. `releases/latest` after each. (RL9)
5. **What isn't said**: a published release made a draft again; its tag deleted, by the API and by `git push --delete`; another `tag_name` for it; a draft of a released tag and two drafts of one tag, each published. (RL5 to RL8)
6. **Refusals**: a `tag_name` of `""`, `a..b` and `v1/x` beside `v1`; a `target_commitish` of `""`, `nope`, a short SHA and a tag, each as a draft too; a reader's and an outsider's write on the public repository; a tag with a `/` read by `releases/tags/`. (RL10, RL12, RL13)
7. **A tag ruleset** (admin) that restricts creations, then a release of a new tag by a member. (RL11)
8. **Webhooks and workflows**: with a repository webhook on everything and a workflow on `push: tags`, a release at once, a draft published, and a release of a tag that was there: the deliveries in order, their senders, and the runs. (RL15)
9. **Workflow files**: a release at a branch that changes a workflow, by a classic token with and without `workflow`, by the writer App with and without `workflows`, and by a job's token.
10. **Assets** (RL16 to RL19): uploads named `my file (1).txt`, `.hidden`, `a..b`, `ü.txt`, with no name, no `Content-Type`, no bytes, a name twice; `label=` empty; the release and the asset read after each. A rename, a label of `""`, `state` set to `open`. Each download without following redirects: the API with `Accept: application/octet-stream`, `browser_download_url`, `releases/latest/download/`, of a public and a private repository and of a draft, with a token and without; a `HEAD` and a `Range` of the link; `download_count` after each. A webhook on everything while an asset is uploaded to a published release.
