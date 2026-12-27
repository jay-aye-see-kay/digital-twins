# GitHub's own runner against the twin

[The decision on who runs a job's steps](../../docs/actions-runner.md#a-githubs-own-runner-actionsrunner) chose a runner of our own, and left `actions/runner` for later. What it would take:

- A capture tool first: a real runner registered with the lab organisation, through a proxy that records registration (`/actions/runner-registration`), the broker (`session`, `message`), the run service (`acquirejob`, `renewjob`, `completejob`), the job's message and the results service (twirp). None of it is in GitHub's specs, so nothing can be built honestly without those recordings.
- Then the surfaces, each a card: registration and the REST lists of runners (documented), the broker and run service, the job's message from the twin's plan and contexts, action downloads (tarballs of the twin's repositories, so a world needs mirrors of the actions it uses), logs and step updates into the twin's logs, artifacts and caches.
- TLS: the runner wants `https`.

Until then `examples/runner` runs steps, and refuses the actions it can't.
