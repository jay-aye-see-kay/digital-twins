# What is left of actions fetched from the twin

`github-runner` [runs composite and JavaScript actions](../../docs/actions-runner.md#uses) that the twin has (card 368). Left:

- `runs.pre` and `pre-if`: before a job's first step, for actions of a repository alone.
- A story, or a script, that mirrors a real action into a world (`actions/checkout`, `softprops/action-gh-release`): a public repository of its name with its `action.yml` and `dist`, and its tags. A dry run of the first worked. A test can't fetch one, so it would be a world to make by hand, or with the network.
- The owner's idea (2026-12-28): a seed option that names upstream repositories and refs to mirror into a world, fetched from github.com once and cached, so that an action is real code with one line of configuration. It would settle whether the stand-in for `actions/checkout` stays: a mirrored one runs in its place already. The two artifact stand-ins stay until the twin serves that service.
- The node that an action names (`node20`, `node24`), where the machine has several.
- `$/path`, the action's own repository at the running commit (documented; not on GitHub Enterprise Server).
- The twin's answer for the tarball of a ref that isn't there is a 501 by name: a capture would let the runner tell "no such ref" from "no such repository".
- `docker` actions stay refused by name.
