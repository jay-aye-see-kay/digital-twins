# REST media type extras

Needs test org: record first (`scripts/capture/media-types.sh` asks for each of these).

Left by card 038 ([media types](../../docs/rest-pull-requests.md#media-types)). The gate answers 501 for every GitHub media type an operation doesn't serve; these are the ones consumers are likeliest to send:

- The body types where card 270 left them refused, with what isn't known ([body types](../../docs/rest-pull-requests.md#body-types)): `text` and `html` on an issue, `full` on one with a pinned comment, every type on reviews, review comments and the pull request and issue writes, and any body that needs GitHub's Markdown rendering, which is its own model.
- The patch of a merge commit (`GET /repos/{o}/{r}/commits/{ref}`), which answers 501; a commit's `sha`, `diff` and `patch` and a comparison's `diff` and `patch` are served.
- The patch of a commit that changes a binary file: GitHub writes a `GIT binary patch`, deflated by its zlib (observed on cli/cli #12866, where local git's deflated bytes differ). Serving it would mean matching GitHub's compressor byte for byte, or the recording showing that consumers only need it to apply.
- A commit's or a comparison's diff past a size limit: the twin serves any size, and the description says only that larger diffs "may time out and return a 5xx status code". A pull request's 406 past 300 files is served (believed).
