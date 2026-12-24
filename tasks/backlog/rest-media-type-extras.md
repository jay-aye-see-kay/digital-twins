# REST media type extras

Needs test org: record first (`scripts/capture/media-types.sh` asks for each of these).

Left by card 038 ([media types](../../docs/rest-pull-requests.md#media-types)). The gate answers 501 for every GitHub media type an operation doesn't serve; these are the ones consumers are likeliest to send:

- The body types, `raw`, `text`, `html` and `full` (`+json`), on pull requests, issues, issue comments, reviews and review comments: they change `body` or add `body_text` and `body_html`, so they need GitHub's Markdown rendering, which is its own model.
- The patch of a merge commit (`GET /repos/{o}/{r}/commits/{ref}`), which answers 501; a commit's `sha`, `diff` and `patch` and a comparison's `diff` and `patch` are served.
- The patch of a commit that changes a binary file: GitHub writes a `GIT binary patch`, deflated by its zlib (observed on cli/cli #12866, where local git's deflated bytes differ). Serving it would mean matching GitHub's compressor byte for byte, or the recording showing that consumers only need it to apply.
- The diff size limits: the twin 501s at 300 files or 20,000 lines, where GitHub is believed to answer 406. Model the 406 once the recording shows its body and edges.
