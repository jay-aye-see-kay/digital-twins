# Capture an App's webhook deliveries

Needs test org: yes, all of it. An installed App whose webhook is on, with its key, and a way to receive or read its deliveries. The lab's reader App has its webhook off and the writer App can't be installed. No prerequisite for cards 180 to 192.

> What only a real delivery can settle in [webhooks](../../docs/webhooks.md#open-questions), most urgent for a reviewer App first.

`GET /app/hook/deliveries/{id}` returns the request's headers and payload, so most of this needs no public endpoint: point the hook at any address that refuses, act, and read the log with the App's JWT. A second pass needs an endpoint that answers 200, 302, 500 and not at all.

1. **A push to an open pull request** under a rule that dismisses stale approvals, with one: which events come, in what order and how far apart, and is there a `pull_request_review` `dismissed` (W5, W11)?
2. **Check runs**: one created already complete (W6), a suite the App makes itself (W13), and the App's own runs and comments coming back to it (W12). A run and a suite rerequested, each beside a `GET` (W34); a completed run given another conclusion (W35); a branch made, then moved, over the refs API to a commit with no suite, and a pull request reverted (W36); a run made with no `external_id` (W37). A button pressed, whole.
3. **The headers** of any App delivery: `X-GitHub-Hook-Installation-Target-Type` (W1), the user agent, the GUID's version.
4. **Failures**: `status` and `status_code` for a refused connection, a timeout, a redirect, a 500; is a redirect followed (W3, W4)? And for an endpoint that hangs up without answering (W20)?
5. **The payload's version**: is `merge_commit_sha` there (W2)? Keep whole payloads for each event served, as the first real evidence for the schemas.
6. **`issue_comment`** on a pull request, to an App with Pull requests and not Issues (W8).
7. A base branch deleted under a stacked pull request (W7); `ping` after changing the URL and reactivating (W9); redelivering after 3 days, and after changing the URL (W10); a run left for 14 days (W14).
8. **The configuration**, which needs only an App's JWT and no deliveries: `GET` and `PATCH /app/hook/config` for an App with no webhook, a `PATCH` with no field and with each value GitHub may refuse, then the secret set empty and to its mask (W15). `events` of an App with Checks: write, with a webhook and without (W16).
9. **The App's own events**: an installation that only loses a permission (W17), one going from all repositories to selected and back with every one selected (W18), and a repository made, forked and deleted under an installation on all (W19). Is `requester` ever there without a request, and are the installation's times UTC with milliseconds, as its App reads them?
10. **Pull requests**: an `opened`, a `synchronize`, a `labeled` and a team's `review_requested`, whole, each beside a `GET` made at once: where the merge settings are, and which label and team fields there are (W26), with Members: read and without (W27). A body added to a pull request opened without one (W21); a branch pushed to while its pull request is closed, then a reopening (W22); the head and the base branch of an open pull request renamed (W23) and the head deleted (W24); a label and a milestone in use deleted (W25); a review by someone asked for one (W28).
11. **Reviews and comments**, whole, each beside a `GET`: a review submitted with inline comments, a bare approval, a reply and a comment made alone (W33): is `submitted` sent for each, with which `state`, `body` and `updated_at` (W29), and are Copilot's fields there (W26)? A body given to a bare approval (W21), and a comment and a review edited to the same text (W31). An issue's `comments` as its first comment is created, and as it is deleted (W30). A thread resolved: is there an `updated_at`, and whose (W32)?

Use synthetic repositories, and take secrets, tokens and addresses out of what is kept. Compare each payload with a `GET` as the installation made at once after it, which is the twin's rule for payloads.
