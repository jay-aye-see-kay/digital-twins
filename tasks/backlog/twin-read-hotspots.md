# Twin read hotspots

Cards 055 and 062 profiled the twin under the agreement tests and the other test packages and fixed the cheapest waste: a statement cache for reads (055) and for every other statement (062, `projection/conn.go`), associations read once per read (055), a per-request memo for `ReviewCommentByID` (062, `prproj/memo.go`), a cheaper REST representation check (062) and the read clock written only when it moves (062). What is left, by its share of the serial CPU of `go test -short ./internal/github/agreement/` after card 062 (about 44 s at `-cpu 1`):

- **gqlgen's goroutine per field.** At the package's 6 Ps the agreement tests use about twice their serial CPU, mostly in the scheduler. The field gate runs fields one at a time anyway, so the goroutines only park and wake. gqlgen's `worker_limit` only limits list elements: card 062 tried `worker_limit: 1` and measured no difference (two paired runs at load 30, within noise), so it isn't set. The lever would be a dispatcher that runs a selection's fields in order, which gqlgen doesn't offer: `FieldSet.Dispatch` is library code, so it means patching or forking gqlgen.
- **GC and the heap** (about 18%: `gcBgMarkWorker` 10%, `madvise` 8%). Building a twin allocates about 17 MB, much of it `prproj.loadFiles` reading file contents in every tick that recomputes changed files. Loading less per tick, or `GOGC` in the test packages, are options.
- **Reading a pull request** (`prproj.Reader.onePull` about 10%, of which `associations` 7%).
- **REST's representation round trip** (`rest.decodeInto`, about 8%, from 11%): it still marshals the body, decodes and re-encodes it through ogen, and canonicalises both documents. Building the bodies straight into ogen's types would remove the round trip but lose the check that nothing was dropped; running the check only in tests is the other option.
- **modernc's allocator lock**: every SQLite allocation takes one process-wide lock, which is why the agreement package runs best on about 6 Ps (`main_test.go`). Fewer statements prepared (card 062 removed most of the write side's) and fewer allocations are the levers; a newer modernc may also help.

## At a real repository's size

After card 333, measured with `internal/scale`, what still grows:

- **A push to a base with its open pull requests**, about 0.3 ms each: a new test merge, whose tree is hashed whole (`gitmodel.finish`; 60 files there). Keeping each blob's ID beside its content would take most of that away, and [making the merge when it is read](lazy-mergeable.md) all of it.
- **The webhook and the feed rules' states around a push** (`prproj.PushState`), which read every commit of the repository twice, about 1 ms for 1,000. The rules only ask which commits are new, and `git_commits.seq` says.
- **A merge commit in the history between two commits** sends their merge base back to a walk of every commit between them (`gitmodel`'s `ancestry.go`); only lines of single parents are skipped along. A repository that merges with merge commits has a longer walk for an old pull request at every push.
- **An object asked for by a full SHA that nobody has** makes every test merge of the repository to look for it (`Store.Object`).
- **The memory**: each commit's whole listing of files is held twice, by the domain and by the projection, about 100 bytes a file and commit.
