# What is left of actions fetched from the twin

`github-runner` [runs composite and JavaScript actions](../../docs/actions-runner.md#uses) that the twin has (card 368). Left:

- `runs.pre` and `pre-if`: before a job's first step, for actions of a repository alone.
- A story, or a script, that mirrors a real action into a world (`actions/checkout`, `softprops/action-gh-release`): a public repository of its name with its `action.yml` and `dist`, and its tags. A dry run of the first worked. A test can't fetch one, so it would be a world to make by hand, or with the network.
- The node that an action names (`node20`, `node24`), where the machine has several.
- `$/path`, the action's own repository at the running commit (documented; not on GitHub Enterprise Server).
- The twin's answer for the tarball of a ref that isn't there is a 501 by name: a capture would let the runner tell "no such ref" from "no such repository".
- `docker` actions stay refused by name.
