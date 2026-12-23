# Capture: what is left to ask about an App's writes

> The [App writers' open questions](../../docs/app-writers.md#open-questions) that no other capture note covers. The setup and safety rules are [App writer live evidence](app-writer-live-evidence.md)'s.

Needs test org: yes, with an installed App that writes.

- **Attribution.** A conversation comment, a review and a review comment by the App: its login on each API, `type`, `author_association` and `performed_via_github_app`, read by the App, a member and, on a public repository, an anonymous viewer. The App private, then public: who sees its object?
- **A missing grant.** An App without Pull requests: each read and write of a pull request on both APIs, with the status, message and GraphQL error type.
- **Other people's comments.** With `contents:read` and then `contents:write`, edit and delete a person's conversation comment and review comment.
- **A locked conversation.** With `contents:read` and then `contents:write`, comment, review, reply, resolve, and edit its own comment there.
- **A team's request** ([P24](../../docs/domain-pull-requests.md#open-questions)). A team is asked to review, and the App submits a comment and an approval. Is the team still asked? The twin says it is.
