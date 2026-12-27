# A labelled pull request's `milestoned` payload

The `pull_request` webhook of a pull request that has a label and is then put in a milestone has `archived_at` and `archived_by` on the label, as REST's labels do. GitHub's schema of that one payload (`webhooks_pull_request_5`) has neither, where its others do. `webhooktest.Checked` finds it (seen in card 349, whose world works around it: `internal/github/hidden`). Leave them out there, and look at `demilestoned` and the plain issue's payloads for the same.
