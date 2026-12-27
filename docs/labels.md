# How sure a rule is

> The one table of the labels that the docs give their rules, from what real services were recorded to answer down to the twin's own choices, and what each of the designs of Actions, Buildkite, npm and Slack calls them.

The strongest first. **Only what is captured counts as evidence**, and towards a [milestone's score](milestones-scope.md): everything under it is **believed**, which is all that [AGENTS.md](../AGENTS.md#fidelity) and the older docs say. The four designs say what a belief rests on, by a label of their own.

| How sure | Means | In [Actions](actions.md) | In [Buildkite](buildkite.md) | In [npm](npm.md) | In [Slack](slack.md) |
| --- | --- | --- | --- | --- | --- |
| **captured** | The real service answered our test organisation so, in the scenario and at the step it names, and [the replay](fidelity.md) holds the twin to it | none yet | none yet | none yet | none yet |
| **observed** | Seen from outside: what public [repositories](public-ci.md) or [packages](public-npm.md) show. It supports a rule or refutes it, and never proves it | **O** | **O** | **O** and the file's number. Where it and a page differ, the twin does as was observed | not used |
| **documented** | The service says so itself | **D**, GitHub's pinned specs in `specs/github/`; **P**, a page of its documentation, read on the day that the sources give | **[B*n*]**, a page in the sources; **P**, one that was read again | **[A]**, npm's description of its API; **[D*n*]**, a page of its documentation; **[R*n*]**, its registry's repository; **[C]**, its client's source | **[D*n*]**, a page of its documentation; **[A]**, its archived descriptions of its API; **[J]**, **[N]**, **[B]** and **[Y]**, its SDKs' source |
| **reported** | People say so, or old code did it | not used | not used | **[I*n*]** and **[W*n*]**, issues of npm's client and of its website; **[S]**, the registry's source as it was until 2020, the weaker | not used |
| **believed** | Inferred, from a neighbouring rule or from what the service has to do | **believed** for a rule that is built, **I** for one of the design | **believed** | **believed** | **believed** |
| **remembered** | From memory, with nothing read. To be read up before a card relies on it | **M**, and no rule marked so is built | **believed** | **remembered** | **remembered** |
| **(twin)** | The twin's own choice, where nothing of the service's could decide | **(twin)** | **(twin)** | **(twin)** | **(twin)** |

What nothing settles is an **open question** with a number, listed at the end of its doc: **A*n*** for Actions, **K*n*** for Buildkite, **Q*n*** for npm, **L*n*** for Slack, and a letter of its own in others. Where the answer would show, the twin refuses by name, or does what the question's row says.
