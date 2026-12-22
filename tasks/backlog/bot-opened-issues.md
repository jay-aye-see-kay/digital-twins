# Issues a bot opened

> Serve a plain issue opened by an App's bot over REST, which answers 501 for it and for every list that holds it.

`issueObj` ([service_issue.go](../../internal/github/rest/service_issue.go)) refuses one because `performed_via_github_app` was unknown. Public issues opened by several Apps, `github-actions[bot]` among them, read `null` in both REST versions on 2026-12-22 ([App writers](../../docs/app-writers.md#public-observations)), unlike a bot's comment, which names its App. Serving `null` would need the refusal removed and tests like `TestAppAttribution`'s. Opening an issue as an App stays a separate question.
